package campaign

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/delivery"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

var (
	// ErrApproved means the campaign can no longer change.
	ErrApproved = errors.New("campaign is already approved")
	// ErrContentChanged means the stored text is not the one the person saw.
	ErrContentChanged = errors.New("the text changed since it was shown")
	// ErrNoRecipients means nobody in the segment can be reached.
	ErrNoRecipients = errors.New("the campaign has no recipients")
	// ErrSendTime means the chosen time is in the past or too far away.
	ErrSendTime = errors.New("the send time is not allowed")
	// ErrNotApproved means there is nothing to cancel yet.
	ErrNotApproved = errors.New("campaign is not approved")
)

// MissingTextError means that some recipients have no text in their language, or
// for their variant of an A/B test. Nobody gets another text instead without a
// person deciding so.
type MissingTextError struct{ Versions []Version }

func (e *MissingTextError) Error() string {
	names := make([]string, len(e.Versions))
	for i, version := range e.Versions {
		names[i] = version.Language + " " + version.Variant
	}
	return "no text for: " + strings.Join(names, ", ")
}

// maxDelay is how far ahead a campaign can be scheduled.
const maxDelay = 90 * 24 * time.Hour

// Queue adds jobs in the caller's transaction. A River client implements it.
type Queue interface {
	InsertManyFastTx(ctx context.Context, tx pgx.Tx, params []river.InsertManyParams) (int, error)
}

// ApprovalRequest is what a person approves.
type ApprovalRequest struct {
	// Texts holds every text the person saw.
	Texts []Text `json:"texts"`
	// SendAt is the time to send. Nil means now.
	SendAt *time.Time `json:"send_at"`
}

// Approval counts the messages of an approved campaign.
type Approval struct {
	SMS    int        `json:"sms"`
	Email  int        `json:"email"`
	SendAt *time.Time `json:"send_at"`
}

// Approve freezes the text and the recipients, and queues one message per person
// and channel. All of it happens in one transaction, or not at all.
//
// If a stored text is not the one the person saw, for example because of an
// edit in another tab, nothing is sent.
//
// Repeating the same approval changes nothing and returns the same result.
func (s *Service) Approve(ctx context.Context, id int64, request ApprovalRequest) (Approval, error) {
	if request.SendAt != nil {
		// PostgreSQL stores microseconds, and repeats are compared with it.
		sendAt := request.SendAt.UTC().Truncate(time.Microsecond)
		request.SendAt = &sendAt
	}
	// These run before the transaction. Inside it they would need a second
	// connection, and many approvals at once could wait for each other forever.
	longest, err := s.longestValues(ctx)
	if err != nil {
		return Approval{}, err
	}
	cities, err := s.audiences.Cities(ctx)
	if err != nil {
		return Approval{}, err
	}

	var approval Approval
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var rawRule []byte
		var approved bool
		var sendAt *time.Time
		// The lock makes a second approval, or an edit, wait for this one.
		err := tx.QueryRow(ctx, `
			SELECT rule, approved_at IS NOT NULL, send_at
			FROM campaigns WHERE id = $1 FOR UPDATE`, id).Scan(&rawRule, &approved, &sendAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read campaign: %w", err)
		}
		texts, err := readTexts(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(texts) == 0 || !sameTexts(texts, request.Texts) {
			return ErrContentChanged
		}
		if approved {
			if !sameTime(sendAt, request.SendAt) {
				return ErrApproved
			}
			approval, err = countMessages(ctx, tx, id)
			return err
		}
		if request.SendAt != nil && (request.SendAt.Before(time.Now()) || request.SendAt.After(time.Now().Add(maxDelay))) {
			return ErrSendTime
		}

		// The users may have changed since the text was stored.
		for _, text := range texts {
			if err := text.Validate(longest); err != nil {
				return err
			}
		}
		rule, err := segment.Parse(rawRule, cities)
		if err != nil {
			return err
		}
		if err := insertMessages(ctx, tx, id, rule, texts); err != nil {
			return err
		}
		if err := s.queueMessages(ctx, tx, id, request.SendAt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET approved_at = now(), send_at = $2, updated_at = now() WHERE id = $1", id, request.SendAt); err != nil {
			return fmt.Errorf("approve campaign: %w", err)
		}
		approval, err = countMessages(ctx, tx, id)
		return err
	})
	if err != nil {
		return Approval{}, err
	}
	return approval, nil
}

// sameTexts ignores the order, which says nothing about what a person saw.
func sameTexts(stored, seen []Text) bool {
	if len(stored) != len(seen) {
		return false
	}
	for _, text := range stored {
		if !slices.Contains(seen, text) {
			return false
		}
	}
	return true
}

// variantFor splits the people of an A/B test in two halves. It is as good as
// random, but the same person always gets the same variant of a campaign, on
// both channels.
func variantFor(campaignID, userID int64) string {
	hash := fnv.New32a()
	fmt.Fprintf(hash, "%d:%d", campaignID, userID)
	if hash.Sum32()%2 == 0 {
		return "A"
	}
	return "B"
}

