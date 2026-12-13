package quickentry

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLines(t *testing.T) {
	type line struct {
		no     int
		text   string
		amount int64 // 0: the line is not an entry (err)
		err    error
		kind   Kind // "" means Expense
		days   int
		note   string
	}
	many := func(n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, "non %d000\n", i+1)
		}
		return b.String()
	}
	for _, c := range []struct {
		name    string
		in      string
		want    []line
		dropped int
		ok      bool
	}{
		{name: "three entries", in: "non 5000\nsut 12000\ntaksi 20000", ok: true, want: []line{
			{no: 1, text: "non 5000", amount: 5_000 * som, note: "non"},
			{no: 2, text: "sut 12000", amount: 12_000 * som, note: "sut"},
			{no: 3, text: "taksi 20000", amount: 20_000 * som, note: "taksi"},
		}},
		{name: "CRLF and spaces", in: "  non 5000 \r\nsut 12000\r\n", ok: true, want: []line{
			{no: 1, text: "non 5000", amount: 5_000 * som, note: "non"},
			{no: 2, text: "sut 12000", amount: 12_000 * som, note: "sut"},
		}},
		{name: "blank lines keep the numbering", in: "\n\nnon 5000\n\n \t\nsut 12000\n\n", ok: true, want: []line{
			{no: 3, text: "non 5000", amount: 5_000 * som, note: "non"},
			{no: 6, text: "sut 12000", amount: 12_000 * som, note: "sut"},
		}},
		{name: "one amount and a note line: one entry", in: "150 ming bozor\nnaqd uchun", want: []line{
			{no: 1, text: "150 ming bozor", amount: 150_000 * som, note: "bozor"},
			{no: 2, text: "naqd uchun", err: ErrNoAmount},
		}},
		{name: "one line with two amounts stays ambiguous", in: "non 5000 sut 12000", want: []line{
			{no: 1, text: "non 5000 sut 12000", err: ErrAmbiguousAmount},
		}},
		{name: "an unreadable line among readable ones", in: "non 5000\nbozorga bordim\nsut 12000\n100-150 meva", ok: true, want: []line{
			{no: 1, text: "non 5000", amount: 5_000 * som, note: "non"},
			{no: 2, text: "bozorga bordim", err: ErrNoAmount},
			{no: 3, text: "sut 12000", amount: 12_000 * som, note: "sut"},
			{no: 4, text: "100-150 meva", err: ErrAmbiguousAmount},
		}},
		{name: "income and yesterday", in: "+5 mln oylik\nkecha taksi 20 ming\nвчера аптека 85 000", ok: true, want: []line{
			{no: 1, text: "+5 mln oylik", amount: 5_000_000 * som, kind: Income, note: "oylik"},
			{no: 2, text: "kecha taksi 20 ming", amount: 20_000 * som, days: 1, note: "taksi"},
			{no: 3, text: "вчера аптека 85 000", amount: 85_000 * som, days: 1, note: "аптека"},
		}},
		{name: "decoration lines are skipped", in: "non 5000\n———\n•••\n+\nsut 12000", ok: true, want: []line{
			{no: 1, text: "non 5000", amount: 5_000 * som, note: "non"},
			{no: 5, text: "sut 12000", amount: 12_000 * som, note: "sut"},
		}},
		{name: "a line too long for one entry", in: "non 5000\n" + strings.Repeat("a", MaxInputLen) + " 5000\nsut 12000", ok: true, want: []line{
			{no: 1, text: "non 5000", amount: 5_000 * som, note: "non"},
			{no: 2, text: strings.Repeat("a", MaxInputLen) + " 5000", err: ErrTooLong},
			{no: 3, text: "sut 12000", amount: 12_000 * som, note: "sut"},
		}},
		{name: "nothing", in: " \n\r\n"},
		{name: "a single entry", in: "non 5000", want: []line{{no: 1, text: "non 5000", amount: 5_000 * som, note: "non"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, dropped, ok := Lines(c.in)
			if ok != c.ok || dropped != c.dropped || len(got) != len(c.want) {
				t.Fatalf("Lines: %d lines, dropped %d, ok %v; want %d, %d, %v", len(got), dropped, ok, len(c.want), c.dropped, c.ok)
			}
			for i, w := range c.want {
				g := got[i]
				kind := w.kind
				if kind == "" {
					kind = Expense
				}
				switch {
				case g.No != w.no || g.Text != w.text:
					t.Errorf("line %d: %d %q, want %d %q", i, g.No, g.Text, w.no, w.text)
				case w.err != nil && !errors.Is(g.Err, w.err):
					t.Errorf("line %d: err %v, want %v", i, g.Err, w.err)
				case w.err == nil && (g.Err != nil || g.Draft.Amount != w.amount || g.Draft.Kind != kind ||
					g.Draft.DaysAgo != w.days || g.Draft.Note != w.note):
					t.Errorf("line %d: %+v (err %v), want %+v", i, g.Draft, g.Err, w)
				}
			}
		})
	}

	// Only MaxLines lines are read; the rest are counted (decoration is not).
	got, dropped, ok := Lines(many(MaxLines+5) + "———\n")
	if !ok || len(got) != MaxLines || dropped != 5 || got[MaxLines-1].Draft.Amount != MaxLines*1000*som {
		t.Fatalf("over the limit: %d lines, dropped %d, ok %v", len(got), dropped, ok)
	}
	// A list may be longer than one entry may be (MaxInputLen).
	var long strings.Builder
	for i := range MaxLines {
		fmt.Fprintf(&long, "bozordan non, sut, qatiq va meva olindi %d000\n", i+1)
	}
	if got, _, ok := Lines(long.String()); long.Len() <= MaxInputLen || !ok || len(got) != MaxLines || got[0].Err != nil {
		t.Fatalf("a long list (%d bytes): %d lines, ok %v", long.Len(), len(got), ok)
	}
}

// Every line Lines returns satisfies Parse's invariants (it is Parse's own
// result), whatever the input.
func FuzzLines(f *testing.F) {
	for _, c := range parseCases {
		f.Add(c.in + "\n" + c.in)
	}
	f.Add("non 5000\r\n\r\nsut 12000\n———")
	f.Fuzz(func(t *testing.T, in string) {
		lines, dropped, ok := Lines(in)
		if len(lines) > MaxLines || dropped < 0 || (dropped > 0 && len(lines) != MaxLines) {
			t.Fatalf("Lines(%q): %d lines, dropped %d", in, len(lines), dropped)
		}
		amounts, prev := 0, 0
		for _, l := range lines {
			if l.No <= prev || l.Text != strings.TrimSpace(l.Text) || l.Text == "" {
				t.Fatalf("Lines(%q): line %d %q after %d", in, l.No, l.Text, prev)
			}
			prev = l.No
			if l.Err == nil {
				amounts++
			}
			checkParseInvariants(t, l.Text)
		}
		if ok != (amounts >= 2) {
			t.Fatalf("Lines(%q): ok %v with %d amounts", in, ok, amounts)
		}
	})
}
