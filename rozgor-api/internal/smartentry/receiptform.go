package smartentry

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// ── The form of a receipt ───────────────────────────────────────────────────
//
// A notification says what happened in words ("Oplata", "Поступление"). A
// receipt is a form: rows of a label and a value, often with no word for the
// direction, and with a word that misleads ("Received date" on a transfer
// the user sent). What such a receipt does say is whose card is whose, so
// its direction comes from the cards it names.

// CardTransfer is the other side of a card-to-card transfer: the Bank that
// carries it is the sending card's (Direction Expense, CardLast4 the sender's
// card, Merchant the receiver's name).
type CardTransfer struct {
	ToCardLast4 string // the receiving card
	FromName    string // the sender's name; "" when none
}

// Received is the same transfer seen from the receiving card: an income from
// the sender. The sender's fee, cashback and balance are not the receiver's. A
// Bank that names no second card is returned as it is.
func (b Bank) Received() Bank {
	if b.Transfer == nil {
		return b
	}
	b.Direction, b.CardLast4, b.Merchant = Income, b.Transfer.ToCardLast4, b.Transfer.FromName
	b.FeeMinor, b.CashbackMinor, b.BalanceAfterMinor, b.Transfer = nil, nil, nil, nil
	return b
}

// parseReceiptText reads the text of a receipt PDF.
func parseReceiptText(text string, loc *time.Location) (Bank, bool) {
	return parseBankWithLimit(unwrapReceipt(text), loc, MaxPDFTextRunes, true)
}

// parties are the cards and the sender a message names on labelled rows.
type parties struct {
	from, to string // last four digits
	fromName string
	// Per segment, worked out once (ParseBank stays linear however many
	// amounts a segment holds).
	receiverRow []bool // the row is about the receiver ("Receiver fee")
	sentRow     []bool // the row is the amount the sender was charged
}

func (d *doc) parties() parties {
	p := parties{receiverRow: make([]bool, len(d.segs)), sentRow: make([]bool, len(d.segs))}
	for i, s := range d.segs {
		t := strings.TrimSpace(string(d.rs[s.start:s.end]))
		ws := strings.Fields(quickentry.Normalize(t))
		if len(ws) < 2 {
			continue
		}
		from, to := matchKeyLenAt0(ws, fromLabels), matchKeyLenAt0(ws, toLabels)
		p.receiverRow[i], p.sentRow[i] = to > 0, hasKeyAt0(ws, sentAmountLabels)
		if from == 0 && to == 0 {
			continue
		}
		card := findCard(d.rs[s.start:s.end], nil)
		switch {
		case card != "" && from > 0 && p.from == "":
			p.from = card
		case card != "" && to > 0 && p.to == "":
			p.to = card
		case card == "" && p.fromName == "":
			if n := matchKeyLenAt0(ws, senderLabels); n > 0 {
				p.fromName = cleanMerchant(stripLeadingWords(t, n))
			}
		}
	}
	return p
}

// sentAmount is the amount the sender's card was charged when the receipt
// tells it apart from the receiver's ("Sender amount"); nil otherwise.
func (d *doc) sentAmount(p parties, cands []*money) *money {
	for _, a := range cands {
		if p.sentRow[d.segIndex(a.start)] {
			return a
		}
	}
	return nil
}

// ── Wrapped rows ────────────────────────────────────────────────────────────

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// unwrapReceipt puts back together the rows a narrow page breaks:
//
//   - a label whose second word fell to the next row ("Сумма 100 UZS",
//     "отправителя" → "Сумма отправителя 100 UZS");
//   - a value of two rows with its label between them ("BRB P2P HUMODAN",
//     "Название сервиса", "UZCARDGA" → "Название сервиса BRB P2P HUMODAN
//     UZCARDGA"). A receipt number is joined only into a whole UUID.
//
// Every other row stays as it is.
func unwrapReceipt(text string) string {
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		ws := receiptWords(lines[i])
		if n := len(out); n > 0 && len(ws) == 1 && hasKeyAt0(ws, labelTails) {
			first, rest, ok := strings.Cut(strings.TrimSpace(out[n-1]), " ")
			tail := strings.TrimSpace(lines[i])
			if head := receiptWords(first); ok && len(head) == 1 && hasKeyAt0(head, labelHeads) && !strings.HasPrefix(rest, tail) {
				out[n-1] = first + " " + tail + " " + rest
				continue
			}
		}
		if n := len(out); n > 0 && i+1 < len(lines) {
			above, below := strings.TrimSpace(out[n-1]), strings.TrimSpace(lines[i+1])
			joined := ""
			switch {
			case isLabel(ws, receiptNoLabel):
				if id := above + below; uuidRe.MatchString(id) {
					joined = id
				}
			case isLabel(ws, serviceLabel):
				if above != "" && below != "" && !isReceiptRow(above) && !isReceiptRow(below) {
					joined = above + " " + below
				}
			}
			if joined != "" {
				out[n-1] = strings.TrimSpace(lines[i]) + " " + joined
				i++
				continue
			}
		}
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n")
}

// receiptWords are the normalised words of a row; none for a row too long to
// be a label.
func receiptWords(line string) []string {
	if utf8.RuneCountInString(line) > 200 {
		return nil
	}
	return strings.Fields(quickentry.Normalize(line))
}

// isLabel: the row is the label and nothing else.
func isLabel(ws, label []string) bool { return len(ws) == len(label) && matchAt(ws, 0, label) }

// isReceiptRow: the row starts with a label of its own.
func isReceiptRow(line string) bool {
	ws := receiptWords(line)
	for _, table := range [][][]string{labelHeads, fromLabels, toLabels, payeeLabels, refLabels, cashbackKeys} {
		if hasKeyAt0(ws, table) {
			return true
		}
	}
	return false
}