// insertMessages writes one message for each channel a user allows, in the
// user's language. With a text for variant B, half of the people get that one.
func insertMessages(ctx context.Context, tx pgx.Tx, campaignID int64, rule segment.Rule, texts []Text) error {
	byVersion := map[Version]content.Content{}
	isTest := false
	for _, text := range texts {
		byVersion[text.Version] = text.Content
		isTest = isTest || text.Variant == "B"
	}
	where, args := rule.SQL()
	rows, err := tx.Query(ctx, `
		SELECT u.id, u.first_name, u.last_name, u.city, u.phone, u.email, u.sms_consent, u.email_consent, u.language
		FROM users u
		WHERE (u.sms_consent OR u.email_consent) AND `+where, args...)
	if err != nil {
		return fmt.Errorf("list recipients: %w", err)
	}

	var messages [][]any
	var missing []Version
	var userID int64
	var firstName, lastName, city, phone, email, language string
	var smsConsent, emailConsent bool
	_, err = pgx.ForEachRow(rows, []any{&userID, &firstName, &lastName, &city, &phone, &email, &smsConsent, &emailConsent, &language}, func() error {
		version := Version{Language: language, Variant: "A"}
		if isTest {
			version.Variant = variantFor(campaignID, userID)
		}
		text, ok := byVersion[version]
		if !ok {
			if !slices.Contains(missing, version) {
				missing = append(missing, version)
			}
			return nil
		}
		personal := text.Render(map[string]string{"first_name": firstName, "last_name": lastName, "city": city})
		if smsConsent {
			messages = append(messages, []any{campaignID, userID, "sms", version.Variant, phone, "", personal.SMS})
		}
		if emailConsent {
			messages = append(messages, []any{campaignID, userID, "email", version.Variant, email, personal.EmailSubject, personal.EmailBody})
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("list recipients: %w", err)
	}
	if len(missing) > 0 {
		return &MissingTextError{Versions: missing}
	}
	if len(messages) == 0 {
		return ErrNoRecipients
	}

	_, err = tx.CopyFrom(ctx,
		pgx.Identifier{"messages"},
		[]string{"campaign_id", "user_id", "channel", "variant", "recipient", "subject", "body"},
		pgx.CopyFromRows(messages),
	)
	if err != nil {
		return fmt.Errorf("insert messages: %w", err)
	}
	return nil
}

func (s *Service) queueMessages(ctx context.Context, tx pgx.Tx, campaignID int64, sendAt *time.Time) error {
	var runAt time.Time // the zero time means now
	if sendAt != nil {
		runAt = *sendAt
	}
	rows, err := tx.Query(ctx, "SELECT id, channel FROM messages WHERE campaign_id = $1 ORDER BY id", campaignID)
	if err != nil {
		return fmt.Errorf("list messages: %w", err)
	}
	var jobs []river.InsertManyParams
	var messageID int64
	var channel string
	_, err = pgx.ForEachRow(rows, []any{&messageID, &channel}, func() error {
		jobs = append(jobs, delivery.NewJob(messageID, channel, runAt))
		return nil
	})
	if err != nil {
		return fmt.Errorf("list messages: %w", err)
	}
	if _, err := s.queue.InsertManyFastTx(ctx, tx, jobs); err != nil {
		return fmt.Errorf("queue messages: %w", err)
	}
	return nil
}

func countMessages(ctx context.Context, tx pgx.Tx, campaignID int64) (Approval, error) {
	var approval Approval
	err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE channel = 'sms'), count(*) FILTER (WHERE channel = 'email'),
		       (SELECT send_at FROM campaigns WHERE id = $1)
		FROM messages WHERE campaign_id = $1`, campaignID).Scan(&approval.SMS, &approval.Email, &approval.SendAt)
	if err != nil {
		return Approval{}, fmt.Errorf("count messages: %w", err)
	}
	return approval, nil
}

func sameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

// Cancel stops everything that has not been sent yet and returns the number of
// messages it stopped. Their jobs stay in the queue and end without sending.
//
// A message whose answer from the provider was lost is stopped as well. It may
// have arrived; its last_error keeps saying so.
func (s *Service) Cancel(ctx context.Context, id int64) (canceled int64, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var approved bool
		err := tx.QueryRow(ctx, "SELECT approved_at IS NOT NULL FROM campaigns WHERE id = $1 FOR UPDATE", id).Scan(&approved)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read campaign: %w", err)
		}
		if !approved {
			return ErrNotApproved
		}
		result, err := tx.Exec(ctx, `
			UPDATE messages SET status = 'canceled', updated_at = now()
			WHERE campaign_id = $1 AND status = 'pending'`, id)
		if err != nil {
			return fmt.Errorf("cancel messages: %w", err)
		}
		canceled = result.RowsAffected()
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET canceled_at = coalesce(canceled_at, now()) WHERE id = $1", id); err != nil {
			return fmt.Errorf("cancel campaign: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return canceled, nil
}
