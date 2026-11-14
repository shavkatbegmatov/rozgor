package quickentry

import (
	"strconv"
	"strings"
)

// literal is a number as written, before a multiplier is applied:
// value = mant / 10^scale.
type literal struct {
	mant  string // digits only
	scale int    // number of fractional digits in mant
	amb3  bool   // "1.500" / "1,500": read as thousands, ambiguous with a multiplier
	err   error
}

func isPlainDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isASCIIDigit(s[i]) {
			return false
		}
	}
	return true
}

// validGroups reports whether parts form a thousands grouping: the first group
// has 1-3 digits, every following group exactly 3.
func validGroups(parts []string) bool {
	for i, p := range parts {
		if !isPlainDigits(p) {
			return false
		}
		if i == 0 && len(p) > 3 || i > 0 && len(p) != 3 {
			return false
		}
	}
	return true
}

// parseLiteral reads one lexed number (digits with '.' and ',' between them).
//
//   - "150000" — integer.
//   - "1,500,000", "1.500.000" — one separator repeated: thousands grouping,
//     which must be well formed (1-3 digits, then groups of exactly 3).
//   - "1,500,000.50", "1.500.000,50" — both separators: the last one is the
//     decimal point (once, 1-2 digits after it), the other groups thousands.
//   - "X.Y" / "X,Y" with a single separator:
//     Y has 3 digits and X has 1-3 non-zero digits → thousands ("1.500" =
//     1500), flagged amb3 because with a multiplier it could be a fraction;
//     Y has 3 digits and X more than 3 → rejected;
//     otherwise → decimal fraction ("1.5", "1,25", "0.125", "12.50").
func parseLiteral(raw string) literal {
	dots, commas := strings.Count(raw, "."), strings.Count(raw, ",")
	bad := literal{err: ErrInvalidAmount}
	switch {
	case dots == 0 && commas == 0:
		return literal{mant: raw}
	case dots > 0 && commas > 0:
		li := strings.LastIndexAny(raw, ".,")
		dec, other := raw[li:li+1], ","
		if dec == "," {
			other = "."
		}
		if strings.Count(raw, dec) != 1 {
			return bad
		}
		groups := strings.Split(raw[:li], other)
		frac := raw[li+1:]
		if !validGroups(groups) || len(frac) > 2 || !isPlainDigits(frac) {
			return bad
		}
		return literal{mant: strings.Join(groups, "") + frac, scale: len(frac)}
	default:
		sep := "."
		if commas > 0 {
			sep = ","
		}
		parts := strings.Split(raw, sep)
		if len(parts) > 2 {
			if !validGroups(parts) {
				return bad
			}
			return literal{mant: strings.Join(parts, "")}
		}
		x, y := parts[0], parts[1]
		if !isPlainDigits(x) || !isPlainDigits(y) {
			return bad
		}
		switch {
		case len(y) == 3 && len(x) <= 3 && strings.TrimLeft(x, "0") != "":
			return literal{mant: x + y, amb3: true}
		case len(y) == 3 && len(x) > 3:
			return bad
		default:
			return literal{mant: x + y, scale: len(y)}
		}
	}
}

// toMinor converts a literal and a power-of-ten multiplier exponent (-1 for
// none) to minor units (2 decimals) using integer arithmetic only.
func toMinor(lit literal, exp int) (int64, error) {
	if lit.err != nil {
		return 0, lit.err
	}
	if exp < 0 {
		if lit.scale > 2 {
			return 0, ErrInvalidAmount // more precision than tiyin/cents
		}
		exp = 0
	}
	m := strings.TrimLeft(lit.mant, "0")
	if m == "" {
		return 0, ErrInvalidAmount // zero
	}
	if len(m) > 18 {
		return 0, ErrTooLarge
	}
	v, err := strconv.ParseInt(m, 10, 64)
	if err != nil {
		return 0, ErrInvalidAmount
	}
	p := exp + 2 - lit.scale
	if p < 0 {
		if -p > 18 {
			return 0, ErrInvalidAmount
		}
		div := pow10(-p)
		if v%div != 0 {
			return 0, ErrInvalidAmount // fraction of a tiyin/cent
		}
		v /= div
	}
	for ; p > 0; p-- {
		if v > MaxAmount {
			return 0, ErrTooLarge
		}
		v *= 10 // v <= MaxAmount (1e13) here, so no overflow
	}
	if v > MaxAmount {
		return 0, ErrTooLarge
	}
	return v, nil
}

func pow10(n int) int64 {
	v := int64(1)
	for ; n > 0; n-- {
		v *= 10
	}
	return v
}

