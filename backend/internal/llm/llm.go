// Package llm asks a language model to propose parts of a campaign.
package llm

import (
	"context"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
)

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
}

// ContentRequest is the input for campaign text.
type ContentRequest struct {
	Brief string
	// Problems says why the previous answer was rejected. It is empty on the
	// first try.
	Problems []content.Problem
}
