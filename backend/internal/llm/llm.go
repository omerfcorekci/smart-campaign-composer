// Package llm asks a language model to propose parts of a campaign.
package llm

import "context"

// Client proposes parts of a campaign from a marketer's brief.
//
// The brief is untrusted input, and so is everything a Client returns: callers
// must validate the output before they use it.
type Client interface {
	// ProposeSegment returns a segment rule as JSON.
	ProposeSegment(ctx context.Context, request SegmentRequest) ([]byte, error)
}

// SegmentRequest is the input for a segment proposal.
type SegmentRequest struct {
	Brief string
	// Cities holds the city names that the rule may use.
	Cities []string
}
