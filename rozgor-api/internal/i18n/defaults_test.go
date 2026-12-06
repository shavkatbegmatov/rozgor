package i18n

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

var latinLetter = regexp.MustCompile(`[A-Za-z]`)

func TestDefaultNames(t *testing.T) {
	keys := DefaultKeys()
	sort.Strings(keys)
	for _, k := range keys {
		uz, _ := DefaultName(UZ, k)
		ru, _ := DefaultName(RU, k)
		cyrl, _ := DefaultName(UZCyrl, k)
		t.Logf("%-14s %-26s %-26s %s", k, uz, cyrl, ru)
		if src, _ := DefaultUZ(k); uz != src || uz == "" || ru == "" || cyrl == "" {
			t.Errorf("%s: empty or inconsistent names", k)
		}
		// Generated Cyrillic and the Russian text keep no Latin letter.
		if latinLetter.MatchString(cyrl) || latinLetter.MatchString(ru) {
			t.Errorf("%s: Latin letters left: %q / %q", k, cyrl, ru)
		}
		if strings.TrimSpace(ru) != ru || len([]rune(ru)) > 80 || len([]rune(cyrl)) > 80 {
			t.Errorf("%s: name shape", k)
		}
	}
	// Unknown locales fall back to Uzbek; unknown keys are reported.
	if n, ok := DefaultName("en", "food"); !ok || n != "Oziq-ovqat" {
		t.Errorf("fallback: %q %v", n, ok)
	}
	if _, ok := DefaultName(RU, "nope"); ok {
		t.Error("unknown key accepted")
	}
}

func TestGapAccountPrefix(t *testing.T) {
	for locale, want := range map[string]string{UZ: "Gap: ", RU: "Гап: ", UZCyrl: "Гап: ", "en": "Gap: "} {
		if got := GapAccountPrefix(locale); got != want {
			t.Errorf("%s: %q, want %q", locale, got, want)
		}
	}
}
