package bot

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
)

const testGroup int64 = -100777

// planEnv is env with the planning features on.
func planEnv(t *testing.T) *env {
	e := newEnv(t)
	e.m.Planning, e.m.Rates = fakePlanning{e.w}, fakeRates{e.w}
	e.m.ExportLimit = NewExportLimiter()
	e.w.plan().owners[e.hh] = e.user
	return e
}

// showText logs a rendered message when ROZGOR_SHOW_TEXTS is set (to review the wording).
func showText(t *testing.T, label, text string) {
	t.Helper()
	if os.Getenv("ROZGOR_SHOW_TEXTS") != "" {
		t.Logf("──── %s ────\n%s\n", label, text)
	}
}

func (e *env) group(tg int64, text string) (reply, bool) {
	e.t.Helper()
	e.msg++
	r, ok, err := e.m.Group(context.Background(), GroupIncoming{
		ChatID: testGroup, ChatTitle: "Oila 👪", MessageID: e.msg, From: auth.TelegramUser{ID: tg}, Text: text, BotUsername: "rozgor_bot",
	})
	if err != nil {
		e.t.Fatalf("%q: %v", text, err)
	}
	return r, ok
}

func (e *env) groupPress(tg int64, data string) callbackResult {
	e.t.Helper()
	res, err := e.m.GroupCallback(context.Background(), GroupCallback{From: auth.TelegramUser{ID: tg}, Data: data, ChatID: testGroup, ChatTitle: "Oila"})
	if err != nil {
		e.t.Fatalf("%q: %v", data, err)
	}
	return res
}

// another adds a Telegram user who is a member of hh with role.
func (e *env) another(tg, hh int64, role string) int64 {
	u := e.w.user(tg)
	e.w.join(u, hh, "Bizning uy", role)
	return u
}

func TestGroupLinkDialogue(t *testing.T) {
	e := planEnv(t)
	pw := e.w.plan()

	// A stranger with no account.
	r, ok := e.group(9001, "/ulash")
	if !ok || r.Text != T("uz", msgGroupUnknownUser) {
		t.Fatalf("unknown: %v %+v", ok, r)
	}
	showText(t, "/ulash — notanish", r.Text)
	// A member who owns nothing.
	e.another(9002, e.hh, "adult")
	if r, _ = e.group(9002, "/ulash"); r.Text != T("uz", msgGroupNotOwner) || pw.links != 0 {
		t.Fatalf("non-owner: %+v", r)
	}
	showText(t, "/ulash — boshliq emas", r.Text)
	// The owner of one household: linked at once (deep link form).
	r, ok = e.group(e.tg, "/start@rozgor_bot ulash")
	if !ok || pw.chatOf[testGroup] != e.hh || pw.titles[testGroup] != "Oila 👪" || r.ReplyTo == 0 {
		t.Fatalf("link: %+v %v", r, pw.chatOf)
	}
	mustContain(t, r.Text, "✅ Guruh «Bizning uy» xonadoniga ulandi.", "/hisobot", "/uzish")
	showText(t, "/ulash — ulandi", r.Text)
	// Again: already linked.
	if r, _ = e.group(e.tg, "/ulash"); !strings.Contains(r.Text, "allaqachon «Bizning uy»") {
		t.Fatalf("again: %+v", r)
	}
	showText(t, "/ulash — allaqachon", r.Text)
	// The adult of the linked household.
	if r, _ = e.group(9002, "/ulash"); !strings.Contains(r.Text, "faqat shu xonadon boshligʻi") {
		t.Fatalf("adult on linked: %+v", r)
	}
	showText(t, "/ulash — aʼzo, guruh ulangan", r.Text)

	// Another household's owner: the group is linked elsewhere.
	other := e.w.user(9003)
	ohh := e.w.household("Qoʻshni")
	e.w.join(other, ohh, "Qoʻshni <b>", "owner")
	if r, _ = e.group(9003, "/ulash"); r.Text != T("uz", msgGroupLinkedElsewhere) || pw.chatOf[testGroup] != e.hh {
		t.Fatalf("elsewhere: %+v", r)
	}
	showText(t, "/ulash — boshqa xonadonga ulangan", r.Text)
	// Their household already has another group.
	pw.hhChat[ohh], pw.chatOf[-1005] = -1005, ohh
	delete(pw.chatOf, testGroup)
	delete(pw.hhChat, e.hh)
	if r, _ = e.group(9003, "/ulash"); !strings.Contains(r.Text, "«Qoʻshni &lt;b&gt;» xonadoniga boshqa guruh ulangan") {
		t.Fatalf("has chat: %+v", r)
	}
	showText(t, "/ulash — xonadonda boshqa guruh", r.Text)

	// An owner of several: asked, then the press links.
	second := e.w.household("Dala hovli")
	e.w.join(e.user, second, "Dala hovli", "owner")
	r, _ = e.group(e.tg, "/ulash")
	if r.Text != T("uz", msgGroupChoose) || !hasButton(r, "gl:"+id64(e.hh)) || !hasButton(r, "gl:"+id64(second)) {
		t.Fatalf("choice: %+v", buttons(r))
	}
	for _, b := range buttons(r) {
		if len(b[strings.Index(b, "|")+1:]) > maxCallbackData {
			t.Fatalf("callback too long: %s", b)
		}
	}
	showText(t, "/ulash — tanlash", r.Text+"\n"+strings.Join(buttons(r), "\n"))
	// Pressed by someone who does not own it, crafted ids: nothing changes.
	for _, d := range []string{"gl:" + id64(second), "gl:" + id64(ohh), "gl:0", "gl:-1", "gl:12345678901234567890", "gl:1x", "tv:1:2"} {
		res := e.groupPress(9003, d)
		if res.Edit != nil || pw.chatOf[testGroup] != 0 {
			t.Fatalf("%s by stranger: %+v", d, res)
		}
	}
	res := e.groupPress(e.tg, "gl:"+id64(second))
	if res.Edit == nil || !strings.Contains(res.Edit.Text, "«Dala hovli» xonadoniga ulandi") || pw.chatOf[testGroup] != second {
		t.Fatalf("press: %+v", res)
	}

	// /uzish: by an adult refused, by a stranger neutral, by the owner done.
	e.w.join(e.w.user(9004), second, "Dala hovli", "adult")
	if r, _ = e.group(9004, "/uzish"); !strings.Contains(r.Text, "faqat «Dala hovli» xonadoni boshligʻi") || pw.chatOf[testGroup] != second {
		t.Fatalf("adult unlink: %+v", r)
	}
	showText(t, "/uzish — boshliq emas", r.Text)
	if r, _ = e.group(9003, "/uzish"); r.Text != T("uz", msgGroupNotLinkedYours) || pw.chatOf[testGroup] != second {
		t.Fatalf("stranger unlink: %+v", r)
	}
	showText(t, "/uzish — begona", r.Text)
	if r, _ = e.group(e.tg, "/uzish"); !strings.Contains(r.Text, "«Dala hovli» xonadonidan uzildi") || pw.chatOf[testGroup] != 0 {
		t.Fatalf("unlink: %+v", r)
	}
	showText(t, "/uzish — uzildi", r.Text)
}

