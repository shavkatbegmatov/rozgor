package bot

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// Reports that grow with data stay within one Telegram message (4096 UTF-16
// code units) — a longer one is refused and nothing is sent — and say how
// much was left out.
func TestReportsFitOneMessage(t *testing.T) {
	f := newFamily(t) // today: 15 November 2026
	lent, borrowed := ledger.DebtLent, ledger.DebtBorrowed
	// Long names and titles, with characters outside the BMP (two UTF-16
	// units each).
	long := strings.Repeat("🏦", 40) + strings.Repeat("Ш", 40)
	title := strings.Repeat("&", 120) // escaped to &amp;: 5 bytes each in the source
	var someDebt int64
	for i := range 60 {
		cp := f.w.counterparty(f.hh, long[:len(long)-2*(i%5)])
		dir := &lent
		if i%2 == 1 {
			dir = &borrowed
		}
		someDebt = f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: dir, CounterpartyID: &cp, Currency: "UZS",
			Title: title, BalanceMinor: int64(1_000_000 + i), DueOn: ptr("2026-12-01"),
			PlanAmountMinor: ptr(int64(500_000)), PlanDay: ptr(int32(5))})
	}
	for i := range 30 {
		m := f.w.join(f.w.user(int64(7000+i)), f.hh, "Bizning uy", "adult")
		f.w.name(f.hh, m, long)
		f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtInternal, MemberAID: &f.member, MemberBID: &m, Currency: "UZS", BalanceMinor: 100})
	}
	r := f.send("/qarz")
	checkFits(t, "/qarz", r.Text)
	mustContain(t, r.Text, "<b>Bizga qarzdor</b>", "<b>Biz qarzdormiz</b>", "<b>Oila ichida</b>", "… va yana ")
	if strings.Count(r.Text, "Jami:") != 2 {
		t.Fatalf("/qarz lost a group total:\n%s", r.Text)
	}

	// /bugun: many entries with long notes and categories.
	food := f.w.cat(f.hh, "food")
	for i := range 80 {
		f.w.tx(f.hh, ledger.Transaction{Type: ledger.TypeExpense, AmountMinor: int64(100 + i), Currency: "UZS", AccountID: &f.cash,
			CategoryID: &food, OccurredAt: time.Date(2026, 11, 15, 5, 0, i, 0, time.UTC), Note: strings.Repeat("😀", 60)})
	}
	for i := range 40 {
		f.w.tx(f.hh, ledger.Transaction{Type: ledger.TypeDebtOut, AmountMinor: int64(100 + i), Currency: "UZS", AccountID: &f.cash,
			DebtID: &someDebt, OccurredAt: time.Date(2026, 11, 15, 6, 0, i, 0, time.UTC), Note: strings.Repeat("😀", 60)})
	}
	r = f.send("/bugun")
	checkFits(t, "/bugun", r.Text)
	mustContain(t, r.Text, "Xarajat: ", "<b>Qarz harakatlari</b>", "… va yana ")

	// /balans: a hundred accounts with long names.
	for i := range 100 {
		f.w.account(f.hh, &f.member, strings.Repeat("Hisob🏦", 9)+strconv.Itoa(i), "cash", "UZS")
	}
	r = f.send("/balans")
	checkFits(t, "/balans", r.Text)
	mustContain(t, r.Text, "… va yana ")
}

func checkFits(t *testing.T, what, text string) {
	t.Helper()
	if n := utf16Len(text); n > maxMessageUnits || n == 0 {
		t.Fatalf("%s is %d UTF-16 units:\n%s", what, n, text)
	}
}

func TestCapText(t *testing.T) {
	short := "a\nb"
	if capText(short) != short {
		t.Fatal("short text changed")
	}
	line := strings.Repeat("😀", 1000) // 2000 units
	got := capText(line + "\n" + line + "\n" + line)
	if utf16Len(got) > maxMessageUnits || !strings.HasSuffix(got, "\n…") || strings.Count(got, "😀") != 2000 {
		t.Fatalf("capText: %d units, %d emoji", utf16Len(got), strings.Count(got, "😀"))
	}
	if utf16Len("a😀é") != 4 {
		t.Fatal("utf16Len")
	}
}

func TestArchivedErrorTexts(t *testing.T) {
	for field, key := range map[string]string{
		"accountId": msgArchivedAccount, "toAccountId": msgArchivedAccount, "categoryId": msgArchivedCategory,
		"debtId": msgArchivedDebt, "parentId": msgArchived,
	} {
		got, ok := ledgerErrorText("uz", access.Archived(field))
		if !ok || got != T("uz", key) {
			t.Errorf("%s: %q", field, got)
		}
	}
	if got, _ := ledgerErrorText("uz", access.ErrArchived); got != T("uz", msgArchived) {
		t.Errorf("bare: %q", got)
	}
}
