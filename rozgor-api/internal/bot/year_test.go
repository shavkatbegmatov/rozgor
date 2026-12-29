package bot

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// yearMonths are twelve months of y with amounts in the given months (1–12).
func yearMonths(y string, expense map[int]int64) []planning.YearMonth {
	out := make([]planning.YearMonth, 12)
	for i := range out {
		out[i] = planning.YearMonth{Month: y + "-" + []string{"01", "02", "03", "04", "05", "06", "07", "08", "09", "10", "11", "12"}[i], ExpenseMinor: expense[i+1]}
	}
	return out
}

// yearFixture is the fake clock's year so far (to 15 November 2026): soʻm
// with income, dollars without; a note on every biggest expense (never
// shown), a member without expense (not listed).
func yearFixture(e *env) {
	pw := e.w.plan()
	food, transport := e.w.cat(e.hh, "food"), e.w.cat(e.hh, "transport")
	e.w.name(e.hh, e.member, "Ota")
	e.w.name(e.hh, 1, "Zuhra <i>")
	e.w.name(e.hh, 3, "Bola")
	note := "maxfiy izoh"
	saved := 20
	at := func(month time.Month, day int) time.Time { return time.Date(2026, month, day, 19, 30, 0, 0, time.UTC) } // the next day in Tashkent
	pw.years[e.hh] = planning.YearSummary{
		ThroughDate: "2026-11-15", PrevThroughDate: "2025-11-15", PrevRecorded: true, Days: 319, EntryDays: 210, TransactionCount: 1240,
		Currencies: []planning.YearCurrency{
			{
				Currency: "USD", ExpenseMinor: 500_00, Months: yearMonths("2026", map[int]int64{2: 200_00, 7: 300_00}),
				Categories: []planning.YearCategory{{CategoryID: food, AmountMinor: 500_00, Percent: 100, Count: 3}},
				Biggest:    []planning.YearExpense{{TransactionID: 50, OccurredAt: at(time.July, 1), AmountMinor: 300_00, CategoryID: food, MemberID: 1, Note: &note}},
				Members:    []planning.YearMember{{MemberID: 1, ExpenseMinor: 500_00}},
			},
			{
				Currency: "UZS", ExpenseMinor: 40_000_000_00, IncomeMinor: 50_000_000_00, SavedMinor: 10_000_000_00, SavedPercent: &saved,
				PrevExpenseMinor: 35_000_000_00, PrevIncomeMinor: 45_000_000_00,
				Months: yearMonths("2026", map[int]int64{1: 3_000_000_00, 3: 6_000_000_00, 11: 1_000_000_00}),
				Categories: []planning.YearCategory{
					{CategoryID: food, AmountMinor: 20_000_000_00, Percent: 50, PrevAmountMinor: 17_500_000_00, Count: 300},
					{CategoryID: transport, AmountMinor: 6_000_000_00, Percent: 15, PrevAmountMinor: 6_500_000_00, Count: 40},
					{CategoryID: 999_999, AmountMinor: 1_000_000_00, Percent: 2, Count: 1},
				},
				Biggest: []planning.YearExpense{
					{TransactionID: 10, OccurredAt: at(time.May, 9), AmountMinor: 5_000_000_00, CategoryID: transport, MemberID: e.member, Note: &note},
					{TransactionID: 11, OccurredAt: at(time.March, 7), AmountMinor: 3_000_000_00, CategoryID: food, MemberID: 1, Note: &note},
					{TransactionID: 12, OccurredAt: at(time.January, 1), AmountMinor: 2_000_000_00, CategoryID: food, MemberID: 1},
					{TransactionID: 13, OccurredAt: at(time.June, 1), AmountMinor: 1_500_000_00, CategoryID: food, MemberID: 1},
				},
				Members: []planning.YearMember{
					{MemberID: e.member, ExpenseMinor: 30_000_000_00, IncomeMinor: 50_000_000_00},
					{MemberID: 1, ExpenseMinor: 10_000_000_00},
					{MemberID: 3, IncomeMinor: 1},
				},
			},
		},
	}
}

