package planning

import (
	"testing"
	"time"
)

func TestExcelDay(t *testing.T) {
	for _, c := range []struct {
		y    int
		m    time.Month
		d    int
		want int64
	}{
		{1900, 1, 1, 1}, {1900, 2, 28, 59}, {1900, 3, 1, 61}, // Excel's 1900-02-29 is 60
		{1970, 1, 1, 25569}, {2000, 1, 1, 36526}, {2026, 11, 17, 46343}, {2100, 1, 1, 73051}, {2200, 12, 31, 109939},
	} {
		// The time of day and the zone do not matter, only the calendar date.
		at := time.Date(c.y, c.m, c.d, 23, 59, 0, 0, time.FixedZone("UTC+5", 5*3600))
		if got := excelDay(at); got != c.want {
			t.Fatalf("%v: %d, want %d", at, got, c.want)
		}
	}
}

func TestAppendXMLText(t *testing.T) {
	const (
		nonChars    = "\xef\xbf\xbe\xef\xbf\xbf" // U+FFFE, U+FFFF: not XML characters
		emoji       = "\xf0\x9f\x98\x80"         // U+1F600
		replacement = "\xef\xbf\xbd"             // U+FFFD
	)
	for in, want := range map[string]string{
		"Oʻtkazma — Aʼzo":                        "Oʻtkazma — Aʼzo",
		`<a href="x">&</a>`:                      "&lt;a href=&quot;x&quot;&gt;&amp;&lt;/a&gt;",
		"a\r\nb\rc\nd\te":                        "a\nb\nc\nd\te",
		"\x00\x01\x08\x0b\x0c\x1f\x7fok":         "\x7fok", // DEL is allowed in XML 1.0
		nonChars + emoji:                         emoji,
		"bad \xff byte":                          "bad " + replacement + " byte",
		"_x0041_ _X00aF_ _x12_ _xZZZZ_ __x0041_": "_x005F_x0041_ _x005F_X00aF_ _x12_ _xZZZZ_ __x005F_x0041_",
	} {
		if got := string(appendXMLText(nil, in)); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestAppendMajorDot(t *testing.T) {
	for in, want := range map[int64]string{0: "0.00", 5: "0.05", -5: "-0.05", 15000000: "150000.00", -123456: "-1234.56", 1e13: "100000000000.00"} {
		if got := string(appendMajor(nil, in, '.')); got != want {
			t.Fatalf("%d: %s, want %s", in, got, want)
		}
	}
	if len(xlsxWidths) != len(exportColumns) {
		t.Fatalf("%d widths for %d columns", len(xlsxWidths), len(exportColumns))
	}
}
