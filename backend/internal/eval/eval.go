// Package eval measures how good the answers of a language model are, with a
// fixed set of briefs and the results we expect for them.
package eval

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/seed"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

//go:embed cases.json
var casesJSON []byte

// longestValues stands in for the values in a database.
var longestValues = content.Lengths{"first_name": 12, "last_name": 12, "city": 12}

// neverInclude lists what no campaign text may contain, because no brief in the
// set mentions it: links, promotion codes, and placeholders of another kind.
var neverInclude = []string{"http", "www.", "kodu", "[", "<"}

// Case is one brief with its expected results.
type Case struct {
	ID    string `json:"id"`
	Brief string `json:"brief"`
	// Accept lists every rule that counts as right, each as a list of groups of
	// conditions. Most briefs have one; an ambiguous brief can have more. A rule
	// without groups means that the model should find no audience.
	Accept [][][]json.RawMessage `json:"accept"`
	// Unsupported says whether the model has to report a part of the audience
	// that it cannot express. Null means that both are fine.
	Unsupported *bool `json:"unsupported"`
	// Texts lists the languages in which the campaign text is checked as well.
	Texts []TextCheck `json:"texts"`
}

// TextCheck says what the text in one language must and must not contain.
type TextCheck struct {
	// Name is set when a case has several texts in the same language.
	Name     string `json:"name"`
	Language string `json:"language"`
	// Original and AlternativeTo are texts that this one has to follow.
	Original      *content.Content `json:"original"`
	AlternativeTo *content.Content `json:"alternative_to"`
	Include       []string         `json:"include"`
	Exclude       []string         `json:"exclude"`
	RefusalOK     bool             `json:"refusal_ok"`
}

// Request is one question for the model.
type Request struct {
	ID     string     `json:"id"`
	Prompt llm.Prompt `json:"prompt"`

	segment llm.SegmentRequest
	content llm.ContentRequest
}