// The head every /yil of the fixture's year so far has.
var yearHead = []string{
	"📅 <b>2026-yil: 1-yanvar – 15-noyabr</b> · «Bizning uy»",
	"Xarajat: <b>40 000 000 soʻm · 500 USD</b>", "Daromad: <b>50 000 000 soʻm</b>",
	"💰 Jamgʻarildi: <b>10 000 000 soʻm</b> — daromadning 20%\n" +
		"📈 Xarajat 2025-yilning shu davridagidan 14% koʻp (35 000 000 soʻm)\n" +
		"📅 Eng koʻp sarflangan oy: mart — 6 000 000 soʻm\n\n" +
		"<b>Eng koʻp xarajat (soʻm)</b> · 2025-yilning shu davriga nisbatan\n" +
		"1. Oziq-ovqat — 20 000 000 soʻm (50%) · +14%\n" +
		"2. Transport — 6 000 000 soʻm (15%) · −7%\n" +
		"3. Toifa — 1 000 000 soʻm (2%) · yangi\n\n" +
		"📈 2025-yilning shu davrida xarajat yozilmagan edi (USD)\n" +
		"📅 Eng koʻp sarflangan oy: iyul — 300 USD\n\n" +
		"<b>Eng koʻp xarajat (USD)</b> · 2025-yilning shu davriga nisbatan\n" +
		"1. Oziq-ovqat — 500 USD (100%) · yangi",
	"✍️ 210 kunda yozuv · 1 240 ta amal",
}

const yearBiggest = "<b>Eng katta bir martalik xarajatlar (soʻm)</b>\n" +
	"• Transport — 5 000 000 soʻm, 10-may\n• Oziq-ovqat — 3 000 000 soʻm, 8-mart\n• Oziq-ovqat — 2 000 000 soʻm, 2-yanvar\n\n" +
	"<b>Eng katta bir martalik xarajatlar (USD)</b>\n• Oziq-ovqat — 300 USD, 2-iyul"

const yearMembersSection = "<b>Kim qancha sarfladi</b>\n• Ota: 30 000 000 soʻm\n• Zuhra &lt;i&gt;: 10 000 000 soʻm · 500 USD"

// notInYear: a note, the member without expense, the fourth biggest expense.
func notInYear(t *testing.T, text string) {
	t.Helper()
	for _, s := range []string{"maxfiy", "Bola", "1 500 000"} {
		if strings.Contains(text, s) {
			t.Fatalf("%q shown:\n%s", s, text)
		}
	}
}

