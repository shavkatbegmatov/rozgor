// Package quickentry parses the short free-form messages people send the
// Roʻzgʻor Telegram bot to record money ("150 ming bozor naqd", "такси 25 минг",
// "+5 mln oylik", "100$ sovg'a") into a Draft for the user to confirm.
//
// The parser is forgiving about form (Uzbek Latin with any apostrophe variant,
// Uzbek Cyrillic, Russian, mixed scripts, any word order, no punctuation) and
// strict about money: when the amount cannot be read with certainty it returns
// an error instead of guessing. It is pure: no I/O, no allocation-heavy state,
// standard library only.
//
// Amount reading
//
//   - Digits with thousands separators: "150000", "150 000" (also NBSP/thin
//     space), "150.000", "150,000", "1.500.000", "1,500,000".
//   - Decimals: "12.50", "1,5". A single '.' or ',' followed by exactly three
//     digits is a thousands separator ("1.500" = 1500); with a multiplier that
//     form is rejected as ambiguous ("1.500 mln").
//   - Multipliers, attached or separate: ming/минг/тыс/тысяч (10^3), mln/млн/
//     million/миллион/лям (10^6), mlrd/млрд/миллиард (10^9); "k"/"к" and Latin
//     "m" only when attached ("100k", "1.5m"). Fractions with a multiplier:
//     "1.5 mln", "1,5 млн", "45.5 ming". Compounds: "2 mln 300 ming".
//   - Rejected: "2 mln 300" and "1 ming 500" (bare number after a multiplied
//     one), "1 500 ming" (space grouping plus multiplier), ranges ("100-150"),
//     fractions of a tiyin/cent, malformed groupings, zero, amounts above
//     MaxAmount.
//
// Which number is the money
//
//   - Not money: a number followed by a unit (kg, ta, dona, litr, шт, kun,
//     yil …), an ordinal ("5-maktab"), a code ("ai-92"), "№5", "20%", times and
//     dates with ':' or '/', phone and card numbers.
//   - A number with a multiplier or currency marker wins over bare numbers.
//     Two such numbers, or one next to a bare number of 1000 or more, are
//     ambiguous. Without any, exactly one bare number is accepted.
package quickentry

import (
	"errors"
	"strings"
	"unicode"
)

// Kind is the direction of the money.
type Kind string

const (
	Expense Kind = "expense"
	Income  Kind = "income"
)

// AccountHint says which kind of account the message mentioned.
type AccountHint string

const (
	AccountNone AccountHint = ""     // no (or contradictory) hint: use the default account
	AccountCash AccountHint = "cash" // naqd, нақд, наличка, nalichka, cash …
	AccountCard AccountHint = "card" // karta, карта, plastik, uzcard, humo, visa, click, payme …
)

// Currency codes (ISO 4217) recognized by Parse. All have two decimals.
const (
	CurrencyUZS = "UZS"
	CurrencyUSD = "USD"
	CurrencyEUR = "EUR"
	CurrencyRUB = "RUB"
)

// MaxAmount is the largest accepted amount in minor units:
// 100 000 000 000.00 (100 mlrd soʻm). Anything larger is ErrTooLarge.
const MaxAmount int64 = 10_000_000_000_000

// MaxInputLen is the longest accepted message in bytes.
const MaxInputLen = 1000

// Errors returned by Parse. Compare with errors.Is.
var (
	ErrEmpty           = errors.New("quickentry: empty message")
	ErrTooLong         = errors.New("quickentry: message too long")
	ErrNoAmount        = errors.New("quickentry: no amount found")
	ErrAmbiguousAmount = errors.New("quickentry: amount is ambiguous")
	ErrInvalidAmount   = errors.New("quickentry: amount is malformed or zero")
	ErrTooLarge        = errors.New("quickentry: amount is too large")
)

