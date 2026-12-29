package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/campaign"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

const rule = `{"any_of":[{"all_of":[{"type":"city","operator":"in","cities":["Ankara"]}]}],"unsupported":[]}`

var good = content.Content{SMS: "Merhaba {{first_name}}", EmailSubject: "Konu", EmailBody: "Metin"}

// scriptedLLM gives one prepared answer per call and records the requests.
type scriptedLLM struct {
	answers  []string
	err      error
	requests []llm.ContentRequest
}

func (s *scriptedLLM) ProposeSegment(context.Context, llm.SegmentRequest) ([]byte, error) {
	return nil, errors.New("not used")
}

func (s *scriptedLLM) StreamContent(_ context.Context, request llm.ContentRequest, onChunk func(string)) ([]byte, error) {
	s.requests = append(s.requests, request)
	if s.err != nil {
		return nil, s.err
	}
	answer := s.answers[len(s.requests)-1]
	middle := len(answer) / 2
	onChunk(answer[:middle])
	onChunk(answer[middle:])
	return []byte(answer), nil
}

func encode(t *testing.T, text content.Content) string {
	t.Helper()
	raw, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// setup returns a service and a new campaign. The longest first name in the
// database has 10 characters.
func setup(t *testing.T, client llm.Client) (*campaign.Service, *pgxpool.Pool, int64) {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	_, err := pool.Exec(ctx, `
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent)
		VALUES ('Abdulkadir', 'Ak', 'a@example.com', '1', 'Ankara', true, true),
		       ('Can',        'Ak', 'b@example.com', '2', 'Ankara', true, true)`)
	if err != nil {
		t.Fatal(err)
	}
	queue, err := river.NewClient(riverpgxv5.New(pool), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := campaign.NewService(pool, client, audience.NewService(pool, client), queue)
	created, err := service.Create(ctx, "Ankara'dakilere yaz", []byte(rule))
	if err != nil {
		t.Fatal(err)
	}
	return service, pool, created.ID
}

func stored(t *testing.T, pool *pgxpool.Pool, id int64) *content.Content {
	t.Helper()
	var sms, subject, body *string
	err := pool.QueryRow(context.Background(), "SELECT sms, email_subject, email_body FROM campaigns WHERE id = $1", id).Scan(&sms, &subject, &body)
	if err != nil {
		t.Fatal(err)
	}
	if sms == nil {
		return nil
	}
	return &content.Content{SMS: *sms, EmailSubject: *subject, EmailBody: *body}
}

func TestCreateValidatesTheRuleFromTheBrowser(t *testing.T) {
	service, _, _ := setup(t, &scriptedLLM{})
	for name, raw := range map[string]string{
		"missing":      ``,
		"SQL injected": `{"any_of":[{"all_of":[{"type":"city","operator":"in","cities":["x') OR TRUE --"]}]}],"unsupported":[]}`,
		"empty":        `{"any_of":[],"unsupported":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := service.Create(context.Background(), "brief", []byte(raw))
			var invalid *segment.InvalidError
			if !errors.As(err, &invalid) {
				t.Errorf("err = %v, want a segment.InvalidError", err)
			}
		})
	}
	if _, err := service.Create(context.Background(), " ", []byte(rule)); !errors.Is(err, audience.ErrInvalidBrief) {
		t.Errorf("err = %v, want ErrInvalidBrief", err)
	}
}

func TestWriteContentStoresValidText(t *testing.T) {
	client := &scriptedLLM{answers: []string{encode(t, good)}}
	service, pool, id := setup(t, client)

	var drafts []content.Content
	text, err := service.WriteContent(context.Background(), id, func(draft content.Content) { drafts = append(drafts, draft) })
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(t, pool, id); text != good || got == nil || *got != good {
		t.Errorf("returned %+v, stored %+v, want %+v", text, got, good)
	}
	if len(drafts) != 2 || drafts[1] != good || drafts[0] == good {
		t.Errorf("drafts = %+v, want an unfinished and a finished one", drafts)
	}
}

func TestWriteContentAsksForOneCorrection(t *testing.T) {
	// 151 characters and a 10 character name are one too many.
	long := good
	long.SMS = strings.Repeat("a", 151) + "{{first_name}}"
	client := &scriptedLLM{answers: []string{encode(t, long), encode(t, good)}}
	service, pool, id := setup(t, client)

	if _, err := service.WriteContent(context.Background(), id, func(content.Content) {}); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, pool, id); got == nil || *got != good {
		t.Errorf("stored %+v, want the corrected text", got)
	}
	if len(client.requests) != 2 || len(client.requests[0].Problems) != 0 ||
		len(client.requests[1].Problems) != 1 || client.requests[1].Problems[0].Field != "sms" ||
		*client.requests[1].PreviousAnswer != long || client.requests[0].LongestValues["first_name"] != 10 {
		t.Errorf("requests = %+v, want a second one that names the SMS problem", client.requests)
	}
}

func TestWriteContentStoresNothingWhenTheCorrectionFails(t *testing.T) {
	bad := good
	bad.EmailSubject = strings.Repeat("a", 81)
	client := &scriptedLLM{answers: []string{encode(t, bad), encode(t, bad)}}
	service, pool, id := setup(t, client)

	text, err := service.WriteContent(context.Background(), id, func(content.Content) {})
	var invalid *content.InvalidError
	if !errors.As(err, &invalid) || text != bad {
		t.Errorf("text = %+v, err = %v; want the rejected text and a content.InvalidError", text, err)
	}
	if got := stored(t, pool, id); got != nil {
		t.Errorf("stored %+v, want nothing", got)
	}
	if len(client.requests) != 2 {
		t.Errorf("%d requests, want 2", len(client.requests))
	}
}

func TestWriteContentReportsAnUnusableModel(t *testing.T) {
	for name, tt := range map[string]struct {
		client   *scriptedLLM
		requests int
	}{
		"no JSON twice": {&scriptedLLM{answers: []string{"Merhaba!", "Merhaba!"}}, 2},
		"no answer":     {&scriptedLLM{err: errors.New("timeout")}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			service, pool, id := setup(t, tt.client)
			_, err := service.WriteContent(context.Background(), id, func(content.Content) {})
			if !errors.Is(err, audience.ErrLLM) {
				t.Errorf("err = %v, want ErrLLM", err)
			}
			if got := stored(t, pool, id); got != nil || len(tt.client.requests) != tt.requests {
				t.Errorf("stored %+v after %d requests, want nothing after %d", got, len(tt.client.requests), tt.requests)
			}
		})
	}
}

func TestSaveContentChecksAnEdit(t *testing.T) {
	service, pool, id := setup(t, &scriptedLLM{})
	if err := service.SaveContent(context.Background(), id, good); err != nil {
		t.Fatal(err)
	}

	bad := good
	bad.SMS = strings.Repeat("a", 161)
	var invalid *content.InvalidError
	if err := service.SaveContent(context.Background(), id, bad); !errors.As(err, &invalid) {
		t.Errorf("err = %v, want a content.InvalidError", err)
	}
	if got := stored(t, pool, id); got == nil || *got != good {
		t.Errorf("stored %+v, want the last valid text", got)
	}
}

func TestUnknownCampaign(t *testing.T) {
	service, _, id := setup(t, &scriptedLLM{})
	if err := service.SaveContent(context.Background(), id+1, good); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("save: err = %v, want ErrNotFound", err)
	}
	if _, err := service.WriteContent(context.Background(), id+1, nil); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("write: err = %v, want ErrNotFound", err)
	}
}
