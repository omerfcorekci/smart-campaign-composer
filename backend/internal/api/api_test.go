package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/audience"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/campaign"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

// fake answers every call with the same result.
type fake struct {
	err    error
	drafts []content.Content
	text   content.Content
}

func (f fake) Preview(context.Context, string) ([]audience.Segment, error) {
	return []audience.Segment{{Name: audience.Main, Reach: audience.Reach{Matched: 3}}}, f.err
}

func (f fake) Create(context.Context, string, []byte) (campaign.Campaign, error) {
	return campaign.Campaign{ID: 7}, f.err
}

func (f fake) WriteContent(_ context.Context, _ int64, _ campaign.Version, onDraft func(content.Content)) (content.Content, error) {
	for _, draft := range f.drafts {
		onDraft(draft)
	}
	return f.text, f.err
}

func (f fake) SaveContent(context.Context, int64, campaign.Version, content.Content) error {
	return f.err
}

func (f fake) Approve(_ context.Context, _ int64, request campaign.ApprovalRequest) (campaign.Approval, error) {
	return campaign.Approval{SMS: len(request.Texts[0].SMS), Email: 2, SendAt: request.SendAt}, f.err
}

func (f fake) Cancel(context.Context, int64) (int64, error) { return 4, f.err }

func call(f fake, method, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	Register(mux, f, f)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestRoutes(t *testing.T) {
	tests := map[string]struct {
		method, path, body string
		status             int
		want               string
	}{
		"preview":             {"POST", "/audience-previews", `{"brief":"Merhaba"}`, 200, `"matched":3`},
		"preview, not JSON":   {"POST", "/audience-previews", `brief`, 400, "not valid JSON"},
		"preview, too large":  {"POST", "/audience-previews", `{"brief":"` + strings.Repeat("a", maxBodyBytes) + `"}`, 400, "not valid JSON"},
		"create":              {"POST", "/campaigns", `{"brief":"Merhaba","rule":{}}`, 201, `"id":7`},
		"save":                {"PUT", "/campaigns/7/texts/tr/A", `{"sms":"a"}`, 200, `"sms":"a"`},
		"save, not a number":  {"PUT", "/campaigns/x/texts/tr/A", `{}`, 404, "does not exist"},
		"approve":             {"POST", "/campaigns/7/approval", `{"texts":[{"language":"tr","sms":"abc"}]}`, 200, `{"sms":3,"email":2,"send_at":null}`},
		"approve for later":   {"POST", "/campaigns/7/approval", `{"texts":[{"language":"tr","sms":"abc"}],"send_at":"2027-01-02T09:00:00+03:00"}`, 200, `"send_at":"2027-01-02T09:00:00+03:00"`},
		"approve, bad time":   {"POST", "/campaigns/7/approval", `{"texts":[{"language":"tr","sms":"abc"}],"send_at":"tomorrow"}`, 400, "not valid JSON"},
		"cancel":              {"POST", "/campaigns/7/cancellation", ``, 200, `{"canceled":4}`},
		"write, not a number": {"POST", "/campaigns/x/texts/tr/A", ``, 404, "does not exist"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := call(fake{}, tt.method, tt.path, tt.body)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.want) {
				t.Errorf("got %d %s, want %d with %q", rec.Code, rec.Body, tt.status, tt.want)
			}
		})
	}
}

func TestErrorsNeverLeakDetails(t *testing.T) {
	tests := map[string]struct {
		err    error
		status int
		want   string
	}{
		"invalid brief":    {audience.ErrInvalidBrief, 400, "1 to 2,000"},
		"unknown campaign": {campaign.ErrNotFound, 404, "does not exist"},
		"already approved": {campaign.ErrApproved, 409, "already approved"},
		"changed text":     {campaign.ErrContentChanged, 409, "nothing was sent"},
		"missing language": {&campaign.MissingTextError{Versions: []campaign.Version{{Language: "en", Variant: "B"}}}, 422, "text for: en B."},
		"bad send time":    {campaign.ErrSendTime, 422, "in the future"},
		"nothing approved": {campaign.ErrNotApproved, 409, "nothing to cancel"},
		"nobody to reach":  {campaign.ErrNoRecipients, 422, "nothing to send"},
		"invalid rule":     {&segment.InvalidError{Reason: "secret detail"}, 422, "more clearly"},
		"invalid content":  {&content.InvalidError{Problems: []content.Problem{{Field: "sms", Message: "Too long."}}}, 422, `"field":"sms"`},
		"model refusal":    {fmt.Errorf("%w: %w", audience.ErrLLM, llm.ErrRefused), 422, "declined"},
		"model failure":    {fmt.Errorf("%w: secret detail", audience.ErrLLM), 502, "not available"},
		"database failure": {errors.New("secret detail"), 500, "went wrong"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := call(fake{err: tt.err}, "PUT", "/campaigns/7/texts/tr/A", `{}`)
			body := rec.Body.String()
			if rec.Code != tt.status || !strings.Contains(body, tt.want) || strings.Contains(body, "secret") {
				t.Errorf("got %d %s, want %d with %q and no internal detail", rec.Code, body, tt.status, tt.want)
			}
		})
	}
}

func TestWriteContentEvents(t *testing.T) {
	draft := content.Content{SMS: "Mer"}
	text := content.Content{SMS: "Merhaba\n"}
	const draftEvent = "event: draft\ndata: {\"sms\":\"Mer\",\"email_subject\":\"\",\"email_body\":\"\"}\n\n"

	tests := map[string]struct {
		fake fake
		want string
	}{
		"done": {
			fake{drafts: []content.Content{draft}, text: text},
			draftEvent + "event: done\ndata: {\"sms\":\"Merhaba\\n\",\"email_subject\":\"\",\"email_body\":\"\"}\n\n",
		},
		"rejected": {
			fake{drafts: []content.Content{draft}, text: draft, err: &content.InvalidError{Problems: []content.Problem{{Field: "sms", Message: "Too long."}}}},
			draftEvent + "event: rejected\ndata: {\"content\":{\"sms\":\"Mer\",\"email_subject\":\"\",\"email_body\":\"\"},\"problems\":[{\"field\":\"sms\",\"message\":\"Too long.\"}]}\n\n",
		},
		"failure after the first draft": {
			fake{drafts: []content.Content{draft}, err: fmt.Errorf("%w: secret detail", audience.ErrLLM)},
			draftEvent + "event: error\ndata: {\"error\":\"The language model is not available. Try again in a moment.\"}\n\n",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := call(tt.fake, "POST", "/campaigns/7/texts/tr/A", "")
			if rec.Header().Get("Content-Type") != "text/event-stream" || !rec.Flushed {
				t.Errorf("content type %q, flushed %v", rec.Header().Get("Content-Type"), rec.Flushed)
			}
			if got := rec.Body.String(); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestWriteContentFailsNormallyBeforeTheFirstEvent(t *testing.T) {
	rec := call(fake{err: campaign.ErrNotFound}, "POST", "/campaigns/7/texts/tr/A", "")
	if rec.Code != 404 || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("got %d with %s, want a 404 with JSON", rec.Code, rec.Header().Get("Content-Type"))
	}
}