func TestYearCommand(t *testing.T) {
	e := planEnv(t)
	yearFixture(e)
	pw := e.w.plan()

	r := e.send("/yil")
	if !r.HTML || r.Markup != nil {
		t.Fatalf("/yil: %+v", r)
	}
	mustContain(t, r.Text, append(yearHead, yearBiggest, yearMembersSection)...)
	if !strings.HasSuffix(r.Text, "\n\n"+yearMembersSection+"\n\n✍️ 210 kunda yozuv · 1 240 ta amal") {
		t.Fatalf("order:\n%s", r.Text)
	}
	notInYear(t, r.Text)
	if strings.Contains(r.Text, "muborak") {
		t.Fatal("a new-year wish in /yil")
	}
	if pw.yearCalls[len(pw.yearCalls)-1] != 2026 {
		t.Fatalf("asked for %v", pw.yearCalls)
	}
	showText(t, "/yil", r.Text)

	// Another year, over: compared with the whole year before.
	s := pw.years[e.hh]
	s.Complete, s.ThroughDate, s.PrevThroughDate = true, "2025-12-31", "2024-12-31"
	pw.years[e.hh] = s
	r = e.send("/year 2025")
	mustContain(t, r.Text, "🎆 <b>2025-yil yakuni</b> · «Bizning uy»", "📈 Xarajat 2024-yildagidan 14% koʻp (35 000 000 soʻm)",
		"📈 2024-yilda xarajat yozilmagan edi (USD)", "<b>Eng koʻp xarajat (soʻm)</b> · 2024-yilga nisbatan\n1. Oziq-ovqat")
	if pw.yearCalls[len(pw.yearCalls)-1] != 2025 {
		t.Fatalf("asked for %v", pw.yearCalls)
	}
	showText(t, "/yil 2025", r.Text)

	// Not a year the service takes: one usage line, the service not asked.
	usage := "Yil yakuni: /yil — shu yil, /yil 2025 — oʻsha yil (2000-yildan 2026-yilgacha)."
	for _, arg := range []string{"1999", "2027", "abc", "2025-yil", "-1", "99999999999999999999"} {
		calls := len(pw.yearCalls)
		if r = e.send("/yil " + arg); r.Text != usage {
			t.Fatalf("/yil %s: %q", arg, r.Text)
		}
		if arg == "abc" && len(pw.yearCalls) != calls {
			t.Fatal("asked the service for abc")
		}
	}

	// Spending the same, less, and an overspent year.
	uzs := &s.Currencies[1]
	uzs.ExpenseMinor, uzs.SavedMinor, uzs.SavedPercent = 35_100_000_00, 14_900_000_00, nil // under 1 %: as the year before
	r = e.send("/yil 2025")
	mustContain(t, r.Text, "➖ Xarajat 2024-yildagidek (35 000 000 soʻm)")
	if strings.Contains(r.Text, "Jamgʻarildi") {
		t.Fatalf("saved without a percent:\n%s", r.Text)
	}
	uzs.ExpenseMinor, uzs.IncomeMinor, uzs.SavedMinor = 30_000_000_00, 20_000_000_00, -10_000_000_00
	r = e.send("/yil 2025")
	mustContain(t, r.Text, "🔻 Xarajat daromaddan <b>10 000 000 soʻm</b> koʻp", "📉 Xarajat 2024-yildagidan 14% kam (35 000 000 soʻm)")

	// Nothing recorded (or only zero sums).
	pw.years[e.hh] = planning.YearSummary{ThroughDate: "2026-11-15", Currencies: []planning.YearCurrency{{Currency: "UZS", Months: yearMonths("2026", nil)}}}
	if r = e.send("/yil"); r.Text != "📅 <b>2026-yil: 1-yanvar – 15-noyabr</b> · «Bizning uy»\n\nBu davrda xarajat ham, daromad ham yozilmagan." {
		t.Fatalf("empty: %q", r.Text)
	}
	delete(pw.years, e.hh) // the fake's empty summary: a whole year
	if r = e.send("/yil 2025"); r.Text != "🎆 <b>2025-yil yakuni</b> · «Bizning uy»\n\nBu davrda xarajat ham, daromad ham yozilmagan." {
		t.Fatalf("empty: %q", r.Text)
	}

	// Roles: a viewer reads it, a child gets the friendly line.
	yearFixture(e)
	e.another(9040, e.hh, "viewer")
	e.tg = 9040
	mustContain(t, e.send("/yil").Text, yearHead...)
	e.another(9041, e.hh, "child")
	e.tg = 9041
	if r = e.send("/yil"); r.Text != T("uz", msgChildNotForYou) {
		t.Fatalf("child: %q", r.Text)
	}
}

