package campaign_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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

var (
	turkish = campaign.Version{Language: "tr", Variant: "A"}
	english = campaign.Version{Language: "en", Variant: "A"}
)

// istanbul is always three hours ahead of UTC.
var istanbul = time.FixedZone("Istanbul", 3*60*60)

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
	service := campaign.NewService(pool, client, audience.NewService(pool, client), queue, istanbul)
	created, err := service.Create(ctx, "Ankara'dakilere yaz", []byte(rule))
	if err != nil {
		t.Fatal(err)
	}
	return service, pool, created.ID
}

func stored(t *testing.T, pool *pgxpool.Pool, id int64) *content.Content {
	t.Helper()
	var text content.Content
	err := pool.QueryRow(context.Background(), `
		SELECT sms, email_subject, email_body FROM campaign_texts
		WHERE campaign_id = $1 AND language = 'tr' AND variant = 'A'`, id).Scan(&text.SMS, &text.EmailSubject, &text.EmailBody)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return &text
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
	text, err := service.WriteContent(context.Background(), id, turkish, func(draft content.Content) { drafts = append(drafts, draft) })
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

	if _, err := service.WriteContent(context.Background(), id, turkish, func(content.Content) {}); err != nil {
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

	text, err := service.WriteContent(context.Background(), id, turkish, func(content.Content) {})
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
			_, err := service.WriteContent(context.Background(), id, turkish, func(content.Content) {})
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
	if err := service.SaveContent(context.Background(), id, turkish, good); err != nil {
		t.Fatal(err)
	}

	bad := good
	bad.SMS = strings.Repeat("a", 161)
	var invalid *content.InvalidError
	if err := service.SaveContent(context.Background(), id, turkish, bad); !errors.As(err, &invalid) {
		t.Errorf("err = %v, want a content.InvalidError", err)
	}
	if got := stored(t, pool, id); got == nil || *got != good {
		t.Errorf("stored %+v, want the last valid text", got)
	}
}

func TestUnknownCampaign(t *testing.T) {
	service, _, id := setup(t, &scriptedLLM{})
	if err := service.SaveContent(context.Background(), id+1, turkish, good); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("save: err = %v, want ErrNotFound", err)
	}
	if _, err := service.WriteContent(context.Background(), id+1, turkish, nil); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("write: err = %v, want ErrNotFound", err)
	}
}

func TestCreateListsTheLanguagesOfTheAudience(t *testing.T) {
	service, pool, _ := setup(t, &scriptedLLM{})
	_, err := pool.Exec(context.Background(), `
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent, language)
		VALUES ('Eve', 'Ak', 'c@example.com', '3', 'Ankara', true,  false, 'en'),
		       ('Bob', 'Ak', 'd@example.com', '4', 'Ankara', false, false, 'en')`)
	if err != nil {
		t.Fatal(err)
	}
	created, err := service.Create(context.Background(), "brief", []byte(rule))
	if err != nil {
		t.Fatal(err)
	}
	// Bob allows no channel, so nobody has to write for him.
	want := []campaign.Language{{Code: "tr", People: 2}, {Code: "en", People: 1}}
	if !slices.Equal(created.Languages, want) {
		t.Errorf("languages = %+v, want %+v", created.Languages, want)
	}
}

func TestOtherLanguagesFollowTheOriginal(t *testing.T) {
	translated := content.Content{SMS: "Hello", EmailSubject: "Subject", EmailBody: "Text"}
	client := &scriptedLLM{answers: []string{encode(t, good), encode(t, translated), encode(t, good)}}
	service, _, id := setup(t, client)
	ctx := context.Background()
	ignore := func(content.Content) {}

	if _, err := service.WriteContent(ctx, id, turkish, ignore); err != nil {
		t.Fatal(err)
	}
	edited := good
	edited.SMS = "Selam"
	if err := service.SaveContent(ctx, id, turkish, edited); err != nil {
		t.Fatal(err)
	}
	if _, err := service.WriteContent(ctx, id, english, ignore); err != nil {
		t.Fatal(err)
	}
	// Writing the original again starts from the brief, not from its translation.
	if _, err := service.WriteContent(ctx, id, turkish, ignore); err != nil {
		t.Fatal(err)
	}

	first, second, third := client.requests[0], client.requests[1], client.requests[2]
	if first.Language != "tr" || first.Original != nil || third.Original != nil {
		t.Errorf("the original was written from another text: %+v, %+v", first, third)
	}
	if second.Language != "en" || second.Original == nil || *second.Original != edited {
		t.Errorf("the translation started from %+v, want the edited original", second.Original)
	}
}

func TestUnknownLanguage(t *testing.T) {
	service, _, id := setup(t, &scriptedLLM{})
	klingon := campaign.Version{Language: "tlh", Variant: "A"}
	if err := service.SaveContent(context.Background(), id, klingon, good); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("save: err = %v, want ErrNotFound", err)
	}
	if _, err := service.WriteContent(context.Background(), id, klingon, nil); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("write: err = %v, want ErrNotFound", err)
	}
}

func TestVariantsAndTranslationsFollowTheRightText(t *testing.T) {
	answers := make([]string, 4)
	for i := range answers {
		answers[i] = encode(t, content.Content{SMS: string(rune('1' + i)), EmailSubject: "s", EmailBody: "b"})
	}
	client := &scriptedLLM{answers: answers}
	service, _, id := setup(t, client)
	for _, version := range []campaign.Version{turkish, {Language: "tr", Variant: "B"}, english, {Language: "en", Variant: "B"}} {
		if _, err := service.WriteContent(context.Background(), id, version, func(content.Content) {}); err != nil {
			t.Fatal(err)
		}
	}
	// Each answer is numbered, so this shows which text a request started from.
	source := func(text *content.Content) string {
		if text == nil {
			return "-"
		}
		return text.SMS
	}
	var got []string
	for _, request := range client.requests {
		got = append(got, request.Language+" original:"+source(request.Original)+" alternative:"+source(request.AlternativeTo))
	}
	want := []string{"tr original:- alternative:-", "tr original:- alternative:1", "en original:1 alternative:-", "en original:2 alternative:-"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
