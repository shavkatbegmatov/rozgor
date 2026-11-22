package bot

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// secretFx is smartFx (a real household, "Ega" the owner, on the fake Bot
// API) on a clock the test moves, with an adult "Ali" who has his own cash
// account and writes secret expenses through /sirli.
type secretFx struct {
	*smartFx
	now                        time.Time
	aliTg, aliUser, ali, aliAc int64
	secretCat                  int64 // created on the first secret
}

// 12:00 on Tuesday 24 November 2026 in Tashkent.
const secretNow = "2026-11-24T07:00:00Z"

func newSecretFx(t *testing.T) *secretFx {
	t.Helper()
	f := &secretFx{}
	f.now, _ = time.Parse(time.RFC3339, secretNow)
	f.smartFx = newSmartFxAt(t, func() time.Time { return f.now })
	f.m = f.bot.money
	f.aliTg, f.aliUser, f.ali = f.addMember("adult", "Ali")
	acc, err := f.svc.CreateAccount(context.Background(), f.user, f.hh, ledger.AccountCreate{Name: "Alining naqdi", Type: "cash", OwnerMemberID: &f.ali})
	if err != nil {
		t.Fatal(err)
	}
	f.aliAc = acc.ID
	return f
}

func (f *secretFx) at(s string) {
	f.t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		f.t.Fatal(err)
	}
	f.now = tm
}

// draft sends "/sirli <text>" from tg: the draft and its "<household>:<token>".
func (f *secretFx) draft(tg int64, text string) (sentMsg, string) {
	f.t.Helper()
	d := f.say(tg, "/sirli "+text, false)
	presets := d.data(cbSecretPreset + ":")
	if len(presets) != len(secretPresets) || len(d.data(cbSecretAsk+":")) != 1 || len(d.data(cbSecretCancel+":")) != 1 {
		f.t.Fatalf("%q: draft buttons %v\n%s", text, d.buttons, d.text)
	}
	parts := strings.Split(presets[0], ":")
	return d, parts[1] + ":" + parts[2]
}

// sayAs posts a private text with a given message id (Telegram delivering
// it again) and returns the messages the bot sent.
func (f *secretFx) sayAs(tg int64, id int, text string) []apiCall {
	f.t.Helper()
	f.post(map[string]any{"message": map[string]any{
		"message_id": id, "date": 1, "text": text,
		"chat": map[string]any{"id": tg, "type": "private"},
		"from": map[string]any{"id": tg, "is_bot": false, "first_name": "U"},
	}})
	return f.api.take("sendMessage")
}

// group posts a group message and returns the bot's messages to the group.
func (f *secretFx) group(tg, chat int64, text string) []apiCall {
	f.t.Helper()
	f.msg++
	f.post(map[string]any{"message": map[string]any{
		"message_id": f.msg, "date": 1, "text": text,
		"chat": map[string]any{"id": chat, "type": "supergroup", "title": "Oila"},
		"from": map[string]any{"id": tg, "is_bot": false, "first_name": "U"},
	}})
	return f.toChat("sendMessage", chat)
}

func (f *secretFx) toChat(method string, chat int64) []apiCall {
	var out []apiCall
	for _, c := range f.api.take(method) {
		if c.fields["chat_id"] == strconv.FormatInt(chat, 10) {
			out = append(out, c)
		}
	}
	return out
}

// planning enqueues and delivers what the scheduler has due now; the
// messages to chat.
func (f *secretFx) planning(chat int64) []apiCall {
	f.t.Helper()
	if _, err := f.sched.EnqueuePlanning(context.Background()); err != nil {
		f.t.Fatal(err)
	}
	for range 40 {
		if _, _, err := f.sched.Deliver(context.Background()); err != nil {
			f.t.Fatal(err)
		}
	}
	return f.toChat("sendMessage", chat)
}

// secretRow is the secret_expenses row of tx: "<until> <category> <note>".
func (f *secretFx) secretRow(tx int64) string {
	f.t.Helper()
	var until time.Time
	var cat int64
	var note string
	err := f.st.Pool.QueryRow(context.Background(),
		"SELECT secret_until, category_id, note FROM secret_expenses WHERE transaction_id = $1", tx).Scan(&until, &cat, &note)
	if err != nil {
		return ""
	}
	return until.Format(time.DateOnly) + " " + strconv.FormatInt(cat, 10) + " " + note
}

