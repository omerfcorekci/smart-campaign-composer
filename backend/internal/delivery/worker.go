package delivery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/mockprovider"
)

const (
	// maxAttempts is how often a message is tried when the provider fails.
	// Being rate limited does not count.
	maxAttempts = 5

	// jobTimeout covers waiting for a slot, one request, and storing the result.
	jobTimeout = 30 * time.Second
	// rescueAfter is when the job of a crashed worker runs again. It must be
	// longer than jobTimeout, or healthy jobs would run twice.
	rescueAfter = time.Minute
	// softStop leaves running sends time to finish on shutdown. Docker kills the
	// process after 10 seconds.
	softStop = 8 * time.Second

	workersPerChannel = 50
)

// Worker sends one message per job.
type Worker struct {
	river.WorkerDefaults[SendArgs]
	db       *pgxpool.Pool
	limiter  *Limiter
	provider *Client
	// firstRetry is the pause after the first failure. It doubles every time.
	firstRetry time.Duration
}

// NewQueue returns the River client that sends messages. Cancelling the context
// given to Start stops it gracefully.
func NewQueue(db *pgxpool.Pool, provider *Client) (*river.Client[pgx.Tx], error) {
	return newQueue(db, provider, time.Second)
}

func newQueue(db *pgxpool.Pool, provider *Client, firstRetry time.Duration) (*river.Client[pgx.Tx], error) {
	workers := river.NewWorkers()
	river.AddWorker(workers, &Worker{db: db, limiter: NewLimiter(db), provider: provider, firstRetry: firstRetry})

	queues := map[string]river.QueueConfig{}
	for _, channel := range Channels {
		queues[channel] = river.QueueConfig{MaxWorkers: workersPerChannel}
	}
	return river.NewClient(riverpgxv5.New(db), &river.Config{
		Queues:               queues,
		Workers:              workers,
		JobTimeout:           jobTimeout,
		RescueStuckJobsAfter: rescueAfter,
		SoftStopTimeout:      softStop,
		Logger:               slog.New(slog.DiscardHandler), // Work logs what matters
	})
}

// NextRetry implements river.Worker: 1, 2, 4, then 8 seconds, each with up to a
// quarter more so that failed messages do not all come back at once.
func (w *Worker) NextRetry(job *river.Job[SendArgs]) time.Time {
	pause := w.firstRetry << min(job.Attempt-1, 6)
	return time.Now().Add(pause + rand.N(pause/4+1))
}

// Work implements river.Worker.
func (w *Worker) Work(ctx context.Context, job *river.Job[SendArgs]) error {
	// A finished or canceled message must not use up a slot.
	if done, err := w.done(ctx, job.Args.MessageID); err != nil {
		return w.stopped(ctx, err)
	} else if done {
		return nil
	}
	message, err := w.prepare(ctx, job)
	var paused *PausedError
	switch {
	case errors.As(err, &paused):
		return river.JobSnooze(paused.For)
	case err != nil:
		return w.stopped(ctx, err)
	case message.status != "pending":
		return nil // An earlier run finished it, or it was canceled meanwhile.
	case !message.consent:
		return w.finish(ctx, job, "skipped", "", "The person withdrew permission for this channel.")
	}

	providerID, err := w.provider.Send(ctx, message.key, message.text)
	var limited *RateLimitedError
	var rejected *RejectedError
	switch {
	case err == nil:
		return w.finish(ctx, job, "sent", providerID, "")
	case errors.As(err, &limited):
		slog.Warn("rate limited by the provider", "channel", job.Queue, "retry_after", limited.RetryAfter)
		if err := w.limiter.Pause(ctx, job.Queue, limited.RetryAfter); err != nil {
			return err
		}
		return river.JobSnooze(limited.RetryAfter)
	case errors.As(err, &rejected):
		return w.finish(ctx, job, "failed", "", err.Error())
	case job.Attempt >= maxAttempts:
		return w.finish(ctx, job, "failed", "", "Gave up after several attempts. The last one may have been delivered: "+err.Error())
	}
	if noteErr := w.noteFailure(ctx, job, err); noteErr != nil {
		slog.Error("store a failed attempt", "message_id", job.Args.MessageID, "error", noteErr)
	}
	return w.stopped(ctx, err)
}

func (w *Worker) done(ctx context.Context, id int64) (done bool, err error) {
	err = w.db.QueryRow(ctx, "SELECT status <> 'pending' FROM messages WHERE id = $1", id).Scan(&done)
	return done, wrap(fmt.Sprintf("read message %d", id), err)
}

type pendingMessage struct {
	status  string
	consent bool
	key     string
	text    mockprovider.Message
}

// prepare waits for the message's turn and reads it, including the consent at
// this moment. Reading comes last, so a permission that was withdrawn while the
// job waited still counts.
func (w *Worker) prepare(ctx context.Context, job *river.Job[SendArgs]) (pendingMessage, error) {
	for {
		slot, err := w.limiter.Acquire(ctx, job.Queue)
		if err != nil {
			return pendingMessage{}, err
		}
		message, paused, err := w.read(ctx, job.Args.MessageID)
		if err != nil {
			return pendingMessage{}, err
		}
		// Another worker may have paused the channel while this one waited, and
		// a slow query may have used up the slot. Then it is not our turn.
		if !paused && !slot.Expired() {
			return message, nil
		}
	}
}

func (w *Worker) read(ctx context.Context, id int64) (message pendingMessage, paused bool, err error) {
	text := &message.text
	err = w.db.QueryRow(ctx, `
		SELECT m.status, m.idempotency_key::text, m.channel, m.recipient, m.subject, m.body,
		       CASE m.channel WHEN 'sms' THEN u.sms_consent WHEN 'email' THEN u.email_consent ELSE false END,
		       c.paused_until > clock_timestamp()
		FROM messages m
		JOIN users u ON u.id = m.user_id
		JOIN channels c ON c.name = m.channel
		WHERE m.id = $1`, id).Scan(
		&message.status, &message.key, &text.Channel, &text.To, &text.Subject, &text.Body, &message.consent, &paused)
	return message, paused, wrap(fmt.Sprintf("read message %d", id), err)
}

// finish stores the final status and completes the job in one transaction. It
// also runs when the job's time is up: the provider has already answered, and
// losing that answer would only cause another attempt.
func (w *Worker) finish(ctx context.Context, job *river.Job[SendArgs], status, providerID, reason string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, w.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE messages
			SET status = $2, provider_id = nullif($3, ''), last_error = nullif($4, ''),
			    attempts = $5, updated_at = now()
			-- A cancellation that came after the request did not stop it.
			WHERE id = $1 AND (status = 'pending' OR (status = 'canceled' AND $2 = 'sent'))`,
			job.Args.MessageID, status, providerID, reason, job.Attempt)
		if err != nil {
			return err
		}
		_, err = river.JobCompleteTx[*riverpgxv5.Driver](ctx, tx, job)
		return err
	})
	return wrap(fmt.Sprintf("finish message %d", job.Args.MessageID), err)
}

func (w *Worker) noteFailure(ctx context.Context, job *river.Job[SendArgs], cause error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := w.db.Exec(ctx, `
		UPDATE messages SET attempts = $2, last_error = $3, updated_at = now()
		-- Also when it was canceled meanwhile: it may have been delivered.
		WHERE id = $1 AND status IN ('pending', 'canceled')`, job.Args.MessageID, job.Attempt, cause.Error())
	return err
}

// stopped gives a job back without using up an attempt when the worker is
// shutting down. Any other error counts as a failed attempt.
func (w *Worker) stopped(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return river.JobSnooze(0)
	}
	return err
}
