package smartentry

import (
	"strings"
	"testing"
	"time"
)

// The two links of the first cases have the shape of the examples in the
// vendor integration documentation (/check and /epi); none was checked
// against a physical receipt.

func TestParseReceipt(t *testing.T) {
	for _, c := range []struct {
		name, text, ref, url string
		at                   time.Time
	}{
		{"check link (vendor example shape)", "https://ofd.soliq.uz/check?t=UZ170703100597&r=2421&c=20230104121801&s=514343190161",
			"UZ170703100597:2421:20230104121801:514343190161", "https://ofd.soliq.uz/check?t=UZ170703100597&r=2421&c=20230104121801&s=514343190161",
			time.Date(2023, 1, 4, 7, 18, 1, 0, time.UTC)},
		{"epi link (vendor example shape)", "https://ofd.soliq.uz/epi?t=EZ000000000102&r=2121&c=20220929013159&s=420808230750",
			"EZ000000000102:2121:20220929013159:420808230750:epi", "https://ofd.soliq.uz/epi?t=EZ000000000102&r=2121&c=20220929013159&s=420808230750",
			time.Date(2022, 9, 28, 20, 31, 59, 0, time.UTC)},
		{"other order, spaces around, extra parameter ignored", "  https://ofd.soliq.uz/check?s=7&c=20260101000000&r=7&t=EZ000011&lang=uz  ",
			"EZ000011:7:20260101000000:7", "https://ofd.soliq.uz/check?t=EZ000011&r=7&c=20260101000000&s=7",
			time.Date(2025, 12, 31, 19, 0, 0, 0, time.UTC)},
		{"escaped parameter", "https://ofd.soliq.uz/check?t=AB%43&r=1&c=20261115143205&s=1",
			"ABC:1:20261115143205:1", "https://ofd.soliq.uz/check?t=ABC&r=1&c=20261115143205&s=1",
			time.Date(2026, 11, 15, 9, 32, 5, 0, time.UTC)},
	} {
		got, ok := ParseReceipt(c.text)
		if !ok {
			t.Fatalf("%s: not recognised", c.name)
		}
		if got.Ref() != c.ref || got.URL != c.url || !got.OccurredAt.Equal(c.at) || got.Currency != "UZS" {
			t.Fatalf("%s: got %+v (ref %s)", c.name, got, got.Ref())
		}
		if u, ok := ReceiptURL(got.Ref()); !ok || u != c.url {
			t.Fatalf("%s: url from ref %q %v", c.name, u, ok)
		}
	}
}

func TestReceiptRef(t *testing.T) {
	for ref, want := range map[string]bool{
		"UZ1:1:20261115143205:1": true, "UZ1:1:20261115143205:1:epi": true, "UZ1:1:20261115143205:12345678901234567890": true,
		"UZ1:1:20261115143205": false, "UZ1:1:20261115143205:1:check": false, "UZ1:1:20261115143205:123456789012345678901": false,
		"U-1:1:20261115143205:1": false, "UZ1:1:20260230143205:1": false, "UZ1:1:20261115143205:1:epi:epi": false, "": false,
	} {
		if _, ok := ParseRef(ref); ok != want {
			t.Errorf("ParseRef(%q) = %v", ref, ok)
		}
	}
}

func TestParseReceiptRejects(t *testing.T) {
	ok := "t=UZ1&r=1&c=20261115143205&s=100"
	for name, text := range map[string]string{
		"http":                "http://ofd.soliq.uz/check?" + ok,
		"look-alike host":     "https://ofd.soliq.uz.evil.example/check?" + ok,
		"subdomain":           "https://x.ofd.soliq.uz/check?" + ok,
		"other host":          "https://soliq.uz/check?" + ok,
		"punycode look-alike": "https://xn--fd-soliq-uz.example/check?" + ok,
		"trailing dot":        "https://ofd.soliq.uz./check?" + ok,
		"upper-case host":     "https://OFD.SOLIQ.UZ/check?" + ok,
		"userinfo":            "https://user@ofd.soliq.uz/check?" + ok,
		"userinfo trick":      "https://ofd.soliq.uz@evil.example/check?" + ok,
		"port":                "https://ofd.soliq.uz:8443/check?" + ok,
		"empty port":          "https://ofd.soliq.uz:/check?" + ok,
		"fragment":            "https://ofd.soliq.uz/check?" + ok + "#x",
		"no scheme":           "//ofd.soliq.uz/check?" + ok,
		"javascript":          "javascript:alert(1)//ofd.soliq.uz/check?" + ok,
		"no path":             "https://ofd.soliq.uz?" + ok,
		"other path":          "https://ofd.soliq.uz/receipt?" + ok,
		"odd path":            "https://ofd.soliq.uz/../check?" + ok,
		"escaped path":        "https://ofd.soliq.uz/ch%65ck?" + ok,
		"path below check":    "https://ofd.soliq.uz/check/x?" + ok,
		"missing t":           "https://ofd.soliq.uz/check?r=1&c=20261115143205&s=100",
		"missing s":           "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205",
		"repeated t":          "https://ofd.soliq.uz/check?t=A&" + ok,
		"bad terminal":        "https://ofd.soliq.uz/check?t=UZ-1&r=1&c=20261115143205&s=100",
		"bad number":          "https://ofd.soliq.uz/check?t=UZ1&r=1a&c=20261115143205&s=100",
		"short stamp":         "https://ofd.soliq.uz/check?t=UZ1&r=1&c=202611151432&s=100",
		"bad date":            "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20260230120000&s=100",
		"bad hour":            "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115250000&s=100",
		"sign with a dot":     "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=1.5",
		"sign too long":       "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=" + strings.Repeat("1", 21),
		"negative sign":       "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=-5",
		"space inside":        "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=1 00",
		"non-ascii":           "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=100&x=ʻ",
		"plain text":          "chek 45000",
		"empty":               "",
		"too long":            "https://ofd.soliq.uz/check?" + ok + "&x=" + strings.Repeat("a", MaxReceiptText),
	} {
		if got, ok := ParseReceipt(text); ok {
			t.Errorf("%s: accepted %+v", name, got)
		}
	}
}
