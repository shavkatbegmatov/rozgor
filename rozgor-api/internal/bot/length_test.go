package bot

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Reports that grow with data stay within one Telegram message (4096 UTF-16
// code units) — a longer one is refused and nothing is sent — and say how
// much was left out; in every language (Russian texts are longer, Cyrillic
// letters are one unit like Latin ones).
func TestReportsFitOneMessage(t *testing.T) {
	for _, locale := range i18n.Locales {
		t.Run(locale, func(t *testing.T) { reportsFitOneMessage(t, locale) })
	}
}

func reportsFitOneMessage(t *testing.T, locale string) {
	f := newFamily(t) // today: 15 November 2026
	f.w.users[f.tg].Locale = locale
	// prefix is a catalog text up to its first argument ("… va yana ", "Jami: ").
	prefix := func(key string) string {
		s, _ := i18n.Lookup(catalog, locale, key)
		return s[:strings.Index(s, "%")]
	}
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
	mustContain(t, r.Text, T(locale, msgDebtsOwedToUs), T(locale, msgDebtsWeOwe), T(locale, msgDebtsFamily), prefix(msgMoreEntries))
	if strings.Count(r.Text, prefix(msgDebtsTotal)) != 2 {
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
	mustContain(t, r.Text, prefix(msgExpenseTotal), T(locale, msgTodayDebtsTitle), prefix(msgMoreEntries))

	// /balans: a hundred accounts with long names.
	for i := range 100 {
		f.w.account(f.hh, &f.member, strings.Repeat("Hisob🏦", 9)+strconv.Itoa(i), "cash", "UZS")
	}
	r = f.send("/balans")
	checkFits(t, "/balans", r.Text)
	mustContain(t, r.Text, prefix(msgMoreEntries))
}

// A list of typed lines (entry_lists.go) at its worst — 25 entries with long
// notes and names, each on its own account, linked and dated, and a block of
// unreadable lines — shortens its lines to stay one message and still shows
// every entry; even made of characters escaping to five bytes, it is sent.
func TestEntryListFitsOneMessage(t *testing.T) {
	for _, locale := range i18n.Locales {
		t.Run(locale, func(t *testing.T) { entryListFits(t, locale) })
	}
}

func entryListFits(t *testing.T, locale string) {
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	c := &Money{Now: func() time.Time { return now }}
	long := strings.Repeat("🏦", 30) + strings.Repeat("Ш", 30) // the 60-rune limit of names
	m := Membership{HouseholdID: 1, MemberID: 1, Role: "owner", Timezone: "Asia/Tashkent", BaseCurrency: "UZS",
		HouseholdName: strings.Repeat("🏠", 50) + strings.Repeat("&", 50)}
	accs := []ledger.Account{{ID: 10, Name: long, Currency: "UZS"}, {ID: 11, Name: long, Currency: "UZS"}}
	key := "utilities"
	cats := []ledger.Category{{ID: 20, Kind: "expense", Name: long, SystemKey: &key}}
	svc := &utility.UtilityService{ID: 30, Kind: "electricity", Name: long}
	d := smartDraft{kind: draftLines, hh: 1, token: 7, dropped: 9}
	at := now.AddDate(0, 0, -2)
	for i := range quickentry.MaxLines {
		it := batchItem{draft: smartDraft{kind: draftTyped, hh: 1, typ: ledger.TypeExpense, amount: 999_999_999_999_00, currency: "UZS",
			accountID: int64(10 + i%2), categoryID: 20, note: strings.Repeat("😀", 200), occurredAt: &at, link: svc, small: true}}
		if i%5 == 4 {
			it.tx = 1 // found recorded
		}
		d.batch = append(d.batch, it)
	}
	for range 3 {
		d.unread = append(d.unread, clip(strings.Repeat("&", 100), unreadRunes))
	}
	text := c.batchView(locale, m, d, accs, cats).Text
	checkFits(t, "a list of typed lines", text)
	mustContain(t, text, "\n1. ", "\n25. ", "🔗", "👛", "❗", T(locale, msgLinesHintOpen))

	amp := strings.Repeat("&", 60)
	accs[0].Name, accs[1].Name, cats[0].Name, svc.Name = amp, amp, amp, amp
	for i := range d.batch {
		d.batch[i].draft.note = amp
	}
	checkFits(t, "a list of escaped names", c.batchView(locale, m, d, accs, cats).Text)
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