func TestGroupCommandsAndSilence(t *testing.T) {
	e := planEnv(t)
	pw := e.w.plan()
	pw.chatOf[testGroup], pw.hhChat[e.hh] = e.hh, testGroup
	food := e.w.cat(e.hh, "food")
	pw.digests[e.hh] = planning.Digest{
		Totals:        []planning.DigestTotal{{Currency: "UZS", ExpenseMinor: 300_000_00, IncomeMinor: 1_000_000_00}},
		TopCategories: []planning.DigestCategory{{CategoryID: food, Name: "Oziq-ovqat", Currency: "UZS", ExpenseMinor: 200_000_00}},
		Members:       []planning.DigestMember{{MemberID: e.member, Name: "Ota", Currency: "UZS", ExpenseMinor: 300_000_00}},
	}
	pw.budgets[e.hh] = []planning.Budget{{ID: 1, CategoryID: &food, Currency: "UZS", AmountMinor: 250_000_00, SpentMinor: 200_000_00, RemainingMinor: 50_000_00, Percent: 80, AlertPercent: 80}}
	pw.digests[e.hh] = func(d planning.Digest) planning.Digest { d.Budgets = pw.budgets[e.hh]; return d }(pw.digests[e.hh])
	viewer := 9010
	e.another(int64(viewer), e.hh, "viewer")
	e.another(9011, e.hh, "child")
	stranger := e.w.user(9012)
	e.w.join(stranger, e.w.household("Boshqa"), "Boshqa", "owner")

	r, ok := e.group(int64(viewer), "/hisobot")
	if !ok || r.Markup != nil {
		t.Fatalf("viewer report: %v %+v", ok, r)
	}
	mustContain(t, r.Text, "📊 <b>Shu oy: 1–15-noyabr</b> · «Bizning uy»", "Xarajat: <b>300 000 soʻm</b>", "1. Oziq-ovqat — 200 000 soʻm (67%)",
		"⚠️ Oziq-ovqat: 200 000 / 250 000 soʻm (80%)")
	if strings.Contains(r.Text, "Ota") || strings.Contains(r.Text, "Naqd") {
		t.Fatalf("group report shows a member or an account:\n%s", r.Text)
	}
	showText(t, "guruh /hisobot", r.Text)
	if r, ok = e.group(e.tg, "/byudjet@rozgor_bot"); !ok || !strings.Contains(r.Text, "Oziq-ovqat: 200 000 / 250 000 soʻm (80%)") {
		t.Fatalf("budget: %+v", r)
	}
	showText(t, "guruh /byudjet", r.Text)
	for _, c := range []struct {
		tg   int64
		text string
	}{
		{9011, "/hisobot"},           // a child
		{9012, "/hisobot"},           // a stranger with their own household
		{9099, "/byudjet"},           // nobody
		{e.tg, "/hisobot@other_bot"}, // another bot's command
		{e.tg, "bozor 150 ming"},     // chatter, even an entry
		{e.tg, "/balans"},            // a private-only command
		{e.tg, "/bugun"},             //
		{e.tg, "salom @rozgor_bot"},  //
		{e.tg, "/nusxa"},             // never a document in a group
		{e.tg, "/maqsad"},            //
		{e.tg, "/start"},             // help, not silence: see below
	} {
		r, ok := e.group(c.tg, c.text)
		if c.text == "/start" {
			if !ok || !strings.Contains(r.Text, "Roʻzgʻor guruhda") {
				t.Fatalf("/start: %+v", r)
			}
			continue
		}
		if ok {
			t.Fatalf("%d %q answered: %+v", c.tg, c.text, r)
		}
	}
	if e.w.creates != 0 {
		t.Fatal("a group message recorded a transaction")
	}
	// An unlinked group stays silent for data commands.
	delete(pw.chatOf, testGroup)
	if _, ok := e.group(e.tg, "/hisobot"); ok {
		t.Fatal("unlinked group answered")
	}
	r, _ = e.group(e.tg, "/yordam")
	showText(t, "guruh /yordam", r.Text)
	showText(t, "guruhga qoʻshilganda", groupWelcome("uz").Text)
}

