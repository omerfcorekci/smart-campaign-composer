// Command eval measures the language model with the briefs in internal/eval.
//
//	eval run      asks Claude when ANTHROPIC_API_KEY is set, otherwise the mock
//	eval export   writes the requests as JSON, for a model that runs elsewhere
//	eval score    reads the answers to exported requests from standard input
//
// The report goes to standard output as JSON and to standard error as text.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/config"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/eval"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
)

// answers is what a model that runs elsewhere has to deliver.
type answers struct {
	Model   string                 `json:"model"`
	Answers map[string]eval.Answer `json:"answers"`
}

func main() {
	if err := run(context.Background(), strings.Join(os.Args[1:], " ")); err != nil {
		fmt.Fprintln(os.Stderr, "eval:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, command string) error {
	cases, err := eval.Cases()
	if err != nil {
		return err
	}
	requests, err := eval.Requests(cases)
	if err != nil {
		return err
	}

	var given answers
	switch command {
	case "export":
		return writeJSON(requests)
	case "score":
		if err := json.NewDecoder(os.Stdin).Decode(&given); err != nil {
			return fmt.Errorf("read answers: %w", err)
		}
	case "run":
		var client llm.Client
		client, given.Model = llm.New(os.Getenv("ANTHROPIC_API_KEY"), config.Getenv("ANTHROPIC_MODEL", llm.DefaultModel))
		if mock, ok := client.(llm.Mock); ok {
			mock.ChunkDelay = 0
			client = mock
		}
		given.Answers = eval.Ask(ctx, client, requests, func(id string) { fmt.Fprintln(os.Stderr, "asking", id) })
	default:
		return fmt.Errorf("unknown command %q; use run, export, or score", command)
	}

	results := eval.Score(cases, given.Answers)
	report(given.Model, results)
	return writeJSON(map[string]any{"model": given.Model, "results": results})
}

func report(model string, results []eval.Result) {
	passed, total := map[string]int{}, map[string]int{}
	fmt.Fprintf(os.Stderr, "\nModel: %s\n", model)
	for _, result := range results {
		kind, _, _ := strings.Cut(result.ID, "/")
		total[kind]++
		mark := "FAIL"
		if result.Passed {
			passed[kind]++
			mark = "ok  "
		}
		fmt.Fprintln(os.Stderr, mark, result.ID)
		for _, problem := range result.Problems {
			fmt.Fprintln(os.Stderr, "       ", problem)
		}
	}
	fmt.Fprintf(os.Stderr, "Segments: %d of %d right. Texts: %d of %d right.\n",
		passed["segment"], total["segment"], passed["content"], total["content"])
}

func writeJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
