package smartentry

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ── Balance list ────────────────────────────────────────────────────────────
//
// A bank bot answers "Balans" with every card and its balance, one card per
// block (HUMO Card bot):
//
//	🔷 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *8015
//	💵 201'150.01 UZS
//
// ParseBalances reads such a list. It moves no money: the bot only compares
// the balances with the accounts of the same cards.

// MaxBalanceCards bounds the cards of one balance list.
const MaxBalanceCards = 20

// CardBalance is one card of a balance list.
type CardBalance struct {
	CardLast4   string
	AmountMinor int64 // signed; within ±MaxBalanceMinor
	Currency    string
}

// listEmoji start a balance list's amount line ("💵 201'150.01 UZS").
var listEmoji = []rune{'💵', '💴', '💶', '💷', '💰', '🏦'}

// cardAt is a masked card number found in the text: its runes and last four
// digits.
type cardAt struct {
	start, end int
	last4      string
}

// ParseBalances reads a bank bot's list of card balances: every masked card
// number ("*8015", "8600 **** 8015") followed by exactly one amount with a
// currency before the next card. ok is false for a transaction (ParseBank
// reads it), a message that moves no money in another way (a code, a
// promotion: notATransaction), an amount before the first card, a card
// without its amount or with several, the same card twice, more than
// MaxBalanceCards cards, or a single card whose amount is neither labelled
// as a balance ("Balans", 💰) nor alone on a money-marked line — then it is
// not clearly a balance.
func ParseBalances(text string) ([]CardBalance, bool) {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxBankText {
		return nil, false
	}
	if _, ok := ParseBank(text, nil); ok {
		return nil, false
	}
	d := newDoc(prepare(text))
	if d.notATransaction() {
		return nil, false
	}
	cards := findCards(d.rs)
	if len(cards) == 0 || len(cards) > MaxBalanceCards {
		return nil, false
	}
	amounts := scanAmounts(d.rs)
	if len(amounts) == 0 || amounts[0].start < cards[0].end {
		return nil, false
	}
	out := make([]CardBalance, 0, len(cards))
	seen := map[string]bool{}
	clear := len(cards) > 1
	for k, c := range cards {
		next := len(d.rs)
		if k+1 < len(cards) {
			next = cards[k+1].start
		}
		var own []*money
		for i := range amounts {
			if a := &amounts[i]; a.start >= c.end && a.start < next {
				own = append(own, a)
			}
		}
		if len(own) != 1 {
			return nil, false
		}
		a := own[0]
		v := a.minor
		if a.sign < 0 {
			v = -v
		}
		if v < -MaxBalanceMinor || v > MaxBalanceMinor {
			return nil, false
		}
		key := c.last4 + "/" + a.currency
		if seen[key] {
			return nil, false
		}
		seen[key] = true
		if d.labelBefore(a.start) == labelBalance || d.moneyLine(*a) {
			clear = true
		}
		out = append(out, CardBalance{CardLast4: c.last4, AmountMinor: v, Currency: a.currency})
	}
	if !clear {
		return nil, false
	}
	return out, true
}

// moneyLine reports whether a's segment holds nothing but a money marker
// (💵, 💰 …), the amount and its currency: "💵 201'150.01 UZS".
func (d *doc) moneyLine(a money) bool {
	s := d.segs[d.segIndex(a.start)]
	if a.start < s.start || a.end > s.end {
		return false // the amount runs over its segment ("0UZS. ")
	}
	before := strings.TrimSpace(string(d.rs[s.start:a.start]))
	after := strings.TrimSpace(string(d.rs[a.end:s.end]))
	if after != "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(before)
	return size > 0 && slices.Contains(listEmoji, r) && strings.TrimSpace(before[size:]) == ""
}

// findCards returns every masked card number in rs, in text order (the masked
// forms findCard reads first: "*1234", "8600 **** **** 1234", "xx1234").
func findCards(rs []rune) []cardAt {
	var out []cardAt
	for i := 0; i < len(rs); i++ {
		if !isMaskAt(rs, i) {
			continue
		}
		j := i
		for {
			for j < len(rs) && (isMaskAt(rs, j) || rs[j] == ' ') {
				j++
			}
			k := j
			for k < len(rs) && isDigit(rs[k]) {
				k++
			}
			if k == j {
				break
			}
			if isMaskAt(rs, k) {
				j = k // a middle group: "8600 12** ****"
				continue
			}
			if k-j == 4 && (k == len(rs) || !(unicode.IsLetter(rs[k]) || isDigit(rs[k]))) {
				out = append(out, cardAt{start: i, end: k, last4: string(rs[j:k])})
			}
			j = k
			break
		}
		if j > i {
			i = j - 1
		}
	}
	return out
}
