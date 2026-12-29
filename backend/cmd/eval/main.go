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
	"io"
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
	if err := run(context.Background(), strings.Join(os.Args[1:], " "), os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "eval:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, command string, in io.Reader, out, log io.Writer) error {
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
		return writeJSON(out, requests)
	case "score":
		if err := json.NewDecoder(in).Decode(&given); err != nil {
			return fmt.Errorf("read answers: %w", err)
		}
	case "run":
		var client llm.Client
		client, given.Model = llm.New(os.Getenv("ANTHROPIC_API_KEY"), config.Getenv("ANTHROPIC_MODEL", llm.DefaultModel))
		if mock, ok := client.(llm.Mock); ok {
			mock.ChunkDelay = 0
			client = mock
		}
		given.Answers = eval.Ask(ctx, client, requests, func(id string) { fmt.Fprintln(log, "asking", id) })
	default:
		return fmt.Errorf("unknown command %q; use run, export, or score", command)
	}

	results := eval.Score(cases, given.Answers)
	report(log, given.Model, results)
	return writeJSON(out, map[string]any{"model": given.Model, "results": results})
}

func report(log io.Writer, model string, results []eval.Result) {
	passed, total := map[string]int{}, map[string]int{}
	fmt.Fprintf(log, "\nModel: %s\n", model)
	for _, result := range results {
		kind, _, _ := strings.Cut(result.ID, "/")
		total[kind]++
		mark := "FAIL"
		if result.Passed {
			passed[kind]++
			mark = "ok  "
		}
		fmt.Fprintln(log, mark, result.ID)
		for _, problem := range result.Problems {
			fmt.Fprintln(log, "       ", problem)
		}
	}
	fmt.Fprintf(log, "Segments: %d of %d right. Texts: %d of %d right.\n",
		passed["segment"], total["segment"], passed["content"], total["content"])
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
