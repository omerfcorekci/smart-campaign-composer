// Package delivery sends the messages of approved campaigns.
package delivery

import (
	"time"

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