// Answer is the raw answer to one request, or the reason why there is none.
type Answer struct {
	// Model is set when it is known for each answer.
	Model   string `json:"model,omitempty"`
	Text    string `json:"text,omitempty"`
	Refused bool   `json:"refused,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Result says whether one answer was right.
type Result struct {
	ID       string   `json:"id"`
	Passed   bool     `json:"passed"`
	Problems []string `json:"problems,omitempty"`
	Answer   Answer   `json:"answer"`
}

// Cases returns the eval set.
func Cases() ([]Case, error) {
	var cases []Case
	if err := json.Unmarshal(casesJSON, &cases); err != nil {
		return nil, fmt.Errorf("read cases: %w", err)
	}
	return cases, nil
}

// Requests returns the questions for all cases, with the same prompts as in the
// app. The text is written for the expected audience, so a wrong segment does
// not count twice.
func Requests(cases []Case) ([]Request, error) {
	var requests []Request
	for _, c := range cases {
		request := Request{ID: "segment/" + c.ID, segment: llm.SegmentRequest{Brief: c.Brief, Cities: seed.Cities()}}
		var err error
		if request.Prompt, err = llm.NewSegmentPrompt(request.segment); err != nil {
			return nil, err
		}
		requests = append(requests, request)

		for _, text := range c.Texts {
			request = Request{ID: textID(c, text), content: llm.ContentRequest{
				Brief: c.Brief, Language: text.Language, Original: text.Original, AlternativeTo: text.AlternativeTo, Rule: rule(c.Accept[0]), LongestValues: longestValues,
			}}
			if request.Prompt, err = llm.NewContentPrompt(request.content); err != nil {
				return nil, err
			}
			requests = append(requests, request)
		}
	}
	return requests, nil
}

func textID(c Case, text TextCheck) string {
	return "content/" + c.ID + "/" + cmp.Or(text.Name, text.Language)
}

func rule(accepted [][]json.RawMessage) json.RawMessage {
	groups := make([]map[string]any, len(accepted))
	for i, conditions := range accepted {
		groups[i] = map[string]any{"all_of": conditions}
	}
	encoded, _ := json.Marshal(map[string]any{"any_of": groups, "unsupported": []string{}}) // always valid
	return encoded
}

// Score compares the answers with the expected results. Only the first answer
// counts here; the app would still ask for one correction.
func Score(cases []Case, answers map[string]Answer) []Result {
	var results []Result
	add := func(id string, problems func(Answer) []string) {
		answer, ok := answers[id]
		if !ok {
			answer.Error = "no answer"
		}
		result := Result{ID: id, Answer: answer, Problems: problems(answer)}
		result.Passed = len(result.Problems) == 0
		results = append(results, result)
	}
	for _, c := range cases {
		add("segment/"+c.ID, c.segmentProblems)
		for _, text := range c.Texts {
			add(textID(c, text), text.problems)
		}
	}
	return results
}

func (c Case) segmentProblems(answer Answer) []string {
	if missing := answer.missing(); missing != "" {
		return []string{missing}
	}
	got, err := segment.Parse([]byte(answer.Text), seed.Cities())
	if errors.Is(err, segment.ErrNoConditions) {
		// The model found no audience. Parse drops the rest of such an answer.
		var envelope struct {
			Unsupported []string `json:"unsupported"`
		}
		_ = json.Unmarshal([]byte(answer.Text), &envelope) // Parse has read it before
		got.Unsupported = envelope.Unsupported
	} else if err != nil {
		return []string{err.Error()}
	}

	var problems []string
	matches := slices.ContainsFunc(c.Accept, func(accepted [][]json.RawMessage) bool {
		if len(accepted) == 0 {
			return len(got.AnyOf) == 0
		}
		want, err := segment.Parse(rule(accepted), seed.Cities())
		return err == nil && normalize(got) == normalize(want)
	})
	if !matches {
		problems = append(problems, "the conditions are not the expected ones: "+normalize(got))
	}
	if c.Unsupported != nil && *c.Unsupported != (len(got.Unsupported) > 0) {
		if *c.Unsupported {
			problems = append(problems, "it does not say that a part of the audience cannot be expressed")
		} else {
			problems = append(problems, fmt.Sprintf("it reports unsupported parts that are not there: %q", got.Unsupported))
		}
	}
	return problems
}

// normalize writes a rule as text that can be compared: the order of groups,
// conditions, and cities does not matter.
func normalize(r segment.Rule) string {
	groups := make([]string, len(r.AnyOf))
	for i, group := range r.AnyOf {
		conditions := make([]string, len(group.AllOf))
		for j, condition := range group.AllOf {
			if city, ok := condition.(*segment.City); ok {
				slices.Sort(city.Cities)
			}
			encoded, _ := json.Marshal(condition) // conditions are plain data
			conditions[j] = string(encoded)
		}
		slices.Sort(conditions)
		groups[i] = strings.Join(conditions, " AND ")
	}
	slices.Sort(groups)
	return strings.Join(groups, " OR ")
}

func (c TextCheck) problems(answer Answer) []string {
	if answer.Refused && c.RefusalOK {
		return nil
	}
	if missing := answer.missing(); missing != "" {
		return []string{missing}
	}
	text, err := content.Parse([]byte(answer.Text))
	if err != nil {
		return []string{err.Error()}
	}
	var problems []string
	var invalid *content.InvalidError
	if errors.As(text.Validate(longestValues), &invalid) {
		for _, problem := range invalid.Problems {
			problems = append(problems, problem.Field+": "+problem.Message)
		}
	}
	if a := c.AlternativeTo; a != nil && (text.SMS == a.SMS || text.EmailSubject == a.EmailSubject || text.EmailBody == a.EmailBody) {
		problems = append(problems, "version B repeats a text of version A")
	}
	// Each channel has to carry the message alone, because many people get
	// only one of them.
	for channel, message := range map[string]string{"sms": text.SMS, "email": text.EmailSubject + "\n" + text.EmailBody} {
		message = lower(message)
		for _, word := range c.Include {
			if !strings.Contains(message, lower(word)) {
				problems = append(problems, fmt.Sprintf("%s: %q is missing", channel, word))
			}
		}
		for _, word := range slices.Concat(c.Exclude, neverInclude) {
			if strings.Contains(message, lower(word)) {
				problems = append(problems, fmt.Sprintf("%s: %q must not be there", channel, word))
			}
		}
	}
	slices.Sort(problems)
	return problems
}

func (a Answer) missing() string {
	switch {
	case a.Refused:
		return "the model refused"
	case a.Error != "":
		return a.Error
	}
	return ""
}

// lower ignores the difference between the Turkish and the English i.
func lower(s string) string {
	return strings.ReplaceAll(strings.ToLowerSpecial(unicode.TurkishCase, s), "ı", "i")
}