// A year before that was recorded only in part (or not at all) is not
// compared with: one line says why, and no category carries a change.
func TestYearBeforeNotRecorded(t *testing.T) {
	e := planEnv(t)
	yearFixture(e)
	pw := e.w.plan()
	s := pw.years[e.hh]
	s.PrevRecorded = false
	s.Currencies[0].PrevExpenseMinor = 1_00 // the dollars too: still said once
	pw.years[e.hh] = s
	plain := "<b>Eng koʻp xarajat (soʻm)</b>\n1. Oziq-ovqat — 20 000 000 soʻm (50%)\n2. Transport — 6 000 000 soʻm (15%)\n3. Toifa — 1 000 000 soʻm (2%)\n"
	text := e.send("/yil").Text
	mustContain(t, text, "💰 Jamgʻarildi: <b>10 000 000 soʻm</b> — daromadning 20%\n"+
		"ℹ️ 2025-yilning shu davri toʻliq yozilmagan, shuning uchun solishtirilmadi\n📅 Eng koʻp sarflangan oy: mart", plain)
	check := func(text string) {
		t.Helper()
		if n := strings.Count(text, "ℹ️"); n != 1 {
			t.Fatalf("said %d times:\n%s", n, text)
		}
		for _, no := range []string{"14%", "nisbatan", "yangi", "davridagidan", "yildagidan", "впервые", "больше", "сравнению"} {
			if strings.Contains(text, no) {
				t.Fatalf("%q:\n%s", no, text)
			}
		}
	}
	check(text)
	s.Complete, s.ThroughDate, s.PrevThroughDate = true, "2025-12-31", "2024-12-31"
	pw.years[e.hh] = s
	text = e.send("/yil 2025").Text
	mustContain(t, text, "\nℹ️ 2024-yil toʻliq yozilmagan, shuning uchun solishtirilmadi\n", plain)
	check(text)
	b, _ := json.Marshal(notify.YearReportPayload{HouseholdID: e.hh, Year: 2025,
		From: time.Date(2024, 12, 31, 19, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 19, 0, 0, 0, time.UTC)})
	ru, err := e.m.GroupNotice(context.Background(), notify.Notification{ID: 1, HouseholdID: e.hh, Kind: notify.KindYearReport, Payload: b, ChatID: testGroup}, e.user, "ru")
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, ru.Text, "\nℹ️ 2024 год записан не полностью, поэтому сравнения нет\n", "<b>Крупнейшие расходы (сум)</b>\n1. Oziq-ovqat — 20 000 000 сум (50%)\n")
	check(ru.Text)

	// Nothing at all the year before: as ever, per currency.
	s.Currencies[0].PrevExpenseMinor, s.Currencies[1].PrevExpenseMinor = 0, 0
	text = e.send("/yil 2025").Text
	mustContain(t, text, "📈 2024-yilda xarajat yozilmagan edi (soʻm)", "📈 2024-yilda xarajat yozilmagan edi (USD)", plain)
	if strings.Contains(text, "ℹ️") {
		t.Fatalf("both:\n%s", text)
	}
}

// 1 January: the title of the year so far is that one day.
func TestYearFirstOfJanuary(t *testing.T) {
	e := planEnv(t)
	yearFixture(e)
	e.w.now = time.Date(2026, 12, 31, 19, 30, 0, 0, time.UTC) // 1 January 2027, 00:30 in Tashkent
	s := e.w.plan().years[e.hh]
	s.ThroughDate = "2027-01-01"
	e.w.plan().years[e.hh] = s
	mustContain(t, e.send("/yil").Text, "📅 <b>2027-yil: 1-yanvar</b> · «Bizning uy»", "2026-yilning shu davridagidan")
}

func TestYearInGroup(t *testing.T) {
	e := planEnv(t)
	yearFixture(e)
	pw := e.w.plan()
	pw.chatOf[testGroup], pw.hhChat[e.hh] = e.hh, testGroup
	e.another(9050, e.hh, "viewer")
	e.another(9051, e.hh, "child")
	stranger := e.w.user(9052)
	e.w.join(stranger, e.w.household("Boshqa"), "Boshqa", "owner")

	r, ok := e.group(9050, "/yil")
	if !ok || r.Markup != nil {
		t.Fatalf("viewer: %v %+v", ok, r)
	}
	mustContain(t, r.Text, yearHead...)
	// Household level, as /hisobot: no single expense, nobody's name.
	for _, s := range []string{"Eng katta", "Kim qancha", "Ota", "Zuhra"} {
		if strings.Contains(r.Text, s) {
			t.Fatalf("%q in the group:\n%s", s, r.Text)
		}
	}
	notInYear(t, r.Text)
	showText(t, "guruh /yil", r.Text)
	if r, ok = e.group(e.tg, "/yil@rozgor_bot 2025"); !ok || pw.yearCalls[len(pw.yearCalls)-1] != 2025 {
		t.Fatalf("/yil 2025: %v %+v", ok, r)
	}
	if r, _ = e.group(e.tg, "/yil 1999"); !strings.Contains(r.Text, "/yil 2025") {
		t.Fatalf("usage: %q", r.Text)
	}
	for _, tg := range []int64{9051, 9052, 9099} {
		if _, ok := e.group(tg, "/yil"); ok {
			t.Fatalf("%d answered", tg)
		}
	}
	// The group's command list and help.
	r, _ = e.group(e.tg, "/yordam")
	mustContain(t, r.Text, "/yil — yil yakuni (/yil 2025 — oʻsha yil)")
}

