// Package audience turns a brief into a validated segment and counts the
// people it reaches.
package audience

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

// maxAttempts allows one correction when the model breaks a rule. Network errors
// are not counted here: the LLM client repeats those requests itself.
const maxAttempts = 2

// MaxBriefLength is the longest accepted brief, in characters.
const MaxBriefLength = 2000

var (
	// ErrInvalidBrief means the brief is empty, too long, or not valid text.
	ErrInvalidBrief = fmt.Errorf("the brief must have 1 to %d characters", MaxBriefLength)
	// ErrLLM means the language model could not be reached or gave no answer.
	ErrLLM = errors.New("language model failed")
)

// Service previews audiences.
type Service struct {
	db  *pgxpool.Pool
	llm llm.Client
}

// NewService returns a Service.
func NewService(db *pgxpool.Pool, client llm.Client) *Service {
	return &Service{db: db, llm: client}
}

// Segment names.
const (
	Main          = "main"
	EarlierBuyers = "earlier_buyers"
)

// Segment is a validated rule and the number of people it reaches.
type Segment struct {
	Name  string       `json:"name"`
	Rule  segment.Rule `json:"rule"`
	Reach Reach        `json:"reach"`
}

// Reach counts the matching users. SMS and Email only count users who gave
// permission for that channel.
type Reach struct {
	Matched int `json:"matched"`
	SMS     int `json:"sms"`
	Email   int `json:"email"`
}

// Preview proposes the main segment for brief. When the brief is about people
// who left a cart without buying, those who bought earlier in the same period
// follow as a separate segment, so the marketer decides about them.
//
// It returns a *segment.InvalidError when the model's answer does not pass
// validation.
func (s *Service) Preview(ctx context.Context, brief string) ([]Segment, error) {
	brief, err := CleanBrief(brief)
	if err != nil {
		return nil, err
	}

	cities, err := s.Cities(ctx)
	if err != nil {
		return nil, err
	}
	rule, err := s.propose(ctx, brief, cities)
	if err != nil {
		return nil, err
	}
	reach, err := s.count(ctx, rule)
	if err != nil {
		return nil, err
	}
	segments := []Segment{{Name: Main, Rule: rule, Reach: reach}}

	if earlier, ok := rule.EarlierBuyers(); ok {
		reach, err := s.count(ctx, earlier)
		if err != nil {
			return nil, err
		}
		if reach.Matched > 0 {
			segments = append(segments, Segment{Name: EarlierBuyers, Rule: earlier, Reach: reach})
		}
	}
	return segments, nil
}

// propose asks the model for a rule. A rejected answer gets one correction.
func (s *Service) propose(ctx context.Context, brief string, cities []string) (segment.Rule, error) {
	request := llm.SegmentRequest{Brief: brief, Cities: cities}
	for attempt := 1; ; attempt++ {
		answer, err := s.llm.ProposeSegment(ctx, request)
		if err != nil {
			return segment.Rule{}, fmt.Errorf("%w: %w", ErrLLM, err)
		}
		rule, err := segment.Parse(answer, cities)
		var rejected *segment.InvalidError
		if attempt == maxAttempts || !errors.As(err, &rejected) || errors.Is(err, segment.ErrNoConditions) {
			return rule, err
		}
		request.PreviousAnswer, request.Problem = string(answer), rejected.Reason
	}
}

// CleanBrief trims a brief and checks its length.
func CleanBrief(brief string) (string, error) {
	brief = strings.TrimSpace(brief)
	if brief == "" || !utf8.ValidString(brief) || utf8.RuneCountInString(brief) > MaxBriefLength {
		return "", ErrInvalidBrief
	}
	return brief, nil
}

// ParseRule validates a rule that comes back from outside, such as the browser.
func (s *Service) ParseRule(ctx context.Context, raw []byte) (segment.Rule, error) {
	cities, err := s.Cities(ctx)
	if err != nil {
		return segment.Rule{}, err
	}
	return segment.Parse(raw, cities)
}

// Cities lists the city names that a rule may use.
func (s *Service) Cities(ctx context.Context) ([]string, error) {
	rows, err := s.db.Query(ctx, "SELECT DISTINCT city FROM users ORDER BY city")
	if err != nil {
		return nil, fmt.Errorf("list cities: %w", err)
	}
	cities, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list cities: %w", err)
	}
	return cities, nil
}

func (s *Service) count(ctx context.Context, rule segment.Rule) (Reach, error) {
	where, args := rule.SQL()
	var reach Reach
	err := s.db.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE u.sms_consent),
		       count(*) FILTER (WHERE u.email_consent)
		FROM users u
		WHERE `+where, args...).Scan(&reach.Matched, &reach.SMS, &reach.Email)
	if err != nil {
		return Reach{}, fmt.Errorf("count audience: %w", err)
	}
	return reach, nil
}
