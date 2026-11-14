package bot

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "bot")) }

var dbTgSeq atomic.Int64

func init() { dbTgSeq.Store(9_100_000) }

// dbFx is a real household (seeded like household creation) whose owner talks
// to the bot through the real ledger service and DBData.
type dbFx struct {
	t      *testing.T
	st     *store.Store
	svc    *ledger.Service
	m      *Money
	tg     int64
	user   int64
	hh     int64
	member int64
	cash   int64
	cats   map[string]int64
	msg    int
}

func dbScalar(t *testing.T, st *store.Store, sql string, args ...any) int64 {
	t.Helper()
	var v int64
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// clockAt is a fixed clock shared by the bot and the ledger.
func clockAt(s string) func() time.Time {
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return func() time.Time { return tm }
}

func newDBFx(t *testing.T, now func() time.Time) *dbFx {
	t.Helper()
	st := testdb.Store(t)
	f := &dbFx{t: t, st: st, svc: &ledger.Service{Store: st, Now: now}, cats: map[string]int64{}}
	f.m = &Money{Data: &DBData{Store: st}, Ledger: f.svc, Now: now}
	f.tg = dbTgSeq.Add(1)
	f.user = dbScalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'U') RETURNING id", f.tg)
	f.hh = dbScalar(t, st, "INSERT INTO households (name, created_by) VALUES ('Uy', $1) RETURNING id", f.user)
	f.member = dbScalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ega') RETURNING id", f.hh, f.user)
	if _, err := st.Pool.Exec(context.Background(), "SELECT seed_household_defaults($1, $2)", f.hh, f.member); err != nil {
		t.Fatal(err)
	}
	f.cash = dbScalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, f.member)
	rows, err := st.Pool.Query(context.Background(), "SELECT system_key, id FROM categories WHERE household_id = $1", f.hh)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var id int64
		if err := rows.Scan(&k, &id); err != nil {
			t.Fatal(err)
		}
		f.cats[k] = id
	}
	return f
}

func (f *dbFx) send(text string) reply {
	f.t.Helper()
	f.msg++
	r, ok, err := f.m.Message(context.Background(), Incoming{
		ChatID: f.tg, ChatType: "private", MessageID: f.msg, From: auth.TelegramUser{ID: f.tg}, Text: text,
	})
	if err != nil || !ok {
		f.t.Fatalf("%q: ok=%v err=%v", text, ok, err)
	}
	return r
}

func (f *dbFx) press(data string) callbackResult {
	f.t.Helper()
	res, ok, err := f.m.Callback(context.Background(), Callback{From: auth.TelegramUser{ID: f.tg}, Data: data})
	if err != nil || !ok {
		f.t.Fatalf("%q: ok=%v err=%v", data, ok, err)
	}
	return res
}

// lastTx is the household's newest transaction id.
func (f *dbFx) lastTx() int64 {
	return dbScalar(f.t, f.st, "SELECT id FROM transactions WHERE household_id = $1 ORDER BY id DESC LIMIT 1", f.hh)
}

func (f *dbFx) balance(acc int64) int64 {
	a, err := f.svc.GetAccount(context.Background(), f.user, f.hh, acc)
	if err != nil {
		f.t.Fatal(err)
	}
	return a.BalanceMinor
}

func (f *dbFx) expect(what string, want map[int64]int64) {
	f.t.Helper()
	for acc, w := range want {
		if got := f.balance(acc); got != w {
			f.t.Fatalf("%s: account %d balance %d, want %d", what, acc, got, w)
		}
	}
	if n := dbScalar(f.t, f.st, `SELECT count(*) FROM (SELECT transaction_id, currency FROM postings
		WHERE household_id = $1 GROUP BY 1, 2 HAVING SUM(amount_minor) <> 0) x`, f.hh); n != 0 {
		f.t.Fatalf("%s: unbalanced postings", what)
	}
}

func id64(v int64) string { return strconv.FormatInt(v, 10) }