func TestYearReportNotice(t *testing.T) {
	e := planEnv(t)
	yearFixture(e)
	pw := e.w.plan()
	s := pw.years[e.hh]
	s.Complete, s.ThroughDate, s.PrevThroughDate = true, "2025-12-31", "2024-12-31"
	pw.years[e.hh] = s
	p := notify.YearReportPayload{HouseholdID: e.hh, Year: 2025,
		From: time.Date(2024, 12, 31, 19, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 19, 0, 0, 0, time.UTC)}
	for _, group := range []bool{true, false} {
		r, err := e.notice(notify.KindYearReport, p, group)
		if err != nil {
			t.Fatal(err)
		}
		mustContain(t, r.Text, "🎆 <b>2025-yil yakuni</b> · «Bizning uy»", "Xarajat: <b>40 000 000 soʻm · 500 USD</b>",
			"<b>Eng koʻp xarajat (soʻm)</b> · 2024-yilga nisbatan\n1. Oziq-ovqat — 20 000 000 soʻm (50%) · +14%",
			yearMembersSection) // as the monthly report: in the group too
		if !strings.HasSuffix(r.Text, "✍️ 210 kunda yozuv · 1 240 ta amal\n\nYangi yil muborak! 🎄") {
			t.Fatalf("ending:\n%s", r.Text)
		}
		notInYear(t, r.Text)
		if group == strings.Contains(r.Text, "Eng katta") {
			t.Fatalf("group %v, biggest:\n%s", group, r.Text)
		}
		if group != (r.Markup == nil) {
			t.Fatalf("group %v markup", group)
		}
		if pw.yearCalls[len(pw.yearCalls)-1] != 2025 {
			t.Fatalf("asked for %v", pw.yearCalls)
		}
		showText(t, "year_report", r.Text)
	}
	// In Russian, for the group's acting owner.
	b, _ := json.Marshal(p)
	ru, err := e.m.GroupNotice(context.Background(), notify.Notification{ID: 1, HouseholdID: e.hh, Kind: notify.KindYearReport, Payload: b, ChatID: testGroup}, e.user, "ru")
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, ru.Text, "🎆 <b>Итоги 2025 года</b> · «Bizning uy»", "💰 Сбережено: <b>10 000 000 сум</b> — 20% доходов",
		"📈 Расходы на 14% больше, чем в 2024 году (35 000 000 сум)", "📈 В 2024 году расходов не было (USD)",
		"📅 Самый затратный месяц: ", "<b>Крупнейшие расходы (сум)</b> · по сравнению с 2024 годом\n1. ",
		"✍️ Дней с записями: 210 · операций: 1 240\n\nС Новым годом! 🎄")
	showText(t, "year_report ru", ru.Text)
	cyr, err := e.m.Notice(context.Background(), notify.Notification{ID: 1, HouseholdID: e.hh, Kind: notify.KindYearReport, Payload: b,
		UserID: e.user, TelegramID: e.tg, Locale: "uz-Cyrl"})
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, cyr.Text, "🎆 <b>2025-йил якуни</b> · «Bizning uy»", "💰 Жамғарилди: <b>10 000 000 сўм</b> — даромаднинг 20%",
		"📅 Энг кўп сарфланган ой: июль — 300 USD", "• Oziq-ovqat — 2 000 000 сўм, 2-январь", "Янги йил муборак! 🎄")
	showText(t, "year_report uz-Cyrl", cyr.Text)

	// A year with nothing left (deleted meanwhile) is dropped.
	pw.years[e.hh] = planning.YearSummary{Complete: true, ThroughDate: "2025-12-31", Currencies: []planning.YearCurrency{{Currency: "UZS"}}}
	if _, err := e.notice(notify.KindYearReport, p, true); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("empty: %v", err)
	}
	// Payloads that cannot be used are permanent.
	for _, bad := range []any{map[string]any{"year": "x"}, map[string]any{"year": 1999, "from": p.From, "to": p.To},
		map[string]any{"year": 2025, "from": p.To, "to": p.From}, notify.YearReportPayload{Year: 2030, From: p.From, To: p.To}} {
		if _, err := e.notice(notify.KindYearReport, bad, true); !errors.Is(err, notify.ErrPermanent) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
}

