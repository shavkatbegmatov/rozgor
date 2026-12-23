package smartentry

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// MaxBankText bounds the text ParseBank reads (the contract's maxLength).
const MaxBankText = 2000

// MaxBankBatchText and MaxBankBatchItems bound a pasted batch of notifications.
const (
	MaxBankBatchText  = 12000
	MaxBankBatchItems = 25
)

// Bank is what ParseBank reads from a bank notification or receipt PDF.
type Bank struct {
	Direction   string // Expense or Income
	AmountMinor int64  // > 0, at most MaxAmountMinor
	Currency    string // ISO code: UZS, USD, EUR, RUB
	CardLast4   string // "" when the message names no card
	Merchant    string // "" when none; at most MaxMerchantRunes
	// OccurredAt is the date and time of the message read in the given
	// location; nil when the message has no date.
	OccurredAt *time.Time
	// When is the same date and time as written (no zone): OccurredIn reads
	// it in another location, so a caller may parse before it knows the zone.
	When *Civil
	// BalanceAfterMinor is the balance the message reports after the
	// operation (in Currency); nil when there is none.
	BalanceAfterMinor *int64
	// CashbackMinor and FeeMinor are optional auxiliary amounts (in Currency)
	// reported alongside the main amount on a bank receipt.
	CashbackMinor *int64
	FeeMinor      *int64
	// Reference is a receipt / transaction reference number when present.
	Reference string
	// SuggestedTransfer is true when the message looks like a card-to-card P2P
	// transfer (e.g., "BRB P2P HUMODAN HUMO"), so the caller can offer
	// switching to a transfer between own accounts.
	SuggestedTransfer bool
	// DirectionAssumed is true when the message does not say which way the
	// money went and Income is what such a message has always meant
	// (changedKeys).
	DirectionAssumed bool
	// Transfer is the other side of a receipt that names both the sending and
	// the receiving card; nil otherwise. Received is the draft from that side.
	Transfer *CardTransfer
}

// Civil is a date and time as written in a message, without a zone.
type Civil struct{ Year, Month, Day, Hour, Minute, Second int }

// OccurredIn is When read in loc (nil: UTC); nil when the message has no date.
func (b Bank) OccurredIn(loc *time.Location) *time.Time {
	if b.When == nil {
		return nil
	}
	if loc == nil {
		loc = time.UTC
	}
	c := b.When
	t := time.Date(c.Year, time.Month(c.Month), c.Day, c.Hour, c.Minute, c.Second, 0, loc).UTC()
	return &t
}

// ParseBank reads a bank card notification. ok is false when the text is not
// recognised: no amount with a currency, no clear direction (but see
// changedKeys), keywords and signs that contradict each other, a message that moves no money (a
// declined or failed operation, a confirmation code, a promotion), or
// several amounts in different currencies of which none is clearly the one
// debited. A fee is never the main amount. Dates are read in loc (nil: UTC).
//
// ParseBank is linear in the length of the text: the words are normalised
// once, and every amount finds its label by a binary search.
func ParseBank(text string, loc *time.Location) (Bank, bool) {
	return parseBankWithLimit(text, loc, MaxBankText, false)
}

// ParseBankPDF extracts text from a bank or payment PDF receipt and parses it
// as a Bank draft. Returns ErrPDFInvalid / ErrPDFEncrypted / ErrPDFEmpty when
// the PDF itself cannot be read, or false ok (nil error) when the text does not
// contain a recognisable transaction.
func ParseBankPDF(raw []byte, loc *time.Location) (Bank, bool, error) {
	text, err := ExtractPDFText(raw)
	if err != nil {
		return Bank{}, false, err
	}
	b, ok := parseReceiptText(text, loc)
	return b, ok, nil
}