func TestDBRecordCorrectDelete(t *testing.T) {
	f := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	ctx := context.Background()
	humo, err := f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: "Humo", Type: "card", CardLast4: ptr("1234"), OpeningBalanceMinor: 100_000_000})
	if err != nil {
		t.Fatal(err)
	}

	r := f.send("bozor 150 naqd")
	tx := f.lastTx()
	id := ref(f.hh, tx)
	mustContain(t, r.Text, "<b>150 soʻm</b>", "Atigi 150 soʻm", "🏷 Oziq-ovqat", "👛 Naqd pul", "Bugun jami xarajat: 150 soʻm")
	if src := dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE id = $1 AND source = 'bot' AND client_id IS NOT NULL AND note = 'bozor'", tx); src != 1 {
		t.Fatal("not recorded as a bot entry with a client id")
	}
	f.expect("recorded", map[int64]int64{f.cash: -15_000, humo.ID: 100_000_000})

	// Change category: teaches "bozor".
	if p := f.press("tc:" + id + ":0"); p.Edit == nil || !strings.Contains(strings.Join(buttons(*p.Edit), " "), "Bolalar") {
		t.Fatalf("picker: %+v", p)
	}
	res := f.press("ts:" + id + ":" + id64(f.cats["kids"]))
	mustContain(t, res.Edit.Text, "🏷 Bolalar")
	if got := dbScalar(t, f.st, "SELECT category_id FROM transactions WHERE id = $1", tx); got != f.cats["kids"] {
		t.Fatalf("category %d", got)
	}
	if n := dbScalar(t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND phrase = 'bozor' AND category_id = $2 AND hits = 1", f.hh, f.cats["kids"]); n != 1 {
		t.Fatal("phrase not taught")
	}
	f.expect("category changed", map[int64]int64{f.cash: -15_000, humo.ID: 100_000_000})

	// Change account.
	res = f.press("ta:" + id)
	mustContain(t, strings.Join(buttons(*res.Edit), " "), "Humo ·1234|tb:"+id+":"+id64(humo.ID))
	res = f.press("tb:" + id + ":" + id64(humo.ID))
	mustContain(t, res.Edit.Text, "👛 Humo ·1234")
	f.expect("account changed", map[int64]int64{f.cash: 0, humo.ID: 100_000_000 - 15_000})

	// Multiply by 1000.
	res = f.press("tx:" + id)
	mustContain(t, res.Edit.Text, "<b>150 000 soʻm</b>", "Bugun jami xarajat: 150 000 soʻm")
	f.expect("multiplied", map[int64]int64{f.cash: 0, humo.ID: 100_000_000 - 15_000_000})

	// Delete, after confirmation.
	f.press("td:" + id)
	f.expect("delete asked", map[int64]int64{humo.ID: 100_000_000 - 15_000_000})
	res = f.press("ty:" + id)
	mustContain(t, res.Edit.Text, "Yozuv oʻchirildi: 150 000 soʻm · Bolalar.")
	f.expect("deleted", map[int64]int64{f.cash: 0, humo.ID: 100_000_000})
	if res = f.press("ty:" + id); res.Toast != T("uz", msgTxNotFound) {
		t.Fatalf("second delete: %+v", res)
	}

	// The taught phrase is used (and counted) next time.
	r = f.send("Bozor 20 ming")
	mustContain(t, r.Text, "🏷 Bolalar")
	if n := dbScalar(t, f.st, "SELECT hits FROM entry_aliases WHERE household_id = $1 AND phrase = 'bozor'", f.hh); n != 2 {
		t.Fatalf("hits %d", n)
	}

	// The last-used account comes from the bot's history.
	f.send("taksi 25 ming karta")
	f.send("non 5 ming")
	if got := dbScalar(t, f.st, "SELECT account_id FROM transactions WHERE household_id = $1 ORDER BY id DESC LIMIT 1", f.hh); got != humo.ID {
		t.Fatalf("last-used account: %d", got)
	}

	// A redelivered update records nothing new.
	before := dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh)
	in := Incoming{ChatID: f.tg, ChatType: "private", MessageID: f.msg, From: auth.TelegramUser{ID: f.tg}, Text: "non 5 ming"}
	if _, _, err := f.m.Message(ctx, in); err != nil {
		t.Fatal(err)
	}
	if after := dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh); after != before {
		t.Fatalf("redelivery recorded again: %d → %d", before, after)
	}

	// A currency the household has no account for records nothing.
	r = f.send("100$ sovgʻa")
	mustContain(t, r.Text, "USD hisobi yoʻq")
	if after := dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh); after != before {
		t.Fatal("recorded without a USD account")
	}
}

