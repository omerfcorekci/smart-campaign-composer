package llm

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// DefaultModel is used when no other model is configured.
const DefaultModel = "claude-opus-5-6"

const (
	// maxTokens leaves ample room: thinking counts toward it as well.
	maxTokens = 16_000
	// attemptTimeout limits one request without streaming. The SDK repeats a
	// failed request up to twice, so there is no retry loop around it here.
	attemptTimeout = 60 * time.Second
	// idleTimeout ends a stream that went silent. While the model thinks, the
	// API can be quiet for 30 seconds between two signs of life.
	idleTimeout = 75 * time.Second
	// callTimeout limits one call with all its repeats.
	callTimeout = 3 * time.Minute
)

// Claude is a Client that uses the Claude API.
type Claude struct {
	api   anthropic.Client
	model string
}

// NewClaude returns a Claude client. Tests use options to reach a fake server.
func NewClaude(apiKey, model string, options ...option.RequestOption) *Claude {
	options = append([]option.RequestOption{option.WithAPIKey(apiKey)}, options...)
	return &Claude{api: anthropic.NewClient(options...), model: model}
}

// ProposeSegment implements Client.
func (c *Claude) ProposeSegment(ctx context.Context, request SegmentRequest) ([]byte, error) {
	prompt, err := NewSegmentPrompt(request)
	if err != nil {
		return nil, err
	}
	return c.Ask(ctx, prompt)
}

// Ask sends one prompt and returns the JSON answer.
func (c *Claude) Ask(ctx context.Context, prompt Prompt) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	message, err := c.api.Messages.New(ctx, c.params(prompt), option.WithRequestTimeout(attemptTimeout))
	if err != nil {
		return nil, fmt.Errorf("ask Claude: %w", err)
	}
	return answer(ctx, message)
}

// StreamContent implements Client.
func (c *Claude) StreamContent(ctx context.Context, request ContentRequest, onChunk func(string)) ([]byte, error) {
	prompt, err := NewContentPrompt(request)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	stream := c.api.Messages.NewStreaming(ctx, c.params(prompt), option.WithStreamIdleTimeout(idleTimeout))
	defer stream.Close()

	var message anthropic.Message
	for stream.Next() {
		event := stream.Current()
		if err := message.Accumulate(event); err != nil {
			return nil, fmt.Errorf("read Claude's answer: %w", err)
		}
		if delta, ok := event.AsAny().(anthropic.ContentBlockDeltaEvent); ok {
			if text, ok := delta.Delta.AsAny().(anthropic.TextDelta); ok {
				onChunk(text.Text)
			}
		}
	}
	if err := stream.Err(); err != nil {
		return nil, fmt.Errorf("stream Claude's answer: %w", err)
	}
	return answer(ctx, &message)
}

func (c *Claude) params(prompt Prompt) anthropic.MessageNewParams {
	return anthropic.MessageNewParams{
		Model:     c.model,
		MaxTokens: maxTokens,
		System:    []anthropic.TextBlockParam{{Text: prompt.System}},
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(prompt.Input))},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: anthropic.OutputConfigEffortMedium,
			Format: anthropic.JSONOutputFormatParam{Schema: prompt.Schema},
		},
	}
}

// answer returns the text of a finished message. With any other stop reason the
// text can be cut short or break the schema, so it is not used at all.
func answer(ctx context.Context, message *anthropic.Message) ([]byte, error) {
	slog.InfoContext(ctx, "Claude answered", "model", message.Model, "stop_reason", message.StopReason,
		"input_tokens", message.Usage.InputTokens, "output_tokens", message.Usage.OutputTokens)

	switch message.StopReason {
	case anthropic.StopReasonEndTurn:
	case anthropic.StopReasonRefusal:
		return nil, ErrRefused
	default:
		return nil, fmt.Errorf("Claude stopped early: %q", message.StopReason)
	}
	for _, block := range message.Content {
		if text, ok := block.AsAny().(anthropic.TextBlock); ok {
			return []byte(text.Text), nil
		}
	}
	return nil, fmt.Errorf("Claude's answer has no text")
}
