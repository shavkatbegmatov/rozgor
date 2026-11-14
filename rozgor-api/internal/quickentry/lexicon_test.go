package quickentry

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

func TestLexiconHasNoConflicts(t *testing.T) {
	for _, c := range lexiconConflicts {
		t.Error(c)
	}
}

func TestCategoryTablesCoverExactlyTheSystemKeys(t *testing.T) {
	if len(systemKeys) != 24 {
		t.Fatalf("want 24 system keys, have %d", len(systemKeys))
	}
	var tableKeys []string
	for _, g := range categoryWords {
		if !slices.Contains(systemKeys, g.key) {
			t.Errorf("table key %q is not a system key", g.key)
		}
		if slices.Contains(tableKeys, g.key) {
			t.Errorf("table key %q appears twice", g.key)
		}
		tableKeys = append(tableKeys, g.key)
		latin, cyrillic := false, false
		for _, w := range g.words {
			for _, r := range w {
				if unicode.Is(unicode.Cyrillic, r) {
					cyrillic = true
				} else if unicode.Is(unicode.Latin, r) {
					latin = true
				}
			}
		}
		if !latin || !cyrillic {
			t.Errorf("%s: needs words in Latin and Cyrillic (latin=%v cyrillic=%v)", g.key, latin, cyrillic)
		}
	}
	for _, k := range systemKeys {
		if !slices.Contains(tableKeys, k) {
			t.Errorf("system key %q has no keywords", k)
		}
	}
	for k := range incomeKeys {
		if !slices.Contains(systemKeys, k) || !IsIncomeCategory(k) {
			t.Errorf("income key %q", k)
		}
	}
	if IsIncomeCategory("food") {
		t.Error("food is not income")
	}
}

func TestEveryKeywordMapsBackToItsKey(t *testing.T) {
	kw := Keywords()
	for _, g := range categoryWords {
		for _, w := range g.words {
			n := Normalize(w)
			if got := kw[n]; got != g.key {
				t.Errorf("keyword %q (%q) maps to %q, want %q", w, n, got, g.key)
			}
			if got, ok := CategoryFor(w); !ok || got != g.key {
				t.Errorf("CategoryFor(%q) = %q, %v; want %q", w, got, ok, g.key)
			}
			if strings.Count(n, " ") > 1 {
				t.Errorf("keyword %q has more than two words", w)
			}
		}
	}
	for k, v := range kw {
		if !slices.Contains(systemKeys, v) {
			t.Errorf("keyword %q maps to unknown key %q", k, v)
		}
	}
}

func TestSpecialWordsAreNotCategories(t *testing.T) {
	for _, w := range []string{"ming", "mln", "so'm", "kg", "ta", "karta", "naqd", "kecha", "bugun", "keldi", "$"} {
		if k, ok := CategoryFor(w); ok {
			t.Errorf("CategoryFor(%q) = %q, want none", w, k)
		}
	}
}

func TestCategoryForInflections(t *testing.T) {
	cases := map[string]string{
		"bozorga":      "food",
		"bozordan":     "food",
		"Bozorda":      "food",
		"dorilarga":    "health",
		"dorixonadan":  "health",
		"аптеку":       "health",
		"аптеке":       "health",
		"продуктов":    "food",
		"молока":       "food",
		"бензина":      "car",
		"taksiga":      "transport",
		"telefonimga":  "telecom",
		"ish haqini":   "salary",
		"Ish  haqi!":   "salary",
		"to'yga":       "celebration",
		"тўйга":        "celebration",
		"sovg'aga":     "gifts",
		"kiyim-kechak": "clothes",
		"sumka":        "clothes",
		"sumkaga":      "clothes",
		"somsa":        "cafe",
		"kartoshka":    "food",
	}
	for in, want := range cases {
		if got, ok := CategoryFor(in); !ok || got != want {
			t.Errorf("CategoryFor(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "xyz", "kecha", "salom dunyo qalay"} {
		if got, ok := CategoryFor(in); ok {
			t.Errorf("CategoryFor(%q) = %q, want none", in, got)
		}
	}
}

func TestSystemKeysIsACopy(t *testing.T) {
	k := SystemKeys()
	k[0] = "x"
	if SystemKeys()[0] != "food" {
		t.Fatal("SystemKeys exposes internal slice")
	}
	kw := Keywords()
	kw["bozor"] = "x"
	if Keywords()["bozor"] != "food" {
		t.Fatal("Keywords exposes internal map")
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"Goʻsht":            "gosht",
		"go'sht":            "gosht",
		"go`sht":            "gosht",
		"go’sht":            "gosht",
		"go‘sht":            "gosht",
		"gosht":             "gosht",
		"гўшт":              "gosht",
		"ГЎШТ":              "gosht",
		"gŏsht":             "gosht",
		"Oʻzbekiston":       "ozbekiston",
		"Ўзбекистон":        "ozbekiston",
		"  Kiyim-kechak!! ": "kiyim kechak",
		"Такси":             "taksi",
		"евро":              "yevro",
		"поезд":             "poyezd",
		"объект":            "obyekt",
		"сегодня":           "segodnya",
		"щётка":             "shyotka",
		"цена":              "tsena",
		"ҳисоб-китоб":       "hisob kitob",
		"маърака":           "maraka",
		"ma'raka":           "maraka",
		"Sogʻliq va dori":   "sogliq va dori",
		"Doğum":             "dogum",
		"150 ming, bozor.":  "150 ming bozor",
		"":                  "",
		"!!!":               "",
		" bozor non\t":      "bozor non",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
		if got := Normalize(want); got != want {
			t.Errorf("Normalize not idempotent on %q: %q", want, got)
		}
	}
}
