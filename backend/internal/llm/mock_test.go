package llm

import (
	"context"
	"testing"
)

func TestMockProposeSegment(t *testing.T) {
	tests := map[string]struct{ brief, want string }{
		"sample brief": {
			"Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun.",
			`{"conditions":[{"cities":["İstanbul"],"operator":"in","type":"city"},{"count":1,"days":30,"event":"cart_add","operator":"at_least","period":"last_days","type":"event_count"},{"count":0,"days":30,"event":"purchase","operator":"at_most","period":"last_days","type":"event_count"}],"unsupported":[]}`,
		},
		"buyers without a period": {
			"Daha önce alışveriş yapan müşterilere teşekkür et",
			`{"conditions":[{"count":1,"event":"purchase","operator":"at_least","period":"all_time","type":"event_count"}],"unsupported":[]}`,
		},
		"everyone": {
			"Tüm kullanıcılara bayram mesajı gönder",
			`{"conditions":[{"type":"all_users"}],"unsupported":[]}`,
		},
		"nothing recognized": {
			"Merhaba",
			`{"conditions":[],"unsupported":[]}`,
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
