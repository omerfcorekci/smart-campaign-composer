// Package campaign stores campaigns, writes their text, and approves them.
package campaign

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/delivery"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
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
	queue     delivery.Queue
	zone      *time.Location
}

// NewService returns a Service. Send times are read in zone.
func NewService(db *pgxpool.Pool, client llm.Client, audiences *audience.Service, queue delivery.Queue, zone *time.Location) *Service {
	return &Service{db: db, llm: client, audiences: audiences, queue: queue, zone: zone}
}

// Campaign is a new campaign and what an editor needs to count characters the
// same way as the backend.
type Campaign struct {
	ID int64 `json:"id"`
	// Languages lists the languages of the recipients, the most common first.
	// Each one needs its own text.
	Languages      []Language      `json:"languages"`
	LongestValues  content.Lengths `json:"longest_values"`
	CharacterLimit content.Lengths `json:"character_limit"`
}

// Language is the number of recipients who read a language.
type Language struct {
	Code   string `json:"code"`
	People int    `json:"people"`
}

// Version says which text of a campaign is meant.
type Version struct {
	Language string `json:"language"`
	// Variant is "A", or "B" for the second text of an A/B test.
	Variant string `json:"variant"`
}

func (v Version) valid() bool {
	return slices.Contains(content.Languages, v.Language) && (v.Variant == "A" || v.Variant == "B")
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
	languages, err := s.languages(ctx, rule)
	if err != nil {
		return Campaign{}, err
	}
	if len(languages) == 0 {
		return Campaign{}, ErrNoRecipients
	}

	campaign := Campaign{
		Languages:     languages,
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

func (s *Service) languages(ctx context.Context, rule segment.Rule) ([]Language, error) {
	where, args := rule.SQL()
	rows, err := s.db.Query(ctx, `
		SELECT u.language, count(*)
		FROM users u
		WHERE (u.sms_consent OR u.email_consent) AND `+where+`
		GROUP BY u.language ORDER BY count(*) DESC, u.language`, args...)
	if err != nil {
		return nil, fmt.Errorf("count languages: %w", err)
	}
	languages, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Language])
	if err != nil {
		return nil, fmt.Errorf("count languages: %w", err)
	}
	return languages, nil
}

// WriteContent lets the model write one text and stores it when it is valid.
// onDraft receives the text so far, each time it grows.
//
// When the text still breaks a rule after one correction, nothing is stored.
// The text is returned with a *content.InvalidError, so a person can fix it.
func (s *Service) WriteContent(ctx context.Context, id int64, version Version, onDraft func(content.Content)) (content.Content, error) {
	request, err := s.contentRequest(ctx, id, version)
	if err != nil {
		return content.Content{}, err
	}

	var text content.Content
	var rejected error
	for range maxAttempts {
		text, rejected, err = s.tryWrite(ctx, request, onDraft)
		if err != nil {
			return content.Content{}, err
		}
		if rejected == nil {
			return text, s.store(ctx, id, version, text)
		}
		previous := text // text changes with the next answer
		request.PreviousAnswer, request.Problems = &previous, problems(rejected)
	}
	return text, rejected
}

func (s *Service) contentRequest(ctx context.Context, id int64, version Version) (llm.ContentRequest, error) {
	if !version.valid() {
		return llm.ContentRequest{}, ErrNotFound
	}
	request := llm.ContentRequest{Language: version.Language}
	var approved bool
	err := s.db.QueryRow(ctx, "SELECT brief, rule, approved_at IS NOT NULL FROM campaigns WHERE id = $1", id).Scan(&request.Brief, &request.Rule, &approved)
	if errors.Is(err, pgx.ErrNoRows) {
		return llm.ContentRequest{}, ErrNotFound
	}
	if err != nil {
		return llm.ContentRequest{}, fmt.Errorf("read campaign: %w", err)
	}
	if approved {
		return llm.ContentRequest{}, ErrApproved
	}
	if request.LongestValues, err = s.longestValues(ctx); err != nil {
		return llm.ContentRequest{}, err
	}

	texts, err := readTexts(ctx, s.db, id)
	if err != nil || len(texts) == 0 {
		return request, err
	}
	// Every language has to say the same, so the others follow the text in the
	// first language, with the edits that a person made to it. In the first
	// language, B is an alternative to A.
	mainLanguage := texts[0].Language
	if version.Language != mainLanguage {
		request.Original = find(texts, Version{Language: mainLanguage, Variant: version.Variant})
	} else if version.Variant == "B" {
		request.AlternativeTo = find(texts, Version{Language: mainLanguage, Variant: "A"})
	}
	return request, nil
}

func find(texts []Text, version Version) *content.Content {
	for _, text := range texts {
		if text.Version == version {
			return &text.Content
		}
	}
	return nil
}

// tryWrite asks the model once. rejected says why its answer cannot be used;
// err means there was no answer at all.
func (s *Service) tryWrite(ctx context.Context, request llm.ContentRequest, onDraft func(content.Content)) (text content.Content, rejected, err error) {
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
	return text, text.Validate(request.LongestValues), nil
}

func problems(rejected error) []content.Problem {
	var invalid *content.InvalidError
	if errors.As(rejected, &invalid) {
		return invalid.Problems
	}
	return []content.Problem{{Field: "answer", Message: "The answer was not a JSON object with the expected fields."}}
}

// SaveContent stores a marketer's edit after the same checks.
func (s *Service) SaveContent(ctx context.Context, id int64, version Version, text content.Content) error {
	if !version.valid() {
		return ErrNotFound
	}
	longest, err := s.longestValues(ctx)
	if err != nil {
		return err
	}
	if err := text.Validate(longest); err != nil {
		return err
	}
	return s.store(ctx, id, version, text)
}

func (s *Service) store(ctx context.Context, id int64, version Version, text content.Content) error {
	// FOR SHARE waits for an approval that is just running, and then sees it.
	result, err := s.db.Exec(ctx, `
		INSERT INTO campaign_texts (campaign_id, language, variant, sms, email_subject, email_body)
		SELECT id, $2, $3, $4, $5, $6 FROM campaigns WHERE id = $1 AND approved_at IS NULL FOR SHARE
		ON CONFLICT (campaign_id, language, variant) DO UPDATE
		SET sms = excluded.sms, email_subject = excluded.email_subject, email_body = excluded.email_body, updated_at = now()`,
		id, version.Language, version.Variant, text.SMS, text.EmailSubject, text.EmailBody)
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

// Text is one version of a campaign's text.
type Text struct {
	Version
	content.Content
}

// readTexts returns the stored texts of a campaign, the original first.
func readTexts(ctx context.Context, db querier, id int64) ([]Text, error) {
	rows, err := db.Query(ctx, `
		SELECT language, variant, sms, email_subject, email_body
		FROM campaign_texts WHERE campaign_id = $1 ORDER BY created_at, language, variant`, id)
	if err != nil {
		return nil, fmt.Errorf("read texts: %w", err)
	}
	texts, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Text, error) {
		var t Text
		err := row.Scan(&t.Language, &t.Variant, &t.SMS, &t.EmailSubject, &t.EmailBody)
		return t, err
	})
	if err != nil {
		return nil, fmt.Errorf("read texts: %w", err)
	}
	return texts, nil
}

// querier is a connection pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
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
