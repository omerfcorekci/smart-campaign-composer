package llm

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
)

// Mock is a Client without a model. It looks for a few Turkish keywords, so
// the app and the tests work without an API key. It does not understand a brief.
type Mock struct {
	// ChunkDelay is the pause between two pieces of streamed text.
	ChunkDelay time.Duration
}

var (
	lastDays   = regexp.MustCompile(`son (\d{1,3}) gün`)
	noPurchase = regexp.MustCompile(`(alışveriş yap|satın al)ma(yan|mış|dı)`)
	purchase   = regexp.MustCompile(`(alışveriş yap|satın al)(an|mış|dı)`)
	discount   = regexp.MustCompile(`(?:%|yüzde )(\d{1,2})`)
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
	// Always one group: the mock does not understand "or".
	groups := []map[string]any{}
	if len(conditions) > 0 {
		groups = append(groups, map[string]any{"all_of": conditions})
	}
	return json.Marshal(map[string]any{"any_of": groups, "unsupported": []string{}})
}

// StreamContent implements Client. It fills a fixed text with the discount from
// the brief and sends it in small pieces.
func (m Mock) StreamContent(ctx context.Context, request ContentRequest, onChunk func(string)) ([]byte, error) {
	brief := turkishLower(request.Brief)
	percent := ""
	if match := discount.FindStringSubmatch(brief); match != nil {
		percent = match[1]
	}
	write := mockTurkish
	if request.Language == "en" {
		write = mockEnglish
	}
	text := write(strings.Contains(brief, "sepet"), percent)
	if request.AlternativeTo != nil {
		text = mockAlternative(*request.AlternativeTo)
	}
	answer, err := json.Marshal(text)
	if err != nil {
		return nil, err
	}
	const chunkLength = 6
	for rest := []rune(string(answer)); len(rest) > 0; {
		size := min(chunkLength, len(rest))
		onChunk(string(rest[:size]))
		rest = rest[size:]

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(m.ChunkDelay):
		}
	}
	return answer, nil
}

func mockTurkish(cart bool, percent string) content.Content {
	reminder, offer, subject := "", "Senin için güzel haberlerimiz var.", "sana bir haberimiz var"
	if cart {
		reminder = "Sepetindeki ürünler seni bekliyor. "
	}
	if percent != "" {
		offer = "Sana özel %" + percent + " indirimi kaçırma!"
		subject = "%" + percent + " indirim seni bekliyor"
	}
	return content.Content{
		SMS:          "Merhaba {{first_name}}! " + reminder + offer,
		EmailSubject: "{{first_name}}, " + subject,
		EmailBody:    "Merhaba {{first_name}},\n\n" + reminder + offer + "\n\nGörüşmek üzere!",
	}
}

func mockEnglish(cart bool, percent string) content.Content {
	reminder, offer, subject := "", "We have good news for you.", "we have news for you"
	if cart {
		reminder = "The products in your cart are waiting for you. "
	}
	if percent != "" {
		offer = "Don't miss your " + percent + "% discount!"
		subject = "a " + percent + "% discount is waiting for you"
	}
	return content.Content{
		SMS:          "Hello {{first_name}}! " + reminder + offer,
		EmailSubject: "{{first_name}}, " + subject,
		EmailBody:    "Hello {{first_name}},\n\n" + reminder + offer + "\n\nSee you soon!",
	}
}

// mockAlternative only turns the sentences around, which is enough to tell the
// two texts of an A/B test apart.
func mockAlternative(a content.Content) content.Content {
	greeting, rest, _ := strings.Cut(a.SMS, "! ")
	return content.Content{
		SMS:          rest + " " + greeting + ".",
		EmailSubject: "✨ " + a.EmailSubject,
		EmailBody:    rest + "\n\n" + a.EmailBody,
	}
}

// turkishLower maps İ to i and I to ı, unlike strings.ToLower.
func turkishLower(s string) string { return strings.ToLowerSpecial(unicode.TurkishCase, s) }