func TestParseGroupCommand(t *testing.T) {
	for in, want := range map[string]string{
		"/ulash": "ulash", "/ULASH@Rozgor_Bot": "ulash", "/start@rozgor_bot ulash": "start", " /hisobot ": "hisobot",
	} {
		if got, _, ok := parseGroupCommand(in, "rozgor_bot"); !ok || got != want {
			t.Errorf("%q: %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"ulash", "/ulash@other", "/", "/@rozgor_bot", "/ulash@"} {
		if got, _, ok := parseGroupCommand(in, "rozgor_bot"); ok {
			t.Errorf("%q parsed as %q", in, got)
		}
	}
	if _, _, ok := parseGroupCommand("/ulash@rozgor_bot", ""); ok {
		t.Error("an addressed command before the bot knows its name")
	}
}

func budget(id int64, cat *int64, amount, spent int64, alert int) planning.Budget {
	b := planning.Budget{ID: id, CategoryID: cat, Currency: "UZS", AmountMinor: amount, SpentMinor: spent, RemainingMinor: amount - spent, AlertPercent: alert}
	if amount > 0 {
		b.Percent = int(spent * 100 / amount)
	}
	return b
}

func TestPrivateBudgetsGoalsAndEmpty(t *testing.T) {
	e := planEnv(t)
	pw := e.w.plan()
	r := e.send("/byudjet")
	mustContain(t, r.Text, "💰 <b>Byudjet: noyabr 2026</b> · «Bizning uy»", "Hali byudjet yoʻq")
	showText(t, "/byudjet — boʻsh", r.Text)
	r = e.send("/maqsad")
	mustContain(t, r.Text, "🎯 <b>Maqsadlar</b> · «Bizning uy»", "Hali maqsad yoʻq")
	showText(t, "/maqsad — boʻsh", r.Text)

	food, transport := e.w.cat(e.hh, "food"), e.w.cat(e.hh, "transport")
	safe := int64(112_500_00)
	general := budget(1, nil, 5_000_000_00, 3_200_000_00, 80)
	general.SafeToSpendTodayMinor = &safe
	pw.budgets[e.hh] = []planning.Budget{
		budget(2, &food, 2_000_000_00, 1_700_000_00, 80),
		general,
		budget(3, &transport, 600_000_00, 900_000_00, 80),
		func() planning.Budget { b := budget(4, &transport, 1, 0, 80); b.Archived = true; return b }(),
	}
	r = e.send("/byudjet")
	mustContain(t, r.Text,
		"✅ Umumiy limit: 3 200 000 / 5 000 000 soʻm (64%)\n└ qoldi 1 800 000 soʻm · bugun yana <b>112 500 soʻm</b> sarflash mumkin",
		"⚠️ Oziq-ovqat: 1 700 000 / 2 000 000 soʻm (85%)\n└ qoldi 300 000 soʻm",
		"🛑 Transport: 900 000 / 600 000 soʻm (150%)\n└ <b>300 000 soʻm</b> oshdi")
	if strings.Index(r.Text, "Umumiy limit") > strings.Index(r.Text, "Oziq-ovqat") || strings.Count(r.Text, "Transport") != 1 {
		t.Fatalf("order or archived shown:\n%s", r.Text)
	}
	showText(t, "/byudjet", r.Text)

	target := "2027-12-01"
	need := int64(5_700_000_00)
	pw.goals[e.hh] = []planning.Goal{
		{ID: 1, Title: "Mashina <3", TargetMinor: 80_000_000_00, SavedMinor: 12_000_000_00, Percent: 15, Currency: "UZS", TargetOn: &target, MonthlyNeededMinor: &need},
		{ID: 2, Title: "Taʼtil", TargetMinor: 1_000_00, SavedMinor: 1_000_00, Percent: 100, Currency: "USD", Achieved: true},
		{ID: 3, Title: "Kitoblar", TargetMinor: 500_000_00, SavedMinor: 0, Currency: "UZS"},
	}
	r = e.send("/maqsad")
	mustContain(t, r.Text, "• <b>Mashina &lt;3</b>: 12 000 000 / 80 000 000 soʻm (15%)\n└ oyiga <b>5 700 000 soʻm</b> kerak · muddat 1-dekabr 2027",
		"• <b>Taʼtil</b>: 1 000 / 1 000 USD (100%)\n└ ✅ maqsadga yetildi", "• <b>Kitoblar</b>: 0 / 500 000 soʻm (0%)")
	showText(t, "/maqsad", r.Text)

	// Over-long data stays within one message and says how much more there is.
	var many []planning.Budget
	var goals []planning.Goal
	for i := range 100 {
		id := int64(9000 + i)
		e.w.cats[e.hh] = append(e.w.cats[e.hh], ledger.Category{ID: id, Kind: "expense", Name: strings.Repeat("Juda uzun toifa nomi ", 5)})
		many = append(many, budget(int64(i+10), &id, 1_000_00, 10_00, 80))
		goals = append(goals, planning.Goal{ID: int64(i), Title: strings.Repeat("M", 80), TargetMinor: 1, Currency: "UZS"})
	}
	pw.budgets[e.hh], pw.goals[e.hh] = many, goals
	for _, cmd := range []string{"/byudjet", "/maqsad"} {
		r = e.send(cmd)
		if utf16Len(r.Text) > maxMessageUnits || !strings.Contains(r.Text, "… va yana") {
			t.Fatalf("%s: %d units", cmd, utf16Len(r.Text))
		}
	}
	// Roles: a child gets the friendly line (6-bosqich).
	kid := e.another(9020, e.hh, "child")
	_ = kid
	e.tg = 9020
	if r = e.send("/byudjet"); r.Text != T("uz", msgChildNotForYou) {
		t.Fatalf("child: %s", r.Text)
	}
}

// /nusxa queues the copy (the outbox's document lane sends it) and answers
// at once: an export of a large household takes longer than an update may.
// A repeat while one waits queues nothing.
func TestBackupCommand(t *testing.T) {
	e := planEnv(t)
	e.w.plan().json[e.hh] = `{"format":"rozgor.household"}`
	r := e.send("/nusxa")
	if r.Doc != nil || r.Text != T("uz", msgBackupQueued) || !e.w.plan().pendingBackups[[2]int64{e.user, e.hh}] {
		t.Fatalf("queued: %+v", r)
	}
	showText(t, "/nusxa — navbatga qoʻyildi", r.Text)
	if r = e.send("/nusxa"); r.Doc != nil || r.Text != T("uz", msgBackupPending) {
		t.Fatalf("pending: %+v", r)
	}
	// The limiter: two at once, then a wait.
	if r = e.send("/nusxa"); r.Doc != nil || r.Text != T("uz", msgExportLimited) {
		t.Fatalf("limited: %+v", r)
	}
	// An adult gets no copy.
	e.another(9030, e.hh, "adult")
	e.tg = 9030
	if r = e.send("/nusxa"); r.Doc != nil || !strings.Contains(r.Text, "faqat boshliq oladi") {
		t.Fatalf("adult: %+v", r)
	}
	showText(t, "/nusxa — boshliq emas", r.Text)
}

func TestLinesAfterExpense(t *testing.T) {
	e := planEnv(t)
	pw := e.w.plan()
	food := e.w.cat(e.hh, "food")
	// No budget: nothing extra.
	r := e.send("150 ming bozor naqd")
	if strings.Contains(r.Text, "💡") || strings.Contains(r.Text, "byudjet") {
		t.Fatalf("no budget:\n%s", r.Text)
	}
	safe := int64(112_500_00)
	general := budget(1, nil, 5_000_000_00, 3_200_000_00, 80)
	general.SafeToSpendTodayMinor = &safe
	cases := []struct {
		name    string
		budgets []planning.Budget
		want    []string
		not     []string
	}{
		{"general only", []planning.Budget{general}, []string{"💡 Bugun yana <b>112 500 soʻm</b> sarflash mumkin (umumiy limit)"}, []string{"⚠️"}},
		{"category below alert", []planning.Budget{budget(2, &food, 2_000_000_00, 1_000_000_00, 80)}, nil, []string{"⚠️", "🛑", "💡"}},
		{"category alert", []planning.Budget{budget(2, &food, 2_000_000_00, 1_700_000_00, 80), general},
			[]string{"⚠️ «Oziq-ovqat» byudjetining 85% ishlatildi — qoldi 300 000 soʻm", "💡 Bugun yana"}, nil},
		{"category used up", []planning.Budget{budget(2, &food, 2_000_000_00, 2_000_000_00, 80)}, []string{"🛑 «Oziq-ovqat» byudjeti toʻliq ishlatildi"}, nil},
		{"category over", []planning.Budget{budget(2, &food, 2_000_000_00, 2_150_000_00, 80)}, []string{"🛑 «Oziq-ovqat» byudjeti <b>150 000 soʻm</b> oshdi"}, nil},
		{"general over", []planning.Budget{budget(1, nil, 1_000_00, 2_000_00, 80)}, []string{"🛑 Oylik umumiy limit <b>1 000 soʻm</b> oshdi"}, []string{"💡"}},
		{"general used up", []planning.Budget{budget(1, nil, 1_000_00, 1_000_00, 80)}, []string{"🛑 Oylik umumiy limit toʻliq ishlatildi"}, nil},
		{"other currency", []planning.Budget{func() planning.Budget { b := budget(2, &food, 100, 200, 80); b.Currency = "USD"; return b }()}, nil, []string{"🛑"}},
		{"other category", []planning.Budget{func() planning.Budget { c := e.w.cat(e.hh, "transport"); return budget(2, &c, 100, 200, 80) }()}, nil, []string{"🛑"}},
	}
	for i, c := range cases {
		pw.budgets[e.hh] = c.budgets
		r := e.send("bozor " + itoa(1000+i) + " ming")
		for _, w := range c.want {
			if !strings.Contains(r.Text, w) {
				t.Fatalf("%s: missing %q in\n%s", c.name, w, r.Text)
			}
		}
		for _, w := range c.not {
			if strings.Contains(r.Text, w) {
				t.Fatalf("%s: unexpected %q in\n%s", c.name, w, r.Text)
			}
		}
		if c.name == "category alert" {
			showText(t, "xarajatdan keyin", r.Text)
		}
	}
	// A child category counts under its parent's budget.
	child := ledger.Category{ID: 7777, Kind: "expense", Name: "Meva", ParentID: &food}
	e.w.cats[e.hh] = append(e.w.cats[e.hh], child)
	pw.budgets[e.hh] = []planning.Budget{budget(2, &food, 2_000_000_00, 2_150_000_00, 80)}
	lines, err := e.m.afterExpense(context.Background(), BotUser{ID: e.user}, Membership{HouseholdID: e.hh}, ledger.Transaction{Type: "expense", Currency: "UZS", CategoryID: &child.ID}, e.w.cats[e.hh], "uz")
	if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "«Oziq-ovqat» byudjeti") {
		t.Fatalf("child category: %v %v", lines, err)
	}
	// Income gets nothing.
	pw.budgets[e.hh] = []planning.Budget{general}
	if r = e.send("+5 mln oylik"); strings.Contains(r.Text, "💡") {
		t.Fatalf("income:\n%s", r.Text)
	}
}

// notice renders n for the group (acting owner) or privately.
func (e *env) notice(kind string, payload any, group bool) (reply, error) {
	b, _ := json.Marshal(payload)
	n := notify.Notification{ID: 1, HouseholdID: e.hh, Kind: kind, Payload: b, Locale: "uz"}
	if group {
		n.ChatID = testGroup
		return e.m.GroupNotice(context.Background(), n, e.w.plan().owners[e.hh], "uz")
	}
	n.UserID, n.TelegramID = e.user, e.tg
	return e.m.Notice(context.Background(), n)
}

func TestBudgetAlertNotices(t *testing.T) {
	e := planEnv(t)
	pw := e.w.plan()
	food := e.w.cat(e.hh, "food")
	pw.budgets[e.hh] = []planning.Budget{budget(5, &food, 2_000_000_00, 1_700_000_00, 80), budget(6, nil, 5_000_000_00, 5_400_000_00, 80)}
	alert := notify.BudgetAlertPayload{HouseholdID: e.hh, BudgetID: 5, CategoryID: &food, Currency: "UZS", Month: "2026-11", Level: notify.LevelAlert, AlertPercent: 80}
	limit := notify.BudgetAlertPayload{HouseholdID: e.hh, BudgetID: 6, Currency: "UZS", Month: "2026-11", Level: notify.LevelLimit, AlertPercent: 80}
	for _, group := range []bool{true, false} {
		r, err := e.notice(notify.KindBudgetAlert, alert, group)
		if err != nil {
			t.Fatal(err)
		}
		mustContain(t, r.Text, "⚠️ <b>Byudjetning 85% ishlatildi: Oziq-ovqat</b> · «Bizning uy»", "Sarflandi: <b>1 700 000 soʻm</b> / 2 000 000 soʻm (85%)",
			"Qoldi: <b>300 000 soʻm</b>", "📅 Oy tugashiga 16 kun qoldi (bugun bilan).", "💡 Kuniga oʻrtacha <b>18 750 soʻm</b> sarflash mumkin.")
		if group != (r.Markup == nil) {
			t.Fatalf("group %v markup %v", group, r.Markup)
		}
		r, err = e.notice(notify.KindBudgetAlert, limit, group)
		if err != nil {
			t.Fatal(err)
		}
		mustContain(t, r.Text, "🛑 <b>Byudjet limiti tugadi: Umumiy limit</b> · «Bizning uy»", "Sarflandi: <b>5 400 000 soʻm</b> / 5 000 000 soʻm (108%)",
			"Limitdan <b>400 000 soʻm</b> oshdi.")
		if strings.Contains(r.Text, "Kuniga") {
			t.Fatal("a daily allowance when over")
		}
		if !group {
			r1, _ := e.notice(notify.KindBudgetAlert, alert, false)
			showText(t, "budget_alert alert", r1.Text)
			showText(t, "budget_alert limit", r.Text)
		}
	}
	// Drops: archived, the month is over, the level no longer holds, a gone budget.
	exact := budget(7, &food, 1_000_00, 1_000_00, 80)
	pw.budgets[e.hh] = append(pw.budgets[e.hh], exact)
	r, err := e.notice(notify.KindBudgetAlert, notify.BudgetAlertPayload{BudgetID: 7, Month: "2026-11", Level: notify.LevelLimit}, true)
	if err != nil || !strings.Contains(r.Text, "Limit toʻliq ishlatildi.") {
		t.Fatalf("exact: %v %s", err, r.Text)
	}
	drops := []notify.BudgetAlertPayload{
		{BudgetID: 5, Month: "2026-10", Level: notify.LevelAlert},
		{BudgetID: 5, Month: "2026-11", Level: notify.LevelLimit}, // 85 %: no limit
		{BudgetID: 6, Month: "2026-11", Level: notify.LevelAlert}, // over: the limit notice says it
		{BudgetID: 404, Month: "2026-11", Level: notify.LevelAlert},
	}
	pw.budgets[e.hh][0].AlertPercent = 90 // raised above the spending
	drops = append(drops, notify.BudgetAlertPayload{BudgetID: 5, Month: "2026-11", Level: notify.LevelAlert})
	arch := budget(8, &food, 1_000_00, 5_000_00, 80)
	arch.Archived = true
	pw.budgets[e.hh] = append(pw.budgets[e.hh], arch)
	drops = append(drops, notify.BudgetAlertPayload{BudgetID: 8, Month: "2026-11", Level: notify.LevelLimit})
	for _, p := range drops {
		if _, err := e.notice(notify.KindBudgetAlert, p, true); !errors.Is(err, errNoticeSkip) {
			t.Fatalf("%+v: %v", p, err)
		}
	}
	if _, err := e.notice(notify.KindBudgetAlert, notify.BudgetAlertPayload{BudgetID: 7, Month: "2026-11", Level: "x"}, true); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("bad level: %v", err)
	}
	// A recipient who left: dropped.
	e.w.members[e.user] = nil
	if _, err := e.notice(notify.KindBudgetAlert, alert, false); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("left: %v", err)
	}
}

