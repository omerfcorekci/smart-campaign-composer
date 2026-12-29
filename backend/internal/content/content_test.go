package content

import (
	"errors"
	"strings"
	"testing"
)

var longest = Lengths{"first_name": 8, "last_name": 8, "city": 9}

func valid() Content {
	return Content{
		SMS:          "Merhaba {{first_name}}, sepetindeki ürünlerde %30 indirim seni bekliyor!",
		EmailSubject: "{{first_name}}, sepetin seni bekliyor",
		EmailBody:    "Merhaba {{first_name}},\n\nSepetindeki ürünlerde %30 indirim var.",
	}
}

func TestValidate(t *testing.T) {
	tests := map[string]struct {
		change func(*Content)
		field  string // "" means valid
		want   string
	}{
		"valid":                        {func(*Content) {}, "", ""},
		"SMS of 160 characters":        {func(c *Content) { c.SMS = strings.Repeat("ş", 160) }, "", ""},
		"SMS of 161 characters":        {func(c *Content) { c.SMS = strings.Repeat("ş", 161) }, "sms", "161 characters"},
		"SMS fits the longest name":    {func(c *Content) { c.SMS = strings.Repeat("a", 152) + "{{first_name}}" }, "", ""},
		"SMS too long for some people": {func(c *Content) { c.SMS = strings.Repeat("a", 153) + "{{first_name}}" }, "sms", "161 characters"},
		"variable used twice":          {func(c *Content) { c.SMS = strings.Repeat("a", 145) + "{{first_name}}{{first_name}}" }, "sms", "161 characters"},
		"subject of 80 characters":     {func(c *Content) { c.EmailSubject = strings.Repeat("ğ", 80) }, "", ""},
		"subject of 81 characters":     {func(c *Content) { c.EmailSubject = strings.Repeat("ğ", 81) }, "email_subject", "limit is 80"},
		"subject with a line break":    {func(c *Content) { c.EmailSubject = "Merhaba\r\nBcc: x@example.com" }, "email_subject", "single line"},
		"body too long":                {func(c *Content) { c.EmailBody = strings.Repeat("a", 5001) }, "email_body", "limit is 5000"},
		"empty SMS":                    {func(c *Content) { c.SMS = " \n" }, "sms", "empty"},
		"unknown variable":             {func(c *Content) { c.SMS = "Merhaba {{password}}" }, "sms", "{{password}}"},
		"unfinished variable":          {func(c *Content) { c.SMS = "Merhaba {{first_name}" }, "sms", "not written correctly"},
		"variable with spaces":         {func(c *Content) { c.SMS = "Merhaba {{ first_name }}" }, "sms", "not written correctly"},
		"control character":            {func(c *Content) { c.EmailBody = "a\x00b" }, "email_body", "control characters"},
		"invalid UTF-8":                {func(c *Content) { c.SMS = "a\xff" }, "sms", "control characters"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			content := valid()
			tt.change(&content)
			err := content.Validate(longest)
			if tt.field == "" {
				if err != nil {
					t.Errorf("err = %v, want none", err)
				}
				return
			}
			var invalid *InvalidError
			if !errors.As(err, &invalid) || len(invalid.Problems) != 1 {
				t.Fatalf("err = %v, want one problem", err)
			}
			if got := invalid.Problems[0]; got.Field != tt.field || !strings.Contains(got.Message, tt.want) {
				t.Errorf("problem = %+v, want %s with %q", got, tt.field, tt.want)
			}
		})
	}
}

func TestParseRejects(t *testing.T) {
	for name, raw := range map[string]string{
		"plain text":      "Merhaba!",
		"unknown field":   `{"sms":"a","email_subject":"b","email_body":"c","approved":true}`,
		"trailing text":   `{"sms":"a","email_subject":"b","email_body":"c"} ok`,
		"wrong type":      `{"sms":1}`,
		"unfinished JSON": `{"sms":"a`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(raw)); err == nil {
				t.Error("no error")
			}
		})
	}
}

func TestPartial(t *testing.T) {
	tests := []struct {
		raw  string
		want Content
	}{
		{``, Content{}},
		{`{`, Content{}},
		{`{"sm`, Content{}},
		{`{"sms"`, Content{}},
		{`{"sms": `, Content{}},
		{`{"sms": "`, Content{}},
		{`{"sms": "Mer`, Content{SMS: "Mer"}},
		{`{"sms": "a\`, Content{SMS: "a"}},
		{`{"sms": "a\n`, Content{SMS: "a\n"}},
		{`{"sms": "a\u01`, Content{SMS: "a"}},
		{`{"sms": "a\u015f`, Content{SMS: "aş"}},
		{`{"sms": "a \"b\" {c}, d`, Content{SMS: `a "b" {c}, d`}},
		{`{"sms": "a"`, Content{SMS: "a"}},
		{`{"sms": "a", "email_sub`, Content{SMS: "a"}},
		{`{"sms": "a", "email_subject": "b`, Content{SMS: "a", EmailSubject: "b"}},
		{`{"sms": "a", "email_subject": "b", "email_body": "c"}`, Content{SMS: "a", EmailSubject: "b", EmailBody: "c"}},
		{`not json`, Content{}},
	}
	for _, tt := range tests {
		if got := Partial(tt.raw); got != tt.want {
			t.Errorf("Partial(%q) = %+v, want %+v", tt.raw, got, tt.want)
		}
	}
}

func TestRender(t *testing.T) {
	text := Content{SMS: "{{first_name}} {{last_name}}, {{city}}", EmailSubject: "{{first_name}}{{first_name}}", EmailBody: "Metin"}
	got := text.Render(map[string]string{"first_name": "{{city}}", "last_name": "Ak", "city": "Ankara"})
	want := Content{SMS: "{{city}} Ak, Ankara", EmailSubject: "{{city}}{{city}}", EmailBody: "Metin"}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
