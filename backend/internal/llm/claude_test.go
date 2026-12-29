package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// fakeAPI answers like the Claude API and records the request bodies.
type fakeAPI struct {
	bodies []map[string]any
	header http.Header
}

func newFakeAPI(t *testing.T, handler func(w http.ResponseWriter, request int)) (*fakeAPI, *Claude) {
	t.Helper()
	fake := &fakeAPI{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil || r.URL.Path != "/v1/messages" {
			t.Errorf("unexpected request %s %s", r.URL.Path, raw)
		}
		fake.bodies = append(fake.bodies, body)
		fake.header = r.Header
		handler(w, len(fake.bodies))
	}))
	t.Cleanup(server.Close)
	return fake, NewClaude("test-key", DefaultModel, option.WithBaseURL(server.URL))
}

func writeMessage(w http.ResponseWriter, stopReason, text string) {
	content := []any{map[string]any{"type": "thinking", "thinking": "", "signature": "x"}}
	if text != "" {
		content = append(content, map[string]any{"type": "text", "text": text})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "model": DefaultModel, "content": content,
		"stop_reason": stopReason, "usage": map[string]any{"input_tokens": 10, "output_tokens": 20},
	})
}

func writeStream(w http.ResponseWriter, stopReason string, chunks ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	event := func(name string, data any) {
		encoded, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, encoded)
	}
	event("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "model": DefaultModel, "content": []any{},
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 1},
	}})
	event("content_block_start", map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
	for _, chunk := range chunks {
		event("content_block_delta", map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": chunk}})
	}
	if stopReason == "" {
		return // the connection ends in the middle of the answer
	}
	event("content_block_stop", map[string]any{"type": "content_block_stop", "index": 0})
	event("message_delta", map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stopReason}, "usage": map[string]any{"output_tokens": 20}})
	event("message_stop", map[string]any{"type": "message_stop"})
}

func TestClaudeSendsTheBriefAsData(t *testing.T) {
	fake, claude := newFakeAPI(t, func(w http.ResponseWriter, _ int) { writeMessage(w, "end_turn", `{"conditions":[]}`) })
	got, err := claude.ProposeSegment(context.Background(), SegmentRequest{Brief: hostileBrief, Cities: []string{"Ankara"}})
	if err != nil || string(got) != `{"conditions":[]}` {
		t.Fatalf("got %s, err = %v", got, err)
	}

	body := fake.bodies[0]
	if system, _ := json.Marshal(body["system"]); strings.Contains(string(system), "Ignore the rules") {
		t.Error("the brief is part of the system prompt")
	}
	config := body["output_config"].(map[string]any)
	if body["model"] != DefaultModel || config["format"].(map[string]any)["type"] != "json_schema" || body["tools"] != nil {
		t.Errorf("request = %v", body)
	}
	if fake.header.Get("Authorization") != "Bearer test-key" {
		t.Error("the configured key is not used")
	}
}

func TestClaudeUsesOnlyFinishedAnswers(t *testing.T) {
	tests := map[string]struct {
		stopReason, text string
		refused          bool
	}{
		"cut off":           {"max_tokens", `{"conditions":[`, false},
		"breaks the schema": {"schema_enforcement_failed", `{}`, false},
		"refused":           {"refusal", `I cannot help with that.`, true},
		"no text":           {"end_turn", "", false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, claude := newFakeAPI(t, func(w http.ResponseWriter, _ int) { writeMessage(w, tt.stopReason, tt.text) })
			got, err := claude.ProposeSegment(context.Background(), SegmentRequest{Brief: "x"})
			if err == nil || got != nil || errors.Is(err, ErrRefused) != tt.refused {
				t.Errorf("got %s, err = %v", got, err)
			}
		})
	}
}

func TestClaudeStreamsContent(t *testing.T) {
	_, claude := newFakeAPI(t, func(w http.ResponseWriter, _ int) { writeStream(w, "end_turn", `{"sms":"Mer`, `haba"}`) })
	var chunks []string
	got, err := claude.StreamContent(context.Background(), ContentRequest{Brief: "x", Rule: json.RawMessage(`{}`)}, func(chunk string) {
		chunks = append(chunks, chunk)
	})
	if err != nil || string(got) != `{"sms":"Merhaba"}` || len(chunks) != 2 {
		t.Errorf("got %s in chunks %q, err = %v", got, chunks, err)
	}
}

func TestClaudeStreamThatBreaksIsAnError(t *testing.T) {
	for _, stopReason := range []string{"", "max_tokens", "refusal"} {
		_, claude := newFakeAPI(t, func(w http.ResponseWriter, _ int) { writeStream(w, stopReason, `{"sms":"Mer`) })
		got, err := claude.StreamContent(context.Background(), ContentRequest{Brief: "x", Rule: json.RawMessage(`{}`)}, func(string) {})
		if err == nil || got != nil {
			t.Errorf("stop reason %q: got %s, err = %v; want an error", stopReason, got, err)
		}
	}
}

// The SDK repeats failed requests itself. If this ever changes, we want to know.
func TestSDKRepeatsTemporaryErrorsOnly(t *testing.T) {
	tests := map[string]struct {
		status, requests int
	}{
		"overloaded":  {529, 3},
		"rate limit":  {429, 3},
		"wrong key":   {401, 1},
		"bad request": {400, 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			fake, claude := newFakeAPI(t, func(w http.ResponseWriter, _ int) {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(tt.status)
			})
			if _, err := claude.ProposeSegment(context.Background(), SegmentRequest{Brief: "x"}); err == nil {
				t.Error("no error")
			}
			if len(fake.bodies) != tt.requests {
				t.Errorf("%d requests, want %d", len(fake.bodies), tt.requests)
			}
		})
	}
}

func TestNewUsesTheMockWithoutAKey(t *testing.T) {
	client, name := New("", DefaultModel)
	if _, isMock := client.(Mock); !isMock || name != "mock" {
		t.Errorf("got %T %q, want the mock", client, name)
	}
	client, name = New("test-key", "some-model")
	if _, isClaude := client.(*Claude); !isClaude || name != "some-model" {
		t.Errorf("got %T %q, want Claude", client, name)
	}
}