func reportFixture(e *env) {
	pw := e.w.plan()
	food, transport := e.w.cat(e.hh, "food"), e.w.cat(e.hh, "transport")
	e.w.name(e.hh, e.member, "Ota")
	target := "2027-12-01"
	need := int64(5_700_000_00)
	pw.digests[e.hh] = planning.Digest{
		Totals: []planning.DigestTotal{
			{Currency: "UZS", ExpenseMinor: 7_100_000_00, IncomeMinor: 9_000_000_00},
			{Currency: "USD", ExpenseMinor: 200_00},
		},
		TopCategories: []planning.DigestCategory{
			{CategoryID: food, Name: "Oziq-ovqat", Currency: "UZS", ExpenseMinor: 3_000_000_00},
			{CategoryID: transport, Name: "Transport", Currency: "UZS", ExpenseMinor: 1_000_000_00},
			{CategoryID: food, Name: "Oziq-ovqat", Currency: "USD", ExpenseMinor: 200_00},
		},
		Members: []planning.DigestMember{
			{MemberID: 1, Name: "Zuhra <i>", Currency: "UZS", ExpenseMinor: 3_100_000_00},
			{MemberID: e.member, Name: "Ota", Currency: "UZS", ExpenseMinor: 4_000_000_00, IncomeMinor: 9_000_000_00},
			{MemberID: 1, Name: "Zuhra <i>", Currency: "USD", ExpenseMinor: 200_00},
			{MemberID: 3, Name: "Bola", Currency: "UZS", IncomeMinor: 1},
		},
		Budgets: []planning.Budget{
			budget(1, &food, 3_500_000_00, 3_000_000_00, 80),
			budget(2, &transport, 600_000_00, 900_000_00, 80),
			budget(3, nil, 8_000_000_00, 7_100_000_00, 80),
		},
		Goals: []planning.Goal{
			{ID: 1, Title: "Mashina", TargetMinor: 80_000_000_00, SavedMinor: 12_000_000_00, Percent: 15, Currency: "UZS", TargetOn: &target, MonthlyNeededMinor: &need},
			{ID: 2, Title: "Taʼtil", TargetMinor: 1_000_00, SavedMinor: 1_000_00, Percent: 100, Currency: "USD", Achieved: true},
		},
	}
	lent, borrowed := ledger.DebtLent, ledger.DebtBorrowed
	cp := e.w.counterparty(e.hh, "Maxfiy Akmal")
	e.w.debt(e.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &lent, CounterpartyID: &cp, Currency: "UZS", BalanceMinor: 1_500_000_00})
	e.w.debt(e.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &borrowed, CounterpartyID: &cp, Currency: "USD", BalanceMinor: 300_00})
	e.w.debt(e.hh, ledger.Debt{Kind: ledger.DebtInternal, Currency: "UZS", BalanceMinor: 50_000_00})
	pw.rates = &rates.Snapshot{Date: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC), Rates: map[string]rates.Decimal{"USD": 12_734_5600}}
	pw.worth[e.hh] = netWorthFixture()
	// Above usual, in the service's order (currency, then excess): four in
	// soʻm (the report shows three), a child category, one the bot cannot name.
	// Two usual amounts carry an average's cents: shown rounded to whole units.
	bread := e.w.id()
	e.w.cats[e.hh] = append(e.w.cats[e.hh], ledger.Category{ID: bread, Kind: "expense", Name: "Non & <qora>", ParentID: &food})
	pw.unusual[e.hh] = []planning.UnusualCategory{
		{CategoryID: food, Currency: "USD", AmountMinor: 50_00, UsualMinor: 19_50, Percent: 156},
		{CategoryID: food, Currency: "UZS", AmountMinor: 1_300_000_00, UsualMinor: 1_000_000_00, Percent: 30},
		{CategoryID: bread, Currency: "UZS", AmountMinor: 450_000_00, UsualMinor: 299_999_67, Percent: 50},
		{CategoryID: 999_999, Currency: "UZS", AmountMinor: 260_000_00, UsualMinor: 200_000_00, Percent: 30},
		{CategoryID: transport, Currency: "UZS", AmountMinor: 240_000_00, UsualMinor: 180_000_00, Percent: 33},
	}
}