func TestDBOtherHouseholdIsUntouchable(t *testing.T) {
	a := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	b := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	a.send("150 ming bozor")
	b.send("90 ming dorixona")
	mine, theirs := a.lastTx(), b.lastTx()
	theirCat := dbScalar(t, b.st, "SELECT category_id FROM transactions WHERE id = $1", theirs)

	crafted := []string{
		"tv:" + ref(b.hh, theirs),
		"tc:" + ref(b.hh, theirs) + ":0",
		"ts:" + ref(b.hh, theirs) + ":" + id64(b.cats["kids"]),
		"ta:" + ref(b.hh, theirs),
		"tb:" + ref(b.hh, theirs) + ":" + id64(b.cash),
		"td:" + ref(b.hh, theirs),
		"ty:" + ref(b.hh, theirs),
		"tx:" + ref(b.hh, theirs),
		// my household id with their transaction id
		"ty:" + ref(a.hh, theirs),
		"ts:" + ref(a.hh, theirs) + ":" + id64(a.cats["kids"]),
	}
	for _, d := range crafted {
		if res := a.press(d); res.Toast != T("uz", msgTxNotFound) {
			t.Errorf("%s: %+v", d, res)
		}
	}
	// My transaction with their category or their account.
	if res := a.press("ts:" + ref(a.hh, mine) + ":" + id64(b.cats["kids"])); res.Toast != T("uz", msgTxNotFound) {
		t.Errorf("foreign category: %+v", res)
	}
	if res := a.press("tb:" + ref(a.hh, mine) + ":" + id64(b.cash)); res.Toast != T("uz", msgStaleButton) {
		t.Errorf("foreign account: %+v", res)
	}
	if res := a.press("hh:" + id64(b.hh) + ":0"); res.Edit == nil || res.Edit.Text != T("uz", msgHouseholdGone) {
		t.Errorf("foreign household: %+v", res)
	}
	if n := dbScalar(t, a.st, "SELECT count(*) FROM transactions WHERE id = $1 AND category_id = $2 AND account_id = $3 AND amount_minor = 9000000",
		theirs, theirCat, b.cash); n != 1 {
		t.Fatal("their transaction changed")
	}
	if n := dbScalar(t, a.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", b.hh); n != 0 {
		t.Fatal("their household learnt a phrase")
	}
	if b.balance(b.cash) != -9_000_000 {
		t.Fatal("their balance changed")
	}

	// A viewer of a household cannot record or correct through the bot.
	viewer := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	if _, err := a.st.Pool.Exec(context.Background(),
		"INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Boshqa')", viewer.hh, a.user); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.Pool.Exec(context.Background(),
		"UPDATE memberships SET role = 'viewer' WHERE id = $1", viewer.member); err != nil {
		t.Fatal(err)
	}
	r := viewer.send("150 ming bozor")
	mustContain(t, r.Text, "rolingiz — kuzatuvchi")
	if n := dbScalar(t, a.st, "SELECT count(*) FROM transactions WHERE household_id = $1", viewer.hh); n != 0 {
		t.Fatal("viewer recorded")
	}
}

