package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// kidFx is smartFx with a child ("Bola") who has its own cash account.
type kidFx struct {
	*smartFx
	kidTg, kidUser, kid, kidCash int64
}

func newKidFx(t *testing.T) *kidFx {
	t.Helper()
	k := &kidFx{smartFx: newSmartFx(t)}
	k.kidTg, k.kidUser, k.kid = k.addMember("child", "Bola")
	acc, err := k.svc.CreateAccount(context.Background(), k.user, k.hh, ledger.AccountCreate{Name: "Choʻntak", Type: "cash", OwnerMemberID: &k.kid})
	if err != nil {
		t.Fatal(err)
	}
	k.kidCash = acc.ID
	return k
}

func TestBotChildQuickEntry(t *testing.T) {
	k := newKidFx(t)
	ctx := context.Background()
	// The parent records through the bot first: its last-used account must
	// never become the child's.
	k.say(k.tg, "taksi 25 ming karta", false)

	r := k.say(k.kidTg, "muzqaymoq 8000", false)
	mustContain(t, r.text, "✅ Xarajat yozildi", "<b>8 000 soʻm</b>", "👛 Choʻntak")
	tx := k.lastTx()
	if n := k.count(" AND id = $2 AND account_id = $3 AND created_by = $4 AND member_id = $4", tx, k.kidCash, k.kid); n != 1 {
		t.Fatal("child's entry not in its own wallet")
	}
	r = k.say(k.kidTg, "+20 000 choʻntak puli", false)
	mustContain(t, r.text, "✅ Daromad yozildi", "👛 Choʻntak")
	income := k.lastTx()
	// "karta" names no account of the child: still its own wallet.
	k.say(k.kidTg, "daftar 12 ming karta", false)
	if n := k.count(" AND created_by = $2 AND account_id <> $3", k.kid, k.kidCash); n != 0 {
		t.Fatal("a child's entry left its wallet")
	}

	// One account: nothing to switch to.
	id := ref(k.hh, tx)
	if p := k.press(k.kidTg, "ta:"+id); p.toast == "" || p.edited {
		t.Fatalf("account picker with one account: %+v", p)
	}
	// With a second own account the picker lists only the child's accounts.
	piggy, err := k.svc.CreateAccount(ctx, k.user, k.hh, ledger.AccountCreate{Name: "Choʻchqacha", Type: "cash", OwnerMemberID: &k.kid})
	if err != nil {
		t.Fatal(err)
	}
	p := k.press(k.kidTg, "ta:"+id)
	got := p.data("tb:")
	if len(got) != 2 {
		t.Fatalf("picker: %v", p.buttons)
	}
	for _, b := range got {
		if !strings.HasSuffix(b, ":"+id64(k.kidCash)) && !strings.HasSuffix(b, ":"+id64(piggy.ID)) {
			t.Fatalf("a foreign account in the child's picker: %v", got)
		}
	}
	p = k.press(k.kidTg, "tb:"+id+":"+id64(piggy.ID))
	mustContain(t, p.text, "👛 Choʻchqacha")

	// Forged callbacks naming the parent's accounts or entries.
	parentTx := dbScalar(t, k.st, "SELECT id FROM transactions WHERE household_id = $1 AND created_by = $2 AND type = 'expense'", k.hh, k.member)
	for data, want := range map[string]string{
		"tb:" + id + ":" + id64(k.cash):                          T("uz", msgStaleButton),
		"tb:" + id + ":" + id64(k.humo):                          T("uz", msgStaleButton),
		"tb:" + ref(k.hh, parentTx) + ":" + id64(k.kidCash):      T("uz", msgTxNotFound),
		"ts:" + ref(k.hh, parentTx) + ":" + id64(k.cats["kids"]): T("uz", msgTxNotFound),
		"td:" + ref(k.hh, parentTx):                              T("uz", msgTxNotFound),
		"ty:" + ref(k.hh, parentTx):                              T("uz", msgTxNotFound),
	} {
		if p := k.press(k.kidTg, data); p.toast != want {
			t.Errorf("%s: %+v (want %q)", data, p, want)
		}
	}
	if n := k.count(" AND id = $2 AND account_id = $3", tx, piggy.ID); n != 1 {
		t.Fatal("child's entry moved by a forged button")
	}
	if n := k.count(" AND id = $2 AND account_id = $3", parentTx, k.humo); n != 1 {
		t.Fatal("parent's entry touched by the child")
	}
	// A forged draft button with the parent's account.
	d := k.say(k.kidTg, "Oplata 5 000 UZS\n📍 KANSTOVAR\n15.11.2026 13:00", false)
	sb := d.data("sb:")
	if len(sb) != 2 {
		t.Fatalf("child draft accounts: %v", d.buttons)
	}
	tok := strings.Split(sb[0], ":")[2]
	if p := k.press(k.kidTg, "sb:"+id64(k.hh)+":"+tok+":"+id64(k.cash)); p.toast != T("uz", msgStaleButton) {
		t.Fatalf("forged draft account: %+v", p)
	}
	p = k.press(k.kidTg, "sb:"+id64(k.hh)+":"+tok+":"+id64(k.kidCash))
	before := k.count("")
	p = k.press(k.kidTg, p.data("ss:")[0])
	mustContain(t, p.text, "✅ Xarajat yozildi", "👛 Choʻntak")
	if k.count(" AND created_by = $2 AND account_id = $3 AND note = 'KANSTOVAR'", k.kid, k.kidCash) != 1 || k.count("") != before+1 {
		t.Fatal("child's bank draft not saved into its wallet")
	}

	// A child's category correction and its bank drafts teach nothing.
	p = k.press(k.kidTg, "ts:"+ref(k.hh, income)+":"+id64(k.cats["support"]))
	if !p.edited {
		t.Fatalf("child category change: %+v", p)
	}
	if n := dbScalar(t, k.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", k.hh); n != 0 {
		t.Fatalf("a child taught %d phrases", n)
	}
	k.expect("child", map[int64]int64{k.kidCash: 2_000_000 - 1_200_000 - 500_000, piggy.ID: -800_000})
}