// netWorthFixture is a household's net worth from August to November 2026
// (the fake clock's month), in the service's currency order: soʻm grew over
// October, EUR is zero at both ends of October (only November has it), GBP
// first appears in October (no change shown), RUB fell and USD is a fifth
// currency the line has no room for.
func netWorthFixture() planning.NetWorth {
	pos := func(cur string, net int64) planning.NetWorthPosition {
		return planning.NetWorthPosition{Currency: cur, NetMinor: net, AccountsMinor: net, ByType: planning.NetWorthByType{Cash: net}}
	}
	month := func(label string, uzs, eur, gbp, rub, usd int64) planning.NetWorthMonth {
		return planning.NetWorthMonth{Month: label, Rates: map[string]string{}, Positions: []planning.NetWorthPosition{
			pos("UZS", uzs), pos("EUR", eur), pos("GBP", gbp), pos("RUB", rub), pos("USD", usd),
		}}
	}
	return planning.NetWorth{AsOf: "2026-11-15", Currencies: []string{"UZS", "EUR", "GBP", "RUB", "USD"}, Months: []planning.NetWorthMonth{
		month("2026-08", 9_000_000_00, 0, 0, 0, 0),
		month("2026-09", 11_300_000_00, 0, 0, 5_000_00, 100_00),
		month("2026-10", 12_500_000_00, 0, 75_00, 4_250_50, 300_00),
		month("2026-11", 13_000_000_00, 10_00, 75_00, 4_000_00, 300_00),
	}}
}

// netWorthLine is netWorthFixture's line in the October report.
const netWorthLine = "💼 <b>Oila boyligi:</b> 12 500 000 soʻm (oyda +1 200 000) · 75 GBP · 4 250,50 RUB (oyda −749,50)"

// unusualSection is reportFixture's «Odatdagidan koʻp», between the top
// categories and the members: soʻm first, three of the four.
const unusualSection = "1. Oziq-ovqat — 200 USD (100%)\n\n<b>Odatdagidan koʻp</b>\n" +
	"1. Oziq-ovqat — 1 300 000 soʻm, odatda 1 000 000 soʻm (+30%)\n" +
	"2. Oziq-ovqat / Non &amp; &lt;qora&gt; — 450 000 soʻm, odatda 300 000 soʻm (+50%)\n" +
	"3. Toifa — 260 000 soʻm, odatda 200 000 soʻm (+30%)\n" +
	"4. Oziq-ovqat — 50 USD, odatda 20 USD (+156%)\n\n<b>Kim qancha sarfladi</b>"

