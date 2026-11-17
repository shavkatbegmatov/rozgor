package planning

import (
	"maps"
	"slices"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
)

// Russian has every export text (CLAUDE.md, "Tillar"); uz-Cyrl is generated.
func TestRuTexts(t *testing.T) {
	uz, ru := slices.Sorted(maps.Keys(texts[i18n.UZ])), slices.Sorted(maps.Keys(ruTexts))
	if !slices.Equal(uz, ru) {
		t.Fatalf("ru keys differ:\nuz %v\nru %v", uz, ru)
	}
	for _, k := range uz {
		if ruTexts[k] == "" {
			t.Errorf("%s: empty", k)
		}
	}
	if text(i18n.UZCyrl, "type.transfer") != "Ўтказма" || text(i18n.RU, "csv.date") != "Дата" || text("xx", "csv.date") != "Sana" {
		t.Fatal("lookup")
	}
	if text(i18n.RU, "missing") != "missing" {
		t.Fatal("missing key")
	}
}