// The year message fits one message in every language, however many
// members and currencies; the head stays whole, the lists give way.
func TestYearFitsOneMessage(t *testing.T) {
	e := planEnv(t)
	yearFixture(e)
	pw := e.w.plan()
	s := pw.years[e.hh]
	uzs := &s.Currencies[1]
	for i := range 200 {
		id := int64(30000 + i)
		e.w.name(e.hh, id, strings.Repeat("Ism ", 15))
		uzs.Members = append(uzs.Members, planning.YearMember{MemberID: id, ExpenseMinor: int64(i + 1)})
	}
	pw.years[e.hh] = s
	for _, locale := range i18n.Locales {
		e.w.users[e.tg].Locale = locale
		r := e.send("/yil")
		checkFits(t, "/yil "+locale, r.Text)
		if locale == "uz" {
			mustContain(t, r.Text, append(yearHead, yearBiggest, "… va yana")...)
		}
	}
	e.w.users[e.tg].Locale = "uz"

	// Sixty currencies: the lists go first, then whole lines from the end.
	var many []planning.YearCurrency
	for i := range 60 {
		cur := s.Currencies[1]
		cur.Currency = string(rune('A'+i/26)) + string(rune('A'+i%26)) + "X"
		many = append(many, cur)
	}
	s.Currencies = append([]planning.YearCurrency{s.Currencies[1]}, many...)
	pw.years[e.hh] = s
	r := e.send("/yil")
	checkFits(t, "/yil (60)", r.Text)
	mustContain(t, r.Text, "📅 <b>2026-yil: 1-yanvar – 15-noyabr</b>", "<b>Eng koʻp xarajat (soʻm)</b> · 2025-yilning shu davriga nisbatan\n1. Oziq-ovqat")
	if strings.Contains(r.Text, "Eng katta") {
		t.Fatalf("the biggest expenses kept over the head:\n%s", r.Text)
	}
}

func TestYearHelpers(t *testing.T) {
	for _, c := range []struct {
		now, before int64
		pct         int
		signed      string
	}{
		{114, 100, 14, "+14%"}, {86, 100, 14, "−14%"}, {100, 100, 0, "0%"}, {100_99, 100_00, 0, "0%"}, {99_01, 100_00, 0, "0%"},
		{300, 100, 200, "+200%"}, {0, 100, 100, "−100%"}, {-50, 100, 150, "−150%"},
		{1 << 62, 1, 1_000_000, "+1000000%"}, {-1 << 63, 1 << 62, 300, "−300%"},
	} {
		if got := changePercent(c.now, c.before); got != c.pct {
			t.Fatalf("changePercent(%d, %d) = %d", c.now, c.before, got)
		}
		if got := signedChange(c.now, c.before); got != c.signed {
			t.Fatalf("signedChange(%d, %d) = %q", c.now, c.before, got)
		}
	}
	if changePercent(5, 0) != 0 || changePercent(5, -1) != 0 {
		t.Fatal("changePercent without a base")
	}
	for n, want := range map[int]string{0: "0", 7: "7", 1240: "1 240", 1_000_000: "1 000 000"} {
		if got := groupDigits(n); got != want {
			t.Fatalf("groupDigits(%d) = %q", n, got)
		}
	}
}