// FormatAmount renders minor units for display and for re-entry: groups of
// three digits separated by spaces and, when the minor part is not zero, a
// comma and two decimals ("150 000", "1 500 000,50", "0,05"). The output is
// accepted back by Parse and yields the same amount.
func FormatAmount(minor int64) string {
	neg := minor < 0
	u := uint64(minor)
	if neg {
		u = uint64(-(minor + 1)) + 1
	}
	major, cents := u/100, u%100
	digits := strconv.FormatUint(major, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i := 0; i < len(digits); i++ {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(digits[i])
	}
	if cents != 0 {
		b.WriteByte(',')
		b.WriteByte(byte('0' + cents/10))
		b.WriteByte(byte('0' + cents%10))
	}
	return b.String()
}

// cand is one possible money amount found in the text.
type cand struct {
	first, last int // token range covered (prefix currency .. trailing currency)
	signIdx     int // index of an attached '+'/'-' sign token, or -1
	minor       int64
	exp         int // multiplier exponent, -1 when none
	integer     bool
	currency    string
	curAfter    bool // currency marker written after the number
	grouped     bool // space-grouped thousands ("85 000")
	excluded    bool // quantity, ordinal, code, phone, time, percent: not money
	err         error
}

func (c *cand) strong() bool { return c.exp >= 0 || c.currency != "" }

// isPhone reports digit runs that are phone or card numbers rather than money.
func isPhone(toks []token, i int) bool {
	t := toks[i]
	if !isPlainDigits(t.raw) {
		return false
	}
	if len(t.raw) == 12 && strings.HasPrefix(t.raw, "998") || len(t.raw) == 16 {
		return true // Uzbek phone without '+', or a card number
	}
	return len(t.raw) >= 9 && i > 0 && toks[i-1].kind == tSym && toks[i-1].key == "+" && t.gap == gapNone
}

// buildCandidates finds every number in toks and attaches multipliers,
// currency markers and context (units, ordinals, ranges) to it.
func buildCandidates(toks []token) []*cand {
	n := len(toks)
	owned := make([]bool, n)
	var out []*cand
	for i := 0; i < n; i++ {
		t := toks[i]
		if t.kind != tNum || owned[i] {
			continue
		}
		c := &cand{first: i, last: i, signIdx: -1, exp: -1}
		var lit literal

		// Space-grouped thousands: "85 000", "1 500 000", "1 500,50".
		j := i
		if isPlainDigits(t.raw) && len(t.raw) <= 3 && t.raw[0] != '0' && !t.leadSep {
			for k := i + 1; k < n && toks[k].kind == tNum && toks[k].gap == gapSpace; k++ {
				r := toks[k].raw
				if isPlainDigits(r) && len(r) == 3 {
					j = k
					continue
				}
				if len(r) >= 5 && len(r) <= 6 && isPlainDigits(r[:3]) && (r[3] == '.' || r[3] == ',') && isPlainDigits(r[4:]) {
					j = k
				}
				break
			}
		}
		switch {
		case j > i:
			c.grouped = true
			var sb strings.Builder
			frac := ""
			for k := i; k <= j; k++ {
				r := toks[k].raw
				if len(r) > 3 {
					sb.WriteString(r[:3])
					frac = r[4:]
				} else {
					sb.WriteString(r)
				}
			}
			lit = literal{mant: sb.String() + frac, scale: len(frac)}
		case t.hasColon:
			c.excluded = true
		case t.leadSep:
			lit = literal{err: ErrInvalidAmount}
		default:
			lit = parseLiteral(t.raw)
		}
		c.last = j
		if j == i && isPhone(toks, i) {
			c.excluded = true
		}

		// Context before the number.
		if p := i - 1; p >= 0 && toks[p].kind == tSym {
			switch {
			case (toks[p].key == "#" || toks[p].key == "№") && t.gap != gapPunct:
				c.excluded = true // "№5"
			case toks[p].key == "-" && t.gap == gapNone && toks[p].gap == gapNone && p > 0:
				switch toks[p-1].kind {
				case tWord:
					c.excluded = true // "ai-92": a code
				case tNum:
					c.err = ErrAmbiguousAmount // "100-150": a range
				}
			}
		}
		// Context after the number.
		k := j + 1
		if k < n && toks[k].kind == tSym && toks[k].gap != gapPunct {
			switch {
			case toks[k].key == "%":
				c.excluded = true
			case toks[k].key == "-" && toks[k].gap == gapNone && k+1 < n && toks[k+1].gap == gapNone:
				if toks[k+1].kind == tWord {
					c.excluded = true // "5-maktab": an ordinal
				} else if toks[k+1].kind == tNum {
					c.err = ErrAmbiguousAmount // range
				}
			}
		}

		// Multiplier or unit right after the number.
		if k < n && toks[k].kind == tWord && toks[k].gap != gapPunct {
			if e, ok := lookupToken(toks[k]); ok {
				switch e.class {
				case cMultiplier:
					switch {
					case e.attachOnly && toks[k].cyr && toks[k].key == "m":
						c.excluded = true // Cyrillic "м" is metres, not million
					case e.attachOnly && toks[k].gap != gapNone:
						c.err = ErrAmbiguousAmount // "100 k": write "100k" or "100 ming"
						c.last = k
						k++
					default:
						c.exp = e.exp
						c.last = k
						k++
					}
				case cUnit:
					c.excluded = true
				}
			}
		}
		// Currency after the number (and after its multiplier).
		if k < n && toks[k].gap != gapPunct && !c.excluded {
			if cur := currencyOf(toks[k]); cur != "" {
				c.currency, c.curAfter = cur, true
				c.last = k
			}
		}
		// Currency before the number: "$100", "usd 100".
		if p := i - 1; p >= 0 && !owned[p] && t.gap != gapPunct && !c.excluded {
			if cur := currencyOf(toks[p]); cur != "" {
				if c.currency != "" && c.currency != cur {
					c.err = ErrAmbiguousAmount
				}
				c.currency = cur
				c.first = p
			}
		}
		// Attached sign: "+5 mln", "oylik +5 mln", "-$20".
		if p := c.first - 1; p >= 0 && !c.excluded && toks[p].kind == tSym &&
			(toks[p].key == "+" || toks[p].key == "-") && toks[c.first].gap == gapNone &&
			(p == 0 || toks[p].gap != gapNone) {
			c.signIdx = p
		}

		if !c.excluded && c.err == nil {
			switch {
			case c.grouped && c.exp >= 0, lit.amb3 && c.exp >= 0:
				c.err = ErrAmbiguousAmount // "1 500 ming", "1.500 mln"
			default:
				c.minor, c.err = toMinor(lit, c.exp)
				c.integer = lit.scale == 0
			}
		}
		for x := c.first; x <= c.last; x++ {
			owned[x] = true
		}
		out = append(out, c)
		i = c.last
	}
	return mergeCompound(toks, out)
}

// mergeCompound joins "2 mln 300 ming" (a multiplied integer followed directly
// by a strictly smaller multiplied part) into one amount. A bare number right
// after a multiplied one ("2 mln 300", "1 ming 500") is ambiguous.
func mergeCompound(toks []token, cs []*cand) []*cand {
	var out []*cand
	for i := 0; i < len(cs); i++ {
		a := cs[i]
		for i+1 < len(cs) {
			b := cs[i+1]
			if b.first != a.last+1 || toks[b.first].gap == gapPunct || a.exp < 0 || a.curAfter ||
				a.excluded || b.excluded || b.signIdx >= 0 {
				break
			}
			if a.err == nil && b.err == nil && b.exp >= 0 && b.exp < a.exp && a.integer &&
				b.minor < pow10(a.exp+2) && (a.currency == "" || b.currency == "" || a.currency == b.currency) {
				a.minor += b.minor // both <= MaxAmount, no overflow
				if a.minor > MaxAmount {
					a.err = ErrTooLarge
				}
				if b.currency != "" {
					a.currency, a.curAfter = b.currency, b.curAfter
				}
				a.last = b.last
				a.exp, a.integer = b.exp, b.integer
				i++
				continue
			}
			if a.err == nil {
				a.err = ErrAmbiguousAmount
			}
			a.last = b.last
			i++
			break
		}
		out = append(out, a)
	}
	return out
}

// selectAmount picks the money among the candidates:
//
//  1. quantities, ordinals, codes, phones, times and percentages are ignored;
//  2. a "strong" candidate (with a multiplier or a currency marker) wins; two
//     strong ones are ambiguous, and so is a strong one next to a bare number
//     of 1000 or more (or a bare range);
//  3. otherwise exactly one bare number is accepted; two or more are ambiguous.
func selectAmount(cs []*cand) (*cand, error) {
	var strong, plain []*cand
	for _, c := range cs {
		if c.excluded {
			continue
		}
		if c.strong() {
			strong = append(strong, c)
		} else {
			plain = append(plain, c)
		}
	}
	switch {
	case len(strong) > 1:
		return nil, ErrAmbiguousAmount
	case len(strong) == 1:
		for _, p := range plain {
			if p.err == nil && p.minor >= 1000*100 || p.err == ErrAmbiguousAmount {
				return nil, ErrAmbiguousAmount
			}
		}
		if strong[0].err != nil {
			return nil, strong[0].err
		}
		return strong[0], nil
	case len(plain) == 1:
		if plain[0].err != nil {
			return nil, plain[0].err
		}
		return plain[0], nil
	case len(plain) > 1:
		return nil, ErrAmbiguousAmount
	}
	return nil, ErrNoAmount
}
