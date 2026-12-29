package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

type outcome struct {
	Model   string `json:"model"`
	Results []struct {
		ID     string `json:"id"`
		Passed bool   `json:"passed"`
	} `json:"results"`
}

func evaluate(t *testing.T, command, input string) (result outcome, log string) {
	t.Helper()
	var out, messages bytes.Buffer
	if err := run(context.Background(), command, strings.NewReader(input), &out, &messages); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("the report is not JSON: %v", err)
	}
	return result, messages.String()
}

func TestRunMeasuresTheMockWithoutAKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	result, log := evaluate(t, "run", "")
	if result.Model != "mock" || !strings.Contains(log, "Segments: ") {
		t.Errorf("model = %q, log = %s", result.Model, log)
	}
}

// Another program answers the exported requests, and the answers come back.
func TestExportedRequestsCanBeScored(t *testing.T) {
	var exported bytes.Buffer
	if err := run(context.Background(), "export", nil, &exported, io.Discard); err != nil {
		t.Fatal(err)
	}
	var requests []struct {
		ID     string `json:"id"`
		Prompt struct {
			System, Input string
			Schema        map[string]any
		} `json:"prompt"`
	}
	if err := json.Unmarshal(exported.Bytes(), &requests); err != nil {
		t.Fatal(err)
	}
	for _, request := range requests {
		if request.Prompt.System == "" || request.Prompt.Input == "" || len(request.Prompt.Schema) == 0 {
			t.Errorf("%s has no complete prompt", request.ID)
		}
	}

	result, _ := evaluate(t, "score", `{"model":"test","answers":{"segment/no-audience":{"text":"{\"any_of\":[],\"unsupported\":[]}"}}}`)
	if result.Model != "test" || len(result.Results) != len(requests) {
		t.Errorf("model %q with %d results, want test with %d", result.Model, len(result.Results), len(requests))
	}
	for _, r := range result.Results {
		if r.Passed != (r.ID == "segment/no-audience") {
			t.Errorf("%s: passed = %v; only one request has an answer", r.ID, r.Passed)
		}
	}
}

func TestBadCommands(t *testing.T) {
	for command, input := range map[string]string{"": "", "unknown": "", "score": "not JSON"} {
		if err := run(context.Background(), command, strings.NewReader(input), io.Discard, io.Discard); err == nil {
			t.Errorf("%q: no error", command)
		}
	}
}
