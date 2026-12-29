// Package content validates the SMS and email text of a campaign.
//
// The text comes from the LLM or from a marketer's edit. Both go through the
// same checks.
package content

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits in characters, counted after the variables are filled in.
const (
	MaxSMS          = 160
	MaxEmailSubject = 80
	MaxEmailBody    = 5000
)

// Variables lists the names that a text may use, as in {{first_name}}.
var Variables = []string{"first_name", "last_name", "city"}

// Languages lists the languages that a user can have and a text can be in.
var Languages = []string{"tr", "en"}

var placeholder = regexp.MustCompile(`\{\{([a-z_]+)\}\}`)

// Content is the text of one campaign. It may contain variables.
type Content struct {
	SMS          string `json:"sms"`
	EmailSubject string `json:"email_subject"`
	EmailBody    string `json:"email_body"`
}

// Problem says why one field was rejected. The message is safe to show.
type Problem struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// InvalidError holds every problem found in a Content.
type InvalidError struct{ Problems []Problem }

func (e *InvalidError) Error() string {
	messages := make([]string, len(e.Problems))
	for i, problem := range e.Problems {
		messages[i] = problem.Field + ": " + problem.Message
	}
	return "invalid content: " + strings.Join(messages, "; ")
}

// Lengths holds the length of the longest value of each variable.
type Lengths map[string]int

// Parse decodes content written by the LLM. It does not check the text itself;
// that is the job of Validate.
func Parse(raw []byte) (Content, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var content Content
	if err := decoder.Decode(&content); err != nil {
		return Content{}, fmt.Errorf("decode content: %w", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Content{}, errors.New("decode content: unexpected data after the JSON value")
	}
	return content, nil
}

// Validate returns an *InvalidError when a text is empty, too long for the
// person with the longest values, or uses something that is not allowed.
func (c Content) Validate(longest Lengths) error {
	var problems []Problem
	check := func(field, text string, limit int, multiline bool) {
		for _, message := range textProblems(text, limit, multiline, longest) {
			problems = append(problems, Problem{Field: field, Message: message})
		}
	}
	check("sms", c.SMS, MaxSMS, true)
	check("email_subject", c.EmailSubject, MaxEmailSubject, false)
	check("email_body", c.EmailBody, MaxEmailBody, true)

	if len(problems) > 0 {
		return &InvalidError{Problems: problems}
	}
	return nil
}

// Render fills in the variables for one person. The text must be valid.
func (c Content) Render(values map[string]string) Content {
	fill := func(text string) string {
		// One pass, so a value that looks like a variable stays as it is.
		return placeholder.ReplaceAllStringFunc(text, func(match string) string {
			return values[strings.Trim(match, "{}")]
		})
	}
	return Content{SMS: fill(c.SMS), EmailSubject: fill(c.EmailSubject), EmailBody: fill(c.EmailBody)}
}

func textProblems(text string, limit int, multiline bool, longest Lengths) []string {
	if strings.TrimSpace(text) == "" {
		return []string{"This text is empty."}
	}
	if !utf8.ValidString(text) || strings.ContainsFunc(text, func(r rune) bool {
		return unicode.IsControl(r) && !(multiline && r == '\n')
	}) {
		if !multiline {
			return []string{"This text must be a single line without control characters."}
		}
		return []string{"This text contains control characters."}
	}

	var problems []string
	for _, match := range placeholder.FindAllStringSubmatch(text, -1) {
		if !slices.Contains(Variables, match[1]) {
			problems = append(problems, fmt.Sprintf("Unknown variable {{%s}}.", match[1]))
		}
	}
	if rest := placeholder.ReplaceAllString(text, ""); strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
		problems = append(problems, "A variable is not written correctly. Use for example {{first_name}}.")
	}
	if length := longestLength(text, longest); length > limit {
		problems = append(problems, fmt.Sprintf("This text can reach %d characters; the limit is %d.", length, limit))
	}
	return problems
}

// longestLength counts the characters of text for the person with the longest
// values.
func longestLength(text string, longest Lengths) int {
	length := utf8.RuneCountInString(placeholder.ReplaceAllString(text, ""))
	for _, match := range placeholder.FindAllStringSubmatch(text, -1) {
		length += longest[match[1]]
	}
	return length
}
