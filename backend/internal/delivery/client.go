package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/mockprovider"
)

const (
	requestTimeout = 10 * time.Second
	// defaultRetryAfter is used when a 429 answer has no usable Retry-After.
	defaultRetryAfter = 5 * time.Second
)

// RateLimitedError means the provider answered 429.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("provider is rate limiting; retry after %s", e.RetryAfter)
}

// RejectedError means the provider will never accept this message.
type RejectedError struct{ Status int }

func (e *RejectedError) Error() string {
	return fmt.Sprintf("provider rejected the message with %d", e.Status)
}

// Client talks to the mock provider.
type Client struct {
	url  string
	http *http.Client
}

// NewClient returns a Client for the provider at url. It refuses anything that
// does not identify itself as the mock provider, so a wrong setting cannot send
// real messages.
func NewClient(ctx context.Context, url string) (*Client, error) {
	client := &Client{
		url: url,
		http: &http.Client{
			Timeout: requestTimeout,
			// A redirect could lead to another provider.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport:     &http.Transport{MaxIdleConnsPerHost: 100, IdleConnTimeout: time.Minute},
		},
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/identity", nil)
	if err != nil {
		return nil, fmt.Errorf("identify provider: %w", err)
	}
	response, err := client.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("identify provider: %w", err)
	}
	defer response.Body.Close()
	var identity struct {
		Service string `json:"service"`
	}
	err = json.NewDecoder(io.LimitReader(response.Body, 1<<10)).Decode(&identity)
	if err != nil || identity.Service != mockprovider.Identity {
		return nil, errors.New("PROVIDER_URL is not the mock provider; refusing to send")
	}
	return client, nil
}

// Send hands one message to the provider and returns the provider's ID for it.
// Every attempt for the same message must use the same key.
//
// The error is a *RateLimitedError, a *RejectedError, or something temporary.
// After a temporary error the message may have been delivered or not.
func (c *Client) Send(ctx context.Context, key string, message mockprovider.Message) (string, error) {
	body, err := json.Marshal(message)
	if err != nil {
		return "", fmt.Errorf("encode message: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/messages", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	// With a body it cannot read twice, the HTTP client never repeats a request
	// by itself. It would do that for requests with an Idempotency-Key, and
	// such a repeat would not pass the rate limit.
	request.GetBody = nil
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", key)

	response, err := c.http.Do(request)
	if err != nil {
		return "", fmt.Errorf("no answer from the provider: %w", err)
	}
	defer response.Body.Close()
	answer, readErr := io.ReadAll(io.LimitReader(response.Body, 64<<10))

	switch status := response.StatusCode; {
	case status == http.StatusTooManyRequests:
		return "", &RateLimitedError{RetryAfter: retryAfter(response.Header)}
	case status >= 500 || status == http.StatusRequestTimeout:
		return "", fmt.Errorf("provider answered %d", status)
	case status >= 300:
		return "", &RejectedError{Status: status}
	}
	var accepted struct {
		ID string `json:"id"`
	}
	if readErr != nil || json.Unmarshal(answer, &accepted) != nil || accepted.ID == "" {
		return "", errors.New("the provider's answer is not readable")
	}
	return accepted.ID, nil
}

// Void makes the provider forget a message for good. When it was already
// delivered, the answer says so. After Void there is no doubt left about a
// message whose answers were lost.
func (c *Client) Void(ctx context.Context, key string) (mockprovider.Voided, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/messages/void", nil)
	if err != nil {
		return mockprovider.Voided{}, fmt.Errorf("build request: %w", err)
	}
	request.Header.Set("Idempotency-Key", key)
	response, err := c.http.Do(request)
	if err != nil {
		return mockprovider.Voided{}, fmt.Errorf("void message: %w", err)
	}
	defer response.Body.Close()
	var voided mockprovider.Voided
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<10)).Decode(&voided); err != nil || response.StatusCode != http.StatusOK {
		return mockprovider.Voided{}, fmt.Errorf("void message: provider answered %d", response.StatusCode)
	}
	return voided, nil
}

// retryAfter reads the header in both of its formats: seconds, or an HTTP date.
func retryAfter(header http.Header) time.Duration {
	value := header.Get("Retry-After")
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	until, err := http.ParseTime(value)
	if err != nil {
		return defaultRetryAfter
	}
	// Compare with the provider's own clock when it is known, because ours may
	// differ. Date has no fractions of a second, so this never waits too short.
	now := time.Now()
	if date, err := http.ParseTime(header.Get("Date")); err == nil {
		now = date
	}
	return max(until.Sub(now), 0)
}
