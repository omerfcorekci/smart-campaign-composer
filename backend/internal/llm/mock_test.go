package llm

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
)

func TestMockProposeSegment(t *testing.T) {
	tests := map[string]struct{ brief, want string }{
		"sample brief": {
			"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.",
			`{"any_of":[{"all_of":[{"cities":["İstanbul"],"operator":"in","type":"city"},{"count":1,"days":30,"event":"cart_add","operator":"at_least","period":"last_days","type":"event_count"},{"count":0,"days":30,"event":"purchase","operator":"at_most","period":"last_days","type":"event_count"}]}],"unsupported":[]}`,
		},
		"buyers without a period": {
			"Daha önce alışveriş yapan müşterilere teşekkür et",
			`{"any_of":[{"all_of":[{"count":1,"event":"purchase","operator":"at_least","period":"all_time","type":"event_count"}]}],"unsupported":[]}`,
		},
		"everyone": {
			"Tüm kullanıcılara bayram mesajı gönder",
			`{"any_of":[{"all_of":[{"type":"all_users"}]}],"unsupported":[]}`,
		},
		"nothing recognized": {
			"Merhaba",
			`{"any_of":[],"unsupported":[]}`,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := Mock{}.ProposeSegment(context.Background(), SegmentRequest{Brief: tt.brief, Cities: []string{"Ankara", "İstanbul"}})
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
		})
	}
}

func TestMockStreamContent(t *testing.T) {
	longest := content.Lengths{"first_name": 20, "last_name": 20, "city": 20}
	for name, tt := range map[string]struct{ language, brief, discount, greeting string }{
		"discount on a cart":          {"tr", "Sepetinde ürün bırakanlara %30 indirim hatırlatması gönder", "%30", "Merhaba"},
		"nothing recognized":          {"tr", "Merhaba", "", "Merhaba"},
		"the same in English":         {"en", "Sepetinde ürün bırakanlara %30 indirim hatırlatması gönder", "30%", "Hello"},
		"nothing recognized, English": {"en", "Merhaba", "", "Hello"},
	} {
		t.Run(name, func(t *testing.T) {
			var streamed strings.Builder
			answer, err := Mock{}.StreamContent(context.Background(), ContentRequest{Brief: tt.brief, Language: tt.language}, func(chunk string) {
				streamed.WriteString(chunk)
			})
			if err != nil {
				t.Fatal(err)
			}
			if streamed.String() != string(answer) {
				t.Errorf("streamed %q, returned %q", streamed.String(), answer)
			}
			text, err := content.Parse(answer)
			if err != nil {
				t.Fatal(err)
			}
			if err := text.Validate(longest); err != nil {
				t.Error(err)
			}
			if !strings.Contains(text.SMS, tt.discount) || !strings.HasPrefix(text.SMS, tt.greeting) {
				t.Errorf("SMS = %q, want %q with %q", text.SMS, tt.greeting, tt.discount)
			}
		})
	}
}

func TestMockStreamContentStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	chunks := 0
	_, err := Mock{ChunkDelay: time.Hour}.StreamContent(ctx, ContentRequest{Brief: "x"}, func(string) {
		chunks++
		cancel()
	})
	if !errors.Is(err, context.Canceled) || chunks != 1 {
		t.Errorf("err = %v after %d chunks, want context.Canceled after 1", err, chunks)
	}
}

func TestMockWritesAnAlternative(t *testing.T) {
	a := mockTurkish(true, "30")
	answer, err := Mock{}.StreamContent(context.Background(), ContentRequest{Brief: "x", Language: "tr", AlternativeTo: &a}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	b, err := content.Parse(answer)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Validate(content.Lengths{"first_name": 20}); err != nil {
		t.Error(err)
	}
	if b.SMS == a.SMS || b.EmailSubject == a.EmailSubject || !strings.Contains(b.SMS, "%30") {
		t.Errorf("B = %+v, want another text with the same offer as %+v", b, a)
	}
}
