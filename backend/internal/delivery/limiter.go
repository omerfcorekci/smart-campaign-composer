package delivery

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The provider allows 100 messages per second and channel. What counts is when a
// request arrives there, and that is a little later than its slot: the worker
// may use the slot up to slotLifetime late, and the network takes time too.
//
// So the requests of one second can come from more than one second of slots.
// With 80 slots per second and 50 ms of lifetime, the network may add almost
// 190 ms before 100 requests could arrive within a second.
const (
	slotInterval = time.Second / 80
	slotLifetime = 50 * time.Millisecond

	// maxPauseWait is how long a worker waits for a paused channel before it
	// gives the job back to the queue.
	maxPauseWait = 5 * time.Second
)

// PausedError means that the channel stays paused for longer than a worker
// should wait.
type PausedError struct{ For time.Duration }

func (e *PausedError) Error() string { return fmt.Sprintf("channel is paused for %s", e.For) }

// Slot is the right to send one message now.
type Slot struct{ expires time.Time }

// Expired reports whether it is too late to use the slot. Using it anyway could
// push the channel over its limit.
func (s Slot) Expired() bool { return time.Now().After(s.expires) }

// Limiter shares one rate limit per channel between all workers. The state is a
// single row per channel in PostgreSQL, and only the database clock counts.
type Limiter struct{ db *pgxpool.Pool }

// NewLimiter returns a Limiter.
func NewLimiter(db *pgxpool.Pool) *Limiter { return &Limiter{db: db} }

// Acquire reserves the next free slot of a channel and waits for it.
func (l *Limiter) Acquire(ctx context.Context, channel string) (Slot, error) {
	for {
		asked := time.Now()
		wait, err := l.reserve(ctx, channel)
		if err == nil {
			// The slot starts between asked+wait and now+wait, because the
			// database answered in between. Sleeping from now means never too
			// early; expiring from asked means never too late.
			if err := sleep(ctx, wait); err != nil {
				return Slot{}, err
			}
			return Slot{expires: asked.Add(wait + slotLifetime)}, nil
		}

		var paused *PausedError
		if !errors.As(err, &paused) || paused.For > maxPauseWait {
			return Slot{}, err
		}
		if err := sleep(ctx, paused.For); err != nil {
			return Slot{}, err
		}
	}
}

// reserve takes the next slot and returns the time until it starts. A paused
// channel gives a *PausedError and takes no slot.
func (l *Limiter) reserve(ctx context.Context, channel string) (time.Duration, error) {
	var wait time.Duration
	err := l.db.QueryRow(ctx, `
		UPDATE channels
		SET next_slot_at = greatest(next_slot_at, clock_timestamp()) + $2::interval
		WHERE name = $1 AND paused_until <= clock_timestamp()
		RETURNING greatest(next_slot_at - $2::interval - clock_timestamp(), interval '0')`,
		channel, slotInterval).Scan(&wait)
	if !errors.Is(err, pgx.ErrNoRows) {
		return wait, wrap("reserve a slot", err)
	}

	err = l.db.QueryRow(ctx, `
		SELECT greatest(paused_until - clock_timestamp(), interval '0')
		FROM channels WHERE name = $1`, channel).Scan(&wait)
	if err != nil {
		return 0, wrap("read the pause of channel "+channel, err)
	}
	return 0, &PausedError{For: wait}
}

// Pause stops a channel for all workers. A shorter pause never ends a longer
// one.
func (l *Limiter) Pause(ctx context.Context, channel string, duration time.Duration) error {
	_, err := l.db.Exec(ctx, `
		UPDATE channels
		SET paused_until = greatest(paused_until, clock_timestamp() + $2::interval)
		WHERE name = $1`, channel, duration)
	return wrap("pause channel "+channel, err)
}

func sleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func wrap(action string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", action, err)
}