// parseBankWithLimit reads a notification, or (receipt) the text of a receipt.
func parseBankWithLimit(text string, loc *time.Location, maxRunes int, receipt bool) (Bank, bool) {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > maxRunes {
		return Bank{}, false
	}
	d := newDoc(prepare(text))
	if d.notATransaction() {
		return Bank{}, false
	}
	amounts := scanAmounts(d.rs)
	p := d.parties()

	var balance *money
	var fee *money
	var cashback *money
	var candidates []*money
	for i := range amounts {
		a := &amounts[i]
		switch d.labelBefore(a.start) {
		case labelBalance:
			if balance == nil {
				balance = a
			}
		case labelFee:
			// A commission is never the operation's amount; the receiver's
			// is not the sender's either.
			if fee == nil && a.minor > 0 && !p.receiverRow[d.segIndex(a.start)] {
				fee = a
			}
		case labelCashback:
			if cashback == nil && a.minor > 0 {
				cashback = a
			}
		default:
			candidates = append(candidates, a)
		}
	}
	main := d.sentAmount(p, candidates)
	if main == nil {
		main = d.mainAmount(candidates)
	}
	if main == nil || main.minor <= 0 || main.minor > MaxAmountMinor {
		return Bank{}, false
	}
	dir, prio, ok := d.direction(*main)
	// The form of a receipt speaks where the words do not: one that names both
	// cards is the sender's payment unless a sign, an incoming transfer or a
	// refund says otherwise; a receipt that names only the sender's card, when
	// there is no word for the direction at all (a notification that names a
	// sender is more likely an incoming one: it stays unrecognised).
	transfer := p.from != "" && p.to != "" && prio <= 1
	if transfer || (receipt && p.from != "" && prio == 0) {
		dir, ok = Expense, true
	}
	rs, segs := d.rs, d.segs
	card, when := findCard(rs, segs), findTime(string(rs))
	// "The account has changed" (changedKeys): the bot leaves the direction
	// out only when money came in.
	assumed := !ok && !receipt && prio == 0 && balance == nil && card != "" && when != nil && hasKey(d.ws, changedKeys)
	if assumed {
		dir, ok = Income, true
	}
	if !ok {
		return Bank{}, false
	}
	out := Bank{Direction: dir, AmountMinor: main.minor, Currency: main.currency, DirectionAssumed: assumed}
	if balance != nil && balance.currency == main.currency {
		v := balance.minor
		if balance.sign < 0 {
			v = -v
		}
		if v >= -MaxBalanceMinor && v <= MaxBalanceMinor {
			out.BalanceAfterMinor = &v
		}
	}
	if cashback != nil && cashback.currency == main.currency && cashback.minor <= MaxAmountMinor {
		v := cashback.minor
		out.CashbackMinor = &v
	}
	if fee != nil && fee.currency == main.currency && fee.minor <= MaxAmountMinor {
		v := fee.minor
		out.FeeMinor = &v
	}
	out.CardLast4 = card
	out.Merchant = findMerchant(d, amounts, dir)
	out.Reference = findReference(rs, segs)
	out.When = when
	out.OccurredAt = out.OccurredIn(loc)
	out.SuggestedTransfer = transfer || hasKey(d.ws, p2pKeys)
	if transfer {
		out.CardLast4 = p.from
		out.Transfer = &CardTransfer{ToCardLast4: p.to, FromName: p.fromName}
	}
	return out, true
}

// ── The document: segments, normalised words, labels ───────────────────────

// word is one normalised word of the message and the rune where its token starts.
type word struct {
	text string
	pos  int
}

// Label kinds of the word (or marker) nearest before an amount.
type label uint8

const (
	labelNone     label = iota
	labelBalance        // "Balans", "Остаток", 💰: the balance after the operation
	labelFee            // "Komissiya", "Fee": a fee, never the main amount
	labelCashback       // "Keshbek", "Cashback": cashback bonus, never the main amount
	labelOther          // the operation's own label ("Summa", "Pokupka", …)
)

type event struct {
	pos  int
	kind label
}

// doc is the message prepared once: its runes, segments, normalised words
// and the label events, all in text order.
type doc struct {
	rs      []rune
	segs    []segment
	words   []word
	ws      []string // the words' texts (for matchAt)
	events  []event  // labels and 💰 markers, by position
	marked  []bool   // per segment: it has a ➖ / ➕ / 🔻 / 🔺 marker
	segSign []int8   // per segment: −1 minus marker, +1 plus marker, 0 none, 2 both
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || isApostrophe(r) || unicode.Is(unicode.Mn, r)
}

