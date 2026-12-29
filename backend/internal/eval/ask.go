package eval

import (
	"context"
	"errors"
	"strings"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
)

// Ask sends every request to client, one after the other.
func Ask(ctx context.Context, client llm.Client, requests []Request, progress func(id string)) map[string]Answer {
	answers := map[string]Answer{}
	for _, request := range requests {
		progress(request.ID)
		var text []byte
		var err error
		if strings.HasPrefix(request.ID, "segment/") {
			text, err = client.ProposeSegment(ctx, request.segment)
		} else {
			text, err = client.StreamContent(ctx, request.content, func(string) {})
		}
		answer := Answer{Text: string(text), Refused: errors.Is(err, llm.ErrRefused)}
		if err != nil && !answer.Refused {
			answer.Error = err.Error()
		}
		answers[request.ID] = answer
	}
	return answers
}
