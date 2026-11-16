package bot

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/receiptfetch"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// botReceipts is a ledger.ReceiptSource for the bot's tests (no network).
type botReceipts struct {
	calls atomic.Int64
	page  smartentry.ReceiptPage
	err   error
}

func (b *botReceipts) Enabled() bool { return true }
func (b *botReceipts) Fetch(context.Context, int64, smartentry.Receipt) (smartentry.ReceiptPage, error) {
	b.calls.Add(1)
	return b.page, b.err
}

// The "Summani chekdan olish" button: only on the user's press, the draft
// gets the receipt's total, shop and lines, and saving stores the lines.
func TestBotReceiptFetch(t *testing.T) {
	s := newSmartFx(t)
	link := "https://ofd.soliq.uz/check?t=ZZ000000000001&r=123&c=20261115143205&s=100200300400"

	// Without a source there is no such button (the question is answered as before).
	d := s.say(s.tg, strings.Replace(link, "r=123", "r=122", 1), false)
	if len(d.data(cbDraftFetch+":")) != 0 || len(d.data(cbCancelAsk+":")) != 1 {
		t.Fatalf("fetch button without a source: %v", d.buttons)
	}
	if r := s.say(s.tg, "500", false); !strings.Contains(r.text, "<b>500 soʻm</b>") {
		t.Fatalf("the sum without a source: %q", r.text)
	}

	at := time.Date(2026, 11, 15, 9, 32, 5, 0, time.UTC)
	src := &botReceipts{page: smartentry.ReceiptPage{TotalMinor: 21_606_700, Currency: "UZS", OccurredAt: &at, Merchant: "SINOV SAVDO",
		Items: []smartentry.ReceiptLine{
			{Name: "Ichimlik", Quantity: 1000, TotalMinor: 599_000, ProductCode: "02202002001010003"},
			{Name: "Pishloq", Quantity: 290, TotalMinor: 21_007_700},
		}}}
	s.svc.Receipts = src

	// A failure leaves the question open: the sum is typed as before.
	src.err = receiptfetch.ErrUnavailable
	d = s.say(s.tg, link, false)
	fetch := d.data(cbDraftFetch + ":")
	if len(fetch) != 1 || src.calls.Load() != 0 {
		t.Fatalf("ask: %q %v, %d calls", d.text, d.buttons, src.calls.Load())
	}
	r := s.press(s.tg, fetch[0])
	if r.toast != T("uz", msgReceiptFetchFailed) || r.edited {
		t.Fatalf("failed fetch: %+v", r)
	}
	src.err = &receiptfetch.LimitError{RetryAfter: time.Minute}
	if r = s.press(s.tg, fetch[0]); r.toast != T("uz", msgReceiptFetchBusy) {
		t.Fatalf("limited: %+v", r)
	}
	if r := s.say(s.tg, "1000", false); !strings.Contains(r.text, "<b>1 000 soʻm</b>") {
		t.Fatalf("the sum after a failed fetch: %q", r.text)
	}
	if s.count("") != 0 {
		t.Fatal("written without Saqlash")
	}

	// A new receipt: the press fills the draft.
	src.err = nil
	link2 := strings.Replace(link, "r=123", "r=124", 1)
	d = s.say(s.tg, link2, false)
	r = s.press(s.tg, d.data(cbDraftFetch + ":")[0])
	mustContain(t, r.text, "➖ Chiqim: <b>216 067 soʻm</b>", "🏪 SINOV SAVDO", "🛒 Chekda 2 ta mahsulot", "👛 Hisobni tanlang")
	if r.toast != T("uz", msgReceiptFetched) || !r.edited {
		t.Fatalf("fetched: %+v", r)
	}
	if _, st := s.bot.money.Dialogs.Get(s.tg); st == dialogOpen {
		t.Fatal("the question about the sum stays open")
	}
	// A second press is stale (nothing is fetched twice).
	calls := src.calls.Load()
	if again := s.press(s.tg, d.data(cbDraftFetch + ":")[0]); again.toast != T("uz", msgStaleButton) || src.calls.Load() != calls {
		t.Fatalf("second press: %+v", again)
	}
	var cashBtn string
	for _, b := range r.data("sb:") {
		if strings.HasSuffix(b, ":"+id64(s.cash)) {
			cashBtn = b
		}
	}
	r = s.press(s.tg, cashBtn)
	r = s.press(s.tg, r.data("ss:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi", "<b>216 067 soʻm</b>")
	tx := s.lastTx()
	if n := s.count(" AND id = $2 AND amount_minor = 21606700 AND note = 'SINOV SAVDO' AND receipt_ref = $3", tx,
		"ZZ000000000001:124:20261115143205:100200300400"); n != 1 {
		t.Fatal("the fetched receipt was not recorded as shown")
	}
	if n := dbScalar(t, s.st, "SELECT count(*) FROM receipt_items WHERE transaction_id = $1 AND household_id = $2", tx, s.hh); n != 2 {
		t.Fatalf("%d lines stored", n)
	}
	// The shop is not taught as a phrase.
	if n := dbScalar(t, s.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND phrase ILIKE '%sinov%'", s.hh); n != 0 {
		t.Fatalf("%d phrases learned", n)
	}

	// Lines that do not explain the receipt's total are not kept: the total is.
	src.page.Items[1].TotalMinor = 1_000_000
	d = s.say(s.tg, strings.Replace(link, "r=123", "r=125", 1), false)
	r = s.press(s.tg, d.data(cbDraftFetch + ":")[0])
	mustContain(t, r.text, "➖ Chiqim: <b>216 067 soʻm</b>")
	if strings.Contains(r.text, "🛒") {
		t.Fatalf("lines offered although they do not add up: %q", r.text)
	}
	for _, b := range r.data("sb:") {
		if strings.HasSuffix(b, ":"+id64(s.cash)) {
			r = s.press(s.tg, b)
		}
	}
	r = s.press(s.tg, r.data("ss:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi")
	if n := dbScalar(t, s.st, "SELECT count(*) FROM receipt_items WHERE transaction_id = $1", s.lastTx()); n != 0 {
		t.Fatalf("%d lines stored for a receipt whose lines do not add up", n)
	}
	// Nothing of the receipt reached the log.
	for _, secret := range []string{"ZZ000000000001", "100200300400", "SINOV"} {
		if strings.Contains(s.logText(), secret) {
			t.Fatalf("log leaks %q", secret)
		}
	}
}