func newDoc(rs []rune) *doc {
	d := &doc{rs: rs, segs: segments(rs)}
	for i := 0; i < len(rs); {
		if !isWordRune(rs[i]) {
			i++
			continue
		}
		j := i
		for j < len(rs) && isWordRune(rs[j]) {
			j++
		}
		for _, w := range strings.Fields(quickentry.Normalize(string(rs[i:j]))) {
			d.words = append(d.words, word{w, i})
			d.ws = append(d.ws, w)
		}
		i = j
	}
	// Word labels and 💰 markers, merged in position order.
	var wordEvents []event
	for i := range d.words {
		if k := d.labelAt(i); k != labelNone {
			wordEvents = append(wordEvents, event{d.words[i].pos, k})
		}
	}
	d.marked = make([]bool, len(d.segs))
	d.segSign = make([]int8, len(d.segs))
	si := 0
	wi := 0
	for i, r := range rs {
		for si < len(d.segs)-1 && i >= d.segs[si].end {
			si++
		}
		for wi < len(wordEvents) && wordEvents[wi].pos < i {
			d.events = append(d.events, wordEvents[wi])
			wi++
		}
		switch {
		case slices.Contains(balanceEmoji, r):
			d.events = append(d.events, event{i, labelBalance})
		case r == '➖' || r == '🔻':
			d.marked[si] = true
			d.segSign[si] = mergeSign(d.segSign[si], -1)
		case r == '➕' || r == '🔺':
			d.marked[si] = true
			d.segSign[si] = mergeSign(d.segSign[si], 1)
		}
	}
	d.events = append(d.events, wordEvents[wi:]...)
	return d
}

// mergeSign keeps a segment's marker; two different ones cancel out (2: both).
func mergeSign(cur, s int8) int8 {
	switch {
	case cur == 0:
		return s
	case cur != s:
		return 2
	}
	return cur
}

// labelAt classifies word i.
func (d *doc) labelAt(i int) label {
	for _, k := range balanceKeys {
		if matchAt(d.ws, i, k) {
			return labelBalance
		}
	}
	for _, k := range feeKeys {
		if matchAt(d.ws, i, k) {
			return labelFee
		}
	}
	for _, k := range cashbackKeys {
		if matchAt(d.ws, i, k) {
			return labelCashback
		}
	}
	for _, k := range amountKeys {
		if matchAt(d.ws, i, k) {
			return labelOther
		}
	}
	for _, k := range directionKeys {
		if matchAt(d.ws, i, k.words) {
			return labelOther
		}
	}
	return labelNone
}

// segIndex is the segment holding rune pos (binary search).
func (d *doc) segIndex(pos int) int {
	i := sort.Search(len(d.segs), func(i int) bool { return d.segs[i].end > pos })
	if i == len(d.segs) {
		return len(d.segs) - 1
	}
	return i
}

// labelBefore is the kind of the nearest label before pos in pos's segment.
func (d *doc) labelBefore(pos int) label {
	s := d.segs[d.segIndex(pos)]
	i := sort.Search(len(d.events), func(i int) bool { return d.events[i].pos >= pos }) - 1
	if i < 0 || d.events[i].pos < s.start {
		return labelNone
	}
	return d.events[i].kind
}

// tied: the amount carries a sign or stands on a ➖ / ➕ line.
func (d *doc) tied(a *money) bool { return a.sign != 0 || d.marked[d.segIndex(a.start)] }

// mainAmount picks the operation's amount among the candidates (neither
// balance nor fee). In one currency: the first. In several currencies: the
// one tied to the sign or the ➖ / ➕ line, when exactly one (value and
// currency) is; otherwise nil — the debited one is not clear.
func (d *doc) mainAmount(cands []*money) *money {
	if len(cands) == 0 {
		return nil
	}
	oneCurrency := true
	for _, a := range cands[1:] {
		if a.currency != cands[0].currency {
			oneCurrency = false
		}
	}
	if oneCurrency {
		return cands[0]
	}
	var pick *money
	for _, a := range cands {
		if !d.tied(a) {
			continue
		}
		switch {
		case pick == nil:
			pick = a
		case pick.currency != a.currency || pick.minor != a.minor:
			return nil
		}
	}
	return pick
}

// notATransaction: the message moves no money — a declined or failed
// operation, a confirmation code or password, a promotion (rejectKeys, and
// "ot" / "от" right before a number: "from 100 000").
func (d *doc) notATransaction() bool {
	for i, w := range d.ws {
		for _, k := range rejectKeys {
			if matchAt(d.ws, i, k) {
				return true
			}
		}
		if rejectWords[w] {
			return true
		}
		if w == "ot" && i+1 < len(d.ws) && d.ws[i+1] != "" && d.ws[i+1][0] >= '0' && d.ws[i+1][0] <= '9' {
			return true
		}
	}
	return false
}

