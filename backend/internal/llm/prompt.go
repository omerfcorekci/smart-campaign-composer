package llm

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"strings"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
)

var (
	//go:embed prompts/segment.md
	segmentInstructions string
	//go:embed prompts/content.md
	contentInstructions string
)

// Prompt is everything the model gets for one answer. The app and the eval
// build it in the same way.
type Prompt struct {
	// System holds our instructions. It never contains text from a brief.
	System string `json:"system"`
	// Input is a JSON object with the brief and other data. Inside a JSON
	// string, a brief cannot end its field and pretend to be something else.
	Input string `json:"input"`
	// Schema is the JSON schema of the answer.
	Schema map[string]any `json:"schema"`
}

// NewSegmentPrompt asks for a segment rule.
func NewSegmentPrompt(request SegmentRequest) (Prompt, error) {
	input, err := encodeInput(struct {
		Brief          string `json:"brief"`
		PreviousAnswer string `json:"previous_answer,omitempty"`
		Problem        string `json:"problem,omitempty"`
	}{request.Brief, request.PreviousAnswer, request.Problem})
	if err != nil {
		return Prompt{}, err
	}
	return Prompt{System: segmentInstructions, Input: input, Schema: segmentSchema(request.Cities)}, nil
}

// NewContentPrompt asks for the text of a campaign.
func NewContentPrompt(request ContentRequest) (Prompt, error) {
	input, err := encodeInput(struct {
		Brief          string            `json:"brief"`
		Language       string            `json:"language"`
		Original       *content.Content  `json:"original,omitempty"`
		AlternativeTo  *content.Content  `json:"alternative_to,omitempty"`
		Audience       json.RawMessage   `json:"audience"`
		LongestValues  content.Lengths   `json:"longest_values"`
		PreviousAnswer *content.Content  `json:"previous_answer,omitempty"`
		Problems       []content.Problem `json:"problems,omitempty"`
	}{request.Brief, request.Language, request.Original, request.AlternativeTo, request.Rule, request.LongestValues, request.PreviousAnswer, request.Problems})
	if err != nil {
		return Prompt{}, err
	}
	return Prompt{System: contentInstructions, Input: input, Schema: contentSchema()}, nil
}

// encodeInput writes JSON that keeps characters such as & and < readable.
func encodeInput(value any) (string, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return strings.TrimSpace(buffer.String()), nil
}

// The schemas make well-formed answers likely. They are not the validation:
// structured outputs do not check ranges or text lengths, and package segment
// and package content have the final say.

func segmentSchema(cities []string) map[string]any {
	threshold := map[string]any{"type": "string", "enum": []string{"at_least", "at_most"}}
	integer := map[string]any{"type": "integer"}
	period := map[string]any{"type": "string", "enum": []string{"last_days", "all_time"}}
	days := map[string]any{"type": []string{"integer", "null"}, "description": "1 to 365 with last_days, null with all_time"}

	condition := map[string]any{"anyOf": []any{
		object(field{"type", constant("all_users")}),
		object(
			field{"type", constant("city")},
			field{"operator", map[string]any{"type": "string", "enum": []string{"in", "not_in"}}},
			field{"cities", map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": cities}}},
		),
		object(
			field{"type", constant("event_count")},
			field{"event", map[string]any{"type": "string", "enum": []string{"cart_add", "purchase"}}},
			field{"operator", threshold},
			field{"count", integer},
			field{"period", period},
			field{"days", days},
		),
		object(
			field{"type", constant("purchase_total")},
			field{"operator", threshold},
			field{"amount", integer},
			field{"period", period},
			field{"days", days},
		),
		object(
			field{"type", constant("abandoned_cart")},
			field{"period", period},
			field{"days", days},
		),
	}}
	group := object(field{"all_of", map[string]any{"type": "array", "items": condition}})
	return object(
		field{"any_of", map[string]any{"type": "array", "items": group}},
		field{"unsupported", map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
	)
}

func contentSchema() map[string]any {
	text := map[string]any{"type": "string"}
	return object(field{"sms", text}, field{"email_subject", text}, field{"email_body", text})
}

type field struct {
	name   string
	schema any
}

// object describes a JSON object that has exactly these fields.
func object(fields ...field) map[string]any {
	properties := map[string]any{}
	required := make([]string, len(fields))
	for i, f := range fields {
		properties[f.name] = f.schema
		required[i] = f.name
	}
	return map[string]any{
		"type": "object", "properties": properties, "required": required, "additionalProperties": false,
	}
}

func constant(value string) map[string]any { return map[string]any{"type": "string", "const": value} }
