// Package mockprovider imitates an SMS and email provider. It keeps messages in
// memory and never contacts anyone.
package mockprovider

import (
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/httpserver"
)

// Identity is what GET /identity answers. A sender can use it to make sure that
// it does not talk to a real provider.
const Identity = "mock-provider"

// limitPerSecond is the number of requests a channel accepts within a second.
const limitPerSecond = 100

// Kind is the way a request ends.
type Kind int

const (
	// Accept delivers the message.
	Accept Kind = iota
	// Fail answers 503 without delivering the message.
	Fail
	// RateLimit answers 429 with Retry-After in seconds.
	RateLimit
	// RateLimitDate answers 429 with Retry-After as an HTTP date.
	RateLimitDate
	// Drop delivers the message, but closes the connection without an answer.
	Drop
)

// Outcome decides what happens to one request.
type Outcome struct {
	Kind       Kind
	Delay      time.Duration
	RetryAfter time.Duration // whole seconds, for the two rate limit kinds
}

// Random mostly accepts, and sometimes fails, stalls, or limits the sender.
func Random() Outcome {
	outcome := Outcome{
		Delay:      time.Duration(20+rand.IntN(60)) * time.Millisecond,
		RetryAfter: time.Duration(1+rand.IntN(3)) * time.Second,
	}
	switch roll := rand.Float64(); {
	case roll < 0.0025:
		outcome.Kind = RateLimit
	case roll < 0.005:
		outcome.Kind = RateLimitDate
	case roll < 0.015:
		outcome.Kind = Drop
	case roll < 0.035:
		outcome.Kind = Fail
	case roll < 0.065:
		outcome.Delay = time.Duration(500+rand.IntN(1000)) * time.Millisecond
	}
	return outcome
}

// Message is the body of POST /messages.
type Message struct {
	Channel string `json:"channel"`
	To      string `json:"to"`
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body"`
}

// Stats describes the traffic of one channel.
type Stats struct {
	Requests int `json:"requests"`
	// Delivered counts the messages that reached a person.
	Delivered int `json:"delivered"`
	// Repeated counts requests for a message that was already delivered. They
	// are answered but not delivered again.
	Repeated int `json:"repeated"`
	// SameText counts deliveries of a text that the same person already got
	// under another idempotency key.
	SameText int `json:"same_text"`
	// PeakPerSecond is the highest number of requests within any second.
	PeakPerSecond int `json:"peak_per_second"`
}

// Server is the provider.
type Server struct {
	choose func() Outcome

	mu        sync.Mutex
	delivered map[string]string      // idempotency key to provider message ID
	voided    map[string]bool        // idempotency keys that must not be delivered
	texts     map[Message]bool       // everything that was delivered
	stats     map[string]*Stats      // by channel
	recent    map[string][]time.Time // requests of the last second, by channel
}

// New returns a Server that asks choose about every valid request.
func New(choose func() Outcome) *Server {
	return &Server{
		choose:    choose,
		delivered: map[string]string{},
		voided:    map[string]bool{},
		texts:     map[Message]bool{},
		stats:     map[string]*Stats{"sms": {}, "email": {}},
		recent:    map[string][]time.Time{},
	}
}

// Register adds the provider's routes to mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /identity", func(w http.ResponseWriter, _ *http.Request) {
		httpserver.WriteJSON(w, http.StatusOK, map[string]string{"service": Identity})
	})
	mux.HandleFunc("GET /stats", func(w http.ResponseWriter, _ *http.Request) {
		httpserver.WriteJSON(w, http.StatusOK, s.Stats())
	})
	mux.HandleFunc("POST /messages", s.receive)
	mux.HandleFunc("POST /messages/void", s.void)
}

// Stats returns the traffic so far, by channel.
func (s *Server) Stats() map[string]Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := map[string]Stats{}
	for channel, stats := range s.stats {
		result[channel] = *stats
	}
	return result
}

func (s *Server) receive(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	var message Message
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&message)
	if err != nil || key == "" || !message.valid() {
		httpserver.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid message"})
		return
	}
	if !s.withinLimit(message.Channel) {
		rateLimited(w, "1")
		return
	}

	outcome := s.choose()
	select {
	case <-time.After(outcome.Delay):
	case <-r.Context().Done():
		return
	}

	switch outcome.Kind {
	case Fail:
		httpserver.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "temporarily unavailable"})
	case RateLimit:
		rateLimited(w, strconv.Itoa(int(outcome.RetryAfter.Seconds())))
	case RateLimitDate:
		rateLimited(w, time.Now().Add(outcome.RetryAfter).UTC().Format(http.TimeFormat))
	case Drop:
		s.deliver(key, message)
		panic(http.ErrAbortHandler) // closes the connection without an answer
	default:
		id, ok := s.deliver(key, message)
		if !ok {
			httpserver.WriteJSON(w, http.StatusConflict, map[string]string{"error": "this message was voided"})
			return
		}
		httpserver.WriteJSON(w, http.StatusAccepted, map[string]string{"id": id})
	}
}

func (m Message) valid() bool {
	if m.To == "" || m.Body == "" {
		return false
	}
	switch m.Channel {
	case "sms":
		return m.Subject == "" && utf8.RuneCountInString(m.Body) <= 160
	case "email":
		return m.Subject != "" && utf8.RuneCountInString(m.Subject) <= 80
	default:
		return false
	}
}

func rateLimited(w http.ResponseWriter, retryAfter string) {
	w.Header().Set("Retry-After", retryAfter)
	httpserver.WriteJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many requests"})
}

// withinLimit records a request and reports whether the channel is still within
// its limit.
func (s *Server) withinLimit(channel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	recent := s.recent[channel]
	for len(recent) > 0 && now.Sub(recent[0]) >= time.Second {
		recent = recent[1:]
	}
	recent = append(recent, now)
	s.recent[channel] = recent

	stats := s.stats[channel]
	stats.Requests++
	stats.PeakPerSecond = max(stats.PeakPerSecond, len(recent))
	return len(recent) <= limitPerSecond
}

// Voided is the answer to POST /messages/void.
type Voided struct {
	// Delivered says that the message got through before it could be voided.
	Delivered bool   `json:"delivered"`
	ID        string `json:"id,omitempty"`
}

// void makes sure that a key is never delivered from now on, also when its
// request is still on the way. If it is too late for that, the answer says so.
// Asking again gives the same answer.
func (s *Server) void(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		httpserver.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "no idempotency key"})
		return
	}
	s.mu.Lock()
	id, delivered := s.delivered[key]
	if !delivered {
		s.voided[key] = true
	}
	s.mu.Unlock()
	httpserver.WriteJSON(w, http.StatusOK, Voided{Delivered: delivered, ID: id})
}

// deliver hands a message over once per key and returns its ID. ok is false for
// a voided key.
func (s *Server) deliver(key string, message Message) (id string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.voided[key] {
		return "", false
	}
	stats := s.stats[message.Channel]
	if id, done := s.delivered[key]; done {
		stats.Repeated++
		return id, true
	}
	if s.texts[message] {
		stats.SameText++
	}
	s.texts[message] = true
	stats.Delivered++
	id = "mock-" + strconv.Itoa(len(s.delivered)+1)
	s.delivered[key] = id
	return id, true
}