func (f *secretFx) secretCategory() int64 {
	return dbScalar(f.t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'secret'", f.hh)
}

// noLeak fails when text tells what the secret was.
func noLeak(t *testing.T, what, text string, hidden ...string) {
	t.Helper()
	for _, h := range hidden {
		if strings.Contains(text, h) {
			t.Fatalf("%s carries %q:\n%s", what, h, text)
		}
	}
}

// The whole flow: /sirli → a draft (nothing written, the taught phrase read
// but not counted) → a preset → one sealed expense. The owner sees it
// sealed, the author sees the real one only with ledger.ShowOwnSecrets; a
// second tap writes nothing; the group's alert and monthly report and every
// bot report show only "Sirli xarajat"; it opens on its date.
func TestDBSecretFromBot(t *testing.T) {
	ctx := context.Background()
	f := newSecretFx(t)
	kids := f.cats["kids"]
	chat := dbChatSeq()

	// Without an entry: how to use it. Income is refused.
	r := f.say(f.aliTg, "/sirli", false)
	mustContain(t, r.text, "🤫 <b>Sirli xarajat</b>", "<code>/sirli 250 ming velosiped Aliga</code>")
	r = f.say(f.aliTg, "/sirli +5 mln oylik", false)
	mustContain(t, r.text, T("uz", msgSecretNotExpense))
	r = f.say(f.aliTg, "/sirli velosiped", false)
	mustContain(t, r.text, "<code>/sirli 250 ming velosiped Aliga</code>")

	// The owner links the family group; budgets: the general limit and Bolalar.
	if msgs := f.group(f.tg, chat, "/ulash"); len(msgs) != 1 || !strings.Contains(msgs[0].fields["text"], "ulandi") {
		t.Fatalf("link: %+v", msgs)
	}
	if _, err := f.ps.CreateBudget(ctx, f.user, f.hh, planning.BudgetCreate{CategoryID: &kids, AmountMinor: ptr(int64(100_000_00))}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ps.CreateBudget(ctx, f.user, f.hh, planning.BudgetCreate{AmountMinor: ptr(int64(250_000_00))}); err != nil {
		t.Fatal(err)
	}
	// The household taught "velosiped" → Bolalar long ago.
	if _, err := f.st.Pool.Exec(ctx, `INSERT INTO entry_aliases (household_id, phrase, category_id, hits, updated_at)
		VALUES ($1, 'velosiped', $2, 1, '2026-01-01T00:00:00Z')`, f.hh, kids); err != nil {
		t.Fatal(err)
	}
	aliasUntouched := func(what string) {
		t.Helper()
		if n := dbScalar(t, f.st, `SELECT count(*) FROM entry_aliases WHERE household_id = $1`, f.hh); n != 1 {
			t.Fatalf("%s: %d phrases (a secret taught one)", what, n)
		}
		if n := dbScalar(t, f.st, `SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND phrase = 'velosiped'
			AND hits = 1 AND updated_at = '2026-01-01T00:00:00Z'`, f.hh); n != 1 {
			t.Fatalf("%s: the phrase's use was counted", what)
		}
	}

	// In a group the command is refused and nothing is parsed or kept.
	msgs := f.group(f.aliTg, chat, "/sirli 100 ming gul")
	if len(msgs) != 1 || msgs[0].fields["text"] != T("uz", msgSecretGroup) {
		t.Fatalf("group: %+v", msgs)
	}

	// The draft: the real category (from the phrase), account and note, in
	// the author's private chat. Nothing is written.
	d, ref := f.draft(f.aliTg, "300 ming velosiped")
	mustContain(t, d.text, "🤫 <b>Sirli xarajat</b> · «Uy»", "💵 <b>300 000 soʻm</b>", "🏷 Bolalar", "👛 Alining naqdi",
		"📅 bugun", "📝 velosiped", "Qaysi sanagacha sir saqlansin?")
	mustContain(t, strings.Join(d.buttons, " "), "1 hafta|xp:"+ref+":1|", "2 hafta|xp:"+ref+":2|", "1 oy|xp:"+ref+":3|",
		"3 oy|xp:"+ref+":4|", "📅 Sanani yozish|xd:"+ref+"|", "✖️ Bekor qilish|xc:"+ref+"|")
	if n := f.count(""); n != 0 {
		t.Fatalf("a draft wrote %d transactions", n)
	}
	aliasUntouched("draft")

	// The owner cannot press Ali's draft (drafts are the user's own).
	if p := f.press(f.tg, "xp:"+ref+":1"); p.text != T("uz", msgSecretGone) || f.count("") != 0 {
		t.Fatalf("another user's press: %+v", p)
	}

	// "2 hafta": sealed until 8 December.
	r = f.press(f.aliTg, "xp:"+ref+":2")
	mustContain(t, r.text, "🤫 <b>Sirli xarajat yozildi</b> · «Uy»", "💵 <b>300 000 soʻm</b>", "🏷 Bolalar", "📝 velosiped",
		"🔓 8-dekabr 2026 kuni hammaga ochiladi")
	if r.toast != T("uz", msgSecretSavedToast) {
		t.Fatalf("toast %q", r.toast)
	}
	tx := f.lastTx()
	if len(r.buttons) != 1 || r.buttons[0] != "🗑 Oʻchirish|td:"+id64(f.hh)+":"+id64(tx)+"|" {
		t.Fatalf("saved buttons: %v", r.buttons)
	}
	f.secretCat = f.secretCategory()
	if n := f.count(" AND id = $2 AND type = 'expense' AND amount_minor = 30000000 AND account_id = $3 AND category_id = $4"+
		" AND note = '' AND source = 'bot' AND created_by = $5 AND client_id IS NOT NULL", tx, f.aliAc, f.secretCat, f.ali); n != 1 {
		t.Fatal("not recorded sealed by Ali")
	}
	if got := f.secretRow(tx); got != "2026-12-08 "+id64(kids)+" velosiped" {
		t.Fatalf("secret row %q", got)
	}
	if n := dbScalar(t, f.st, "SELECT count(*) FROM postings WHERE transaction_id = $1 AND category_id = $2", tx, f.secretCat); n != 1 {
		t.Fatal("the category posting is not sealed")
	}
	aliasUntouched("save")

	// A double tap, another preset, a cancel: the saved expense, never a second write.
	for _, data := range []string{"xp:" + ref + ":2", "xp:" + ref + ":1", "xc:" + ref, "xd:" + ref} {
		p := f.press(f.aliTg, data)
		if p.toast != T("uz", msgSecretAlreadyToast) || !strings.Contains(p.text, "8-dekabr 2026") || f.count("") != 1 {
			t.Fatalf("%s after saving: %+v", data, p)
		}
	}

	// Sealed for the owner and, without ShowOwnSecrets, for the author too;
	// the author's app view (ShowOwnSecrets) has the real one.
	for _, c := range []struct {
		what string
		ctx  context.Context
		user int64
		real bool
	}{
		{"owner", ctx, f.user, false},
		{"author in the bot", ctx, f.aliUser, false},
		{"owner asking for own secrets", ledger.ShowOwnSecrets(ctx), f.user, false},
		{"author in the app", ledger.ShowOwnSecrets(ctx), f.aliUser, true},
	} {
		got, err := f.svc.GetTransaction(c.ctx, c.user, f.hh, tx)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case !got.Secret:
			t.Fatalf("%s: not secret", c.what)
		case c.real && (*got.CategoryID != kids || got.Note != "velosiped" || got.SecretUntil == nil || *got.SecretUntil != "2026-12-08"):
			t.Fatalf("%s: %+v", c.what, got)
		case !c.real && (*got.CategoryID != f.secretCat || got.Note != "" || got.SecretUntil != nil):
			t.Fatalf("%s sees the secret: %+v", c.what, got)
		}
	}

	// The bot's reports: sealed for everyone, the author included.
	for _, tg := range []int64{f.tg, f.aliTg} {
		for _, cmd := range []string{"/bugun", "/oy", "/byudjet"} {
			r := f.say(tg, cmd, false)
			noLeak(t, cmd, strings.ReplaceAll(r.text, "Bolalar: 0 / 100 000 soʻm", ""), "velosiped", "Bolalar")
		}
	}
	mustContain(t, f.say(f.tg, "/bugun", false).text, "Sirli xarajat", "300 000 soʻm")

	// The group: the general limit alerts (the expense counts), Bolalar does
	// not (sealed), and nothing tells what it was.
	msgs = f.planning(chat)
	if len(msgs) == 0 {
		t.Fatal("no budget alert in the group")
	}
	alerted := false
	for _, m := range msgs {
		noLeak(t, "group alert", m.fields["text"], "velosiped", "Bolalar")
		alerted = alerted || strings.Contains(m.fields["text"], "300 000 soʻm")
	}
	if !alerted {
		t.Fatalf("no general limit alert: %+v", msgs)
	}

	// The November report in the group (1 December, still sealed).
	f.at("2026-12-01T04:30:00Z")
	msgs = f.planning(chat)
	report := ""
	for _, m := range msgs {
		noLeak(t, "monthly report", strings.ReplaceAll(m.fields["text"], "Bolalar: 0 / 100 000 soʻm (0%)", ""), "velosiped", "Bolalar")
		report += m.fields["text"]
	}
	mustContain(t, report, "Sirli xarajat — 300 000 soʻm")

	// A normal entry still reads and counts the taught phrase.
	f.say(f.tg, "velosiped 10 ming", false)
	if n := dbScalar(t, f.st, "SELECT hits FROM entry_aliases WHERE household_id = $1 AND phrase = 'velosiped'", f.hh); n != 2 {
		t.Fatalf("a normal entry's use not counted: %d", n)
	}

	// 8 December (Tashkent): it opens to everyone.
	if _, err := ledger.RevealSecrets(ctx, f.st, time.Date(2026, 12, 7, 19, 1, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.GetTransaction(ctx, f.user, f.hh, tx)
	if err != nil || got.Secret || *got.CategoryID != kids || got.Note != "velosiped" {
		t.Fatalf("revealed: %+v %v", got, err)
	}
}

// A typed date: "15.12" and friends; a wrong or out-of-range date keeps the
// question open and writes nothing (a bare number is never an expense
// then); the answer delivered again writes nothing; the next text is an
// entry again.
func TestDBSecretTypedDate(t *testing.T) {
	f := newSecretFx(t)
	_, ref := f.draft(f.aliTg, "50 ming gul")
	p := f.press(f.aliTg, "xd:"+ref)
	mustContain(t, p.text, "💬 <b>Qaysi sanagacha sir saqlansin?</b>", "<i>24.12.2026</i>", "<i>24.12</i>", "<i>2026-12-24</i>",
		"Eng erta — 25-noyabr 2026, eng kech — 25-noyabr 2027.", "🤫 50 000 soʻm · Sovgʻalar · Alining naqdi",
		"Keyingi xabaringiz sana sifatida olinadi")
	if p.toast != T("uz", msgAskToast) || len(p.data("xv:"+ref)) != 1 || len(p.data("xc:"+ref)) != 1 {
		t.Fatalf("prompt: %+v", p)
	}

	for _, c := range []struct{ text, want string }{
		{"ertaga", "Sanani tushunmadim"},
		{"31.02.2027", "Sanani tushunmadim"},
		{"15", "Sanani tushunmadim"}, // never an expense of 15 soʻm
		{"24.11.2026", "Eng erta — 25-noyabr 2026, eng kech — 25-noyabr 2027."},
		{"2027-11-26", "Bu sana toʻgʻri kelmaydi"},
	} {
		r := f.say(f.aliTg, c.text, false)
		mustContain(t, r.text, c.want, T("uz", msgStillOpen))
		if len(r.data("xv:"+ref)) != 1 || f.count("") != 0 {
			t.Fatalf("%q: %+v (%d written)", c.text, r, f.count(""))
		}
	}

	r := f.say(f.aliTg, "15.12", false)
	answer := f.msg
	mustContain(t, r.text, "🤫 <b>Sirli xarajat yozildi</b>", "🔓 15-dekabr 2026 kuni hammaga ochiladi")
	tx := f.lastTx()
	if got := f.secretRow(tx); got != "2026-12-15 "+id64(f.cats["gifts"])+" gul" {
		t.Fatalf("secret row %q", got)
	}
	// Telegram delivers the answer again: silence, nothing written.
	if sent := f.sayAs(f.aliTg, answer, "15.12"); len(sent) != 0 || f.count("") != 1 {
		t.Fatalf("redelivered answer: %+v, %d written", sent, f.count(""))
	}
	// The prompt's buttons now show what was saved.
	if p := f.press(f.aliTg, "xv:"+ref); !strings.Contains(p.text, "15-dekabr 2026") || p.toast != T("uz", msgSecretAlreadyToast) {
		t.Fatalf("back after saving: %+v", p)
	}
	// The next text is an ordinary entry.
	r = f.say(f.aliTg, "taksi 20 ming", false)
	mustContain(t, r.text, "✅ Xarajat yozildi", "<b>20 000 soʻm</b>")
	if f.count("") != 2 {
		t.Fatal("the entry after the answer was not recorded")
	}

	// ISO and full dates; a question that expired: a late date is explained,
	// not recorded.
	for _, typed := range []string{"2026-12-31", "31.12.2026"} {
		_, ref := f.draft(f.aliTg, "1 ming gul")
		f.press(f.aliTg, "xd:"+ref)
		mustContain(t, f.say(f.aliTg, typed, false).text, "31-dekabr 2026 kuni")
	}
	n := f.count("")
	_, ref = f.draft(f.aliTg, "2 ming gul")
	f.press(f.aliTg, "xd:"+ref)
	f.now = f.now.Add(questionTTL + time.Minute)
	if r := f.say(f.aliTg, "2026-12-15", false); !strings.Contains(r.text, "⌛") || f.count("") != n {
		t.Fatalf("late date: %+v", r)
	}
}

// Who may not: a child, a viewer; who may: a proxy (the ledger allows it).
// Cancel, a forged or expired draft, the delete button and the sealed
// expense's other buttons.
func TestDBSecretRefusalsAndButtons(t *testing.T) {
	ctx := context.Background()
	f := newSecretFx(t)

	kidTg, _, kid := f.addMember("child", "Bola")
	if _, err := f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: "Choʻntak", Type: "cash", OwnerMemberID: &kid}); err != nil {
		t.Fatal(err)
	}
	if r := f.say(kidTg, "/sirli 10 ming muzqaymoq", false); r.text != T("uz", msgChildNotForYou) {
		t.Fatalf("child: %q", r.text)
	}
	viewerTg, _, _ := f.addMember("viewer", "Buvi")
	mustContain(t, f.say(viewerTg, "/sirli 10 ming gul", false).text, "Bu rol yozuv qoʻshish")
	if n := f.count(""); n != 0 {
		t.Fatal("written")
	}

	// A proxy writes it from the shared card (it has no account of its own).
	proxyTg, _, proxy := f.addMember("proxy", "Vakil")
	d, ref := f.draft(proxyTg, "20 ming gul")
	mustContain(t, d.text, "👛 Humo ·1234")
	f.press(proxyTg, "xp:"+ref+":1")
	if n := f.count(" AND created_by = $2 AND account_id = $3 AND category_id = $4", proxy, f.humo, f.secretCategory()); n != 1 {
		t.Fatal("the proxy's secret")
	}
	if got := f.secretRow(f.lastTx()); !strings.HasPrefix(got, "2026-12-01 ") {
		t.Fatalf("proxy secret row %q", got)
	}

	// Cancel: nothing written, the draft gone.
	_, ref = f.draft(f.aliTg, "30 ming gul")
	if p := f.press(f.aliTg, "xc:"+ref); p.text != T("uz", msgSecretCancelled) {
		t.Fatalf("cancel: %+v", p)
	}
	if p := f.press(f.aliTg, "xp:"+ref+":1"); p.text != T("uz", msgSecretGone) || f.count("") != 1 {
		t.Fatalf("after cancel: %+v", p)
	}
	// Unknown token; a secret draft's token in a bank draft's button.
	if p := f.press(f.aliTg, "xp:"+id64(f.hh)+":999:1"); p.text != T("uz", msgSecretGone) {
		t.Fatalf("unknown: %+v", p)
	}
	_, ref = f.draft(f.aliTg, "40 ming gul")
	if p := f.press(f.aliTg, "ss:"+ref); p.text != T("uz", msgDraftGone) || f.count("") != 1 {
		t.Fatalf("saved through a bank button: %+v", p)
	}
	// An expired draft.
	f.now = f.now.Add(draftTTL + time.Minute)
	if p := f.press(f.aliTg, "xp:"+ref+":1"); p.text != T("uz", msgSecretGone) || f.count("") != 1 {
		t.Fatalf("expired: %+v", p)
	}

	// Saved: the sealed view's buttons. Corrections are refused, the
	// delete asks first and deletes (the author only).
	_, ref = f.draft(f.aliTg, "60 ming gul")
	f.press(f.aliTg, "xp:"+ref+":3")
	tx := f.lastTx()
	id := id64(f.hh) + ":" + id64(tx)
	for _, data := range []string{"tc:" + id + ":0", "ta:" + id, "tx:" + id} {
		if p := f.press(f.aliTg, data); p.toast != T("uz", msgSecretEditInApp) || p.edited {
			t.Fatalf("%s: %+v", data, p)
		}
	}
	if p := f.press(f.tg, "ty:"+id); p.toast != T("uz", msgForbiddenShort) || f.secretRow(tx) == "" {
		t.Fatalf("the owner deleted Ali's secret: %+v", p)
	}
	p := f.press(f.aliTg, "td:"+id)
	mustContain(t, p.text, "60 000 soʻm", "Sirli xarajat")
	noLeak(t, "delete prompt", p.text, "gul", "Sovgʻalar")
	if p := f.press(f.aliTg, "tv:"+id); len(p.buttons) != 1 || !strings.Contains(p.buttons[0], "td:"+id) {
		t.Fatalf("sealed view: %+v", p)
	}
	p = f.press(f.aliTg, "ty:"+id)
	mustContain(t, p.text, "Yozuv oʻchirildi: 60 000 soʻm · Sirli xarajat.")
	if f.secretRow(tx) != "" || dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE id = $1", tx) != 0 {
		t.Fatal("not deleted")
	}
	// The draft's buttons after the deletion: gone, not written again.
	if p := f.press(f.aliTg, "xp:"+ref+":3"); p.text != T("uz", msgTxNotFound) || dbScalar(t, f.st, "SELECT count(*) FROM transactions WHERE id = $1", tx) != 0 {
		t.Fatalf("after deletion: %+v", p)
	}
}

