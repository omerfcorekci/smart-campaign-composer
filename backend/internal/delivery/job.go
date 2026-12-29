// Package delivery sends the messages of approved campaigns.
package delivery

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// Channels are the ways to reach a person. Each one has its own River queue and
// its own rate limit.
var Channels = []string{"sms", "email"}

// SendArgs is a River job that sends one message. It carries only the ID: the
// messages table holds everything else, and the queue name is the channel.
type SendArgs struct {
	MessageID int64 `json:"message_id"`
}

// Kind implements river.JobArgs.
func (SendArgs) Kind() string { return "send_message" }

// NewJob returns the job for one message. It does not run before sendAt; the zero
// time means now.
func NewJob(messageID int64, channel string, sendAt time.Time) river.InsertManyParams {
	return river.InsertManyParams{
		Args:       SendArgs{MessageID: messageID},
		InsertOpts: &river.InsertOpts{Queue: channel, ScheduledAt: sendAt},
	}
}

// cancelQueue is apart from the channels, so a cancellation never waits behind
// the messages it should stop.
const cancelQueue = "cancellations"

// VoidArgs is a River job that finds out whether a message got through before
// its campaign was canceled, and makes sure that it never does afterwards.
type VoidArgs struct {
	MessageID int64 `json:"message_id"`
}

// Kind implements river.JobArgs.
func (VoidArgs) Kind() string { return "void_message" }

// Queue adds jobs in the caller's transaction. A River client implements it.
type Queue interface {
	InsertManyFastTx(ctx context.Context, tx pgx.Tx, params []river.InsertManyParams) (int, error)
}

// Canceled counts what a cancellation did.
type Canceled struct {
	// Canceled messages were never given to the provider.
	Canceled int `json:"canceled"`
	// Checking counts the messages that were on the way. The provider is asked
	// about each one; within moments it is either sent or canceled.
	Checking int `json:"checking"`
}

// Cancel stops the messages of a campaign that are not finished.
func Cancel(ctx context.Context, tx pgx.Tx, queue Queue, campaignID int64) (Canceled, error) {
	// One statement for both cases. With two, a message could change from one
	// status to the other in between and slip through.
	rows, err := tx.Query(ctx, `
		UPDATE messages
		SET status = CASE status WHEN 'pending' THEN 'canceled' ELSE 'canceling' END, updated_at = now()
		WHERE campaign_id = $1 AND status IN ('pending', 'sending')
		RETURNING id, status`, campaignID)
	if err != nil {
		return Canceled{}, fmt.Errorf("cancel messages: %w", err)
	}
	var result Canceled
	var jobs []river.InsertManyParams
	var id int64
	var status string
	_, err = pgx.ForEachRow(rows, []any{&id, &status}, func() error {
		if status == "canceled" {
			result.Canceled++
			return nil
		}
		result.Checking++
		jobs = append(jobs, river.InsertManyParams{
			Args:       VoidArgs{MessageID: id},
			InsertOpts: &river.InsertOpts{Queue: cancelQueue, MaxAttempts: maxVoidAttempts},
		})
		return nil
	})
	if err != nil {
		return Canceled{}, fmt.Errorf("cancel messages: %w", err)
	}
	if len(jobs) > 0 {
		if _, err := queue.InsertManyFastTx(ctx, tx, jobs); err != nil {
			return Canceled{}, fmt.Errorf("queue checks: %w", err)
		}
	}
	return result, nil
}
