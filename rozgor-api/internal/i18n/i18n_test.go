package i18n

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// translit.json is shared with the web app's tests (rozgor-web/src/i18n):
// the same vectors must pass in both implementations.
type sharedVectors struct {
	Exceptions map[string]string `json:"exceptions"`
	Vectors    [][2]string       `json:"vectors"`
	PluralRu   [][2]int64        `json:"pluralRu"`
	GenitiveRu [][2]string       `json:"genitiveRu"`
}

func readVectors(t *testing.T) sharedVectors {
	t.Helper()
	var v sharedVectors
	if err := json.Unmarshal(translitJSON, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Vectors) < 20 || len(v.PluralRu) == 0 || len(v.GenitiveRu) != 12 {
		t.Fatalf("translit.json looks truncated: %d vectors", len(v.Vectors))
	}
	return v
}

func TestTranslitVectors(t *testing.T) {
	for _, c := range readVectors(t).Vectors {
		if got := Translit(c[0]); got != c[1] {
			t.Errorf("Translit(%q)\n got %q\nwant %q", c[0], got, c[1])
		}
	}
}

// The file the web app reads is this package's file (go:embed reads the same
// bytes): a copy elsewhere would drift.
func TestSharedFileIsTheEmbeddedOne(t *testing.T) {
	disk, err := os.ReadFile(filepath.Join(".", "translit.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(disk) != string(translitJSON) {
		t.Fatal("translit.json differs from the embedded copy")
	}
	v := readVectors(t)
	n := len(exceptions.words) + len(exceptions.exact) + len(exceptions.stems)
	if n != len(v.Exceptions) {
		t.Fatalf("loaded %d exceptions, file has %d", n, len(v.Exceptions))
	}
	got := maps.Clone(exceptions.words)
	maps.Copy(got, exceptions.exact)
	for _, s := range exceptions.stems {
		got[s.from+"*"] = s.to
	}
	if !maps.Equal(got, v.Exceptions) {
		t.Fatal("exception table differs from translit.json")
	}
}

func TestPluralRu(t *testing.T) {
	for _, c := range readVectors(t).PluralRu {
		if got := PluralRu(c[0]); got != int(c[1]) {
			t.Errorf("PluralRu(%d) = %d, want %d", c[0], got, c[1])
		}
	}
}

func TestGenitiveRu(t *testing.T) {
	for _, c := range readVectors(t).GenitiveRu {
		if got := GenitiveRu(c[0]); got != c[1] {
			t.Errorf("GenitiveRu(%q) = %q, want %q", c[0], got, c[1])
		}
	}
	if got := DayMonth(RU, 15, "ноябрь"); got != "15 ноября" {
		t.Errorf("DayMonth ru: %q", got)
	}
	if got := DayMonth(UZ, 15, "noyabr"); got != "15-noyabr" {
		t.Errorf("DayMonth uz: %q", got)
	}
	if got := DayMonth(UZCyrl, 15, "ноябрь"); got != "15-ноябрь" {
		t.Errorf("DayMonth uz-Cyrl: %q", got)
	}
}

func TestPlurals(t *testing.T) {
	for _, c := range []struct {
		in   string
		args []any
		want string
	}{
		{"%d {{1:день|дня|дней}}", []any{1}, "%d день"},
		{"%d {{1:день|дня|дней}}", []any{int64(3)}, "%d дня"},
		{"%[2]s (%[1]d {{1:день|дня|дней}})", []any{int32(11), "x"}, "%[2]s (%[1]d дней)"},
		{"ещё %s {{1:запись|записи|записей}}", []any{"1 021"}, "ещё %s запись"},
		{"%s {{1:запись|записи|записей}}", []any{"1,5"}, "%s записи"},
		{"%s {{2:a|b|c}}", []any{"x"}, "%s c"},
		{"{{x:a|b|c}} {{1:one|few|many}}", []any{2}, "{{x:a|b|c}} few"},
		{"no markers {{", nil, "no markers {{"},
	} {
		if got := Plurals(c.in, c.args); got != c.want {
			t.Errorf("Plurals(%q, %v) = %q, want %q", c.in, c.args, got, c.want)
		}
	}
}

func TestLookup(t *testing.T) {
	cat := map[string]map[string]string{
		UZ: {"a": "Hisob", "b": "Toifa"},
		RU: {"a": "Счёт"},
	}
	for _, c := range []struct{ locale, key, want string }{
		{UZ, "a", "Hisob"}, {RU, "a", "Счёт"}, {RU, "b", "Toifa"}, {UZCyrl, "a", "Ҳисоб"}, {"xx", "b", "Toifa"},
	} {
		if got, ok := Lookup(cat, c.locale, c.key); !ok || got != c.want {
			t.Errorf("Lookup(%s, %s) = %q", c.locale, c.key, got)
		}
	}
	if _, ok := Lookup(cat, RU, "missing"); ok {
		t.Error("missing key found")
	}
}

func TestLocales(t *testing.T) {
	for in, want := range map[string]string{"ru": RU, "ru-RU": RU, "uz": UZ, "en": UZ, "": UZ, "rus": UZ} {
		if got := FromTelegram(in); got != want {
			t.Errorf("FromTelegram(%q) = %q", in, got)
		}
	}
	if Normalize("uz-Cyrl") != UZCyrl || Normalize("de") != UZ || !Valid(RU) || Valid("") {
		t.Error("Normalize/Valid")
	}
}
