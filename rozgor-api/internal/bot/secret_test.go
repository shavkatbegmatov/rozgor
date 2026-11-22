package bot

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
)

func civil(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

// A typed reveal date: three forms; "15.12" is this year's or, once past,
// next year's; days that do not exist and anything else are refused.
func TestParseSecretDate(t *testing.T) {
	today := civil("2026-11-24")
	for _, c := range []struct {
		in, want string // want "" = refused
	}{
		{"15.12.2026", "2026-12-15"},
		{" 5.1.2027 ", "2027-01-05"},
		{"2026-12-15", "2026-12-15"},
		{"2027-1-5", "2027-01-05"},
		{"15.12", "2026-12-15"},
		{"24.11", "2026-11-24"}, // today: this year (out of range, checked apart)
		{"23.11", "2027-11-23"}, // past: next year
		{"01.01", "2027-01-01"},
		{"31.02.2027", ""},
		{"31.04", ""},
		{"2026-13-01", ""},
		{"15", ""},
		{"15.12.26", ""},
		{"15/12/2026", ""},
		{"ertaga", ""},
		{"15 dekabr", ""},
		{"", ""},
	} {
		got, ok := parseSecretDate(c.in, today)
		switch {
		case c.want == "" && ok:
			t.Errorf("%q: accepted as %s", c.in, got.Format(time.DateOnly))
		case c.want != "" && (!ok || got.Format(time.DateOnly) != c.want):
			t.Errorf("%q: %s %v, want %s", c.in, got.Format(time.DateOnly), ok, c.want)
		}
		if c.want != "" && !dateLike(c.in) {
			t.Errorf("%q: not dateLike", c.in)
		}
	}
	// 29 February without a year: the next one that exists.
	if d, ok := parseSecretDate("29.02", civil("2027-03-01")); !ok || d.Format(time.DateOnly) != "2028-02-29" {
		t.Fatalf("29.02: %v %v", d, ok)
	}
	if d, ok := parseSecretDate("29.02", civil("2028-01-10")); !ok || d.Format(time.DateOnly) != "2028-02-29" {
		t.Fatalf("29.02 in a leap year: %v %v", d, ok)
	}
	// The range is the ledger's: tomorrow .. 366 days ahead.
	for _, c := range []struct {
		d  string
		ok bool
	}{{"2026-11-24", false}, {"2026-11-25", true}, {"2027-11-25", true}, {"2027-11-26", false}, {"2025-12-01", false}} {
		if got := inSecretRange(civil(c.d), today); got != c.ok {
			t.Errorf("range %s: %v", c.d, got)
		}
	}
	if !dateLike("31.02.2027") || dateLike("15") || dateLike("15 ming") {
		t.Fatal("dateLike")
	}
}

func TestSecretPresets(t *testing.T) {
	for _, c := range []struct {
		today string
		id    int64
		want  string
	}{
		{"2026-11-24", 1, "2026-12-01"},
		{"2026-11-24", 2, "2026-12-08"},
		{"2026-11-24", 3, "2026-12-24"},
		{"2026-11-24", 4, "2027-02-24"},
		{"2026-12-31", 1, "2027-01-07"},
		{"2027-01-31", 3, "2027-02-28"}, // the month's last day
		{"2028-01-31", 3, "2028-02-29"},
		{"2026-11-30", 4, "2027-02-28"},
		{"2027-05-31", 3, "2027-06-30"},
	} {
		got, ok := presetDate(civil(c.today), c.id)
		if !ok || got.Format(time.DateOnly) != c.want {
			t.Errorf("%s +%d: %s, want %s", c.today, c.id, got.Format(time.DateOnly), c.want)
		}
		if !inSecretRange(got, civil(c.today)) {
			t.Errorf("%s +%d out of the ledger's range", c.today, c.id)
		}
	}
	if _, ok := presetDate(civil("2026-11-24"), 5); ok {
		t.Fatal("unknown preset accepted")
	}
	if len(secretPresets) != 4 {
		t.Fatal("four presets")
	}
}

func TestSecretCallbackData(t *testing.T) {
	for _, c := range []struct {
		data  string
		valid bool
	}{
		{"xp:12:345:1", true},
		{"xp:12:345", false},
		{"xp:12:345:0", false},
		{"xp:12:1000000000:1", false}, // tokens have nine digits at most
		{"xd:12:345", true},
		{"xv:12:345", true},
		{"xc:12:345", true},
		{"xc:12:0", false},
		{"xd:0:345", false},
	} {
		a, known, valid := parseAction(c.data)
		if !known || valid != c.valid || (valid && !isSecretOp(a.op)) {
			t.Errorf("%q: known %v valid %v", c.data, known, valid)
		}
	}
	// The longest value fits Telegram's 64 bytes.
	if s := cbData(cbSecretPreset, 1<<62, maxDraftToken-1, 4); len(s) > maxCallbackData {
		t.Fatalf("too long: %q", s)
	}
}

// A command's arguments may start on the next line.
func TestCommandArguments(t *testing.T) {
	for _, c := range []struct{ in, cmd, arg string }{
		{"/sirli 250 ming velosiped", "sirli", "250 ming velosiped"},
		{"/sirli\n250 ming velosiped", "sirli", "250 ming velosiped"},
		{"/Sirli@rozgor_bot  250 ming ", "sirli", "250 ming"},
		{"/sirli", "sirli", ""},
	} {
		cmd, ok := parseCommand(c.in)
		if !ok || cmd != c.cmd || commandArg(c.in) != c.arg {
			t.Errorf("%q: %q %q", c.in, cmd, commandArg(c.in))
		}
	}
}

// /sirli is in the help and the command hints (not a child's), in every
// language, and the help still fits one message.
func TestSecretHelpAndHints(t *testing.T) {
	if slices.Contains(childCommands, "sirli") {
		t.Fatal("a child's hints list /sirli")
	}
	for _, locale := range i18n.Locales {
		for _, key := range []string{msgHelp, msgStartHowTo} {
			text := T(locale, key)
			if !strings.Contains(text, "/sirli") {
				t.Errorf("%s %s: no /sirli", locale, key)
			}
			if n := utf16Len(text); n > 4096 {
				t.Errorf("%s %s: %d units", locale, key, n)
			}
		}
	}
	b := &Bot{money: &Money{Drafts: NewDrafts(nil)}}
	for _, locale := range i18n.Locales {
		found := false
		for _, c := range b.commandList(locale) {
			if c.Command == "sirli" {
				found = c.Description == T(locale, msgCommandSecret)
			}
		}
		if !found {
			t.Errorf("%s: /sirli not in the command hints", locale)
		}
	}
	if !strings.Contains(T(i18n.UZCyrl, msgCommandSecret), "Сирли") {
		t.Fatalf("uz-Cyrl: %q", T(i18n.UZCyrl, msgCommandSecret))
	}
}
