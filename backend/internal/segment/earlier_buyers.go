package segment

// EarlierBuyers returns the segment that an "added to the cart but did not buy"
// rule leaves out: users who bought in the same period, but before their last
// cart addition. ok is false when the rule is not of that kind.
func (r Rule) EarlierBuyers() (earlier Rule, ok bool) {
	notBought := -1
	for i, condition := range r.Conditions {
		count, isCount := condition.(*EventCount)
		if isCount && count.Event == "purchase" && count.Operator == "at_most" && *count.Count == 0 && r.addedToCartIn(count.Period) {
			notBought = i
		}
	}
	if notBought < 0 {
		return Rule{}, false
	}

	period := r.Conditions[notBought].(*EventCount).Period
	once := 1
	earlier.Unsupported = r.Unsupported
	for i, condition := range r.Conditions {
		if i != notBought {
			earlier.Conditions = append(earlier.Conditions, condition)
			continue
		}
		earlier.Conditions = append(earlier.Conditions,
			&EventCount{Type: "event_count", Event: "purchase", Operator: "at_least", Count: &once, Period: period},
			&AbandonedCart{Type: "abandoned_cart", Period: period},
		)
	}
	// The result must be as valid as a rule from Parse.
	return earlier, len(earlier.Conditions) <= maxConditions
}

func (r Rule) addedToCartIn(period Period) bool {
	for _, condition := range r.Conditions {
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