func TestMonthlyReportNotice(t *testing.T) {
	e := planEnv(t)
	reportFixture(e)
	p := notify.MonthlyReportPayload{HouseholdID: e.hh, Month: "2026-10",
		From: time.Date(2026, 9, 30, 19, 0, 0, 0, time.UTC), To: time.Date(2026, 10, 31, 19, 0, 0, 0, time.UTC)}
	for _, group := range []bool{true, false} {
		r, err := e.notice(notify.KindMonthlyReport, p, group)
		if err != nil {
			t.Fatal(err)
		}
		mustContain(t, r.Text,
			"📊 <b>Oylik hisobot: oktyabr 2026</b> · «Bizning uy»",
			"Xarajat: <b>7 100 000 soʻm · 200 USD</b>", "Daromad: <b>9 000 000 soʻm</b>",
			"≈ Soʻmda: xarajat <b>~9 646 912 soʻm</b>, daromad <b>~9 000 000 soʻm</b>",
			"<i>Markaziy bank kursi, 31-oktyabr 2026; taxminiy hisob",
			"<b>Eng koʻp xarajat (soʻm)</b>\n1. Oziq-ovqat — 3 000 000 soʻm (42%)\n2. Transport — 1 000 000 soʻm (14%)",
			"<b>Eng koʻp xarajat (USD)</b>\n1. Oziq-ovqat — 200 USD (100%)",
			"<b>Kim qancha sarfladi</b>\n• Ota: 4 000 000 soʻm\n• Zuhra &lt;i&gt;: 3 100 000 soʻm · 200 USD",
			"<b>Byudjetlar</b> — 3 tadan 2 tasida limit saqlandi",
			"✅ Umumiy limit: 7 100 000 / 8 000 000 soʻm (88%)", "✅ Oziq-ovqat: 3 000 000 / 3 500 000 soʻm (85%)",
			"🛑 Transport: 900 000 / 600 000 soʻm — 300 000 soʻm oshdi",
			"🎯 Mashina: 12 000 000 / 80 000 000 soʻm (15%) · oyiga 5 700 000 soʻm kerak (muddat 1-dekabr 2027)",
			"🎯 Taʼtil: 1 000 / 1 000 USD (100%) · ✅ yetildi",
			netWorthLine+"\n🤝 <b>Ochiq qarzlar:</b> bizga qarzdor 1 500 000 soʻm · biz qarzdormiz 300 USD",
			unusualSection)
		if strings.Contains(r.Text, "Maxfiy") || strings.Contains(r.Text, "Bola") {
			t.Fatalf("counterparty or a member without spending shown:\n%s", r.Text)
		}
		if strings.Contains(r.Text, "240 000") {
			t.Fatalf("a fourth category in soʻm above usual:\n%s", r.Text)
		}
		if group != (r.Markup == nil) {
			t.Fatalf("group %v markup", group)
		}
		if !group {
			showText(t, "monthly_report", r.Text)
		}
	}
	// The report's own month (as the household's first day), whole: it is over.
	if months := e.w.plan().unusualMonths; months[len(months)-1] != time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC) {
		t.Fatalf("unusual asked for %v", months[len(months)-1])
	}
	// In Russian.
	b, _ := json.Marshal(p)
	ru, err := e.m.GroupNotice(context.Background(), notify.Notification{ID: 1, HouseholdID: e.hh, Kind: notify.KindMonthlyReport, Payload: b, ChatID: testGroup}, e.user, "ru")
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, ru.Text, "<b>Больше обычного</b>\n1. Oziq-ovqat — 1 300 000 сум, обычно 1 000 000 сум (+30%)",
		"💼 <b>Капитал семьи:</b> 12 500 000 сум (за месяц +1 200 000) · 75 GBP · 4 250,50 RUB (за месяц −749,50)\n🤝 <b>Открытые долги:</b>")
	// Nothing above usual: no section.
	e.w.plan().unusual[e.hh] = nil
	if r, _ := e.notice(notify.KindMonthlyReport, p, true); strings.Contains(r.Text, "Odatdagidan") {
		t.Fatalf("an empty section:\n%s", r.Text)
	}
	// Without a rate for a currency there is no partial ≈ line.
	e.w.plan().rates.Rates = map[string]rates.Decimal{}
	r, _ := e.notice(notify.KindMonthlyReport, p, true)
	if strings.Contains(r.Text, "≈") {
		t.Fatal("approximate total without a rate")
	}
	// Everything in soʻm: nothing to convert.
	e.w.plan().digests[e.hh] = planning.Digest{Totals: []planning.DigestTotal{{Currency: "UZS", ExpenseMinor: 1}}}
	if r, _ = e.notice(notify.KindMonthlyReport, p, true); strings.Contains(r.Text, "≈") || strings.Contains(r.Text, "Byudjetlar") {
		t.Fatalf("plain:\n%s", r.Text)
	}
	// An empty month (all deleted meanwhile) is dropped.
	e.w.plan().digests[e.hh] = planning.Digest{}
	if _, err := e.notice(notify.KindMonthlyReport, p, true); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("empty: %v", err)
	}
	// Payloads that cannot be decoded are permanent.
	if _, err := e.notice(notify.KindMonthlyReport, map[string]any{"from": 1}, true); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("bad payload: %v", err)
	}
	// The digest is read as the acting owner.
	calls := e.w.plan().digestCalls
	if calls[len(calls)-1].user != e.user {
		t.Fatalf("read as %d", calls[len(calls)-1].user)
	}
}

func TestMonthlyReportFitsOneMessage(t *testing.T) {
	e := planEnv(t)
	reportFixture(e)
	d := e.w.plan().digests[e.hh]
	for i := range 200 {
		id := int64(20000 + i)
		e.w.cats[e.hh] = append(e.w.cats[e.hh], ledger.Category{ID: id, Kind: "expense", Name: strings.Repeat("Uzun nom ", 8)})
		d.Members = append(d.Members, planning.DigestMember{MemberID: id, Name: strings.Repeat("Ism ", 15), Currency: "UZS", ExpenseMinor: int64(i + 1)})
		d.Budgets = append(d.Budgets, budget(id, &id, 100, int64(i), 80))
		d.Goals = append(d.Goals, planning.Goal{ID: id, Title: strings.Repeat("Maqsad ", 11), TargetMinor: 1, Currency: "UZS"})
	}
	e.w.plan().digests[e.hh] = d
	p := notify.MonthlyReportPayload{Month: "2026-10", From: time.Date(2026, 9, 30, 19, 0, 0, 0, time.UTC), To: time.Date(2026, 10, 31, 19, 0, 0, 0, time.UTC)}
	r, err := e.notice(notify.KindMonthlyReport, p, true)
	if err != nil || utf16Len(r.Text) > maxMessageUnits || !strings.Contains(r.Text, "… va yana") || !strings.Contains(r.Text, netWorthLine+"\n🤝 <b>Ochiq qarzlar") {
		t.Fatalf("%v: %d units", err, utf16Len(r.Text))
	}
	// The long lists give way first: «Odatdagidan koʻp» is whole.
	mustContain(t, r.Text, unusualSection[:strings.Index(unusualSection, "\n\n<b>Kim")], " kishi\n\n<b>Byudjetlar</b>")
	if strings.Contains(r.Text, "ta toifa") {
		t.Fatalf("the short section was cut:\n%s", r.Text)
	}

	// Above usual in sixty currencies: that section is cut too, never the
	// head, and the report still ends with the debts.
	var many []planning.UnusualCategory
	for i := range 60 {
		cur := string(rune('A'+i/26)) + string(rune('A'+i%26)) + "X"
		for j := range 3 {
			id := int64(20000 + j)
			many = append(many, planning.UnusualCategory{CategoryID: id, Currency: cur, AmountMinor: 1_300_000_00, UsualMinor: 1_000_000_00, Percent: 30})
		}
	}
	e.w.plan().unusual[e.hh] = many
	r, err = e.notice(notify.KindMonthlyReport, p, true)
	if err != nil || utf16Len(r.Text) > maxMessageUnits {
		t.Fatalf("%v: %d units", err, utf16Len(r.Text))
	}
	mustContain(t, r.Text, "<b>Eng koʻp xarajat (soʻm)</b>\n1. Oziq-ovqat — 3 000 000 soʻm (42%)", "<b>Odatdagidan koʻp</b>\n1. ", " ta toifa\n\n<b>Kim qancha sarfladi</b>",
		"Ochiq qarzlar")
	showText(t, "monthly_report (cut)", r.Text)
}

