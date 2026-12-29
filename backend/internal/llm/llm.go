// Package llm asks a language model to propose parts of a campaign.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
)

// ErrRefused means the model declined to work on a brief.
var ErrRefused = errors.New("the language model declined the brief")

// Client proposes parts of a campaign from a marketer's brief.
//
// The brief is untrusted input, and so is everything a Client returns: callers
// must validate the output before they use it.
type Client interface {
	// ProposeSegment returns a segment rule as JSON.
	ProposeSegment(ctx context.Context, request SegmentRequest) ([]byte, error)

	// StreamContent writes the SMS and the email as one JSON object with the
	// fields of content.Content. onChunk receives each new piece of that JSON;
	// the return value is all of it.
	StreamContent(ctx context.Context, request ContentRequest, onChunk func(chunk string)) ([]byte, error)
}

// SegmentRequest is the input for a segment proposal.
type SegmentRequest struct {
	Brief string
	// Cities holds the city names that the rule may use.
	Cities []string
	// PreviousAnswer and Problem are set when an answer was rejected.
	PreviousAnswer string
	Problem        string
}

// ContentRequest is the input for campaign text.
type ContentRequest struct {
	Brief string
	// Language is the code of the language to write in, such as "tr".
	Language string
	// Original is the text of the campaign in another language, when there is
	// one. The new text has to say the same.
	Original *content.Content
	// AlternativeTo is the other text of an A/B test, when this one is B.
	AlternativeTo *content.Content
	// Rule is the segment rule that selects the recipients.
	Rule          json.RawMessage
	LongestValues content.Lengths
	// PreviousAnswer and Problems are set when an answer was rejected.
	PreviousAnswer *content.Content
	Problems       []content.Problem
}

// New returns the Claude API when there is a key, and the mock otherwise. The
// name says which one it is.
func New(apiKey, model string) (client Client, name string) {
	if apiKey == "" {
		return Mock{ChunkDelay: 15 * time.Millisecond}, "mock"
	}
	return NewClaude(apiKey, model), model
}