func TestDBDefaultHousehold(t *testing.T) {
	f := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	ctx := context.Background()
	other := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	// f joins other's household as an adult, with an own cash account.
	m2 := dbScalar(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'A') RETURNING id", other.hh, f.user)
	if _, err := f.st.Pool.Exec(ctx, "SELECT seed_member_defaults($1, $2)", other.hh, m2); err != nil {
		t.Fatal(err)
	}
	r := f.send("150 ming bozor")
	mustContain(t, r.Text, "Qaysi xonadonga yozay?")
	res := f.press("hh:" + id64(other.hh) + ":0")
	mustContain(t, res.Edit.Text, "Endi yozuvlar «Uy» xonadoniga tushadi")
	if d := dbScalar(t, f.st, "SELECT COALESCE(default_household_id, 0) FROM users WHERE id = $1", f.user); d != other.hh {
		t.Fatalf("default %d", d)
	}
	f.send("150 ming bozor")
	if n := dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", other.hh); n != 1 {
		t.Fatal("entry not in the default household")
	}

	// Leaving the default household clears it.
	hs := &household.Service{Store: f.st}
	if err := hs.RemoveMember(ctx, f.user, other.hh, m2); err != nil {
		t.Fatal(err)
	}
	if d := dbScalar(t, f.st, "SELECT COALESCE(default_household_id, 0) FROM users WHERE id = $1", f.user); d != 0 {
		t.Fatalf("default not cleared on leave: %d", d)
	}
	// A stale default (removed by the owner, so not cleared) is cleared by the bot.
	m3 := dbScalar(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'A') RETURNING id", other.hh, f.user)
	if _, err := f.st.Pool.Exec(ctx, "UPDATE users SET default_household_id = $1 WHERE id = $2", other.hh, f.user); err != nil {
		t.Fatal(err)
	}
	if err := hs.RemoveMember(ctx, other.user, other.hh, m3); err != nil {
		t.Fatal(err)
	}
	f.send("20 ming taksi")
	if d := dbScalar(t, f.st, "SELECT COALESCE(default_household_id, 0) FROM users WHERE id = $1", f.user); d != 0 {
		t.Fatalf("stale default kept: %d", d)
	}
	if n := dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh); n != 1 {
		t.Fatal("entry not in the only household left")
	}
	// Leaving a household that is not the default keeps the default.
	m4 := dbScalar(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'A') RETURNING id", other.hh, f.user)
	if _, err := f.st.Pool.Exec(ctx, "UPDATE users SET default_household_id = $1 WHERE id = $2", f.hh, f.user); err != nil {
		t.Fatal(err)
	}
	if err := hs.RemoveMember(ctx, f.user, other.hh, m4); err != nil {
		t.Fatal(err)
	}
	if d := dbScalar(t, f.st, "SELECT COALESCE(default_household_id, 0) FROM users WHERE id = $1", f.user); d != f.hh {
		t.Fatalf("unrelated default cleared: %d", d)
	}
}

