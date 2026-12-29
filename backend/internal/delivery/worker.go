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

	// Checks of canceled messages. With pauses of up to 30 seconds, they go on
	// for more than an hour when the provider cannot be reached.
	voidWorkers     = 10
	maxVoidAttempts = 150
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

	river.AddWorker(workers, &VoidWorker{db: db, provider: provider})

	queues := map[string]river.QueueConfig{cancelQueue: {MaxWorkers: voidWorkers}}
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
	if open, err := w.isOpen(ctx, job.Args.MessageID); err != nil {
		return w.stopped(ctx, err)
	} else if !open {
		return nil
	}
	message, ready, err := w.prepare(ctx, job)
	var paused *PausedError
	switch {
	case errors.As(err, &paused):
		return river.JobSnooze(paused.For)
	case err != nil:
		return w.stopped(ctx, err)
	case !message.open():
		return nil // An earlier run finished it, or it was canceled meanwhile.
	case !message.consent:
		return w.settle(ctx, job, message, "skipped", "The person withdrew permission for this channel.")
	case !ready:
		return w.settle(ctx, job, message, "failed", "Gave up after several attempts.")
	}

	providerID, err := w.provider.Send(ctx, message.key, message.text)
	var limited *RateLimitedError
	var rejected *RejectedError
	switch {
	case err == nil:
		return finish(ctx, w.db, job, job.Args.MessageID, "sent", providerID, "")
	case errors.As(err, &limited):
		slog.Warn("rate limited by the provider", "channel", job.Queue, "retry_after", limited.RetryAfter)
		if err := w.limiter.Pause(ctx, job.Queue, limited.RetryAfter); err != nil {
			return err
		}
		if message.status == "pending" {
			// This was its first request, and the provider did not take it.
			if err := w.putBack(ctx, job.Args.MessageID); err != nil {
				return err
			}
		}
		return river.JobSnooze(limited.RetryAfter)
	case errors.As(err, &rejected):
		return finish(ctx, w.db, job, job.Args.MessageID, "failed", "", err.Error())
	}
	if noteErr := w.noteFailure(ctx, job, err); noteErr != nil {
		slog.Error("store a failed attempt", "message_id", job.Args.MessageID, "error", noteErr)
	}
	if job.Attempt >= maxAttempts && ctx.Err() == nil {
		message.status = "sending"
		return w.settle(ctx, job, message, "failed", "Gave up after several attempts: "+err.Error())
	}
	return w.stopped(ctx, err)
}

func (w *Worker) isOpen(ctx context.Context, id int64) (open bool, err error) {
	err = w.db.QueryRow(ctx, "SELECT status IN ('pending', 'sending') FROM messages WHERE id = $1", id).Scan(&open)
	return open, wrap(fmt.Sprintf("read message %d", id), err)
}

type openMessage struct {
	// status is "pending" when the provider has never heard of the message.
	status  string
	consent bool
	key     string
	text    mockprovider.Message
}

func (m openMessage) open() bool { return m.status == "pending" || m.status == "sending" }

// prepare waits for the message's turn and reads it, including the consent at
// this moment. Reading comes last, so a permission that was withdrawn while the
// job waited still counts.
//
// When ready is true, the message is marked as "sending" and can go out now.
func (w *Worker) prepare(ctx context.Context, job *river.Job[SendArgs]) (message openMessage, ready bool, err error) {
	for {
		slot, err := w.limiter.Acquire(ctx, job.Queue)
		if err != nil {
			return openMessage{}, false, err
		}
		message, paused, err := w.read(ctx, job.Args.MessageID)
		if err != nil {
			return openMessage{}, false, err
		}
		if paused {
			continue // Another worker paused the channel while this one waited.
		}
		if !message.open() || !message.consent || job.Attempt > maxAttempts {
			return message, false, nil
		}
		// From here on a cancellation has to ask the provider. If it came first,
		// nothing is marked, and nothing may be sent.
		result, err := w.db.Exec(ctx, `
			UPDATE messages SET status = 'sending', updated_at = now()
			WHERE id = $1 AND status IN ('pending', 'sending')`, job.Args.MessageID)
		if err != nil {
			return openMessage{}, false, wrap(fmt.Sprintf("start message %d", job.Args.MessageID), err)
		}
		if result.RowsAffected() == 0 {
			message.status = "canceled"
			return message, false, nil
		}
		// Slow queries may have used up the slot. Then it is not our turn.
		if !slot.Expired() {
			return message, true, nil
		}
	}
}