// prepare turns the text into runes with every kind of space (no-break,
// narrow, thin, figure, tab) as one plain space, runs of spaces collapsed,
// and CR as LF.
func prepare(text string) []rune {
	in := []rune(text)
	rs := in[:0]
	for _, r := range in {
		switch {
		case r == '\r':
			r = '\n'
		case r == '\t' || r == ' ' || r == ' ' || r == ' ' || r == ' ' || r == ' ' || r == ' ':
			r = ' '
		}
		if r == ' ' && len(rs) > 0 && rs[len(rs)-1] == ' ' {
			continue
		}
		rs = append(rs, r)
	}
	return rs
}

// segment is a half-open rune range of one field of the message: a line, or
// a part of a line separated by ";", "|", ", " or ". ".
type segment struct{ start, end int }

func segments(rs []rune) []segment {
	var out []segment
	start := 0
	for i := 0; i < len(rs); i++ {
		cut := rs[i] == '\n' || rs[i] == ';' || rs[i] == '|' ||
			((rs[i] == ',' || rs[i] == '.') && i+1 < len(rs) && rs[i+1] == ' ')
		if cut {
			out = append(out, segment{start, i})
			start = i + 1
		}
	}
	return append(out, segment{start, len(rs)})
}

// ── Amounts ─────────────────────────────────────────────────────────────────