func TestDBReports(t *testing.T) {
	// 12:00 on 15 November 2026 in Tashkent (UTC+5).
	f := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	ctx := context.Background()
	usd, err := f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: "Dollar", Type: "cash", Currency: "USD", OwnerMemberID: &f.member, OpeningBalanceMinor: 50_000})
	if err != nil {
		t.Fatal(err)
	}
	shared, err := f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: "Uy kassasi", Type: "cash", OpeningBalanceMinor: 1_000_000_00})
	if err != nil {
		t.Fatal(err)
	}
	add := func(typ string, amount, acc int64, cat, at, note string) {
		t.Helper()
		tm, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
			Type: typ, AmountMinor: amount, AccountID: acc, CategoryID: f.cats[cat], OccurredAt: &tm, Note: note,
		}); err != nil {
			t.Fatal(err)
		}
	}
	add("expense", 30_000_00, f.cash, "food", "2026-10-31T23:59:00+05:00", "oktyabr")      // previous month
	add("expense", 20_000_00, f.cash, "food", "2026-11-01T00:01:00+05:00", "noyabr boshi") // this month
	add("expense", 100_000_00, f.cash, "food", "2026-11-14T23:59:00+05:00", "kecha")       // yesterday, a minute before midnight
	add("expense", 50_000_00, f.cash, "transport", "2026-11-15T00:01:00+05:00", "taksi")   // today, a minute after midnight
	add("income", 5_000_000_00, f.cash, "salary", "2026-11-15T09:00:00+05:00", "oylik")
	add("expense", 10_00, usd.ID, "gifts", "2026-11-15T10:00:00+05:00", "")
	add("expense", 1, f.cash, "food", "2026-11-16T00:00:00+05:00", "ertaga") // tomorrow (within the ledger's future window)

	r := f.send("/bugun")
	mustContain(t, r.Text,
		"📅 <b>Bugun, 15-noyabr</b> · «Uy»",
		"➖ 50 000 soʻm · Transport · taksi\n➕ 5 000 000 soʻm · Maosh · oylik\n➖ 10 USD · Sovgʻalar",
		"Xarajat: <b>50 000 soʻm · 10 USD</b>",
		"Daromad: <b>5 000 000 soʻm</b>")
	for _, absent := range []string{"kecha", "ertaga", "100 000"} {
		if strings.Contains(r.Text, absent) {
			t.Errorf("/bugun includes %q:\n%s", absent, r.Text)
		}
	}

	r = f.send("/oy")
	mustContain(t, r.Text,
		"📊 <b>Shu oy: 1–15-noyabr</b> · «Uy»",
		"Xarajat: <b>170 000,01 soʻm · 10 USD</b>",
		"Daromad: <b>5 000 000 soʻm</b>",
		"<b>Eng koʻp xarajat (soʻm)</b>\n1. Oziq-ovqat — 120 000,01 soʻm (71%)\n2. Transport — 50 000 soʻm (29%)",
		"<b>Eng koʻp xarajat (USD)</b>\n1. Sovgʻalar — 10 USD (100%)")
	if strings.Contains(r.Text, "150 000") {
		t.Errorf("/oy includes October:\n%s", r.Text)
	}

	r = f.send("/balans")
	// cash: −30 000 −20 000 −100 000 −50 000 +5 000 000 −0,01
	mustContain(t, r.Text,
		"💰 <b>Balans</b> · «Uy»",
		"<b>Mening hisoblarim</b>\n• Naqd pul: 4 799 999,99 soʻm\n• Dollar: 490 USD",
		"<b>Umumiy hisoblar</b>\n• Uy kassasi: 1 000 000 soʻm",
		"<b>Jami</b>\n<b>5 799 999,99 soʻm</b>\n<b>490 USD</b>")

	// "today" follows the household's time zone.
	if _, err := f.st.Pool.Exec(ctx, "UPDATE households SET timezone = 'UTC' WHERE id = $1", f.hh); err != nil {
		t.Fatal(err)
	}
	r = f.send("/bugun") // 07:00 UTC on the 15th: the 23:59 and 00:01 Tashkent entries are both on the 14th in UTC
	if strings.Contains(r.Text, "taksi") || !strings.Contains(r.Text, "oylik") {
		t.Errorf("UTC household today:\n%s", r.Text)
	}
	_ = shared
}

func TestDBCategorySortBeforeCatchAll(t *testing.T) {
	f := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	ctx := context.Background()
	c1, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Uy hayvonlari"})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "income", Name: "Ijara"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Mushuk", ParentID: &c1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if c1.SortOrder != 190 || c2.SortOrder != 50 || child.SortOrder != 10 {
		t.Fatalf("sort orders %d %d %d", c1.SortOrder, c2.SortOrder, child.SortOrder)
	}
	cats, err := f.svc.ListCategories(ctx, f.user, f.hh, false)
	if err != nil {
		t.Fatal(err)
	}
	pos := map[int64]int{}
	for i, c := range cats {
		pos[c.ID] = i
	}
	if pos[c1.ID] > pos[f.cats["other_expense"]] || pos[c2.ID] > pos[f.cats["other_income"]] {
		t.Fatal("new categories must come before the catch-all")
	}
	// Many categories never pass the catch-all.
	for i := range 85 {
		c, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "K" + strconv.Itoa(i)})
		if err != nil {
			t.Fatal(err)
		}
		if c.SortOrder >= 990 {
			t.Fatalf("category %d got sort order %d", i, c.SortOrder)
		}
	}
}

func ptr[T any](v T) *T { return &v }
