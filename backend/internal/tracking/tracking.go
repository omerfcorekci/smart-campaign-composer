// Package tracking reports how the delivery of approved campaigns is going. The
// messages table is its only source, so the numbers hold for all workers and
// survive restarts.
package tracking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// listLimit is the number of campaigns that List returns.
const listLimit = 50

// ErrNotFound means there is no approved campaign with the given ID.
var ErrNotFound = errors.New("approved campaign not found")

// Counts is the number of messages in each status.
type Counts struct {
	Pending int `json:"pending"`
	Sent    int `json:"sent"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
	// Canceled counts the messages that a person stopped. None of them arrived.
	Canceled int `json:"canceled"`
	// Checking counts messages of a canceled campaign that were on the way. They
	// turn into sent or canceled as soon as the provider has answered.
	Checking int `json:"checking"`
}

// Status describes the delivery of one campaign.
type Status struct {
	SMS   Counts `json:"sms"`
	Email Counts `json:"email"`
	// A and B compare the two halves of an A/B test. Without a test, everything
	// is in A.
	A Variant `json:"a"`
	B Variant `json:"b"`
	// Scheduled is true until the send time has come, by the database clock.
	Scheduled bool `json:"scheduled"`
}

// Variant counts the messages with one of the two texts.
type Variant struct {
	Messages int `json:"messages"`
	Sent     int `json:"sent"`
}

// Done reports whether every message has reached its final status.
func (s Status) Done() bool {
	return s.SMS.Pending+s.SMS.Checking+s.Email.Pending+s.Email.Checking == 0
}

// Campaign is an approved campaign with its delivery.
type Campaign struct {
	ID         int64     `json:"id"`
	Brief      string    `json:"brief"`
	ApprovedAt time.Time `json:"approved_at"`
	// SendAt is nil when the campaign was sent right after the approval.
	SendAt *time.Time `json:"send_at"`
	Status Status     `json:"status"`
}

// Service reads delivery reports.
type Service struct{ db *pgxpool.Pool }

// NewService returns a Service.
func NewService(db *pgxpool.Pool) *Service { return &Service{db: db} }

const selectCampaigns = `
	SELECT c.id, c.brief, c.approved_at, c.send_at, coalesce(c.send_at > now(), false),
	       count(*) FILTER (WHERE m.channel = 'sms' AND m.status IN ('pending', 'sending')),
	       count(*) FILTER (WHERE m.channel = 'sms' AND m.status = 'sent'),
	       count(*) FILTER (WHERE m.channel = 'sms' AND m.status = 'failed'),
	       count(*) FILTER (WHERE m.channel = 'sms' AND m.status = 'skipped'),
	       count(*) FILTER (WHERE m.channel = 'sms' AND m.status = 'canceled'),
	       count(*) FILTER (WHERE m.channel = 'sms' AND m.status = 'canceling'),
	       count(*) FILTER (WHERE m.channel = 'email' AND m.status IN ('pending', 'sending')),
	       count(*) FILTER (WHERE m.channel = 'email' AND m.status = 'sent'),
	       count(*) FILTER (WHERE m.channel = 'email' AND m.status = 'failed'),
	       count(*) FILTER (WHERE m.channel = 'email' AND m.status = 'skipped'),
	       count(*) FILTER (WHERE m.channel = 'email' AND m.status = 'canceled'),
	       count(*) FILTER (WHERE m.channel = 'email' AND m.status = 'canceling'),
	       count(*) FILTER (WHERE m.variant = 'A'),
	       count(*) FILTER (WHERE m.variant = 'A' AND m.status = 'sent'),
	       count(*) FILTER (WHERE m.variant = 'B'),
	       count(*) FILTER (WHERE m.variant = 'B' AND m.status = 'sent')
	FROM campaigns c JOIN messages m ON m.campaign_id = c.id`

func scanCampaign(row pgx.CollectableRow) (Campaign, error) {
	var c Campaign
	sms, email := &c.Status.SMS, &c.Status.Email
	err := row.Scan(&c.ID, &c.Brief, &c.ApprovedAt, &c.SendAt, &c.Status.Scheduled,
		&sms.Pending, &sms.Sent, &sms.Failed, &sms.Skipped, &sms.Canceled, &sms.Checking,
		&email.Pending, &email.Sent, &email.Failed, &email.Skipped, &email.Canceled, &email.Checking,
		&c.Status.A.Messages, &c.Status.A.Sent, &c.Status.B.Messages, &c.Status.B.Sent)
	return c, err
}

// List returns the campaigns that were approved last, newest first.
func (s *Service) List(ctx context.Context) ([]Campaign, error) {
	rows, err := s.db.Query(ctx, selectCampaigns+`
		WHERE c.id IN (
			SELECT id FROM campaigns WHERE approved_at IS NOT NULL
			ORDER BY approved_at DESC, id DESC LIMIT $1
		)
		GROUP BY c.id ORDER BY c.approved_at DESC, c.id DESC`, listLimit)
	if err != nil {
		return nil, fmt.Errorf("list campaigns: %w", err)
	}
	campaigns, err := pgx.CollectRows(rows, scanCampaign)
	if err != nil {
		return nil, fmt.Errorf("list campaigns: %w", err)
	}
	return campaigns, nil
}

// Status returns the delivery of one approved campaign.
func (s *Service) Status(ctx context.Context, id int64) (Status, error) {
	rows, err := s.db.Query(ctx, selectCampaigns+" WHERE c.id = $1 GROUP BY c.id", id)
	if err != nil {
		return Status{}, fmt.Errorf("read campaign status: %w", err)
	}
	campaign, err := pgx.CollectExactlyOneRow(rows, scanCampaign)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, ErrNotFound
	}
	if err != nil {
		return Status{}, fmt.Errorf("read campaign status: %w", err)
	}
	return campaign.Status, nil
}
