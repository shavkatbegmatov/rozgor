package smartentry

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// MaxBalanceText and MaxBalanceSummaryCards bound ParseBankBalances.
const (
	MaxBalanceText         = 4000
	MaxBalanceSummaryCards = 50
	maxCardNameRunes       = 60
)

// BankCardBalance is one card line from a bank bot's balance summary (such as
// HUMO Card bot's "💰 Balans" reply), including its cleaned bank / card title.
type BankCardBalance struct {
	CardName     string // cleaned card / bank title, at most 60 runes ("" when unnamed)
	CardLast4    string // 4 digits
	BalanceMinor int64  // minor units (may be 0 or negative, within ±MaxBalanceMinor)
	Currency     string // ISO code: UZS, USD, EUR, RUB
}

// Telegram Desktop / Mobile multi-message copy headers, e.g.:
//
//	"HUMO Card, [26.11.2026 09:32]"
//	"[26.11.2026 09:32] HUMO Card:"
var (
	tgCopyHeaderCommaRe = regexp.MustCompile(`^.+?,\s*\[\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\s+\d{1,2}:\d{2}(?::\d{2})?\]\s*$`)
	tgCopyHeaderLeadRe  = regexp.MustCompile(`^\[\d{1,2}[./-]\d{1,2}[./-]\d{2,4}\s+\d{1,2}:\d{2}(?::\d{2})?\]\s+.+:\s*$`)
	cardMaskStripRe     = regexp.MustCompile(`(?:\d{4}[\s]*)?(?:[*•·●∗…]{1,}|[xX]{2,})(?:[\s*•·●∗…xX]*)\d{4}\b`)
)

func isTelegramCopyHeader(line string) bool {
	t := strings.TrimSpace(line)
	return tgCopyHeaderCommaRe.MatchString(t) || tgCopyHeaderLeadRe.MatchString(t)
}

var batchStartEmoji = []rune{'💸', '🎉', '🔴', '🟢', '📥', '📤'}

// isChangedTitle: "ℹ️ Karta hisobi oʻzgardi", the title above a 💸 line of the
// same alert (changedKeys).
func isChangedTitle(line string) bool {
	first, _ := utf8.DecodeRuneInString(strings.TrimSpace(line))
	return first == 'ℹ' && hasKey(strings.Fields(quickentry.Normalize(line)), changedKeys)
}

// SplitBankMessages splits a pasted block of one or more bank notifications
// into individual notification texts (capped at MaxBankBatchItems). It handles
// blank-line separation, Telegram copy-paste headers ("Bot, [26.11.2026 09:32]"),
// and stacked alerts beginning with bank alert emojis (💸, 🎉, …). A single
// valid message that happens to contain blank lines stays intact.
func SplitBankMessages(text string) []string {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxBankBatchText {
		return nil
	}
	norm := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	trimmed := strings.TrimSpace(norm)
	if trimmed == "" {
		return nil
	}
	var chunks []string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		if s := strings.TrimSpace(strings.Join(cur, "\n")); s != "" {
			chunks = append(chunks, s)
		}
		cur = cur[:0]
	}
	for _, line := range strings.Split(norm, "\n") {
		lt := strings.TrimSpace(line)
		switch {
		case lt == "":
			flush()
		case isTelegramCopyHeader(lt):
			flush()
		default:
			if len(cur) > 0 {
				first, _ := utf8.DecodeRuneInString(lt)
				titled := len(cur) == 1 && isChangedTitle(cur[0]) // its own 💸 line
				if isChangedTitle(lt) || (slices.Contains(batchStartEmoji, first) && !titled) {
					flush()
				}
			}
			cur = append(cur, line)
		}
	}
	flush()
	if len(chunks) <= 1 {
		if len(chunks) == 1 {
			return chunks
		}
		return []string{trimmed}
	}
	valid := 0
	for _, ch := range chunks {
		if _, ok := ParseBank(ch, nil); ok {
			valid++
		}
	}
	if valid <= 1 && utf8.RuneCountInString(trimmed) <= MaxBankText {
		if _, ok := ParseBank(trimmed, nil); ok {
			return []string{trimmed}
		}
	}
	if len(chunks) > MaxBankBatchItems {
		chunks = chunks[:MaxBankBatchItems]
	}
	return chunks
}