// The «Oila boyligi» line: the reported month's end against the month
// before, asked for exactly the months from that one to the current one;
// left out when nothing is there or the month has left the window.
func TestMonthlyReportNetWorth(t *testing.T) {
	e := planEnv(t)
	reportFixture(e)
	pw := e.w.plan()
	oct := notify.MonthlyReportPayload{HouseholdID: e.hh, Month: "2026-10",
		From: time.Date(2026, 9, 30, 19, 0, 0, 0, time.UTC), To: time.Date(2026, 10, 31, 19, 0, 0, 0, time.UTC)}
	for _, group := range []bool{true, false} {
		r, err := e.notice(notify.KindMonthlyReport, oct, group)
		if err != nil {
			t.Fatal(err)
		}
		mustContain(t, r.Text, "\n\n"+netWorthLine+"\n🤝 ")
		if strings.Contains(r.Text, "USD (oyda") || strings.Contains(r.Text, "EUR") {
			t.Fatalf("a currency beyond three, or one zero at both ends:\n%s", r.Text)
		}
	}
	if got := pw.worthMonths; got[len(got)-1] != 3 { // September … November
		t.Fatalf("months asked: %v", got)
	}

	// No change over the month: ±0. September against August: RUB and USD
	// are new then (no change shown); EUR and GBP are zero at both ends.
	nw := netWorthFixture()
	nw.Months[2].Positions[0].NetMinor = 11_300_000_00
	pw.worth[e.hh] = nw
	r, _ := e.notice(notify.KindMonthlyReport, oct, true)
	mustContain(t, r.Text, "💼 <b>Oila boyligi:</b> 11 300 000 soʻm (oyda ±0) · ")
	sep := notify.MonthlyReportPayload{HouseholdID: e.hh, Month: "2026-09",
		From: time.Date(2026, 8, 31, 19, 0, 0, 0, time.UTC), To: time.Date(2026, 9, 30, 19, 0, 0, 0, time.UTC)}
	r, _ = e.notice(notify.KindMonthlyReport, sep, true)
	mustContain(t, r.Text, "💼 <b>Oila boyligi:</b> 11 300 000 soʻm (oyda +2 300 000) · 5 000 RUB · 100 USD\n")
	if got := pw.worthMonths; got[len(got)-1] != 4 {
		t.Fatalf("months asked: %v", got)
	}

	// A household without currencies (or all zero at both ends): no line,
	// the debts follow the goals as before.
	delete(pw.worth, e.hh)
	r, _ = e.notice(notify.KindMonthlyReport, oct, true)
	if strings.Contains(r.Text, "Oila boyligi") || !strings.Contains(r.Text, "\n\n🤝 <b>Ochiq qarzlar:</b>") {
		t.Fatalf("an empty net worth line:\n%s", r.Text)
	}
	pw.worth[e.hh] = planning.NetWorth{Currencies: []string{"UZS"}, Months: []planning.NetWorthMonth{
		{Month: "2026-09", Positions: []planning.NetWorthPosition{{Currency: "UZS"}}},
		{Month: "2026-10", Positions: []planning.NetWorthPosition{{Currency: "UZS"}}},
		{Month: "2026-11", Positions: []planning.NetWorthPosition{{Currency: "UZS", NetMinor: 1, AccountsMinor: 1}}},
	}}
	if r, _ = e.notice(notify.KindMonthlyReport, oct, true); strings.Contains(r.Text, "Oila boyligi") {
		t.Fatalf("a currency zero at both ends:\n%s", r.Text)
	}

	// A report delayed past the window (24 months) has no line and asks nothing.
	pw.worth[e.hh] = netWorthFixture()
	calls := len(pw.worthMonths)
	old := notify.MonthlyReportPayload{HouseholdID: e.hh, Month: "2024-10",
		From: time.Date(2024, 9, 30, 19, 0, 0, 0, time.UTC), To: time.Date(2024, 10, 31, 19, 0, 0, 0, time.UTC)}
	if r, _ = e.notice(notify.KindMonthlyReport, old, true); strings.Contains(r.Text, "Oila boyligi") || len(pw.worthMonths) != calls {
		t.Fatalf("a report out of the window (%v):\n%s", pw.worthMonths, r.Text)
	}
}

func TestSignedAmount(t *testing.T) {
	for minor, want := range map[int64]string{1_200_000_00: "+1 200 000", -50: "−0,50", -749_50: "−749,50", 0: "±0", math.MinInt64: "−92 233 720 368 547 758,08"} {
		if got := signedAmount(minor); got != want {
			t.Errorf("%d: %q, want %q", minor, got, want)
		}
	}
}