func TestBotChildWalletAndCommands(t *testing.T) {
	k := newKidFx(t)
	ctx := context.Background()
	k.say(k.kidTg, "muzqaymoq 8000", false)

	// /hamyon without a goal.
	r := k.say(k.kidTg, "/hamyon", false)
	mustContain(t, r.text, "👛 <b>Hamyonim</b>", "• Choʻntak: <b>-8 000 soʻm</b>", "🎯 Maqsad hali yoʻq",
		"<b>Oxirgi yozuvlar</b>", "bugun · ➖ 8 000 soʻm", "muzqaymoq")
	for _, absent := range []string{"Humo", "Naqd pul", "Uy kassasi"} {
		if strings.Contains(r.text, absent) {
			t.Fatalf("/hamyon shows %q:\n%s", absent, r.text)
		}
	}
	if !strings.Contains(strings.Join(r.buttons, " "), "Roʻzgʻorni ochish") {
		t.Fatalf("no Mini App button: %v", r.buttons)
	}
	// A goal on its account: progress and what is left. A goal on a parent's
	// account is not the child's.
	if _, err := k.ps.CreateGoal(ctx, k.user, k.hh, planning.GoalCreate{Title: ptr("Velosiped"), TargetMinor: ptr(int64(100_000_000)), AccountID: &k.kidCash}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.ps.CreateGoal(ctx, k.user, k.hh, planning.GoalCreate{Title: ptr("Mashina"), TargetMinor: ptr(int64(100_000_000)), AccountID: &k.cash}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.svc.CreateTransaction(ctx, k.user, k.hh, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: 25_000_000, AccountID: k.cash, ToAccountID: k.kidCash, Purpose: "allowance",
	}); err != nil {
		t.Fatal(err)
	}
	r = k.say(k.kidTg, "/hamyon", false)
	mustContain(t, r.text, "🎯 <b>Velosiped</b>: 242 000 / 1 000 000 soʻm (24%)", "Yana 758 000 soʻm kerak",
		"bugun · ➕ 250 000 soʻm · Ega berdi")
	for _, absent := range []string{"Mashina", "Naqd pul", "Maqsad hali yoʻq"} {
		if strings.Contains(r.text, absent) {
			t.Fatalf("/hamyon shows %q:\n%s", absent, r.text)
		}
	}
	// /balans and /maqsad are the wallet for a child.
	for _, cmd := range []string{"/balans", "/maqsad"} {
		mustContain(t, k.say(k.kidTg, cmd, false).text, "👛 <b>Hamyonim</b>")
	}
	// /bugun shows its own entries only.
	k.say(k.tg, "taksi 25 ming", false)
	b := k.say(k.kidTg, "/bugun", false)
	mustContain(t, b.text, "muzqaymoq")
	if strings.Contains(b.text, "taksi") {
		t.Fatalf("/bugun shows the parent's entry:\n%s", b.text)
	}
	// Not the child's: one friendly line.
	// (/kommunal and /tolovlar: utility_test.go, with the utilities wired.)
	for _, cmd := range []string{"/qarz", "/byudjet", "/nusxa", "/doira", "/toyona Akmal"} {
		if got := k.say(k.kidTg, cmd, false).text; got != T("uz", msgChildNotForYou) {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	// The help and the command hints list only what a child can use.
	h := k.say(k.kidTg, "/yordam", false)
	mustContain(t, h.text, "/hamyon", "/bugun", "Oldim")
	for _, absent := range []string{"/qarz", "/byudjet", "/doira", "/toyona", "/nusxa", "/kommunal", "/balans"} {
		if strings.Contains(h.text, absent) {
			t.Errorf("child help lists %s", absent)
		}
	}
	k.say(k.kidTg, "/start", false)
	k.api.mu.Lock()
	k.api.calls = nil
	k.api.mu.Unlock()
	// After a restart nothing is remembered: /start sets them again.
	k.bot.childChats = nil
	k.say(k.kidTg, "/start", false)
	// (say took the sendMessage; the hints call went to the API too.)
	if !k.bot.childChats[k.kidTg] {
		t.Fatal("child's command hints not set")
	}

	// An adult's /hamyon: own accounts only (not the shared card), and a hint
	// for an adult with none.
	a := k.say(k.tg, "/hamyon", false)
	mustContain(t, a.text, "👛 <b>Mening hisoblarim</b> · «Uy»", "• Naqd pul:", "🎯 <b>Mashina</b>", "taksi")
	if strings.Contains(a.text, "Humo") || strings.Contains(a.text, "Velosiped") || strings.Contains(a.text, "Maqsad hali yoʻq") {
		t.Fatalf("adult /hamyon:\n%s", a.text)
	}
	adultTg, _, _ := k.addMember("adult", "Opa")
	e := k.say(adultTg, "/hamyon", false)
	mustContain(t, e.text, "shaxsiy hisobingiz yoʻq")
	// An adult's /start resets the hints of its chat; a child's sets them.
	if k.bot.childChats[adultTg] {
		t.Fatal("adult chat marked as a child's")
	}
}

func TestBotChildPocketMoneyConfirm(t *testing.T) {
	k := newKidFx(t)
	ctx := context.Background()
	give := func(amount int64) ledger.Transaction {
		t.Helper()
		tr, _, err := k.svc.CreateTransaction(ctx, k.user, k.hh, ledger.NewTransaction{
			Type: ledger.TypeTransfer, AmountMinor: amount, AccountID: k.cash, ToAccountID: k.kidCash, Purpose: "allowance",
		})
		if err != nil || tr.ConfirmStatus != ledger.ConfirmPending {
			t.Fatalf("transfer: %+v %v", tr, err)
		}
		return tr
	}
	deliver := func() sentMsg {
		t.Helper()
		for range 3 {
			if _, _, err := k.sched.Deliver(ctx); err != nil {
				t.Fatal(err)
			}
		}
		var out []sentMsg
		for _, c := range k.api.take("sendMessage") {
			if c.fields["chat_id"] == id64(k.kidTg) {
				out = append(out, decodeSent(t, c))
			}
		}
		if len(out) != 1 {
			t.Fatalf("child got %d messages", len(out))
		}
		return out[0]
	}

	tr := give(2_000_000)
	m := deliver()
	mustContain(t, m.text, "🎁 <b>Ega</b> sizga <b>20 000 soʻm</b> berdi", "👛 Qayerga: Choʻntak", "Nima uchun: choʻntak puli", "Pulni oldingizmi?")
	for _, absent := range []string{"Naqd pul", "Qayerdan", "Tasdiqlash soʻrovi", "xabardorlik"} {
		if strings.Contains(m.text, absent) {
			t.Fatalf("child card names %q:\n%s", absent, m.text)
		}
	}
	if !strings.Contains(strings.Join(m.buttons, " "), "✅ Oldim|ca:") || !strings.Contains(strings.Join(m.buttons, " "), "❌ Olmadim|cr:") {
		t.Fatalf("buttons: %v", m.buttons)
	}
	accept := m.data("ca:")[0]
	r := k.press(k.kidTg, accept)
	mustContain(t, r.text, "Rahmat! Pul hamyoningizda.")
	if s := dbScalarText(t, k, "SELECT confirm_status FROM transactions WHERE id = $1", tr.ID); s != ledger.ConfirmConfirmed {
		t.Fatalf("status %s", s)
	}

	tr2 := give(1_000_000)
	m = deliver()
	r = k.press(k.kidTg, m.data("cr:")[0])
	mustContain(t, r.text, "«Olmadim» dedingiz — Ega buni koʻradi")
	if s := dbScalarText(t, k, "SELECT confirm_status FROM transactions WHERE id = $1", tr2.ID); s != ledger.ConfirmRejected {
		t.Fatalf("status %s", s)
	}
	if strings.Contains(r.text, "Naqd pul") {
		t.Fatalf("outcome names the source account:\n%s", r.text)
	}
}

func dbScalarText(t *testing.T, k *kidFx, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := k.st.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBotChildJoin(t *testing.T) {
	s := newSmartFx(t)
	ctx := context.Background()
	inv, err := s.hs.CreateInvite(ctx, s.user, s.hh, household.InviteInput{Role: "child", BotUsername: "rozgor_bot"})
	if err != nil {
		t.Fatal(err)
	}
	_, token, ok := strings.Cut(inv.Link, "start="+household.JoinPayloadPrefix)
	if !ok {
		t.Fatalf("link %q", inv.Link)
	}
	kidTg := dbTgSeq.Add(1)
	prompt := s.say(kidTg, "/start "+household.JoinPayloadPrefix+token, false)
	mustContain(t, prompt.text, "«Uy» xonadoniga taklif qilishdi", "bola sifatida", "oʻz hamyoningizni", "sizga koʻrinmaydi", "Qoʻshilasizmi?")
	if strings.Contains(prompt.text, "Rolingiz: bola") {
		t.Fatalf("plain role wording: %q", prompt.text)
	}
	join := prompt.data("ja:")
	if len(join) != 1 {
		t.Fatalf("buttons: %v", prompt.buttons)
	}
	s.post(map[string]any{"callback_query": map[string]any{
		"id": "q", "data": join[0],
		"from":    map[string]any{"id": kidTg, "is_bot": false, "first_name": "Ali"},
		"message": map[string]any{"message_id": 77, "date": 1, "text": "x", "chat": map[string]any{"id": kidTg, "type": "private"}},
	}})
	s.api.mu.Lock()
	calls := s.api.calls
	s.api.calls = nil
	s.api.mu.Unlock()
	var welcome, hints string
	for _, c := range calls {
		switch c.method {
		case "editMessageText":
			welcome = c.fields["text"]
		case "setMyCommands":
			hints = c.fields["commands"] + " " + c.fields["scope"]
		}
	}
	mustContain(t, welcome, "Xush kelibsiz", "«Uy» xonadoniga qoʻshildingiz", "hamyoningiz", "/hamyon", "muzqaymoq 8000", "Oldim")
	mustContain(t, hints, `"hamyon"`, `"chat"`, id64(kidTg))
	if strings.Contains(hints, `"qarz"`) || strings.Contains(hints, `"balans"`) {
		t.Fatalf("child hints: %s", hints)
	}
	var role string
	if err := s.st.Pool.QueryRow(ctx, "SELECT m.role FROM memberships m JOIN users u ON u.id = m.user_id WHERE u.telegram_id = $1", kidTg).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != "child" {
		t.Fatalf("role %s", role)
	}
	// The new child records into the wallet the invite opened for it.
	r := s.say(kidTg, "muzqaymoq 8000", false)
	mustContain(t, r.text, "✅ Xarajat yozildi", "👛 Naqd pul")
	h := s.say(kidTg, "/hamyon", false)
	mustContain(t, h.text, "👛 <b>Hamyonim</b>", "• Naqd pul: <b>-8 000 soʻm</b>")
}
