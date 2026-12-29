// Package segment turns an untrusted segment rule into a safe SQL filter.
//
// A rule comes from the LLM as JSON. Parse accepts only the condition types,
// fields, and operators defined here, and SQL builds the filter from fixed text
// with every value as a bound parameter. No text from the rule becomes SQL.
package segment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

const (
	maxGroups      = 5
	maxConditions  = 10 // in one group
	maxCities      = 20
	maxDays        = 365
	maxCount       = 1000
	maxAmount      = 10_000_000
	maxUnsupported = 10
	maxNoteLength  = 300
)

// InvalidError says why a rule was rejected.
type InvalidError struct{ Reason string }

func (e *InvalidError) Error() string { return "invalid segment rule: " + e.Reason }

// ErrNoConditions is an InvalidError for a rule without groups. That is how
// the model says that a brief names no audience, so asking again is pointless.
var ErrNoConditions = &InvalidError{Reason: "it has no conditions"}

func invalid(format string, args ...any) error {
	return &InvalidError{Reason: fmt.Sprintf(format, args...)}
}

// Rule selects the users that match at least one group. Two levels, "any of these
// groups" and "all of these conditions", can express every combination of "and"
// and "or" without nesting.
type Rule struct {
	AnyOf []Group `json:"any_of"`
	// Unsupported lists the parts of the brief that no condition can express.
	Unsupported []string `json:"unsupported"`
}

// Group selects the users that match every condition.
type Group struct {
	AllOf []Condition `json:"all_of"`
}

// Condition is one filter on users.
type Condition interface {
	validate(cities []string) error
	sql(args *arguments) string
}

// AllUsers selects everyone. It has to be asked for explicitly, so an empty
// rule can never reach the whole user base by accident.
type AllUsers struct {
	Type string `json:"type"` // "all_users"
}

// City selects users by where they live.
type City struct {
	Type     string   `json:"type"`     // "city"
	Operator string   `json:"operator"` // "in" or "not_in"
	Cities   []string `json:"cities"`
}

// EventCount compares how often something happened. "Did not buy" is a
// purchase count of at most 0.
type EventCount struct {
	Type     string `json:"type"`     // "event_count"
	Event    string `json:"event"`    // "cart_add" or "purchase"
	Operator string `json:"operator"` // "at_least" or "at_most"
	Count    *int   `json:"count"`
	Period
}

// PurchaseTotal compares how much a user spent, in Turkish lira.
type PurchaseTotal struct {
	Type     string `json:"type"`     // "purchase_total"
	Operator string `json:"operator"` // "at_least" or "at_most"
	Amount   *int   `json:"amount"`
	Period
}

// AbandonedCart selects users who added a product to the cart in the period and
// have bought nothing since the last time they did.
type AbandonedCart struct {
	Type string `json:"type"` // "abandoned_cart"
	Period
}

// Period limits a condition to recent events. "all_time" is a separate value,
// so a missing number of days is an error instead of a wider audience.
type Period struct {
	Period string `json:"period"`         // "last_days" or "all_time"
	Days   *int   `json:"days,omitempty"` // only with "last_days"
}

// Parse decodes and validates a rule. cities holds the only city names that a
// rule may use.
func Parse(raw []byte, cities []string) (Rule, error) {
	var envelope struct {
		AnyOf []struct {
			AllOf []json.RawMessage `json:"all_of"`
		} `json:"any_of"`
		Unsupported []string `json:"unsupported"`
	}
	if err := decodeStrict(raw, &envelope); err != nil {
		return Rule{}, err
	}
	if len(envelope.AnyOf) == 0 {
		return Rule{}, ErrNoConditions
	}
	if len(envelope.AnyOf) > maxGroups {
		return Rule{}, invalid("it has more than %d groups", maxGroups)
	}
	if len(envelope.Unsupported) > maxUnsupported {
		return Rule{}, invalid("it has more than %d unsupported parts", maxUnsupported)
	}
	for _, note := range envelope.Unsupported {
		if len([]rune(note)) > maxNoteLength {
			return Rule{}, invalid("an unsupported part is longer than %d characters", maxNoteLength)
		}
	}

	rule := Rule{Unsupported: envelope.Unsupported}
	if rule.Unsupported == nil {
		rule.Unsupported = []string{}
	}
	for i, rawGroup := range envelope.AnyOf {
		group, err := parseGroup(rawGroup.AllOf, cities)
		var rejected *InvalidError
		if errors.As(err, &rejected) {
			return Rule{}, invalid("group %d: %s", i+1, rejected.Reason)
		}
		if err != nil {
			return Rule{}, err
		}
		if group.selectsEveryone() && len(envelope.AnyOf) > 1 {
			return Rule{}, invalid("all_users cannot be combined with other groups")
		}
		rule.AnyOf = append(rule.AnyOf, group)
	}
	return rule, nil
}