// Russian: the draft, the buttons and the saved message.
func TestDBSecretRussian(t *testing.T) {
	f := newSecretFx(t)
	if _, err := f.st.Pool.Exec(context.Background(), "UPDATE users SET locale = 'ru' WHERE id = $1", f.aliUser); err != nil {
		t.Fatal(err)
	}
	d, ref := f.draft(f.aliTg, "300 тыс велосипед")
	mustContain(t, d.text, "🤫 <b>Секретный расход</b> · «Uy»", "💵 <b>300 000 сум</b>", "категория не определена",
		"📝 велосипед", "До какой даты хранить секрет?")
	mustContain(t, strings.Join(d.buttons, " "), "1 неделя|", "2 недели|", "1 месяц|", "3 месяца|", "📅 Ввести дату|", "✖️ Отменить|")
	p := f.press(f.aliTg, "xd:"+ref)
	mustContain(t, p.text, "До какой даты хранить секрет?", "Самая ранняя — 25 ноября 2026, самая поздняя — 25 ноября 2027.")
	mustContain(t, f.say(f.aliTg, "завтра", false).text, "Не удалось понять дату")
	p = f.press(f.aliTg, "xp:"+ref+":1")
	mustContain(t, p.text, "🤫 <b>Секретный расход записан</b>", "🔓 Откроется для всех 1 декабря 2026.")
	if p.toast != T("ru", msgSecretSavedToast) {
		t.Fatalf("toast %q", p.toast)
	}
	if !strings.HasPrefix(f.secretRow(f.lastTx()), "2026-12-01 ") {
		t.Fatal("not saved")
	}
	if r := f.say(f.aliTg, "/sirli +5 млн зарплата", false); r.text != T("ru", msgSecretNotExpense) {
		t.Fatalf("income: %q", r.text)
	}
}

