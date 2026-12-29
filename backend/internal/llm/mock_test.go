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
	for name, brief := range map[string]string{
		"discount on a cart": "Sepetinde ürün bırakanlara %30 indirim hatırlatması gönder",
		"nothing recognized": "Merhaba",
	} {
		t.Run(name, func(t *testing.T) {
			var streamed strings.Builder
			answer, err := Mock{}.StreamContent(context.Background(), ContentRequest{Brief: brief}, func(chunk string) {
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
			if got, want := strings.Contains(text.SMS, "%30"), strings.Contains(brief, "%30"); got != want {
				t.Errorf("SMS mentions the discount: %v, want %v", got, want)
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