// money is one amount with a currency found in the text.
type money struct {
	start, end int // runes of the number (and an adjacent currency)
	numStart   int // the first digit
	minor      int64
	currency   string
	sign       int // −1 (minus mark right before it), +1 (plus mark), 0
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func isMaskAt(rs []rune, i int) bool {
	if i < 0 || i >= len(rs) {
		return false
	}
	if slices.Contains(maskRunes, rs[i]) {
		return true
	}
	if rs[i] != 'x' && rs[i] != 'X' {
		return false
	}
	near := func(j int) bool {
		return j >= 0 && j < len(rs) && (rs[j] == 'x' || rs[j] == 'X' || slices.Contains(maskRunes, rs[j]))
	}
	return near(i-1) || near(i+1)
}

// scanAmounts finds every number followed (or preceded) by a currency. A
// number starts after a space or punctuation, never inside a word, a card
// mask or a time ("14:32"), so the digits of "*1234" or "15.11.26" are not
// taken for an amount.
func scanAmounts(rs []rune) []money {
	var out []money
	lastEnd := 0
	for i := 0; i < len(rs); i++ {
		if !isDigit(rs[i]) {
			continue
		}
		if i > 0 {
			p := rs[i-1]
			// Not inside a number, a word, a card mask, or after "14:" / "15.".
			if isDigit(p) || unicode.IsLetter(p) || isMaskAt(rs, i-1) ||
				((p == '.' || p == ',' || p == ':') && i > 1 && isDigit(rs[i-2])) {
				continue
			}
		}
		end, minor, ok := parseNumber(rs, i)
		if !ok {
			// Every digit up to end belongs to this malformed number: none
			// of them starts another one (this keeps the scan linear).
			i = max(i, end-1)
			continue
		}
		m := money{start: i, end: end, numStart: i, minor: minor}
		if cur, e := currencyAfter(rs, end); cur != "" {
			m.currency, m.end = cur, e
		} else if cur, s := currencyBefore(rs, i); cur != "" && s >= lastEnd {
			m.currency, m.start = cur, s
		} else {
			// A number without a currency: its groups are not amounts either.
			i = end - 1
			continue
		}
		m.sign = signBefore(rs, m.start)
		out = append(out, m)
		lastEnd = m.end
		i = m.end - 1
	}
	return out
}

// parseNumber reads an amount at rs[i:] in any of the usual groupings:
// "45000", "45 000", "45,000", "45.000", "45'000", with an optional decimal
// part of one or two digits after "," or "." ("45 000.00", "45.000,00",
// "1,234,567.89"). It returns the value in minor units (two decimals).
// Groups must be of three digits; an ambiguous or malformed number ("1.2345",
// "15.11.26", "1.234.56") is not an amount.
func parseNumber(rs []rune, i int) (end int, minor int64, ok bool) {
	j := i
	for j < len(rs) && isDigit(rs[j]) {
		j++
	}
	intDigits := string(rs[i:min(j, i+20)])
	frac := ""
	var groupSep rune
	for j+1 < len(rs) {
		sep := rs[j]
		if sep != ' ' && sep != ',' && sep != '.' && sep != '\'' && sep != '’' {
			break
		}
		k := j + 1
		for k < len(rs) && isDigit(rs[k]) {
			k++
		}
		n := k - (j + 1)
		if n == 0 {
			break
		}
		firstGroup := groupSep == 0 && len(intDigits) <= 3
		switch {
		case n == 3 && (firstGroup || groupSep == sep):
			// A thousands group.
			groupSep = sep
			if len(intDigits) < 20 { // beyond that it is over the limit anyway
				intDigits += string(rs[j+1 : k])
			}
			j = k
			continue
		case sep == ' ':
			// "45000 12": the number ends before the space.
			return finishNumber(j, intDigits, frac)
		case (sep == ',' || sep == '.') && n <= 2 && sep != groupSep:
			frac = string(rs[j+1 : k])
			j = k
			// Another group right after the decimals ("15.11.26") is not a number.
			if j+1 < len(rs) && (rs[j] == '.' || rs[j] == ',') && isDigit(rs[j+1]) {
				return j, 0, false
			}
			return finishNumber(j, intDigits, frac)
		default:
			return k, 0, false
		}
	}
	return finishNumber(j, intDigits, frac)
}

func finishNumber(end int, intDigits, frac string) (int, int64, bool) {
	intDigits = strings.TrimLeft(intDigits, "0")
	if len(intDigits) > 11 { // ≥ 10^11 units is beyond MaxAmountMinor
		return end, 0, false
	}
	var v int64
	if intDigits != "" {
		n, err := strconv.ParseInt(intDigits, 10, 64)
		if err != nil {
			return end, 0, false
		}
		v = n
	}
	f := int64(0)
	switch len(frac) {
	case 1:
		f = int64(frac[0]-'0') * 10
	case 2:
		f = int64(frac[0]-'0')*10 + int64(frac[1]-'0')
	}
	return end, v*100 + f, true
}

// currencyAfter reads a currency word or symbol after the number (at most
// one space between): "45 000 UZS", "45000so'm", "12.50 $".
func currencyAfter(rs []rune, i int) (string, int) {
	j := i
	if j < len(rs) && rs[j] == ' ' {
		j++
	}
	if j >= len(rs) {
		return "", i
	}
	if c, ok := currencyWords[string(rs[j])]; ok && !unicode.IsLetter(rs[j]) {
		return c, j + 1
	}
	k := j
	for k < len(rs) && (unicode.IsLetter(rs[k]) || isApostrophe(rs[k])) {
		k++
	}
	if k == j {
		return "", i
	}
	if c := currencyWord(string(rs[j:k])); c != "" {
		if k < len(rs) && rs[k] == '.' && (k+1 == len(rs) || !isDigit(rs[k+1])) {
			k++
		}
		return c, k
	}
	return "", i
}

// currencyBefore reads an ISO code or a symbol right before the number:
// "UZS 45 000", "$12.50".
func currencyBefore(rs []rune, i int) (string, int) {
	j := i
	if j > 0 && rs[j-1] == ' ' {
		j--
	}
	if j == 0 {
		return "", i
	}
	if s := string(rs[j-1]); currencyPrefixes[s] {
		return currencyWords[s], j - 1
	}
	k := j
	for k > 0 && unicode.IsLetter(rs[k-1]) {
		k--
	}
	w := strings.ToLower(string(rs[k:j]))
	if k < j && currencyPrefixes[w] {
		return currencyWords[w], k
	}
	return "", i
}

func currencyWord(w string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(w) {
		if !isApostrophe(r) {
			b.WriteRune(r)
		}
	}
	return currencyWords[b.String()]
}

func isApostrophe(r rune) bool {
	switch r {
	case '\'', '`', 'ʻ', 'ʼ', '’', '‘', '´':
		return true
	}
	return false
}

// signBefore: a minus or plus mark right before the amount ("➖ 45 000",
// "-45 000", "+500"). ASCII "-" and "+" count only when they touch the
// number, so a dash used as a separator ("KORZINKA - 45 000") is no sign.
func signBefore(rs []rune, i int) int {
	if i > 0 && (rs[i-1] == '-' || rs[i-1] == '+') {
		if rs[i-1] == '-' {
			return -1
		}
		return 1
	}
	j := i
	for j > 0 && rs[j-1] == ' ' {
		j--
	}
	if j == 0 {
		return 0
	}
	switch p := rs[j-1]; {
	case p != '-' && p != '+' && slices.Contains(minusMarks, p):
		return -1
	case p != '-' && p != '+' && slices.Contains(plusMarks, p):
		return 1
	}
	return 0
}

// ── Labels and direction ────────────────────────────────────────────────────

// matchAt reports whether key matches ws starting at i (each key word a
// prefix of the message word).
func matchAt(ws []string, i int, key []string) bool {
	if i+len(key) > len(ws) {
		return false
	}
	for k, kw := range key {
		if !strings.HasPrefix(ws[i+k], kw) {
			return false
		}
	}
	return true
}

func hasKey(ws []string, keys [][]string) bool {
	for i := range ws {
		for _, k := range keys {
			if matchAt(ws, i, k) {
				return true
			}
		}
	}
	return false
}

// direction decides expense or income: from a sign at the amount (or a ➖/➕
// in its segment) and from the keywords of the whole message (the highest
// priority found). When both exist they must agree; keywords of the top
// priority must agree among themselves. prio is how strongly the message
// speaks: 0 no word and no sign, 1–3 the keywords' priority, signPrio a sign.
func (d *doc) direction(a money) (dir string, prio int, ok bool) {
	sign := a.sign
	if sign == 0 {
		switch s := d.segSign[d.segIndex(a.start)]; s {
		case -1, 1:
			sign = int(s)
		case 2:
			return "", signPrio, false // both a minus and a plus on the amount's line
		}
	}
	ws := d.ws
	best, kw := 0, ""
	for i := range ws {
		for _, d := range directionKeys {
			if !matchAt(ws, i, d.words) {
				continue
			}
			switch {
			case d.prio > best:
				best, kw = d.prio, d.dir
			case d.prio == best && d.dir != kw:
				kw = "ambiguous"
			}
		}
	}
	var bySign string
	switch sign {
	case -1:
		bySign = Expense
	case 1:
		bySign = Income
	}
	if bySign != "" {
		best = signPrio
	}
	switch {
	case kw == "ambiguous":
		return "", best, false
	case bySign != "" && kw != "" && bySign != kw:
		return "", best, false
	case bySign != "":
		return bySign, best, true
	case kw != "":
		return kw, best, true
	}
	return "", best, false
}

// ── Card ────────────────────────────────────────────────────────────────────

// findCard returns the last four digits of a masked card number ("*1234",
// "***1234", "8600 **** **** 1234", "860012******1234", "HUMOCARD *1234"), or
// of a card label with a lone four-digit number ("💳 1234", "Karta: 1234").
func findCard(rs []rune, segs []segment) string {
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
				return string(rs[j:k])
			}
			break
		}
		if j > i {
			i = j - 1
		}
	}
	for _, s := range segs {
		if !cardSegment(rs, s) {
			continue
		}
		var found string
		n := 0
		for i := s.start; i < s.end; i++ {
			if !isDigit(rs[i]) || (i > s.start && isDigit(rs[i-1])) {
				continue
			}
			k := i
			for k < s.end && isDigit(rs[k]) {
				k++
			}
			n++
			if k-i == 4 {
				found = string(rs[i:k])
			} else {
				found = "x"
			}
		}
		if n == 1 && found != "x" {
			return found
		}
	}
	return ""
}

