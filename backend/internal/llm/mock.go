package llm

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Mock is a Client without a model. It looks for a few Turkish keywords, so
// the app and the tests work without an API key. It does not understand a brief.
type Mock struct{}

var (
	lastDays   = regexp.MustCompile(`son (\d{1,3}) gün`)
	noPurchase = regexp.MustCompile(`(alışveriş yap|satın al)ma(yan|mış|dı)`)
	purchase   = regexp.MustCompile(`(alışveriş yap|satın al)(an|mış|dı)`)
	everyone   = regexp.MustCompile(`(tüm|bütün) (kullanıcı|müşteri)|herkese`)
)

// ProposeSegment implements Client.
func (Mock) ProposeSegment(_ context.Context, request SegmentRequest) ([]byte, error) {
	brief := turkishLower(request.Brief)
	conditions := []map[string]any{}

	var cities []string
	for _, city := range request.Cities {
		if strings.Contains(brief, turkishLower(city)) {
			cities = append(cities, city)
		}
	}
	if len(cities) > 0 {
		conditions = append(conditions, map[string]any{"type": "city", "operator": "in", "cities": cities})
	}

	event := func(name, operator string, count int) {
		condition := map[string]any{
			"type": "event_count", "event": name, "operator": operator, "count": count, "period": "all_time",
		}
		if match := lastDays.FindStringSubmatch(brief); match != nil {
			days, _ := strconv.Atoi(match[1]) // the pattern only matches digits
			condition["period"], condition["days"] = "last_days", days
		}
		conditions = append(conditions, condition)
	}
	if strings.Contains(brief, "sepet") {
		event("cart_add", "at_least", 1)
	}
	if noPurchase.MatchString(brief) {
		event("purchase", "at_most", 0)
	} else if purchase.MatchString(brief) {
		event("purchase", "at_least", 1)
	}

	if len(conditions) == 0 && everyone.MatchString(brief) {
		conditions = append(conditions, map[string]any{"type": "all_users"})
	}
	return json.Marshal(map[string]any{"conditions": conditions, "unsupported": []string{}})
}

// turkishLower maps İ to i and I to ı, unlike strings.ToLower.
func turkishLower(s string) string { return strings.ToLowerSpecial(unicode.TurkishCase, s) }
