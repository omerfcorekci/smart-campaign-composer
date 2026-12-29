package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/tracking"
)

// fakeTracking returns one prepared status per call, and then its error.
type fakeTracking struct {
	statuses []tracking.Status
	err      error
	calls    int
}

func (f *fakeTracking) List(context.Context) ([]tracking.Campaign, error) {
	return []tracking.Campaign{{ID: 7, Brief: "Merhaba"}}, f.err
}

func (f *fakeTracking) Status(context.Context, int64) (tracking.Status, error) {
	f.calls++
	if f.calls > len(f.statuses) {
		return tracking.Status{}, f.err
	}
	return f.statuses[f.calls-1], nil
}

func (f *fakeTracking) Metrics(context.Context) (string, error) {
	return "campaign_messages 1\n", f.err
}

func get(f *fakeTracking, path string, stopping <-chan struct{}) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	RegisterTracking(mux, f, time.Millisecond, stopping)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func pending(n int) tracking.Status {
	return tracking.Status{SMS: tracking.Counts{Pending: n, Sent: 2 - n}}
}

func TestFollowCampaignSendsChangesUntilDone(t *testing.T) {
	f := &fakeTracking{statuses: []tracking.Status{pending(2), pending(2), pending(1), pending(0), pending(0)}}
	body := get(f, "/campaigns/7/events", nil).Body.String()

	if got := strings.Count(body, "event: status\n"); got != 3 {
		t.Errorf("%d events, want 3 for 3 different states:\n%s", got, body)
	}
	if !strings.HasSuffix(body, `data: {"sms":{"pending":0,"sent":2,"failed":0,"skipped":0,"canceled":0,"checking":0},"email":{"pending":0,"sent":0,"failed":0,"skipped":0,"canceled":0,"checking":0},"a":{"messages":0,"sent":0},"b":{"messages":0,"sent":0},"scheduled":false}`+"\n\n") {
		t.Errorf("the last event is not the final state:\n%s", body)
	}
	if f.calls != 4 {
		t.Errorf("%d reads, want 4: nothing changes after the end", f.calls)
	}
}

func TestFollowCampaignEndsOnShutdown(t *testing.T) {
	stopping := make(chan struct{})
	close(stopping)
	f := &fakeTracking{statuses: make([]tracking.Status, 1000)}
	for i := range f.statuses {
		f.statuses[i] = pending(1)
	}
	get(f, "/campaigns/7/events", stopping)
	if f.calls > 50 {
		t.Errorf("%d reads after the shutdown began", f.calls)
	}
}

func TestTrackingErrors(t *testing.T) {
	broken := errors.New("secret detail")
	tests := map[string]struct {
		fake   *fakeTracking
		path   string
		status int
	}{
		"unknown campaign":  {&fakeTracking{err: tracking.ErrNotFound}, "/campaigns/9/events", 404},
		"broken status":     {&fakeTracking{err: broken}, "/campaigns/9/events", 500},
		"broken list":       {&fakeTracking{err: broken}, "/campaigns", 500},
		"broken metrics":    {&fakeTracking{err: broken}, "/metrics", 500},
		"broken in between": {&fakeTracking{err: broken, statuses: []tracking.Status{pending(1)}}, "/campaigns/9/events", 200},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec := get(tt.fake, tt.path, nil)
			if rec.Code != tt.status || strings.Contains(rec.Body.String(), "secret") {
				t.Errorf("got %d %s, want %d without details", rec.Code, rec.Body, tt.status)
			}
		})
	}
}

func TestListAndMetrics(t *testing.T) {
	if body := get(&fakeTracking{}, "/campaigns", nil).Body.String(); !strings.Contains(body, `"id":7`) {
		t.Errorf("campaigns: %s", body)
	}
	rec := get(&fakeTracking{}, "/metrics", nil)
	if rec.Body.String() != "campaign_messages 1\n" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("metrics: %s %s", rec.Header().Get("Content-Type"), rec.Body)
	}
}
