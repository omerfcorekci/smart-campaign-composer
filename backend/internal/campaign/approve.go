package campaign

import (
	"context"
	"errors"
	"fmt"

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
)

// Queue adds jobs in the caller's transaction. A River client implements it.
type Queue interface {
	InsertManyFastTx(ctx context.Context, tx pgx.Tx, params []river.InsertManyParams) (int, error)
}

// Approval counts the messages of an approved campaign.
type Approval struct {
	SMS   int `json:"sms"`
	Email int `json:"email"`
}

// Approve freezes the text and the recipients, and queues one message per person
// and channel. All of it happens in one transaction, or not at all.
//
// seen is the text the person approved. If the stored text differs, for example
// because of an edit in another tab, nothing is sent.
//
// Approving the same text again changes nothing and returns the same result.
func (s *Service) Approve(ctx context.Context, id int64, seen content.Content) (Approval, error) {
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
		var sms, subject, body *string
		var approved bool
		// The lock makes a second approval, or an edit, wait for this one.
		err := tx.QueryRow(ctx, `
			SELECT rule, sms, email_subject, email_body, approved_at IS NOT NULL
			FROM campaigns WHERE id = $1 FOR UPDATE`, id).Scan(&rawRule, &sms, &subject, &body, &approved)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read campaign: %w", err)
		}
		if sms == nil || seen != (content.Content{SMS: *sms, EmailSubject: *subject, EmailBody: *body}) {
			return ErrContentChanged
		}
		if approved {
			approval, err = countMessages(ctx, tx, id)
			return err
		}

		// The users may have changed since the text was stored.
		if err := seen.Validate(longest); err != nil {
			return err
		}
		rule, err := segment.Parse(rawRule, cities)
		if err != nil {
			return err
		}
		if err := insertMessages(ctx, tx, id, rule, seen); err != nil {
			return err
		}
		if err := s.queueMessages(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE campaigns SET approved_at = now(), updated_at = now() WHERE id = $1", id); err != nil {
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

// insertMessages writes one message for each channel a user allows.
func insertMessages(ctx context.Context, tx pgx.Tx, campaignID int64, rule segment.Rule, text content.Content) error {
	where, args := rule.SQL()
	rows, err := tx.Query(ctx, `
		SELECT u.id, u.first_name, u.last_name, u.city, u.phone, u.email, u.sms_consent, u.email_consent
		FROM users u
		WHERE (u.sms_consent OR u.email_consent) AND `+where, args...)
	if err != nil {
		return fmt.Errorf("list recipients: %w", err)
	}

	var messages [][]any
	var userID int64
	var firstName, lastName, city, phone, email string
	var smsConsent, emailConsent bool
	_, err = pgx.ForEachRow(rows, []any{&userID, &firstName, &lastName, &city, &phone, &email, &smsConsent, &emailConsent}, func() error {
		personal := text.Render(map[string]string{"first_name": firstName, "last_name": lastName, "city": city})
		if smsConsent {
			messages = append(messages, []any{campaignID, userID, "sms", phone, "", personal.SMS})
		}
		if emailConsent {
			messages = append(messages, []any{campaignID, userID, "email", email, personal.EmailSubject, personal.EmailBody})
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("list recipients: %w", err)
	}
	if len(messages) == 0 {
		return ErrNoRecipients
	}

	_, err = tx.CopyFrom(ctx,
		pgx.Identifier{"messages"},
		[]string{"campaign_id", "user_id", "channel", "recipient", "subject", "body"},
		pgx.CopyFromRows(messages),
	)
	if err != nil {
		return fmt.Errorf("insert messages: %w", err)
	}
	return nil
}

func (s *Service) queueMessages(ctx context.Context, tx pgx.Tx, campaignID int64) error {
	rows, err := tx.Query(ctx, "SELECT id, channel FROM messages WHERE campaign_id = $1 ORDER BY id", campaignID)
	if err != nil {
		return fmt.Errorf("list messages: %w", err)
	}
	var jobs []river.InsertManyParams
	var messageID int64
	var channel string
	_, err = pgx.ForEachRow(rows, []any{&messageID, &channel}, func() error {
		jobs = append(jobs, delivery.NewJob(messageID, channel))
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
		SELECT count(*) FILTER (WHERE channel = 'sms'), count(*) FILTER (WHERE channel = 'email')
		FROM messages WHERE campaign_id = $1`, campaignID).Scan(&approval.SMS, &approval.Email)
	if err != nil {
		return Approval{}, fmt.Errorf("count messages: %w", err)
	}
	return approval, nil
}
