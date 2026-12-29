package delivery

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/mockprovider"
)

var message = mockprovider.Message{Channel: "sms", To: "+905000000001", Body: "Merhaba"}

func TestRetryAfter(t *testing.T) {
	provider := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) // not our clock
	date := func(offset time.Duration) string { return provider.Add(offset).Format(http.TimeFormat) }
	tests := map[string]struct {
		header http.Header
		want   time.Duration
	}{
		"seconds":            {http.Header{"Retry-After": {"7"}}, 7 * time.Second},
		"zero":               {http.Header{"Retry-After": {"0"}}, 0},
		"date":               {http.Header{"Retry-After": {date(9 * time.Second)}, "Date": {date(0)}}, 9 * time.Second},
		"date in the past":   {http.Header{"Retry-After": {date(-time.Minute)}, "Date": {date(0)}}, 0},
		"missing":            {http.Header{}, defaultRetryAfter},
		"negative":           {http.Header{"Retry-After": {"-3"}}, defaultRetryAfter},
		"not a known format": {http.Header{"Retry-After": {"soon"}}, defaultRetryAfter},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := retryAfter(tt.header); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}

	t.Run("date without the provider's clock", func(t *testing.T) {
		header := http.Header{"Retry-After": {time.Now().Add(30 * time.Second).UTC().Format(http.TimeFormat)}}
		if got := retryAfter(header); got < 28*time.Second || got > 30*time.Second {
			t.Errorf("got %s, want about 30s", got)
		}
	})
}

// newProvider starts a server that identifies as the mock provider and answers
// messages with handler.
func newProvider(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /identity", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"service":"mock-provider"}`))
	})
	mux.HandleFunc("POST /messages", handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client, err := NewClient(context.Background(), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestSendClassifiesAnswers(t *testing.T) {
	const temporary, rejected, limited = "temporary", "rejected", "limited"
	tests := map[string]struct {
		handler http.HandlerFunc
		want    string
	}{
		"accepted":     {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"id":"mock-1"}`)) }, ""},
		"rate limited": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(429) }, limited},
		"server error": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, temporary},
		"bad request":  {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(400) }, rejected},
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		}, rejected},
		"connection lost":   {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, temporary},
		"unreadable answer": {func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`ok`)) }, temporary},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			id, err := newProvider(t, tt.handler).Send(context.Background(), "key", message)
			var rejectedErr *RejectedError
			var limitedErr *RateLimitedError
			got := temporary
			switch {
			case err == nil:
				got = ""
			case errors.As(err, &rejectedErr):
				got = rejected
			case errors.As(err, &limitedErr):
				got = limited
			}
			if got != tt.want || (err == nil) != (id == "mock-1") {
				t.Errorf("id = %q, err = %v; want %q", id, err, tt.want)
			}
		})
	}
}

// Go's HTTP client repeats a request with an Idempotency-Key by itself when a
// reused connection breaks. Such a repeat would not pass the rate limit.
func TestLostAnswerIsNotRepeatedBehindOurBack(t *testing.T) {
	var requests atomic.Int64
	client := newProvider(t, func(w http.ResponseWriter, _ *http.Request) {
		if requests.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"id":"mock-1"}`)) // leaves a connection to reuse
			return
		}
		panic(http.ErrAbortHandler)
	})
	if _, err := client.Send(context.Background(), "a", message); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Send(context.Background(), "b", message); err == nil {
		t.Error("the lost answer gave no error")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("%d requests for 2 calls", got)
	}
}

func TestNewClientRefusesAnythingButTheMock(t *testing.T) {
	for name, handler := range map[string]http.HandlerFunc{
		"another service": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"service":"real-provider"}`)) },
		"no identity":     http.NotFound,
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(handler)
			defer server.Close()
			if _, err := NewClient(context.Background(), server.URL); err == nil {
				t.Error("no error")
			}
		})
	}
}