func cardSegment(rs []rune, s segment) bool {
	t := strings.TrimSpace(string(rs[s.start:s.end]))
	if t == "" {
		return false
	}
	if first, _ := utf8.DecodeRuneInString(t); slices.Contains(cardEmoji, first) {
		return true
	}
	label, _, ok := strings.Cut(t, ":")
	if !ok {
		return false
	}
	ws := strings.Fields(quickentry.Normalize(label))
	return len(ws) > 0 && hasKey(ws[:1], cardLabels)
}

// ── Merchant ────────────────────────────────────────────────────────────────

// findMerchant returns the merchant (or, on income, the sender): a line
// marked 📍, a labelled field ("Savdo nuqtasi: …", "Название …"), or the
// text after "Pokupka:" when it is not an amount.
func findMerchant(d *doc, amounts []money, dir string) string {
	rs := d.rs
	withAmount := make([]bool, len(d.segs))
	for _, a := range amounts {
		withAmount[d.segIndex(a.start)] = true
	}
	var bySender string
	var byKeyword string
	for si, s := range d.segs {
		t := strings.TrimSpace(string(rs[s.start:s.end]))
		if t == "" {
			continue
		}
		if first, size := utf8.DecodeRuneInString(t); slices.Contains(merchantEmoji, first) {
			if m := cleanMerchant(t[size:]); m != "" {
				return m
			}
			continue
		}
		if label, value, ok := strings.Cut(t, ":"); ok {
			ws := strings.Fields(quickentry.Normalize(label))
			if len(ws) > 0 && len(ws) <= 3 {
				if hasKeyAt0(ws, payeeLabels) {
					if m := cleanMerchant(value); m != "" {
						return m
					}
					continue
				}
				if hasKeyAt0(ws, senderLabels) {
					if dir == Income && bySender == "" {
						bySender = cleanMerchant(value)
					}
					continue
				}
				if byKeyword == "" && isDirectionLabel(ws) && !withAmount[si] {
					byKeyword = cleanMerchant(value)
				}
				continue
			}
		}
		// Tabular PDF receipt lines often separate label and value with spaces ("Название ATTO ...").
		ws := strings.Fields(quickentry.Normalize(t))
		if len(ws) < 2 {
			continue
		}
		if kLen := matchKeyLenAt0(ws, payeeLabels); kLen > 0 {
			// "Qabul qiluvchi kartasi 8600…": the payee's card, not its name.
			if rest := stripLeadingWords(t, kLen); rest != "" && findCard([]rune(t), nil) == "" {
				if m := cleanMerchant(rest); m != "" {
					return m
				}
			}
			continue
		}
		if kLen := matchKeyLenAt0(ws, senderLabels); kLen > 0 {
			if dir == Income && bySender == "" {
				if rest := stripLeadingWords(t, kLen); rest != "" {
					bySender = cleanMerchant(rest)
				}
			}
		}
	}
	if bySender != "" {
		return bySender
	}
	return byKeyword
}

