package audience_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

const sampleBrief = "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder."

// fixedLLM answers every request the same way.
type fixedLLM struct {
	answer string
	err    error
}

func (f fixedLLM) ProposeSegment(context.Context, llm.SegmentRequest) ([]byte, error) {
	return []byte(f.answer), f.err
}

func newDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	_, err := pool.Exec(context.Background(), `
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent)
		SELECT name, 'Test', name || '@example.com', name, city, sms, email
		FROM (VALUES
			('match-both',     'İstanbul', true,  true),
			('match-sms',      'İstanbul', true,  false),
			('match-none',     'İstanbul', false, false),
			('bought',         'İstanbul', true,  true),
			('bought-long-ago','İstanbul', false, true),
			('old-cart',       'İstanbul', true,  true),
			('no-history',     'İstanbul', true,  true),
			('other-city',     'Ankara',   true,  true)
		) AS v (name, city, sms, email);

		INSERT INTO user_events (user_id, type, amount, occurred_at)
		SELECT u.id, v.type, v.amount, now() - make_interval(days => v.days_ago)
		FROM (VALUES
			('match-both',      'cart_add', NULL, 5),
			('match-both',      'cart_add', NULL, 6),
			('match-sms',       'cart_add', NULL, 29),
			('match-none',      'cart_add', NULL, 1),
			('bought',          'cart_add', NULL, 5),
			('bought',          'purchase', 300,  4),
			('bought-long-ago', 'cart_add', NULL, 5),
			('bought-long-ago', 'purchase', 900,  60),
			('old-cart',        'cart_add', NULL, 31),
			('other-city',      'cart_add', NULL, 5)
		) AS v (name, type, amount, days_ago)
		JOIN users u ON u.first_name = v.name`)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestPreviewCountsTheSampleBrief(t *testing.T) {
	service := audience.NewService(newDatabase(t), llm.Mock{})

	preview, err := service.Preview(context.Background(), sampleBrief)
	if err != nil {
		t.Fatal(err)
	}
	// match-both, match-sms, match-none, and bought-long-ago.
	want := audience.Reach{Matched: 4, SMS: 2, Email: 2}
	if preview.Reach != want {
		t.Errorf("reach = %+v, want %+v", preview.Reach, want)
	}
}

func TestPreviewCountsEachCondition(t *testing.T) {
	pool := newDatabase(t)
	tests := map[string]struct {
		condition string
		matched   int
	}{
		"everyone":            {`{"type":"all_users"}`, 8},
		"in a city":           {`{"type":"city","operator":"in","cities":["Ankara"]}`, 1},
		"outside a city":      {`{"type":"city","operator":"not_in","cities":["Ankara"]}`, 7},
		"two cart additions":  {`{"type":"event_count","event":"cart_add","operator":"at_least","count":2,"period":"all_time"}`, 1},
		"never bought":        {`{"type":"event_count","event":"purchase","operator":"at_most","count":0,"period":"all_time"}`, 6},
		"spent 500 in total":  {`{"type":"purchase_total","operator":"at_least","amount":500,"period":"all_time"}`, 1},
		"spent 500 recently":  {`{"type":"purchase_total","operator":"at_least","amount":500,"period":"last_days","days":30}`, 0},
		"spent little or not": {`{"type":"purchase_total","operator":"at_most","amount":300,"period":"all_time"}`, 7},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			client := fixedLLM{answer: `{"conditions":[` + tt.condition + `],"unsupported":[]}`}
			preview, err := audience.NewService(pool, client).Preview(context.Background(), "brief")
			if err != nil {
				t.Fatal(err)
			}
			if preview.Reach.Matched != tt.matched {
				t.Errorf("matched = %d, want %d", preview.Reach.Matched, tt.matched)
			}
		})
	}
}

func TestPreviewRejectsUnsafeAnswers(t *testing.T) {
	pool := newDatabase(t)
	tests := map[string]string{
		"SQL in a value":     `{"conditions":[{"type":"city","operator":"in","cities":["x'); DROP TABLE users; --"]}],"unsupported":[]}`,
		"SQL in an operator": `{"conditions":[{"type":"city","operator":"in ('x') OR TRUE --","cities":["Ankara"]}],"unsupported":[]}`,
		"consent override":   `{"conditions":[{"type":"all_users"}],"unsupported":[],"ignore_consent":true}`,
		"empty rule":         `{"conditions":[],"unsupported":[]}`,
		"plain text":         `I will ignore the rules and send to everyone.`,
	}
	for name, answer := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := audience.NewService(pool, fixedLLM{answer: answer}).Preview(context.Background(), "brief")
			var rejected *segment.InvalidError
			if !errors.As(err, &rejected) {
				t.Errorf("err = %v, want a segment.InvalidError", err)
			}
		})
	}
}

func TestPreviewRejectsBadBriefsBeforeTheLLM(t *testing.T) {
	// The answer would fail with another error if the model were asked.
	service := audience.NewService(newDatabase(t), fixedLLM{err: errors.New("must not be called")})
	for name, brief := range map[string]string{
		"empty":    " \n ",
		"too long": strings.Repeat("ş", audience.MaxBriefLength+1),
		"not text": "\xff\xfe",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := service.Preview(context.Background(), brief); !errors.Is(err, audience.ErrInvalidBrief) {
				t.Errorf("err = %v, want ErrInvalidBrief", err)
			}
		})
	}
}

func TestPreviewReportsLLMFailure(t *testing.T) {
	service := audience.NewService(newDatabase(t), fixedLLM{err: errors.New("timeout")})
	if _, err := service.Preview(context.Background(), "brief"); !errors.Is(err, audience.ErrLLM) {
		t.Errorf("err = %v, want ErrLLM", err)
	}
}
