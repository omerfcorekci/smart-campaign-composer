package segment

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

var cities = []string{"Ankara", "İstanbul", "İzmir"}

func TestParseBuildsBoundSQL(t *testing.T) {
	rule, err := Parse([]byte(`{
		"conditions": [
			{"type": "city", "operator": "in", "cities": ["İstanbul"]},
			{"type": "event_count", "event": "cart_add", "operator": "at_least", "count": 1, "period": "last_days", "days": 30},
			{"type": "event_count", "event": "purchase", "operator": "at_most", "count": 0, "period": "all_time"},
			{"type": "purchase_total", "operator": "at_least", "amount": 500, "period": "last_days", "days": 90},
			{"type": "abandoned_cart", "period": "last_days", "days": 7}
		],
		"unsupported": ["Samimi olsun"]
	}`), cities)
	if err != nil {
		t.Fatal(err)
	}

	where, args := rule.SQL()
	wantWhere := "u.city = ANY($1)" +
		" AND (SELECT count(*) FROM user_events e WHERE e.user_id = u.id AND e.type = $2 AND e.occurred_at >= now() - make_interval(days => $3)) >= $4" +
		" AND (SELECT count(*) FROM user_events e WHERE e.user_id = u.id AND e.type = $5) <= $6" +
		" AND (SELECT coalesce(sum(e.amount), 0) FROM user_events e WHERE e.user_id = u.id AND e.type = 'purchase' AND e.occurred_at >= now() - make_interval(days => $7)) >= $8::bigint" +
		" AND (SELECT max(e.occurred_at) FILTER (WHERE e.type = 'cart_add') > coalesce(max(e.occurred_at) FILTER (WHERE e.type = 'purchase'), '-infinity') FROM user_events e WHERE e.user_id = u.id AND e.occurred_at >= now() - make_interval(days => $9))"
	if where != wantWhere {
		t.Errorf("where =\n%s\nwant\n%s", where, wantWhere)
	}
	wantArgs := []any{[]string{"İstanbul"}, "cart_add", 30, 1, "purchase", 0, 90, 500, 7}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Errorf("args = %#v, want %#v", args, wantArgs)
	}
}

func TestParseSurvivesARoundTrip(t *testing.T) {
	raw := `{"conditions":[{"type":"event_count","event":"purchase","operator":"at_most","count":0,"period":"last_days","days":30}],"unsupported":[]}`
	rule, err := Parse([]byte(raw), cities)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(rule)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != raw {
		t.Errorf("round trip = %s, want %s", encoded, raw)
	}
}

func TestParseRejects(t *testing.T) {
	condition := func(body string) string { return `{"conditions":[` + body + `],"unsupported":[]}` }
	tests := map[string]struct{ raw, reason string }{
		"text instead of JSON":        {"Sure! Here is the rule", "invalid character"},
		"text after the JSON":         {condition(`{"type":"all_users"}`) + " DROP TABLE users", "after the JSON value"},
		"no conditions":               {`{"conditions":[],"unsupported":[]}`, "no conditions"},
		"raw SQL field":               {`{"conditions":[{"type":"all_users"}],"sql":"DELETE FROM users"}`, "unknown field"},
		"consent override":            {condition(`{"type":"all_users","ignore_consent":true}`), "unknown field"},
		"unknown type":                {condition(`{"type":"email","operator":"in"}`), "unknown type"},
		"everyone plus a filter":      {condition(`{"type":"all_users"},{"type":"city","operator":"in","cities":["Ankara"]}`), "cannot be combined"},
		"SQL as a city":               {condition(`{"type":"city","operator":"in","cities":["x') OR TRUE --"]}`), "unknown city"},
		"SQL as an operator":          {condition(`{"type":"event_count","event":"purchase","operator":">= 0 OR 1=1 --","count":1,"period":"all_time"}`), "unknown operator"},
		"no city":                     {condition(`{"type":"city","operator":"in","cities":[]}`), "needs 1 to"},
		"unknown event":               {condition(`{"type":"event_count","event":"refund","operator":"at_least","count":1,"period":"all_time"}`), "unknown event"},
		"missing count":               {condition(`{"type":"event_count","event":"purchase","operator":"at_most","period":"all_time"}`), "count is missing"},
		"at least 0 matches anyone":   {condition(`{"type":"event_count","event":"purchase","operator":"at_least","count":0,"period":"all_time"}`), "between 1"},
		"negative amount":             {condition(`{"type":"purchase_total","operator":"at_most","amount":-1,"period":"all_time"}`), "between 0"},
		"fraction":                    {condition(`{"type":"purchase_total","operator":"at_least","amount":1.5,"period":"all_time"}`), "cannot unmarshal"},
		"missing period":              {condition(`{"type":"event_count","event":"purchase","operator":"at_most","count":0}`), "unknown period"},
		"last_days without days":      {condition(`{"type":"event_count","event":"purchase","operator":"at_most","count":0,"period":"last_days"}`), "days must be"},
		"all_time with days":          {condition(`{"type":"event_count","event":"purchase","operator":"at_most","count":0,"period":"all_time","days":30}`), "days cannot be used"},
		"period longer than allowed":  {condition(`{"type":"event_count","event":"purchase","operator":"at_most","count":0,"period":"last_days","days":366}`), "days must be"},
		"abandoned cart with a count": {condition(`{"type":"abandoned_cart","count":1,"period":"all_time"}`), "unknown field"},
		"too many conditions":         {condition(strings.Repeat(`{"type":"all_users"},`, 10) + `{"type":"all_users"}`), "more than 10"},
		"very long unsupported part":  {`{"conditions":[{"type":"all_users"}],"unsupported":["` + strings.Repeat("a", 301) + `"]}`, "longer than"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tt.raw), cities)
			var rejected *InvalidError
			if !errors.As(err, &rejected) {
				t.Fatalf("err = %v, want an InvalidError", err)
			}
			if !strings.Contains(rejected.Reason, tt.reason) {
				t.Errorf("reason = %q, want it to contain %q", rejected.Reason, tt.reason)
			}
		})
	}
}
