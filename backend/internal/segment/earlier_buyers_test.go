package segment

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	cartIn30    = `{"type":"event_count","event":"cart_add","operator":"at_least","count":1,"period":"last_days","days":30}`
	cartIn7     = `{"type":"event_count","event":"cart_add","operator":"at_least","count":1,"period":"last_days","days":7}`
	noBuyIn30   = `{"type":"event_count","event":"purchase","operator":"at_most","count":0,"period":"last_days","days":30}`
	inAnkara    = `{"type":"city","operator":"in","cities":["Ankara"]}`
	boughtIn30  = `{"type":"event_count","event":"purchase","operator":"at_least","count":1,"period":"last_days","days":30}`
	leftIn30    = `{"type":"abandoned_cart","period":"last_days","days":30}`
	noBuyEver   = `{"type":"event_count","event":"purchase","operator":"at_most","count":0,"period":"all_time"}`
	fewBuysIn30 = `{"type":"event_count","event":"purchase","operator":"at_most","count":2,"period":"last_days","days":30}`
)

func ruleJSON(conditions ...string) string {
	return `{"any_of":[` + groupJSON(conditions...) + `],"unsupported":[]}`
}

func groupJSON(conditions ...string) string {
	return `{"all_of":[` + strings.Join(conditions, ",") + `]}`
}

func TestEarlierBuyers(t *testing.T) {
	tests := map[string]struct{ rule, want string }{
		"cart without purchase":   {ruleJSON(inAnkara, cartIn30, noBuyIn30), ruleJSON(inAnkara, cartIn30, boughtIn30, leftIn30)},
		"no cart condition":       {ruleJSON(inAnkara, noBuyIn30), ""},
		"no purchase condition":   {ruleJSON(cartIn30), ""},
		"different periods":       {ruleJSON(cartIn7, noBuyIn30), ""},
		"different period types":  {ruleJSON(cartIn30, noBuyEver), ""},
		"a few purchases allowed": {ruleJSON(cartIn30, fewBuysIn30), ""},
		"several groups":          {`{"any_of":[` + groupJSON(cartIn30, noBuyIn30) + `,` + groupJSON(inAnkara) + `],"unsupported":[]}`, ""},
		"too many conditions": {
			ruleJSON(inAnkara, inAnkara, inAnkara, inAnkara, inAnkara, inAnkara, inAnkara, inAnkara, cartIn30, noBuyIn30), "",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rule, err := Parse([]byte(tt.rule), cities)
			if err != nil {
				t.Fatal(err)
			}
			earlier, ok := rule.EarlierBuyers()
			if !ok {
				if tt.want != "" {
					t.Fatal("no segment, want one")
				}
				return
			}
			got, err := json.Marshal(earlier)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Fatalf("got  %s\nwant %s", got, tt.want)
			}
			if _, err := Parse(got, cities); err != nil {
				t.Errorf("the derived rule is not valid: %v", err)
			}
		})
	}
}