func matchKeyLenAt0(ws []string, keys [][]string) int {
	for _, k := range keys {
		if matchAt(ws, 0, k) {
			return len(k)
		}
	}
	return 0
}

func stripLeadingWords(s string, count int) string {
	n := len(s)
	i := 0
	for w := 0; w < count && i < n; w++ {
		for i < n {
			r, sz := utf8.DecodeRuneInString(s[i:])
			if isWordRune(r) {
				break
			}
			i += sz
		}
		for i < n {
			r, sz := utf8.DecodeRuneInString(s[i:])
			if !isWordRune(r) {
				break
			}
			i += sz
		}
	}
	return strings.TrimSpace(strings.TrimLeft(s[i:], " :-\t"))
}

func findReference(rs []rune, segs []segment) string {
	for _, s := range segs {
		t := strings.TrimSpace(string(rs[s.start:s.end]))
		if t == "" {
			continue
		}
		ws := strings.Fields(quickentry.Normalize(t))
		if len(ws) < 2 || !hasKey(ws[:min(len(ws), 3)], refLabels) {
			continue
		}
		for _, tok := range strings.Fields(t) {
			tok = strings.Trim(tok, ".,;:()[]\"'№#")
			if len(tok) < 6 || len(tok) > 64 {
				continue
			}
			hasDigit, valid := false, true
			for _, r := range tok {
				if r >= '0' && r <= '9' {
					hasDigit = true
				}
				if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
					valid = false
					break
				}
			}
			if !valid || !hasDigit || strings.Contains(tok, "*") {
				continue
			}
			if len(tok) == 10 && (tok[2] == '.' || tok[4] == '-' || tok[2] == '-') {
				continue
			}
			return tok
		}
	}
	return ""
}

func hasKeyAt0(ws []string, keys [][]string) bool {
	for _, k := range keys {
		if matchAt(ws, 0, k) {
			return true
		}
	}
	return false
}

func isDirectionLabel(ws []string) bool {
	for _, d := range directionKeys {
		if matchAt(ws, 0, d.words) && len(d.words) == len(ws) {
			return true
		}
	}
	return false
}

