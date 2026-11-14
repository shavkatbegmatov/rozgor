package bot

import (
	"strings"
	"testing"
)

func TestParseStart(t *testing.T) {
	cases := map[string]struct {
		payload string
		ok      bool
	}{
		"/start":                    {"", true},
		"/start login_abc":          {"login_abc", true},
		"/start@rozgor_bot login_x": {"login_x", true},
		"  /start   foo ":           {"foo", true},
		"/starter":                  {"", false},
		"hello":                     {"", false},
	}
	for in, want := range cases {
		p, ok := parseStart(in)
		if p != want.payload || ok != want.ok {
			t.Errorf("parseStart(%q) = %q,%v want %q,%v", in, p, ok, want.payload, want.ok)
		}
	}
}

func TestStartReply(t *testing.T) {
	r := startReply("uz", "Aziza", "https://rozgor.example")
	if r.Markup == nil || r.Markup.InlineKeyboard[0][0].WebApp == nil || r.Markup.InlineKeyboard[0][0].WebApp.URL != "https://rozgor.example" {
		t.Fatalf("https must offer a web_app button: %+v", r)
	}
	if !strings.Contains(r.Text, "Aziza") {
		t.Fatalf("greeting: %q", r.Text)
	}
	r = startReply("uz", "Aziza", "http://localhost:5173")
	if r.Markup != nil || !strings.Contains(r.Text, "http://localhost:5173") {
		t.Fatalf("http must fall back to a text hint: %+v", r)
	}
}

func TestSummarizeUserAgent(t *testing.T) {
	cases := map[string]string{
		"": "",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Version/17.0 Mobile/15E148 Safari/604.1": "Safari · iPhone",
		"Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0":                                              "Firefox · Linux",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0 Safari/537.36 Edg/130.0":                   "Edge · Windows",
		"curl/8.4.0": "curl/8.4.0",
	}
	for ua, want := range cases {
		if got := summarizeUserAgent(ua); got != want {
			t.Errorf("summarizeUserAgent(%q) = %q, want %q", ua, got, want)
		}
	}
}

// TestOrthography guards rule 8: no ASCII or typographic quotes standing in
// for oʻ/gʻ (U+02BB) or the tutuq belgisi (U+02BC).
func TestOrthography(t *testing.T) {
	for locale, msgs := range catalog {
		for key, s := range msgs {
			for _, bad := range []string{"'", "`", "‘", "’"} {
				if strings.Contains(s, bad) {
					t.Errorf("%s/%s contains %q: %q", locale, key, bad, s)
				}
			}
		}
	}
	if !strings.Contains(T("uz", msgOpenAppButton), "Roʻzgʻor") {
		t.Error("brand name must use U+02BB")
	}
}
