package ledger

import (
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func sums(ps []Posting) map[string]int64 {
	out := map[string]int64{}
	for _, p := range ps {
		out[p.Currency] += p.AmountMinor
	}
	return out
}

func TestPostingsForSignTable(t *testing.T) {
	cases := []struct {
		name string
		h    header
		want []Posting
	}{
		{"expense", header{Type: TypeExpense, AmountMinor: 500, Currency: "UZS", AccountID: 1, CategoryID: ptr[int64](9)},
			[]Posting{{LegAccount, ptr[int64](1), nil, -500, "UZS"}, {LegCategory, nil, ptr[int64](9), 500, "UZS"}}},
		{"income", header{Type: TypeIncome, AmountMinor: 500, Currency: "UZS", AccountID: 1, CategoryID: ptr[int64](9)},
			[]Posting{{LegAccount, ptr[int64](1), nil, 500, "UZS"}, {LegCategory, nil, ptr[int64](9), -500, "UZS"}}},
		{"transfer", header{Type: TypeTransfer, AmountMinor: 500, Currency: "UZS", AccountID: 1, ToAccountID: ptr[int64](2), ToAmountMinor: ptr[int64](500), ToCurrency: ptr("UZS")},
			[]Posting{{LegAccount, ptr[int64](1), nil, -500, "UZS"}, {LegAccount, ptr[int64](2), nil, 500, "UZS"}}},
		{"fx transfer", header{Type: TypeTransfer, AmountMinor: 1270000, Currency: "UZS", AccountID: 1, ToAccountID: ptr[int64](2), ToAmountMinor: ptr[int64](100), ToCurrency: ptr("USD")},
			[]Posting{{LegAccount, ptr[int64](1), nil, -1270000, "UZS"}, {LegAccount, ptr[int64](2), nil, 100, "USD"},
				{LegTrading, nil, nil, 1270000, "UZS"}, {LegTrading, nil, nil, -100, "USD"}}},
		{"opening negative", header{Type: TypeOpening, AmountMinor: -300, Currency: "USD", AccountID: 3},
			[]Posting{{LegAccount, ptr[int64](3), nil, -300, "USD"}, {LegEquity, nil, nil, 300, "USD"}}},
		{"adjustment", header{Type: TypeAdjustment, AmountMinor: 42, Currency: "USD", AccountID: 3},
			[]Posting{{LegAccount, ptr[int64](3), nil, 42, "USD"}, {LegEquity, nil, nil, -42, "USD"}}},
	}
	eq := func(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	for _, c := range cases {
		got, err := postingsFor(c.h)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(got) != len(c.want) {
			t.Fatalf("%s: %+v", c.name, got)
		}
		for i := range got {
			g, w := got[i], c.want[i]
			if g.Leg != w.Leg || g.AmountMinor != w.AmountMinor || g.Currency != w.Currency || !eq(g.AccountID, w.AccountID) || !eq(g.CategoryID, w.CategoryID) {
				t.Fatalf("%s posting %d: got %+v want %+v", c.name, i, g, w)
			}
		}
		for cur, s := range sums(got) {
			if s != 0 {
				t.Fatalf("%s: %s sums to %d", c.name, cur, s)
			}
		}
	}
}

func TestPostingsForRejectsMalformed(t *testing.T) {
	for name, h := range map[string]header{
		"expense without category": {Type: TypeExpense, AmountMinor: 1, Currency: "UZS", AccountID: 1},
		"negative expense":         {Type: TypeExpense, AmountMinor: -1, Currency: "UZS", AccountID: 1, CategoryID: ptr[int64](1)},
		"transfer to itself":       {Type: TypeTransfer, AmountMinor: 1, Currency: "UZS", AccountID: 1, ToAccountID: ptr[int64](1), ToAmountMinor: ptr[int64](1), ToCurrency: ptr("UZS")},
		"same currency mismatch":   {Type: TypeTransfer, AmountMinor: 1, Currency: "UZS", AccountID: 1, ToAccountID: ptr[int64](2), ToAmountMinor: ptr[int64](2), ToCurrency: ptr("UZS")},
		"zero opening":             {Type: TypeOpening, AmountMinor: 0, Currency: "UZS", AccountID: 1},
		"unknown type":             {Type: "gift", AmountMinor: 1, Currency: "UZS", AccountID: 1},
	} {
		if _, err := postingsFor(h); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := encodeCursor(mustTime("2026-03-01T10:00:00.123456Z"), 77)
	at, id, ok := decodeCursor(c)
	if !ok || id != 77 || !at.Equal(mustTime("2026-03-01T10:00:00.123456Z")) {
		t.Fatalf("%v %d %v", at, id, ok)
	}
	for _, bad := range []string{"", "!!", "MTIz", encodeCursor(mustTime("2026-03-01T10:00:00Z"), 0)} {
		if _, _, ok := decodeCursor(bad); ok {
			t.Fatalf("%q must not decode", bad)
		}
	}
}

func TestNoteAndText(t *testing.T) {
	if s, r := cleanNote("  ikki\nqator\t "); r != "" || s != "ikki\nqator" {
		t.Fatalf("%q %q", s, r)
	}
	if _, r := cleanNote("a\x00b"); r == "" {
		t.Fatal("NUL accepted")
	}
	if _, r := CleanText("Uy\nnomi", 60); r == "" {
		t.Fatal("newline accepted in a name")
	}
	if s, r := CleanText("  Oʻgʻil  ", 60); r != "" || s != "Oʻgʻil" {
		t.Fatalf("%q %q", s, r)
	}
}

func mustTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}