// Draft is the structured reading of one message. It is a suggestion for the
// user to confirm, never a ledger entry by itself.
type Draft struct {
	// Amount in minor units (tiyin, cents), always > 0 when Parse returns nil.
	Amount int64
	// Currency is an ISO code written in the message (CurrencyUZS …), or ""
	// when none was written: use the chosen account's currency.
	Currency string
	// Kind is Expense unless the message starts with '+' (or has '+' attached
	// to the amount) or names income (oylik, maosh, pensiya, keldi, зарплата …)
	// without naming an expense category. A leading '-' forces Expense.
	Kind Kind
	// Category is a default category system_key ("food", "salary" …) guessed
	// from keywords and consistent with Kind, or "" when nothing matched.
	Category string
	// CategoryConfident is true when every matched keyword pointed to the same
	// category and nothing in the message contradicted Kind.
	CategoryConfident bool
	// CategoryWords are the words of the message (as written) that produced
	// Category.
	CategoryWords []string
	// Account is the account hint, AccountNone if absent or contradictory.
	Account AccountHint
	// DaysAgo is 0 for today (or no hint), 1 for kecha/вчера, 2 for позавчера.
	DaysAgo int
	// Note is the message without the amount, sign, currency, account and day
	// words, with whitespace collapsed; meant for display and as a memo.
	Note string
}

// Parse reads a quick-entry message.
//
// On success the Draft has Amount > 0. On an amount error (ErrNoAmount,
// ErrAmbiguousAmount, ErrInvalidAmount, ErrTooLarge) the Draft is still
// filled best-effort with Amount 0 — the bot can keep the category, account
// and note and ask only for the sum. ErrEmpty and ErrTooLong return a zero
// Draft.
func Parse(text string) (Draft, error) {
	d := Draft{Kind: Expense}
	if len(text) > MaxInputLen {
		return Draft{}, ErrTooLong
	}
	toks := lex(text)
	hasContent := false
	for _, t := range toks {
		if t.kind == tNum || t.kind == tWord {
			hasContent = true
			break
		}
	}
	if !hasContent {
		return Draft{}, ErrEmpty
	}
	removed := make([]bool, len(toks))

	// Leading sign: "+5 mln oylik", "- 20 ming taksi" (not "+998…" phones).
	sign := 0
	if t := toks[0]; t.kind == tSym && (t.key == "+" || t.key == "-") {
		phone := len(toks) > 1 && toks[1].kind == tNum && toks[1].gap == gapNone && isPhone(toks, 1)
		if !phone {
			sign = 1
			if t.key == "-" {
				sign = -1
			}
			removed[0] = true
		}
	}

	sel, amountErr := selectAmount(buildCandidates(toks))
	if sel != nil {
		d.Amount, d.Currency = sel.minor, sel.currency
		for i := sel.first; i <= sel.last; i++ {
			removed[i] = true
		}
		if sel.signIdx >= 0 {
			removed[sel.signIdx] = true
			if sign == 0 {
				sign = 1
				if toks[sel.signIdx].key == "-" {
					sign = -1
				}
			}
		}
	}

	classifyWords(&d, toks, removed, sign)
	d.Note = buildNote(text, toks, removed)
	return d, amountErr
}

type catMatch struct {
	key  string
	word string
	pos  int
}

