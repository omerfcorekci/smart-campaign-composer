package mockprovider

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const sms = `{"channel":"sms","to":"+905000000001","body":"Merhaba"}`

func start(t *testing.T, outcomes ...Outcome) (*Server, string) {
	t.Helper()
	next := 0
	server := New(func() Outcome {
		if next >= len(outcomes) {
			return Outcome{}
		}
		next++
		return outcomes[next-1]
	})
	mux := http.NewServeMux()
	server.Register(mux)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	return server, httpServer.URL
}

func post(url, key, body string) (*http.Response, error) { return postTo(url+"/messages", key, body) }

func postTo(url, key, body string) (*http.Response, error) {
	request, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Idempotency-Key", key)
	response, err := http.DefaultClient.Do(request)
	if err == nil {
		response.Body.Close()
	}
	return response, err
}

func TestRepeatedKeyIsDeliveredOnce(t *testing.T) {
	server, url := start(t, Outcome{Kind: Drop}, Outcome{}, Outcome{})
	if _, err := post(url, "a", sms); err == nil {
		t.Error("the dropped connection gave an answer")
	}
	for range 2 {
		response, err := post(url, "a", sms)
		if err != nil || response.StatusCode != http.StatusAccepted {
			t.Fatalf("response = %v, err = %v; want 202", response, err)
		}
	}
	if got, want := server.Stats()["sms"], (Stats{Requests: 3, Delivered: 1, Repeated: 2, PeakPerSecond: 3}); got != want {
		t.Errorf("stats = %+v, want %+v", got, want)
	}
}

func TestSameTextUnderAnotherKeyIsCounted(t *testing.T) {
	server, url := start(t)
	for _, key := range []string{"a", "b"} {
		if _, err := post(url, key, sms); err != nil {
			t.Fatal(err)
		}
	}
	if got := server.Stats()["sms"]; got.Delivered != 2 || got.SameText != 1 {
		t.Errorf("stats = %+v, want 2 deliveries with 1 repeated text", got)
	}
}

func TestFailuresDeliverNothing(t *testing.T) {
	server, url := start(t,
		Outcome{Kind: Fail},
		Outcome{Kind: RateLimit, RetryAfter: 2 * time.Second},
		Outcome{Kind: RateLimitDate, RetryAfter: 2 * time.Second},
	)
	response, err := post(url, "a", sms)
	if err != nil || response.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("response = %v, err = %v; want 503", response, err)
	}
	response, err = post(url, "a", sms)
	if err != nil || response.StatusCode != http.StatusTooManyRequests || response.Header.Get("Retry-After") != "2" {
		t.Errorf("response = %v, err = %v; want 429 after 2 seconds", response, err)
	}
	response, err = post(url, "a", sms)
	if err != nil || response.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("response = %v, err = %v; want 429", response, err)
	}
	if _, err := http.ParseTime(response.Header.Get("Retry-After")); err != nil {
		t.Errorf("Retry-After = %q, want an HTTP date", response.Header.Get("Retry-After"))
	}
	if got := server.Stats()["sms"].Delivered; got != 0 {
		t.Errorf("%d deliveries, want 0", got)
	}
}

func TestMoreThan100RequestsPerSecondAreRefused(t *testing.T) {
	server, url := start(t)
	refused := 0
	for i := range 101 {
		response, err := post(url, strconv.Itoa(i), sms)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode == http.StatusTooManyRequests {
			refused++
		}
	}
	// On a very slow machine the requests take more than a second.
	if stats := server.Stats()["sms"]; stats.PeakPerSecond > 100 && refused == 0 {
		t.Errorf("peak = %d, but nothing was refused", stats.PeakPerSecond)
	}
}

func TestInvalidMessagesAreRejected(t *testing.T) {
	_, url := start(t)
	for name, tt := range map[string]struct{ key, body string }{
		"no key":            {"", sms},
		"not JSON":          {"a", "x"},
		"unknown channel":   {"a", `{"channel":"push","to":"1","body":"a"}`},
		"no recipient":      {"a", `{"channel":"sms","body":"a"}`},
		"SMS too long":      {"a", `{"channel":"sms","to":"1","body":"` + strings.Repeat("ş", 161) + `"}`},
		"email, no subject": {"a", `{"channel":"email","to":"a@example.com","body":"a"}`},
	} {
		t.Run(name, func(t *testing.T) {
			response, err := post(url, tt.key, tt.body)
			if err != nil || response.StatusCode != http.StatusBadRequest {
				t.Errorf("response = %v, err = %v; want 400", response, err)
			}
		})
	}
}

func TestVoidedKeyIsNeverDelivered(t *testing.T) {
	server, url := start(t, Outcome{Delay: 200 * time.Millisecond})
	// The request is on the way when the key is voided.
	answer := make(chan int)
	go func() {
		response, err := post(url, "a", sms)
		if err != nil {
			t.Error(err)
			answer <- 0
			return
		}
		answer <- response.StatusCode
	}()
	for server.Stats()["sms"].Requests == 0 {
		time.Sleep(time.Millisecond)
	}
	if _, err := postTo(url+"/messages/void", "a", ""); err != nil {
		t.Fatal(err)
	}
	if status := <-answer; status != http.StatusConflict {
		t.Errorf("status = %d, want 409", status)
	}
	if got := server.Stats()["sms"].Delivered; got != 0 {
		t.Errorf("%d deliveries, want 0", got)
	}
}
