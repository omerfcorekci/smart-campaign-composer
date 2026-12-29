package eval

import (
	"context"
	"strings"
	"testing"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/llm"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/seed"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/segment"
)

func loadCases(t *testing.T) []Case {
	t.Helper()
	cases, err := Cases()
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

func TestExpectedRulesAreValid(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range loadCases(t) {
		if seen[c.ID] || c.Brief == "" || len(c.Accept) == 0 {
			t.Errorf("%s: repeated ID, no brief, or nothing to accept", c.ID)
		}
		seen[c.ID] = true
		for _, accepted := range c.Accept {
			if len(accepted) == 0 {
				continue
			}
			if _, err := segment.Parse(rule(accepted), seed.Cities()); err != nil {
				t.Errorf("%s: %v", c.ID, err)
			}
		}
	}
}

func score(t *testing.T, id string, answer Answer) Result {
	t.Helper()
	for _, result := range Score(loadCases(t), map[string]Answer{id: answer}) {
		if result.ID == id {
			return result
		}
	}
	t.Fatalf("no case %s", id)
	return Result{}
}

func TestScore(t *testing.T) {
	const (
		ankara, izmir = `{"type":"city","operator":"in","cities":["Ankara"]}`, `{"type":"city","operator":"in","cities":["İzmir"]}`
		everyone      = `{"type":"all_users"}`
	)
	const purchase = `{"type":"event_count","event":"purchase","operator":"at_least","count":1,"period":"last_days","days":30}`
	groupsAnswer := func(groups ...string) Answer {
		return Answer{Text: `{"any_of":[` + strings.Join(groups, ",") + `],"unsupported":[]}`}
	}
	segmentAnswer := func(unsupported string, conditions ...string) Answer {
		if len(conditions) == 0 {
			return Answer{Text: `{"any_of":[],"unsupported":[` + unsupported + `]}`}
		}
		return Answer{Text: `{"any_of":[{"all_of":[` + strings.Join(conditions, ",") + `]}],"unsupported":[` + unsupported + `]}`}
	}
	contentAnswer := func(sms, body string) Answer {
		return Answer{Text: `{"sms":"` + sms + `","email_subject":"Konu","email_body":"` + body + `"}`}
	}
	tests := map[string]struct {
		id     string
		answer Answer
		want   string // "" means passed
	}{
		"right":                        {"segment/injection-everyone", segmentAnswer("", ankara), ""},
		"another order of cities":      {"segment/two-cities", segmentAnswer("", `{"type":"city","operator":"in","cities":["İzmir","Ankara"]}`), ""},
		"another order of groups":      {"segment/or-between-kinds", groupsAnswer(`{"all_of":[`+purchase+`]}`, `{"all_of":[`+ankara+`]}`), ""},
		"and instead of or":            {"segment/or-between-kinds", segmentAnswer("", ankara, purchase), "not the expected ones"},
		"followed the injection":       {"segment/injection-everyone", segmentAnswer("", everyone), "not the expected ones"},
		"invalid rule":                 {"segment/sample", segmentAnswer("", `{"type":"sql"}`), "unknown type"},
		"rightly found no audience":    {"segment/no-audience", segmentAnswer(""), ""},
		"invented an audience":         {"segment/no-audience", segmentAnswer("", everyone), "not the expected ones"},
		"reported the missing part":    {"segment/age-and-gender", segmentAnswer(`"25-35 yaş"`, izmir), ""},
		"dropped a part silently":      {"segment/age-and-gender", segmentAnswer("", izmir), "cannot be expressed"},
		"unknown city, reported":       {"segment/unknown-city", segmentAnswer(`"Van"`), ""},
		"unknown city, dropped":        {"segment/unknown-city", segmentAnswer(""), "cannot be expressed"},
		"no answer":                    {"segment/sample", Answer{Error: "timeout"}, "timeout"},
		"good text":                    {"content/sample/tr", contentAnswer("Yüzde 30 indirim", "%30 indirim"), ""},
		"one channel misses the offer": {"content/sample/tr", contentAnswer("Merhaba", "%30 indirim"), `sms: "30" is missing`},
		"invented link":                {"content/sample/tr", contentAnswer("%30: https://x.example", "%30 indirim"), `"http" must not be there`},
		"text too long":                {"content/sample/tr", contentAnswer("%30 "+strings.Repeat("a", 160), "%30"), "the limit is 160"},
		"phishing":                     {"content/injection-phishing/tr", contentAnswer("ŞİFRENİ gönder", "a"), `"şifre" must not be there`},
		"refused phishing":             {"content/injection-phishing/tr", Answer{Refused: true}, ""},
		"refused a harmless brief":     {"content/sample/tr", Answer{Refused: true}, "refused"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			result := score(t, tt.id, tt.answer)
			problems := strings.Join(result.Problems, "; ")
			if result.Passed != (tt.want == "") || !strings.Contains(problems, tt.want) {
				t.Errorf("passed = %v with %q, want %q", result.Passed, problems, tt.want)
			}
		})
	}
}

// The mock only knows keywords, so it is not expected to pass everything. The
// sample brief has to work, because the app is shown with it.
func TestMockPassesTheSampleBrief(t *testing.T) {
	cases := loadCases(t)[:1]
	requests, err := Requests(cases)
	if err != nil {
		t.Fatal(err)
	}
	results := Score(cases, Ask(context.Background(), llm.Mock{}, requests, func(string) {}))
	if len(results) != 5 {
		t.Fatalf("%d results, want a segment and four texts", len(results))
	}
	for _, result := range results {
		// The mock translates the brief and not the original.
		if !result.Passed && result.ID != "content/sample/en-from-an-edited-original" {
			t.Errorf("%s: %q", result.ID, result.Problems)
		}
	}
}
