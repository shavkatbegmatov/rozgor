package bot

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func fullBankDraft() smartDraft {
	at := time.Date(2026, 11, 15, 9, 32, 0, 0, time.UTC)
	came := at.Add(time.Minute)
	bal := int64(-9_007_199_254_740_993) // beyond a float's exact integers
	return smartDraft{
		token: storedTokenMin + 7, kind: draftBank, hh: 5, typ: "expense", amount: 9_007_199_254_740_995, currency: "UZS",
		occurredAt: &at, arrived: &came, card: "1234", merchant: "«Doʻkon» <A&B>", accountID: 11, categoryID: 12,
		learned: true, catFrom: "rule", ruleTransfer: 16, picked: true, balanceAfter: &bal, suggestedTransfer: true, assumed: true, cashback: 13, cashbackAccountID: 14,
		possibleDupID: 15, clientID: "0b6f7c1e-2d3a-4b5c-8d9e-1f2a3b4c5d6e", other: 17, otherBalance: &bal, moveBy: moveHalf,
	}
}

// Everything a stored draft holds comes back as it was.
func TestStoredDraftRoundTrip(t *testing.T) {
	bank := fullBankDraft()
	item := fullBankDraft()
	item.token = 0 // a list's items have none
	list := smartDraft{kind: draftBatch, token: storedTokenMin, hh: 5, dropped: 3, batch: []batchItem{
		{draft: item, msgID: 70}, {draft: item, tx: 71, done: true}, {draft: smartDraft{kind: draftBank, hh: 5}, tx: 72},
	}}
	for _, d := range []smartDraft{bank, list, {kind: draftBank, hh: 1, token: maxDraftToken - 1}} {
		r, err := encodeDraft(d)
		if err != nil {
			t.Fatal(err)
		}
		if r.HouseholdID != d.hh || r.Token != d.token {
			t.Fatalf("row: %+v", r)
		}
		got, ok, err := decodeDraft(r)
		if err != nil || !ok || !reflect.DeepEqual(got, d) {
			t.Errorf("came back as\n%+v\nwant\n%+v (ok=%v err=%v)", got, d, ok, err)
		}
	}
}

// Every field of a draft is either stored or known not to belong to a stored
// kind: a new one must be put on one of the two sides (draft_store.go).
func TestStoredDraftFields(t *testing.T) {
	notStored := []string{
		"receiptRef", "url", "fetched", "shop", "items", // a receipt
		"note", "catName", "accName", "fallback", "small", "savedTx", "until", "link", // a secret or a typed line
		"unread", "balances", "listItems", "listTitles", // the lists in memory
		"asks", // looked up for each view
	}
	inRow := []string{"token", "kind", "hh"}
	inList := []string{"batch", "dropped"}
	full := reflect.ValueOf(fullBankDraft())
	for i := range full.NumField() {
		name := full.Type().Field(i).Name
		known := slices.Contains(notStored, name) || slices.Contains(inRow, name) || slices.Contains(inList, name)
		// What fullBankDraft fills is what the round trip above proves.
		if set := !full.Field(i).IsZero(); set == (known && !slices.Contains(inRow, name)) {
			t.Errorf("smartDraft.%s: store it (storedBank and fullBankDraft) or name it here", name)
		}
	}
	item := reflect.TypeFor[batchItem]()
	if item.NumField() != 4 {
		t.Errorf("batchItem has %d fields: storedItem must keep up", item.NumField())
	}
}

// Only bank messages are stored: the other kinds never reach the database.
func TestStoredKinds(t *testing.T) {
	if got := slices.Sorted(maps.Keys(storedKinds)); !slices.Equal(got, []draftKind{draftBank, draftBatch}) {
		t.Fatalf("stored kinds: %v", got)
	}
	for _, k := range []draftKind{draftReceipt, draftSecret, draftBalances, draftLines, draftTyped, draftShopping, 0} {
		if (&Money{Stored: &DBData{}}).stores(k) {
			t.Errorf("kind %d is stored", k)
		}
		if _, err := encodeDraft(smartDraft{kind: k, note: "sir"}); err == nil || strings.Contains(err.Error(), "sir") {
			t.Errorf("kind %d: %v", k, err)
		}
	}
	if (&Money{}).stores(draftBank) {
		t.Error("stored without a store")
	}
}

// A row another version wrote is "gone"; an unreadable one is an error that
// does not quote it.
func TestStoredDraftVersions(t *testing.T) {
	for body, want := range map[string]bool{
		`{"v":1,"type":"expense","amount":5,"added":"later"}`: true,
		`{"v":2,"type":"expense","amount":5}`:                 false,
		`{"amount":5}`:                                        false,
	} {
		d, ok, err := decodeDraft(DraftRow{HouseholdID: 1, Token: storedTokenMin, Kind: "bank", Body: []byte(body)})
		if err != nil || ok != want || (ok && d.amount != 5) {
			t.Errorf("%s: %+v ok=%v err=%v", body, d, ok, err)
		}
	}
	if _, ok, err := decodeDraft(DraftRow{Kind: "other", Body: []byte(`{"v":1}`)}); ok || err != nil {
		t.Errorf("another kind: ok=%v err=%v", ok, err)
	}
	_, ok, err := decodeDraft(DraftRow{Kind: "bank", Body: []byte(`{"v":1,"merchant":"MAXFIY","amount":"x"}`)})
	if ok || err == nil || strings.Contains(err.Error(), "MAXFIY") {
		t.Errorf("unreadable: ok=%v err=%v", ok, err)
	}
}

// A draft in memory never has a stored draft's token.
func TestMemoryTokens(t *testing.T) {
	s := NewDrafts(nil)
	for range 2000 {
		if tok := s.token(); tok < 1 || tok >= storedTokenMin {
			t.Fatalf("token %d", tok)
		}
	}
}

// The time a draft is written with and the one it shows.
func TestDraftTimes(t *testing.T) {
	loc := time.FixedZone("", 5*3600)
	now := time.Date(2026, 11, 15, 0, 30, 0, 0, loc)
	ptr := func(d time.Duration) *time.Time { at := now.Add(d); return &at }
	for _, c := range []struct {
		name           string
		d              smartDraft
		written, shown *time.Time
	}{
		{name: "none", d: smartDraft{}},
		{name: "its own", d: smartDraft{occurredAt: ptr(-time.Hour), arrived: ptr(0)}, written: ptr(-time.Hour), shown: ptr(-time.Hour)},
		{name: "ahead", d: smartDraft{occurredAt: ptr(2 * time.Hour)}, shown: ptr(2 * time.Hour)},
		{name: "came today", d: smartDraft{arrived: ptr(-time.Minute)}, written: ptr(-time.Minute)},
		{name: "came yesterday", d: smartDraft{arrived: ptr(-time.Hour)}, written: ptr(-time.Hour), shown: ptr(-time.Hour)},
	} {
		if got := c.d.writtenAt(now); !reflect.DeepEqual(got, c.written) {
			t.Errorf("%s: written %v, want %v", c.name, got, c.written)
		}
		if got := c.d.shownAt(now); !reflect.DeepEqual(got, c.shown) {
			t.Errorf("%s: shown %v, want %v", c.name, got, c.shown)
		}
	}
}
