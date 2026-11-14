package quickentry

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode/utf8"
)

func checkParseInvariants(t *testing.T, in string) {
	t.Helper()
	d, err := Parse(in)
	if err == nil {
		if d.Amount <= 0 || d.Amount > MaxAmount {
			t.Fatalf("Parse(%q) = amount %d with nil error", in, d.Amount)
		}
		switch d.Currency {
		case "", CurrencyUZS, CurrencyUSD, CurrencyEUR, CurrencyRUB:
		default:
			t.Fatalf("Parse(%q): currency %q", in, d.Currency)
		}
	} else if d.Amount != 0 {
		t.Fatalf("Parse(%q) = amount %d with error %v", in, d.Amount, err)
	}
	if d.Kind != Expense && d.Kind != Income && err != ErrEmpty && err != ErrTooLong {
		t.Fatalf("Parse(%q): kind %q", in, d.Kind)
	}
	if d.Category != "" && IsIncomeCategory(d.Category) != (d.Kind == Income) {
		t.Fatalf("Parse(%q): category %q inconsistent with kind %q", in, d.Category, d.Kind)
	}
	if d.DaysAgo < 0 || d.DaysAgo > 2 {
		t.Fatalf("Parse(%q): days %d", in, d.DaysAgo)
	}
	if utf8.ValidString(in) && !utf8.ValidString(d.Note) {
		t.Fatalf("Parse(%q): invalid note %q", in, d.Note)
	}
}

func FuzzParse(f *testing.F) {
	for _, c := range parseCases {
		f.Add(c.in)
	}
	for _, s := range []string{"+", "-", "$", "у.", "у.е", "1.", ",5", "1-", "5-", "-5-", "+-+1", "1:", "١٢٣", "\xff\xfe1 ming"} {
		f.Add(s)
	}
	f.Fuzz(checkParseInvariants)
}

func FuzzNormalize(f *testing.F) {
	for _, c := range parseCases {
		f.Add(c.in)
	}
	f.Add("İstanbul ǅ ʻʼ ё Ё ъе")
	f.Fuzz(func(t *testing.T, in string) {
		n := Normalize(in)
		if Normalize(n) != n {
			t.Fatalf("not idempotent: %q -> %q -> %q", in, n, Normalize(n))
		}
		if strings.HasPrefix(n, " ") || strings.HasSuffix(n, " ") || strings.Contains(n, "  ") {
			t.Fatalf("bad spacing: %q", n)
		}
		if n != strings.ToLower(n) {
			t.Fatalf("not lower-case: %q", n)
		}
	})
}

func checkRoundTrip(t *testing.T, v int64) {
	t.Helper()
	if v <= 0 || v > MaxAmount {
		return
	}
	text := FormatAmount(v)
	for _, in := range []string{text, text + " bozor", "bozor " + text + " so'm"} {
		d, err := Parse(in)
		if err != nil || d.Amount != v {
			t.Fatalf("round trip %d -> %q -> %d, %v", v, in, d.Amount, err)
		}
	}
}

func FuzzFormatRoundTrip(f *testing.F) {
	for _, v := range []int64{1, 5, 99, 100, 150, 99_999, 100_000, 15_000_000, 100_000_050, MaxAmount} {
		f.Add(v)
	}
	f.Fuzz(checkRoundTrip)
}

// TestPropertiesRandom runs the fuzz properties on random inputs during a
// normal `go test`, without the fuzzing engine.
func TestPropertiesRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < 20000; i++ {
		var v int64
		switch i % 4 {
		case 0:
			v = r.Int64N(1000) + 1
		case 1:
			v = r.Int64N(10_000_000) + 1
		case 2:
			v = (r.Int64N(1_000_000) + 1) * 100
		default:
			v = r.Int64N(MaxAmount) + 1
		}
		checkRoundTrip(t, v)
	}

	alphabet := []string{
		"0", "1", "5", "9", "00", "150", "000", ".", ",", " ", " ", "-", "+", "$", "€", "₽", "%", ":", "/", "#",
		"ming", "mln", "k", "m", "м", "к", "тыс", "mlrd", "so'm", "сум", "usd", "у.е.", "kg", "ta", "dona",
		"bozor", "taksi", "oylik", "keldi", "naqd", "karta", "kecha", "bugun", "go'sht", "sim", "ʻ", "'", "ё", "Е",
	}
	for i := 0; i < 50000; i++ {
		var b strings.Builder
		for n := r.IntN(12); n >= 0; n-- {
			b.WriteString(alphabet[r.IntN(len(alphabet))])
			if r.IntN(3) == 0 {
				b.WriteByte(' ')
			}
		}
		in := b.String()
		checkParseInvariants(t, in)
		if n := Normalize(in); Normalize(n) != n {
			t.Fatalf("Normalize not idempotent on %q", in)
		}
	}
}