func TestWeeklyDigestNotice(t *testing.T) {
	e := planEnv(t)
	reportFixture(e)
	d := e.w.plan().digests[e.hh]
	d.Totals = []planning.DigestTotal{{Currency: "UZS", ExpenseMinor: 1_250_000_00, IncomeMinor: 5_000_000_00}, {Currency: "USD", ExpenseMinor: 20_00}}
	d.Budgets = d.Budgets[:2]
	e.w.plan().digests[e.hh] = d
	// The previous week, read from the ledger summary.
	e.w.tx(e.hh, ledger.Transaction{Type: "expense", AmountMinor: 1_116_000_00, Currency: "UZS", OccurredAt: time.Date(2026, 11, 3, 6, 0, 0, 0, time.UTC)})
	p := notify.WeeklyDigestPayload{HouseholdID: e.hh, WeekStart: "2026-11-09",
		From: time.Date(2026, 11, 8, 19, 0, 0, 0, time.UTC), To: time.Date(2026, 11, 15, 19, 0, 0, 0, time.UTC)}
	r, err := e.notice(notify.KindWeeklyDigest, p, true)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, r.Text, "🗓 <b>Haftalik xulosa: 9–15-noyabr</b> · «Bizning uy»",
		"Xarajat: <b>1 250 000 soʻm · 20 USD</b>", "Daromad: <b>5 000 000 soʻm</b>",
		"📈 Xarajat oʻtgan haftadan 12% koʻp (oʻtgan hafta: 1 116 000 soʻm)",
		"📈 Oʻtgan hafta xarajat yoʻq edi (USD)",
		"<b>Eng koʻp xarajat (soʻm)</b>", "<b>Byudjetlar · noyabr</b>", "⚠️ Oziq-ovqat: 3 000 000 / 3 500 000 soʻm (85%)",
		"🛑 Transport: 900 000 / 600 000 soʻm (150%)")
	if r.Markup != nil || strings.Contains(r.Text, "Ota") || strings.Contains(r.Text, "Maxfiy") {
		t.Fatalf("digest shows more than the household level:\n%s", r.Text)
	}
	if strings.Contains(r.Text, "Odatdagidan") || len(e.w.plan().unusualMonths) != 0 {
		t.Fatalf("the weekly digest compares with usual:\n%s", r.Text)
	}
	if strings.Contains(r.Text, "Oila boyligi") || len(e.w.plan().worthMonths) != 0 {
		t.Fatalf("the weekly digest shows the net worth:\n%s", r.Text)
	}
	showText(t, "weekly_digest", r.Text)
	// Fewer than the previous week, and the same.
	e.w.tx(e.hh, ledger.Transaction{Type: "expense", AmountMinor: 384_000_00, Currency: "UZS", OccurredAt: time.Date(2026, 11, 4, 6, 0, 0, 0, time.UTC)})
	r, _ = e.notice(notify.KindWeeklyDigest, p, true)
	mustContain(t, r.Text, "📉 Xarajat oʻtgan haftadan 17% kam (oʻtgan hafta: 1 500 000 soʻm)")
	d.Totals[0].ExpenseMinor = 1_500_000_00
	e.w.plan().digests[e.hh] = d
	r, _ = e.notice(notify.KindWeeklyDigest, p, true)
	mustContain(t, r.Text, "➖ Xarajat oʻtgan haftadagidek (1 500 000 soʻm)")
	// Privately it is never sent; across months the label names both.
	if _, err := e.notice(notify.KindWeeklyDigest, p, false); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("private digest: %v", err)
	}
	if got := periodLabel("uz", time.Date(2026, 10, 25, 19, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 19, 0, 0, 0, time.UTC), location("Asia/Tashkent")); got != "26-oktyabr – 1-noyabr" {
		t.Fatalf("label %q", got)
	}
}

func TestDocumentNotices(t *testing.T) {
	e := planEnv(t)
	pw := e.w.plan()
	pw.json[e.hh] = `{"household":{}}`
	pw.csv[e.hh] = "\xef\xbb\xbfSana;Vaqt\r\n"
	r, err := e.notice(notify.KindHouseholdBackup, notify.HouseholdBackupPayload{HouseholdID: e.hh, On: "2026-11-01"}, false)
	if err != nil || r.Doc == nil || r.Text != "" {
		t.Fatalf("backup: %+v %v", r, err)
	}
	mustContain(t, r.Doc.Caption, "🗄 <b>«Bizning uy» xonadonining oylik nusxasi</b> · 15-noyabr 2026", "moliyaviy maʼlumotlari")
	if r.Doc.Name != "rozgor-nusxa-"+id64(e.hh)+"-20261115.json" {
		t.Fatalf("name %q", r.Doc.Name)
	}
	showText(t, "household_backup izohi ("+r.Doc.Name+")", r.Doc.Caption)
	// A group never gets a document.
	if _, err := e.notice(notify.KindHouseholdBackup, notify.HouseholdBackupPayload{}, true); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("group backup: %v", err)
	}
	from, to := time.Date(2026, 10, 31, 19, 0, 0, 0, time.UTC), time.Date(2026, 11, 15, 19, 0, 0, 0, time.UTC)
	r, err = e.notice(notify.KindExportCSV, notify.ExportCSVPayload{HouseholdID: e.hh, From: from, To: to}, false)
	if err != nil || r.Doc == nil || r.Doc.Name != "rozgor-amallar-20261101-20261115.csv" {
		t.Fatalf("csv: %+v %v", r.Doc, err)
	}
	mustContain(t, r.Doc.Caption, "📄 <b>«Bizning uy» · amallar</b>\n1-noyabr – 15-noyabr", "Excel")
	var b strings.Builder
	if err := r.Doc.Write(context.Background(), &b); err != nil || b.String() != pw.csv[e.hh] {
		t.Fatalf("csv bytes %q %v", b.String(), err)
	}
	showText(t, "export_csv izohi ("+r.Doc.Name+")", r.Doc.Caption)
	if _, err := e.notice(notify.KindExportCSV, notify.ExportCSVPayload{From: to, To: from}, false); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("bad range: %v", err)
	}
	// The same export as an Excel workbook: its own name, the same caption.
	csvCaption := r.Doc.Caption
	r, err = e.notice(notify.KindExportCSV, notify.ExportCSVPayload{HouseholdID: e.hh, From: from, To: to, Format: "xlsx"}, false)
	if err != nil || r.Doc == nil || r.Doc.Name != "rozgor-amallar-20261101-20261115.xlsx" || r.Doc.Caption != csvCaption {
		t.Fatalf("xlsx: %+v %v", r.Doc, err)
	}
	b.Reset()
	if err := r.Doc.Write(context.Background(), &b); err != nil || b.String() != "xlsx:"+pw.csv[e.hh] {
		t.Fatalf("xlsx bytes %q %v", b.String(), err)
	}
	if _, err := e.notice(notify.KindExportCSV, notify.ExportCSVPayload{HouseholdID: e.hh, From: from, To: to, Format: "pdf"}, false); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("unknown format: %v", err)
	}
	// No longer an owner: no backup.
	e.w.members[e.user][0].Role = "adult"
	if _, err := e.notice(notify.KindHouseholdBackup, notify.HouseholdBackupPayload{}, false); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("adult backup: %v", err)
	}
	// Other kinds are refused for a group.
	if _, err := e.notice(notify.KindConfirmRequest, notify.ConfirmRequestPayload{}, true); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("confirm to group: %v", err)
	}
}

func TestApproxUZS(t *testing.T) {
	for _, c := range []struct {
		minor int64
		rate  rates.Decimal
		want  int64
	}{
		{200_00, 12_734_5600, 2_546_912_00},   // 200 USD × 12 734,56 = 2 546 912 soʻm
		{1, 12_734_5600, 127_00},              // 0,01 USD = 127,35 soʻm → 127 soʻm
		{3, 1_5000, 0},                        // 0,03 × 1,5 = 0,045 soʻm
		{-200_00, 12_734_5600, -2_546_912_00}, //
		{1 << 60, 10_000_000 * 10_000, 0},     // beyond int64: shown as nothing
	} {
		if got := approxUZS(c.minor, c.rate); got != c.want {
			t.Errorf("approxUZS(%d, %s) = %d, want %d", c.minor, c.rate, got, c.want)
		}
	}
}
