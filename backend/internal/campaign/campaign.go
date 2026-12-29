// Package campaign stores campaigns, writes their text, and approves them.
package campaign

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
)

// maxAttempts allows one correction when the model breaks a content rule.
// Network errors are not counted here: the LLM client retries those itself.
const maxAttempts = 2

// ErrNotFound means there is no campaign with the given ID.
var ErrNotFound = errors.New("campaign not found")

// Service creates campaigns, changes their text, and approves them.
type Service struct {
	db        *pgxpool.Pool
	llm       llm.Client
	audiences *audience.Service
	queue     Queue
}

// NewService returns a Service.
func NewService(db *pgxpool.Pool, client llm.Client, audiences *audience.Service, queue Queue) *Service {
	return &Service{db: db, llm: client, audiences: audiences, queue: queue}
}

// Campaign is a new campaign and what an editor needs to count characters the
// same way as the backend.
type Campaign struct {
	ID             int64           `json:"id"`
	LongestValues  content.Lengths `json:"longest_values"`
	CharacterLimit content.Lengths `json:"character_limit"`
}

// Create stores a campaign without text. The rule comes from the browser, so it
// is validated again.
func (s *Service) Create(ctx context.Context, brief string, rawRule []byte) (Campaign, error) {
	brief, err := audience.CleanBrief(brief)
	if err != nil {
		return Campaign{}, err
	}
	rule, err := s.audiences.ParseRule(ctx, rawRule)
	if err != nil {
		return Campaign{}, err
	}
	longest, err := s.longestValues(ctx)
	if err != nil {
		return Campaign{}, err
	}

	campaign := Campaign{
		LongestValues: longest,
		CharacterLimit: content.Lengths{
			"sms": content.MaxSMS, "email_subject": content.MaxEmailSubject, "email_body": content.MaxEmailBody,
		},
	}
	err = s.db.QueryRow(ctx, "INSERT INTO campaigns (brief, rule) VALUES ($1, $2) RETURNING id", brief, rule).Scan(&campaign.ID)
	if err != nil {
		return Campaign{}, fmt.Errorf("create campaign: %w", err)
	}
	return campaign, nil
}

// WriteContent lets the model write the text and stores it when it is valid.
// onDraft receives the text so far, each time it grows.
//
// When the text still breaks a rule after one correction, nothing is stored.
// The text is returned with a *content.InvalidError, so a person can fix it.
func (s *Service) WriteContent(ctx context.Context, id int64, onDraft func(content.Content)) (content.Content, error) {
	var request llm.ContentRequest
	var approved bool
	err := s.db.QueryRow(ctx, "SELECT brief, rule, approved_at IS NOT NULL FROM campaigns WHERE id = $1", id).Scan(&request.Brief, &request.Rule, &approved)
	if errors.Is(err, pgx.ErrNoRows) {
		return content.Content{}, ErrNotFound
	}
	if err != nil {
		return content.Content{}, fmt.Errorf("read campaign: %w", err)
	}
	if approved {
		return content.Content{}, ErrApproved
	}
	longest, err := s.longestValues(ctx)
	if err != nil {
		return content.Content{}, err
	}

	request.LongestValues = longest

	var text content.Content
	var rejected error
	for range maxAttempts {
		text, rejected, err = s.tryWrite(ctx, request, longest, onDraft)
		if err != nil {
			return content.Content{}, err
		}
		if rejected == nil {
			return text, s.store(ctx, id, text)
		}
		previous := text // text changes with the next answer
		request.PreviousAnswer, request.Problems = &previous, problems(rejected)
	}
	return text, rejected
}

// tryWrite asks the model once. rejected says why its answer cannot be used;
// err means there was no answer at all.
func (s *Service) tryWrite(ctx context.Context, request llm.ContentRequest, longest content.Lengths, onDraft func(content.Content)) (text content.Content, rejected, err error) {
	var received strings.Builder
	var last content.Content
	answer, err := s.llm.StreamContent(ctx, request, func(chunk string) {
		received.WriteString(chunk)
		if draft := content.Partial(received.String()); draft != last {
			last = draft
			onDraft(draft)
		}
	})
	if err != nil {
		return content.Content{}, nil, fmt.Errorf("%w: %w", audience.ErrLLM, err)
	}
	text, err = content.Parse(answer)
	if err != nil {
		return content.Content{}, fmt.Errorf("%w: %w", audience.ErrLLM, err), nil
	}
	return text, text.Validate(longest), nil
}

func problems(rejected error) []content.Problem {
	var invalid *content.InvalidError
	if errors.As(rejected, &invalid) {
		return invalid.Problems
	}
	return []content.Problem{{Field: "answer", Message: "The answer was not a JSON object with the expected fields."}}
}

// SaveContent stores a marketer's edit after the same checks.
func (s *Service) SaveContent(ctx context.Context, id int64, text content.Content) error {
	longest, err := s.longestValues(ctx)
	if err != nil {
		return err
	}
	if err := text.Validate(longest); err != nil {
		return err
	}
	return s.store(ctx, id, text)
}

func (s *Service) store(ctx context.Context, id int64, text content.Content) error {
	result, err := s.db.Exec(ctx, `
		UPDATE campaigns
		SET sms = $2, email_subject = $3, email_body = $4, updated_at = now()
		WHERE id = $1 AND approved_at IS NULL`, id, text.SMS, text.EmailSubject, text.EmailBody)
	if err != nil {
		return fmt.Errorf("store content: %w", err)
	}
	if result.RowsAffected() > 0 {
		return nil
	}
	var exists bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM campaigns WHERE id = $1)", id).Scan(&exists); err != nil {
		return fmt.Errorf("store content: %w", err)
	}
	if exists {
		return ErrApproved
	}
	return ErrNotFound
}

func (s *Service) longestValues(ctx context.Context) (content.Lengths, error) {
	var firstName, lastName, city int
	err := s.db.QueryRow(ctx, `
		SELECT coalesce(max(char_length(first_name)), 0),
		       coalesce(max(char_length(last_name)), 0),
		       coalesce(max(char_length(city)), 0)
		FROM users`).Scan(&firstName, &lastName, &city)
	if err != nil {
		return nil, fmt.Errorf("measure variables: %w", err)
	}
	return content.Lengths{"first_name": firstName, "last_name": lastName, "city": city}, nil
}