// classifyWords fills Kind, Category*, Account and DaysAgo from the words not
// used by the amount, and marks account/day words as removed from the note.
func classifyWords(d *Draft, toks []token, removed []bool, sign int) {
	var matches []catMatch
	generic := false
	var accIdx, dayIdx []int
	var accVals []AccountHint
	var dayVals []int

	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind != tWord || removed[i] {
			continue
		}
		// Two-word phrase ("ish haqi", "sim karta", "kiyim-kechak").
		j := -1
		if i+1 < len(toks) && toks[i+1].kind == tWord && toks[i+1].gap != gapPunct {
			j = i + 1
		} else if i+2 < len(toks) && toks[i+1].kind == tSym && toks[i+1].key == "-" &&
			toks[i+1].gap == gapNone && toks[i+2].kind == tWord && toks[i+2].gap == gapNone {
			j = i + 2
		}
		if j > 0 && !removed[j] {
			if e, ok := lookupPair(t.key, toks[j].key); ok && e.class == cCategory {
				matches = append(matches, catMatch{e.value, t.raw + " " + toks[j].raw, i})
				i = j
				continue
			}
		}
		e, ok := lookupToken(t)
		if !ok {
			continue
		}
		switch e.class {
		case cCategory:
			matches = append(matches, catMatch{e.value, t.raw, i})
		case cIncome:
			generic = true
		case cAccount:
			accIdx = append(accIdx, i)
			accVals = append(accVals, AccountHint(e.value))
		case cDay:
			dayIdx = append(dayIdx, i)
			dayVals = append(dayVals, e.n)
		}
	}

	if len(accVals) > 0 && allSame(accVals) {
		d.Account = accVals[0]
		for _, i := range accIdx {
			removed[i] = true
		}
	}
	if len(dayVals) > 0 && allSame(dayVals) {
		d.DaysAgo = dayVals[0]
		for _, i := range dayIdx {
			removed[i] = true
		}
	}

	var inc, exp []catMatch
	gifts := false
	for _, m := range matches {
		if incomeKeys[m.key] {
			inc = append(inc, m)
		} else {
			exp = append(exp, m)
			if m.key == "gifts" {
				gifts = true
			}
		}
	}
	onlyGifts := gifts
	for _, m := range exp {
		if m.key != "gifts" {
			onlyGifts = false
		}
	}

	switch {
	case sign > 0:
		d.Kind = Income
	case sign < 0:
		d.Kind = Expense
	case len(exp) == 0 && (len(inc) > 0 || generic):
		d.Kind = Income
	case onlyGifts && (len(inc) > 0 || generic):
		d.Kind = Income
	default:
		d.Kind = Expense
	}

	// Matches compatible with the kind; a gift received is "support".
	var compat []catMatch
	incompatible := 0
	for _, m := range matches {
		isInc := incomeKeys[m.key]
		switch {
		case d.Kind == Income && isInc, d.Kind == Expense && !isInc:
			compat = append(compat, m)
		case d.Kind == Income && m.key == "gifts":
			compat = append(compat, catMatch{"support", m.word, m.pos})
		default:
			incompatible++
		}
	}
	if len(compat) == 0 {
		return
	}
	count := map[string]int{}
	for _, m := range compat {
		count[m.key]++
	}
	best := compat[0].key
	for _, m := range compat { // highest count; ties go to the earliest word
		if count[m.key] > count[best] {
			best = m.key
		}
	}
	d.Category = best
	for _, m := range compat {
		if m.key == best {
			d.CategoryWords = append(d.CategoryWords, m.word)
		}
	}
	d.CategoryConfident = len(count) == 1 && incompatible == 0 && !(d.Kind == Expense && generic && sign == 0)
}

func allSame[T comparable](v []T) bool {
	for _, x := range v[1:] {
		if x != v[0] {
			return false
		}
	}
	return true
}

func trimNoteRune(r rune) bool {
	return unicode.IsPunct(r) && !isApostrophe(r) && r != '%'
}

// buildNote blanks the removed tokens out of the original text, drops
// leftover punctuation-only fields and collapses whitespace.
func buildNote(text string, toks []token, removed []bool) string {
	b := []byte(text)
	for i, t := range toks {
		if removed[i] {
			for k := t.start; k < t.end; k++ {
				b[k] = ' '
			}
		}
	}
	fields := strings.Fields(string(b))
	out := fields[:0]
	for _, f := range fields {
		f = strings.TrimFunc(f, trimNoteRune)
		if strings.IndexFunc(f, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			out = append(out, f)
		}
	}
	return strings.Join(out, " ")
}
