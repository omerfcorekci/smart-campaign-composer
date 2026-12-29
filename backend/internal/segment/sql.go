package segment

import (
	"fmt"
	"strings"
)

var comparisons = map[string]string{"at_least": ">=", "at_most": "<="}

// arguments collects bound parameters.
type arguments struct{ values []any }

// add stores value and returns its placeholder.
func (a *arguments) add(value any) string {
	a.values = append(a.values, value)
	return fmt.Sprintf("$%d", len(a.values))
}

// SQL returns a filter for a query on "users u", with its bound parameters.
// The rule must come from Parse.
func (r Rule) SQL() (where string, args []any) {
	var bound arguments
	parts := make([]string, len(r.Conditions))
	for i, condition := range r.Conditions {
		parts[i] = condition.sql(&bound)
	}
	return strings.Join(parts, " AND "), bound.values
}

func (c *AllUsers) sql(*arguments) string { return "TRUE" }

func (c *City) sql(args *arguments) string {
	if c.Operator == "not_in" {
		return fmt.Sprintf("u.city <> ALL(%s)", args.add(c.Cities))
	}
	return fmt.Sprintf("u.city = ANY(%s)", args.add(c.Cities))
}

func (c *EventCount) sql(args *arguments) string {
	return fmt.Sprintf(
		"(SELECT count(*) FROM user_events e WHERE e.user_id = u.id AND e.type = %s%s) %s %s",
		args.add(c.Event), c.Period.sql(args), comparisons[c.Operator], args.add(*c.Count))
}

func (c *PurchaseTotal) sql(args *arguments) string {
	return fmt.Sprintf(
		"(SELECT coalesce(sum(e.amount), 0) FROM user_events e WHERE e.user_id = u.id AND e.type = 'purchase'%s) %s %s::bigint",
		c.Period.sql(args), comparisons[c.Operator], args.add(*c.Amount))
}

func (c *AbandonedCart) sql(args *arguments) string {
	return fmt.Sprintf(
		"(SELECT max(e.occurred_at) FILTER (WHERE e.type = 'cart_add') > coalesce(max(e.occurred_at) FILTER (WHERE e.type = 'purchase'), '-infinity')"+
			" FROM user_events e WHERE e.user_id = u.id%s)",
		c.Period.sql(args))
}

func (p Period) sql(args *arguments) string {
	if p.Period == "all_time" {
		return ""
	}
	return fmt.Sprintf(" AND e.occurred_at >= now() - make_interval(days => %s)", args.add(*p.Days))
}