// The reveal date is counted in the household's time zone with the injected
// clock: a second before midnight in Tashkent is still the old day, midnight
// the new one — for the presets, a typed date and the ledger alike.
func TestDBSecretDayBoundary(t *testing.T) {
	f := newSecretFx(t)
	save := func(entry, op string) string {
		t.Helper()
		_, ref := f.draft(f.aliTg, entry)
		p := f.press(f.aliTg, "xp:"+ref+":"+op)
		if p.toast != T("uz", msgSecretSavedToast) {
			t.Fatalf("%s: %+v", entry, p)
		}
		return strings.Fields(f.secretRow(f.lastTx()))[0]
	}
	typed := func(entry, date string) sentMsg {
		t.Helper()
		_, ref := f.draft(f.aliTg, entry)
		f.press(f.aliTg, "xd:"+ref)
		return f.say(f.aliTg, date, false)
	}

	f.at("2026-11-30T18:59:59Z") // 23:59:59, 30 November
	if got := save("10 ming gul", "1"); got != "2026-12-07" {
		t.Fatalf("1 week before midnight: %s", got)
	}
	if got := save("11 ming gul", "3"); got != "2026-12-30" {
		t.Fatalf("1 month before midnight: %s", got)
	}
	mustContain(t, typed("12 ming gul", "1.12").text, "🔓 1-dekabr 2026 kuni")

	f.at("2026-11-30T19:00:00Z") // 00:00, 1 December
	if got := save("13 ming gul", "1"); got != "2026-12-08" {
		t.Fatalf("1 week after midnight: %s", got)
	}
	if got := save("14 ming gul", "3"); got != "2027-01-01" {
		t.Fatalf("1 month after midnight: %s", got)
	}
	r := typed("15 ming gul", "1.12")
	mustContain(t, r.text, "Bu sana toʻgʻri kelmaydi", "Eng erta — 2-dekabr 2026")
	mustContain(t, f.say(f.aliTg, "2.12", false).text, "🔓 2-dekabr 2026 kuni")
}

