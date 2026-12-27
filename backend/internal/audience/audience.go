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

// Preview is a validated segment rule and the number of people it reaches.
type Preview struct {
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

// Preview proposes a segment for brief. It returns a *segment.InvalidError when
// the model's answer does not pass validation.
func (s *Service) Preview(ctx context.Context, brief string) (Preview, error) {
	brief = strings.TrimSpace(brief)
	if brief == "" || !utf8.ValidString(brief) || utf8.RuneCountInString(brief) > MaxBriefLength {
		return Preview{}, ErrInvalidBrief
	}

	cities, err := s.cities(ctx)
	if err != nil {
		return Preview{}, err
	}
	proposal, err := s.llm.ProposeSegment(ctx, llm.SegmentRequest{Brief: brief, Cities: cities})
	if err != nil {
		return Preview{}, fmt.Errorf("%w: %w", ErrLLM, err)
	}
	rule, err := segment.Parse(proposal, cities)
	if err != nil {
		return Preview{}, err
	}
	reach, err := s.count(ctx, rule)
	if err != nil {
		return Preview{}, err
	}
	return Preview{Rule: rule, Reach: reach}, nil
}

func (s *Service) cities(ctx context.Context) ([]string, error) {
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
