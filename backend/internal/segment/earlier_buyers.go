package segment

// EarlierBuyers returns the segment that an "added to the cart but did not buy"
// rule leaves out: users who bought in the same period, but before their last
// cart addition. ok is false when the rule is not of that kind.
//
// It is only for rules with one group. With several, someone it finds could
// already be in the audience through another group and get two campaigns.
func (r Rule) EarlierBuyers() (earlier Rule, ok bool) {
	if len(r.AnyOf) != 1 {
		return Rule{}, false
	}
	group := r.AnyOf[0]
	notBought := -1
	for i, condition := range group.AllOf {
		count, isCount := condition.(*EventCount)
		if isCount && count.Event == "purchase" && count.Operator == "at_most" && *count.Count == 0 && group.addedToCartIn(count.Period) {
			notBought = i
		}
	}
	if notBought < 0 {
		return Rule{}, false
	}

	period := group.AllOf[notBought].(*EventCount).Period
	once := 1
	var buyers Group
	for i, condition := range group.AllOf {
		if i != notBought {
			buyers.AllOf = append(buyers.AllOf, condition)
			continue
		}
		buyers.AllOf = append(buyers.AllOf,
			&EventCount{Type: "event_count", Event: "purchase", Operator: "at_least", Count: &once, Period: period},
			&AbandonedCart{Type: "abandoned_cart", Period: period},
		)
	}
	// The result must be as valid as a rule from Parse.
	return Rule{AnyOf: []Group{buyers}, Unsupported: r.Unsupported}, len(buyers.AllOf) <= maxConditions
}

func (g Group) addedToCartIn(period Period) bool {
	for _, condition := range g.AllOf {
		count, isCount := condition.(*EventCount)
		if isCount && count.Event == "cart_add" && count.Operator == "at_least" && count.Period.equal(period) {
			return true
		}
	}
	return false
}

func (p Period) equal(other Period) bool {
	if p.Period != other.Period {
		return false
	}
	return p.Period == "all_time" || *p.Days == *other.Days
}