func (w *Worker) read(ctx context.Context, id int64) (message openMessage, paused bool, err error) {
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

// settle ends a message that should not be sent any more. If the provider may
// have it from an earlier attempt, it is asked first, so the final status is
// certain. If the provider cannot be asked now, the job tries again later.
func (w *Worker) settle(ctx context.Context, job *river.Job[SendArgs], message openMessage, status, reason string) error {
	if message.status == "pending" {
		return finish(ctx, w.db, job, job.Args.MessageID, status, "", reason)
	}
	voided, err := w.provider.Void(ctx, message.key)
	if err != nil {
		return w.stopped(ctx, err)
	}
	if voided.Delivered {
		return finish(ctx, w.db, job, job.Args.MessageID, "sent", voided.ID, "")
	}
	return finish(ctx, w.db, job, job.Args.MessageID, status, "", reason)
}

func (w *Worker) putBack(ctx context.Context, id int64) error {
	_, err := w.db.Exec(ctx, "UPDATE messages SET status = 'pending' WHERE id = $1 AND status = 'sending'", id)
	return wrap(fmt.Sprintf("put message %d back", id), err)
}

func (w *Worker) noteFailure(ctx context.Context, job *river.Job[SendArgs], cause error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := w.db.Exec(ctx, `
		UPDATE messages SET attempts = $2, last_error = $3, updated_at = now()
		WHERE id = $1 AND status = 'sending'`, job.Args.MessageID, job.Attempt, cause.Error())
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

// VoidWorker finishes the messages that were on the way when their campaign was
// canceled.
type VoidWorker struct {
	river.WorkerDefaults[VoidArgs]
	db       *pgxpool.Pool
	provider *Client
}

// NextRetry implements river.Worker. A person is waiting for the answer, so the
// pauses stay short.
func (w *VoidWorker) NextRetry(job *river.Job[VoidArgs]) time.Time {
	return time.Now().Add(min(time.Duration(job.Attempt)*time.Second, 30*time.Second))
}

// Work implements river.Worker.
func (w *VoidWorker) Work(ctx context.Context, job *river.Job[VoidArgs]) error {
	id := job.Args.MessageID
	var status, key string
	err := w.db.QueryRow(ctx, "SELECT status, idempotency_key::text FROM messages WHERE id = $1", id).Scan(&status, &key)
	if err != nil {
		return wrap(fmt.Sprintf("read message %d", id), err)
	}
	if status != "canceling" {
		return nil // The answer to its request arrived in the meantime.
	}
	voided, err := w.provider.Void(ctx, key)
	if err != nil {
		return err
	}
	if voided.Delivered {
		return finish(ctx, w.db, job, id, "sent", voided.ID, "")
	}
	return finish(ctx, w.db, job, id, "canceled", "", "")
}

// finish stores the final status and completes the job in one transaction. It
// also runs when the job's time is up: the provider has already answered, and
// losing that answer would only cause another attempt.
func finish[T river.JobArgs](ctx context.Context, db *pgxpool.Pool, job *river.Job[T], id int64, status, providerID, reason string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE messages
			SET status = $2, provider_id = nullif($3, ''), last_error = nullif($4, ''),
			    attempts = greatest(attempts, CASE WHEN $5 = 'send_message' THEN $6 ELSE 0 END), updated_at = now()
			-- During a cancellation, only the provider's word counts.
			WHERE id = $1 AND (status IN ('pending', 'sending') OR (status = 'canceling' AND $2 IN ('sent', 'canceled')))`,
			id, status, providerID, reason, job.Kind, min(job.Attempt, maxAttempts))
		if err != nil {
			return err
		}
		_, err = river.JobCompleteTx[*riverpgxv5.Driver](ctx, tx, job)
		return err
	})
	return wrap(fmt.Sprintf("finish message %d", id), err)
}