// cleanMerchant trims a merchant name: no controls, single spaces, no
// leading or trailing punctuation, at least one letter and no digits-only
// time or card fragment, at most MaxMerchantRunes.
func cleanMerchant(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsControl(r) || r == ' ' || r == ' ':
			space = true
		case unicode.IsSpace(r):
			space = true
		case unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r) || unicode.Is(unicode.Cs, r) || unicode.Is(unicode.Co, r) || r == '️' || r == '‍':
			// Emoji and other symbols are decoration, not part of a name.
			space = true
		default:
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), " .,;:-–—_*\"«»")
	if strings.HasPrefix(out, "(") && strings.HasSuffix(out, ")") && strings.Count(out, "(") == 1 && strings.Count(out, ")") == 1 {
		out = strings.TrimSpace(out[1 : len(out)-1])
	} else if !strings.Contains(out, "(") {
		out = strings.TrimRight(out, ")")
	}
	if !strings.HasSuffix(out, ")") {
		out = strings.TrimLeft(out, "(")
	}
	out = strings.TrimSpace(out)
	if !strings.ContainsFunc(out, unicode.IsLetter) {
		return ""
	}
	if utf8.RuneCountInString(out) > MaxMerchantRunes {
		out = strings.TrimSpace(string([]rune(out)[:MaxMerchantRunes]))
	}
	return out
}

// ── Date and time ───────────────────────────────────────────────────────────

var (
	dmyRe = regexp.MustCompile(`(?:^|[^\d.,/-])(\d{1,2})([./-])(\d{1,2})([./-])(\d{4}|\d{2})(?:[^\d]|$)`)
	ymdRe = regexp.MustCompile(`(?:^|[^\d])(\d{4})([.-])(\d{2})([.-])(\d{2})(?:[^\d]|$)`)
	// "12 марта 2026": the month in words, in the genitive.
	dMonthYRe = regexp.MustCompile(`(?i)(?:^|[^\d.,/-])(\d{1,2}) (января|февраля|марта|апреля|мая|июня|июля|августа|сентября|октября|ноября|декабря) (\d{4})(?:[^\d]|$)`)
	hmsRe     = regexp.MustCompile(`(?:^|[^\d:])(\d{1,2}):(\d{2})(?::(\d{2}))?(?:[^\d:]|$)`)
)

func digits(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// findTime reads the first valid date (DD.MM.YYYY, DD.MM.YY, DD/MM/YYYY,
// DD-MM-YYYY, YYYY-MM-DD; without one, "12 марта 2026") and the first valid
// time (HH:MM, HH:MM:SS).
// Without a date it returns nil; a date without a time is midnight.
func findTime(s string) *Civil {
	var y, mo, d int
	found := false
	for _, m := range ymdRe.FindAllStringSubmatch(s, -1) {
		if m[2] != m[4] {
			continue
		}
		if yy, mm, dd := digits(m[1]), digits(m[3]), digits(m[5]); validDate(yy, mm, dd) {
			y, mo, d, found = yy, mm, dd, true
			break
		}
	}
	if !found {
		for _, m := range dmyRe.FindAllStringSubmatch(s, -1) {
			if m[2] != m[4] {
				continue
			}
			yy := digits(m[5])
			if len(m[5]) == 2 {
				yy += 2000
			}
			if dd, mm := digits(m[1]), digits(m[3]); validDate(yy, mm, dd) {
				y, mo, d, found = yy, mm, dd, true
				break
			}
		}
	}
	if !found {
		for _, m := range dMonthYRe.FindAllStringSubmatch(s, -1) {
			if yy, mm, dd := digits(m[3]), ruMonths[strings.ToLower(m[2])], digits(m[1]); validDate(yy, mm, dd) {
				y, mo, d, found = yy, mm, dd, true
				break
			}
		}
	}
	if !found {
		return nil
	}
	h, mi, sec := 0, 0, 0
	for _, m := range hmsRe.FindAllStringSubmatch(s, -1) {
		hh, mm, ss := digits(m[1]), digits(m[2]), 0
		if m[3] != "" {
			ss = digits(m[3])
		}
		if hh < 24 && mm < 60 && ss < 60 {
			h, mi, sec = hh, mm, ss
			break
		}
	}
	return &Civil{Year: y, Month: mo, Day: d, Hour: h, Minute: mi, Second: sec}
}

func validDate(y, m, d int) bool {
	if y < 2000 || y > 2100 || m < 1 || m > 12 || d < 1 {
		return false
	}
	return d <= time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