// ParseBankBalances reads a multi-card (or single-card) balance summary message
// from a bank bot (e.g., HUMO Card bot's "💰 Balans" reply):
//
//	🔹 HUMOCARD BANK NAME *1234
//	💵 1'311'276.28 UZS
//
// Transaction notifications (anything with a direction keyword or ➖/➕ marker)
// and non-balance messages (promos, OTPs, blocked-card alerts) return ok=false.
func ParseBankBalances(text string) ([]BankCardBalance, bool) {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxBalanceText {
		return nil, false
	}
	d := newDoc(prepare(text))
	if d.notATransaction() {
		return nil, false
	}
	// Never mistake a transaction alert for a balance summary.
	for _, marked := range d.marked {
		if marked {
			return nil, false
		}
	}
	for i := range d.ws {
		for _, dk := range directionKeys {
			if matchAt(d.ws, i, dk.words) {
				return nil, false
			}
		}
	}

	norm := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	type pendingCard struct {
		name  string
		last4 string
	}
	var (
		pending *pendingCard
		out     []BankCardBalance
	)
	for _, rawLine := range strings.Split(norm, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if isTelegramCopyHeader(line) {
			pending = nil
			continue
		}
		lrs := prepare(line)
		lsegs := segments(lrs)
		last4 := findCard(lrs, lsegs)
		amts := scanAmounts(lrs)

		switch {
		case last4 != "" && len(amts) == 1:
			v, ok := signedBalance(amts[0])
			if !ok {
				pending = nil
				continue
			}
			// Remove the amount portion before cleaning the card title.
			beforeAmt := string(lrs[:amts[0].start]) + " " + string(lrs[amts[0].end:])
			out = append(out, BankCardBalance{
				CardName:     cleanCardName(beforeAmt, last4),
				CardLast4:    last4,
				BalanceMinor: v,
				Currency:     amts[0].currency,
			})
			pending = nil
		case last4 != "" && len(amts) == 0:
			pending = &pendingCard{name: cleanCardName(line, last4), last4: last4}
		case last4 == "" && len(amts) == 1 && pending != nil:
			v, ok := signedBalance(amts[0])
			if ok {
				out = append(out, BankCardBalance{
					CardName:     pending.name,
					CardLast4:    pending.last4,
					BalanceMinor: v,
					Currency:     amts[0].currency,
				})
			}
			pending = nil
		default:
			pending = nil
		}
		if len(out) > MaxBalanceSummaryCards {
			return nil, false
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func signedBalance(a money) (int64, bool) {
	v := a.minor
	if a.sign < 0 {
		v = -v
	}
	if v < -MaxBalanceMinor || v > MaxBalanceMinor {
		return 0, false
	}
	return v, true
}

func cleanCardName(line, last4 string) string {
	s := cardMaskStripRe.ReplaceAllString(line, " ")
	// Strip a bare trailing 4-digit card number if no mask was used ("Karta: 1234").
	s = strings.ReplaceAll(s, last4, " ")
	name := cleanMerchant(s)
	// Drop lone generic labels like "Karta" / "Card" if nothing else remains.
	if name != "" {
		lower := strings.ToLower(strings.TrimRight(name, ":"))
		if lower == "karta" || lower == "card" || lower == "карта" || lower == "balans" || lower == "balance" {
			return ""
		}
	}
	if utf8.RuneCountInString(name) > maxCardNameRunes {
		rs := []rune(name)[:maxCardNameRunes]
		for len(rs) > 0 && unicode.IsSpace(rs[len(rs)-1]) {
			rs = rs[:len(rs)-1]
		}
		name = string(rs)
	}
	return name
}