// Telegram delivers the /sirli message again: another draft of the same
// expense. Its key comes from the message, so saving it writes nothing new —
// with the same date it is the saved one, with another a stated conflict.
func TestDBSecretRedeliveredCommand(t *testing.T) {
	f := newSecretFx(t)
	_, first := f.draft(f.aliTg, "70 ming gul")
	msg := f.msg
	again := func() string {
		t.Helper()
		sent := f.sayAs(f.aliTg, msg, "/sirli 70 ming gul")
		if len(sent) != 1 {
			t.Fatalf("redelivered command: %+v", sent)
		}
		d := decodeSent(t, sent[0])
		p := d.data(cbSecretPreset + ":")
		if len(p) != len(secretPresets) {
			t.Fatalf("second draft: %+v", d)
		}
		parts := strings.Split(p[0], ":")
		return parts[1] + ":" + parts[2]
	}
	second, third := again(), again()
	if second == first || third == first {
		t.Fatal("the same token for another draft")
	}
	if p := f.press(f.aliTg, "xp:"+first+":1"); p.toast != T("uz", msgSecretSavedToast) {
		t.Fatalf("first: %+v", p)
	}
	tx := f.lastTx()
	if p := f.press(f.aliTg, "xp:"+second+":1"); p.toast != T("uz", msgSecretAlreadyToast) || !strings.Contains(p.text, "1-dekabr 2026") {
		t.Fatalf("second, same date: %+v", p)
	}
	p := f.press(f.aliTg, "xp:"+third+":2")
	mustContain(t, p.text, T("uz", msgSecretAlready), "Sirli xarajat", "70 000 soʻm")
	if p.toast != T("uz", msgSecretAlreadyToast) || f.count("") != 1 || f.lastTx() != tx {
		t.Fatalf("third, another date: %+v (%d written)", p, f.count(""))
	}
	if got := f.secretRow(tx); !strings.HasPrefix(got, "2026-12-01 ") {
		t.Fatalf("the date changed: %q", got)
	}
}
