package bot

import (
	"context"
	"strings"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// utilityWords maps the words (and two-word phrases) that unambiguously name
// a utility bill, in their quickentry.Normalize form (Cyrillic is
// transliterated, so «газ пули» is «gaz puli»), to the contract's
// UtilityKind. It sits beside the quick-entry parser, not inside it: the
// parser and Normalize stay as they are.
//
// A link marks the bill paid and silences its reminders, so only wording
// that means the bill links. «gaz» alone is also car fuel (metan, propan),
// «suv» / «вода» / «ichimlik suvi» usually bottled water, «musor» bin bags,
// «tok» or «тепло» something else again: those need «puli» / «toʻlovi» or
// the full name (sovuq suv, issiq suv, tabiiy gaz, oplata gaza).
var utilityWords = func() map[string]string {
	out := map[string]string{}
	for kind, words := range map[string][]string{
		"electricity": {"svet", "свет", "elektr", "электр", "elektrenergiya", "elektroenergiya", "электроэнергия",
			"электроэнергияси", "электричество", "elektr energiya", "elektr energiyasi", "электр энергия",
			"svet puli", "свет пули", "tok puli", "ток пули", "elektr toʻlovi", "электр тўлови", "svet toʻlovi",
			"оплата света", "за электричество"},
		"gas": {"gaz puli", "газ пули", "gaz toʻlovi", "газ тўлови", "tabiiy gaz", "табиий газ", "hududgaz", "худудгаз",
			"оплата газа"},
		"cold_water": {"suv puli", "сув пули", "suv toʻlovi", "сув тўлови", "sovuq suv", "совуқ сув", "холодная вода",
			"оплата воды", "vodokanal", "водоканал", "suvoqova", "сувоқова"},
		"hot_water":   {"issiq suv", "иссиқ сув", "горячая вода"},
		"heating":     {"isitish", "иситиш", "isitish puli", "отопление", "otoplenie", "otopleniye"},
		"internet":    {"internet", "интернет", "wifi", "вайфай", "wi fi"},
		"waste":       {"chiqindi puli", "чиқинди пули", "chiqindi toʻlovi", "musor puli", "мусор пули", "вывоз мусора"},
		"maintenance": {"kvartplata", "квартплата", "ekspluatatsiya", "эксплуатация"},
	} {
		for _, w := range words {
			out[quickentry.Normalize(w)] = kind
		}
	}
	return out
}()

// utilityHints are words that may mean a utility but usually mean something
// else (car fuel, bottled water, bin bags). They never link on their own, but
// they still count as naming that kind: "svet va gaz" names two bills, so it
// links to neither.
var utilityHints = func() map[string]string {
	out := map[string]string{}
	for kind, words := range map[string][]string{
		"electricity": {"tok", "ток"},
		"gas":         {"gaz", "газ"},
		"cold_water":  {"suv", "сув", "вода", "voda", "ichimlik suvi"},
		"heating":     {"teplo", "тепло", "issiqlik"},
		"waste":       {"chiqindi", "чиқинди", "musor", "мусор"},
	} {
		for _, w := range words {
			out[quickentry.Normalize(w)] = kind
		}
	}
	return out
}()

// utilitySuffixes are the case endings stripped from a single word before
// lookup ("svetga", "gazni", "internetdan").
var utilitySuffixes = []string{"ning", "dan", "ga", "ni", "ka"}

func lookupSuffixed(table map[string]string, w string) (string, bool) {
	if k, ok := table[w]; ok {
		return k, true
	}
	for _, s := range utilitySuffixes {
		if stem, cut := strings.CutSuffix(w, s); cut && len(stem) >= 3 {
			if k, ok := table[stem]; ok {
				return k, true
			}
		}
	}
	return "", false
}

func utilityWord(w string) (string, bool) { return lookupSuffixed(utilityWords, w) }

// utilityKindOf returns the single utility kind the note unambiguously
// names; false when it names none, only hints at one ("gaz 40 ming") or
// names more than one ("svet va gaz").
func utilityKindOf(note string) (string, bool) {
	words := strings.Fields(quickentry.Normalize(note))
	kinds := map[string]bool{}
	strong := false
	used := make([]bool, len(words))
	for i := 0; i+1 < len(words); i++ {
		if used[i] {
			continue
		}
		if k, ok := utilityWord(words[i] + " " + words[i+1]); ok { // "gaz puliga"
			kinds[k], used[i], used[i+1], strong = true, true, true, true
		}
	}
	for i, w := range words {
		if used[i] {
			continue
		}
		if k, ok := utilityWord(w); ok {
			kinds[k], strong = true, true
		} else if k, ok := lookupSuffixed(utilityHints, w); ok {
			kinds[k] = true
		}
	}
	if len(kinds) != 1 || !strong {
		return "", false
	}
	for k := range kinds {
		return k, true
	}
	return "", false
}

// linkAllowed reports whether an expense recorded in cat may be linked to
// svc: cat must be the service's own category or the general «Kommunal
// toʻlovlar» / «Aloqa va internet». A category the household or the parser
// chose for something else (the car, groceries) means the words were not
// about the bill.
func linkAllowed(cat ledger.Category, svc utility.UtilityService) bool {
	if svc.CategoryID != nil && cat.ID == *svc.CategoryID {
		return true
	}
	return cat.SystemKey != nil && (*cat.SystemKey == "utilities" || *cat.SystemKey == "telecom")
}

// serviceLinker finds the service a note links to, listing the household's
// services at most once however many entries ask (a message of several
// entries may name several bills).
type serviceLinker struct {
	list func() ([]utility.UtilityService, error)
	done bool
	svcs []utility.UtilityService
	err  error
}

func (c *Money) serviceLinker(ctx context.Context, userID, hh int64) *serviceLinker {
	return &serviceLinker{list: func() ([]utility.UtilityService, error) {
		if c.Utilities == nil {
			return nil, nil
		}
		return c.Utilities.ListServices(ctx, userID, hh, false)
	}}
}

// service is the household's only active service of the kind the note
// names, in currency; nil when there is none or more than one.
func (s *serviceLinker) service(note, currency string) (*utility.UtilityService, error) {
	kind, ok := utilityKindOf(note)
	if !ok {
		return nil, nil
	}
	if !s.done {
		s.done = true
		s.svcs, s.err = s.list()
	}
	if s.err != nil {
		return nil, s.err
	}
	var found *utility.UtilityService
	for i := range s.svcs {
		if s.svcs[i].Kind != kind || s.svcs[i].Archived {
			continue
		}
		if found != nil {
			return nil, nil // several: not clear which one
		}
		found = &s.svcs[i]
	}
	if found == nil || found.Currency != currency {
		return nil, nil
	}
	svc := *found
	return &svc, nil
}

// entryLink is a typed entry's utility rule (3-bosqich): an expense whose
// words unambiguously name a utility bill is linked to the household's only
// active service of that kind (none or several: no link, no question) — but
// only when it is recorded in the service's own category or the general
// utilities/telecom one. With no category found (the catch-all) it moves to
// the service's category (ch changes); a category chosen for something else
// (the car) means no link. Income and a child's entry are never linked. A
// failed lookup is returned for logging and never blocks the entry.
func entryLink(svcs *serviceLinker, kind quickentry.Kind, child bool, ch *entryChoice) (*utility.UtilityService, error) {
	if kind != quickentry.Expense || child {
		return nil, nil
	}
	link, err := svcs.service(ch.note, ch.acc.Currency)
	if link == nil {
		return nil, err
	}
	if ch.fallback {
		if cc := serviceCategory(ch.cats, *link); cc != nil && !isCatchAll(*cc) {
			ch.cat, ch.fallback = *cc, false
		}
	}
	if !linkAllowed(ch.cat, *link) {
		return nil, nil
	}
	return link, nil
}

// linkLine names the service a payment is linked to ("" when none or unknown).
func (c *Money) linkLine(ctx context.Context, userID, hh int64, serviceID *int64, locale string) string {
	if serviceID == nil || c.Utilities == nil {
		return ""
	}
	svc, err := c.Utilities.GetService(ctx, userID, hh, *serviceID)
	if err != nil {
		return ""
	}
	return T(locale, msgLinkedTo, esc(svc.Name))
}