func parseGroup(rawConditions []json.RawMessage, cities []string) (Group, error) {
	if len(rawConditions) == 0 {
		// A group that demands nothing would match everyone.
		return Group{}, invalid("it has no conditions")
	}
	if len(rawConditions) > maxConditions {
		return Group{}, invalid("it has more than %d conditions", maxConditions)
	}
	var group Group
	for i, rawCondition := range rawConditions {
		condition, err := parseCondition(rawCondition)
		if err == nil {
			err = condition.validate(cities)
		}
		var rejected *InvalidError
		if errors.As(err, &rejected) {
			return Group{}, invalid("condition %d: %s", i+1, rejected.Reason)
		}
		if err != nil {
			return Group{}, err
		}
		group.AllOf = append(group.AllOf, condition)
	}
	if group.selectsEveryone() && len(group.AllOf) > 1 {
		return Group{}, invalid("all_users cannot be combined with other conditions")
	}
	return group, nil
}

func (g Group) selectsEveryone() bool {
	return slices.ContainsFunc(g.AllOf, func(condition Condition) bool {
		_, everyone := condition.(*AllUsers)
		return everyone
	})
}

func parseCondition(raw json.RawMessage) (Condition, error) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, invalid("it is not a JSON object")
	}

	var condition Condition
	switch head.Type {
	case "all_users":
		condition = &AllUsers{}
	case "city":
		condition = &City{}
	case "event_count":
		condition = &EventCount{}
	case "purchase_total":
		condition = &PurchaseTotal{}
	case "abandoned_cart":
		condition = &AbandonedCart{}
	default:
		return nil, invalid("unknown type %q", head.Type)
	}
	return condition, decodeStrict(raw, condition)
}

// decodeStrict rejects unknown fields and anything after the JSON value.
func decodeStrict(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return invalid("%s", err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return invalid("unexpected data after the JSON value")
	}
	return nil
}

func (c *AllUsers) validate([]string) error { return nil }

func (c *City) validate(known []string) error {
	if c.Operator != "in" && c.Operator != "not_in" {
		return invalid("unknown operator %q for city", c.Operator)
	}
	if len(c.Cities) == 0 || len(c.Cities) > maxCities {
		return invalid("it needs 1 to %d cities", maxCities)
	}
	for _, city := range c.Cities {
		if !slices.Contains(known, city) {
			return invalid("unknown city %q", city)
		}
	}
	return nil
}

func (c *EventCount) validate([]string) error {
	if c.Event != "cart_add" && c.Event != "purchase" {
		return invalid("unknown event %q", c.Event)
	}
	if err := validateThreshold(c.Operator, "count", c.Count, maxCount); err != nil {
		return err
	}
	return c.Period.validate()
}

func (c *PurchaseTotal) validate([]string) error {
	if err := validateThreshold(c.Operator, "amount", c.Amount, maxAmount); err != nil {
		return err
	}
	return c.Period.validate()
}

func (c *AbandonedCart) validate([]string) error { return c.Period.validate() }

func validateThreshold(operator, name string, value *int, limit int) error {
	if _, ok := comparisons[operator]; !ok {
		return invalid("unknown operator %q for %s", operator, name)
	}
	if value == nil {
		return invalid("%s is missing", name)
	}
	lowest := 0
	if operator == "at_least" {
		lowest = 1 // "at least 0" would match everyone.
	}
	if *value < lowest || *value > limit {
		return invalid("%s must be between %d and %d", name, lowest, limit)
	}
	return nil
}

func (p Period) validate() error {
	switch p.Period {
	case "all_time":
		if p.Days != nil {
			return invalid("days cannot be used with all_time")
		}
	case "last_days":
		if p.Days == nil || *p.Days < 1 || *p.Days > maxDays {
			return invalid("days must be between 1 and %d", maxDays)
		}
	default:
		return invalid("unknown period %q", p.Period)
	}
	return nil
}
