package bot

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/gift"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// circleFx: real households, the real circle and gift services and a bot
// core on them (no Telegram: see the webhook tests for the I/O layer).
type circleFx struct {
	t    *testing.T
	st   *store.Store
	csvc *circle.Service
	gsvc *gift.Service
	lsvc *ledger.Service
	m    *Money
	msg  int
}

// person is a Telegram user with the household they belong to.
type person struct {
	tg, user, hh, member int64
	name                 string
}

func newCircleFx(t *testing.T) *circleFx {
	st := testdb.Store(t)
	// The bot and the gift ledger on a fixed day (dates render without a
	// year); circles on the real clock, like the invites' expiry in SQL.
	clock := clockAt("2026-11-15T07:00:00Z")
	f := &circleFx{t: t, st: st, csvc: &circle.Service{Store: st}, gsvc: &gift.Service{Store: st, Now: clock}, lsvc: &ledger.Service{Store: st}}
	f.m = &Money{Data: &DBData{Store: st}, Ledger: f.lsvc, Circles: f.csvc, Gifts: f.gsvc, AppURL: "https://r.example", Now: clock}
	return f
}

func (f *circleFx) user(first string) (tg, id int64) {
	tg = dbTgSeq.Add(1)
	return tg, dbScalar(f.t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tg, first)
}

// owner creates a household (seeded with its defaults) whose owner is a new
// user with the display name "Ega <tag>"; the household's own name is
// secret to every other household.
func (f *circleFx) owner(tag string) person {
	f.t.Helper()
	tg, uid := f.user(tag)
	hh := dbScalar(f.t, f.st, "INSERT INTO households (name, created_by) VALUES ($1, $2) RETURNING id", "Maxfiy uy "+tag, uid)
	m := dbScalar(f.t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', $3) RETURNING id",
		hh, uid, "Ega "+tag)
	if _, err := f.st.Pool.Exec(context.Background(), "SELECT seed_household_defaults($1, $2)", hh, m); err != nil {
		f.t.Fatal(err)
	}
	return person{tg: tg, user: uid, hh: hh, member: m, name: "Ega " + tag}
}

// join adds a new user to p's household with role.
func (f *circleFx) join(p person, role, name string) person {
	f.t.Helper()
	tg, uid := f.user(name)
	m := dbScalar(f.t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $4) RETURNING id",
		p.hh, uid, role, name)
	return person{tg: tg, user: uid, hh: p.hh, member: m, name: name}
}

func (f *circleFx) invite(circleID int64, admin person, uses int) string {
	f.t.Helper()
	inv, err := f.csvc.CreateInvite(context.Background(), admin.user, circleID, circle.InviteInput{BotUsername: "test_bot", MaxUses: uses})
	if err != nil {
		f.t.Fatalf("invite: %v", err)
	}
	_, token, _ := strings.Cut(inv.Link, "start="+circle.InvitePayloadPrefix)
	return token
}

// circle opens a circle "name" by admin (label "Oila <first>") and joins the
// others with labels from labels (in order).
func (f *circleFx) circle(name string, admin person, adminLabel string, others map[string]person) int64 {
	f.t.Helper()
	ctx := context.Background()
	c, err := f.csvc.Create(ctx, admin.user, circle.CreateInput{Name: name, HouseholdID: admin.hh, Label: &adminLabel})
	if err != nil {
		f.t.Fatalf("create circle: %v", err)
	}
	for label, p := range others {
		l := label
		if _, err := f.csvc.AcceptInvite(ctx, f.invite(c.ID, admin, 1), p.user, p.hh, &l); err != nil {
			f.t.Fatalf("join %s: %v", label, err)
		}
	}
	return c.ID
}

func (f *circleFx) pot(circleID int64, by person, kind, title, currency string, members map[person]int32, custodian *int64, monthly *int64) int64 {
	f.t.Helper()
	var ms []circle.Member
	for p, w := range members {
		ms = append(ms, circle.Member{HouseholdID: p.hh, Weight: w})
	}
	p, err := f.csvc.CreatePot(context.Background(), by.user, circleID, circle.PotCreate{
		Kind: kind, Title: title, HouseholdID: by.hh, Currency: currency, Members: ms,
		CustodianHouseholdID: custodian, MonthlyMinor: monthly,
	})
	if err != nil {
		f.t.Fatalf("create pot: %v", err)
	}
	return p.ID
}

func (f *circleFx) expense(circleID, potID int64, by person, amount int64, note string) circle.Entry {
	f.t.Helper()
	e, _, err := f.csvc.CreateEntry(context.Background(), by.user, circleID, potID, circle.EntryCreate{
		Kind: circle.KindExpense, FromHouseholdID: by.hh, AmountMinor: amount, Note: note,
	})
	if err != nil {
		f.t.Fatalf("expense: %v", err)
	}
	return e
}

func (f *circleFx) transfer(circleID, potID int64, from, to person, amount int64) circle.Entry {
	f.t.Helper()
	e, _, err := f.csvc.CreateEntry(context.Background(), from.user, circleID, potID, circle.EntryCreate{
		Kind: circle.KindTransfer, FromHouseholdID: from.hh, ToHouseholdID: &to.hh, AmountMinor: amount,
	})
	if err != nil {
		f.t.Fatalf("transfer: %v", err)
	}
	return e
}

func (f *circleFx) start(p person, token string) reply {
	f.t.Helper()
	r, err := f.m.StartCircle(context.Background(), auth.TelegramUser{ID: p.tg}, token)
	if err != nil {
		f.t.Fatalf("start: %v", err)
	}
	return r
}

// press presses data as p in p's own private chat.
func (f *circleFx) press(p person, data string) circleResult {
	f.t.Helper()
	return f.pressIn(p, p.tg, data)
}

func (f *circleFx) pressIn(p person, chat int64, data string) circleResult {
	f.t.Helper()
	res, ok, err := f.m.CircleCallback(context.Background(), auth.TelegramUser{ID: p.tg}, chat, data)
	if err != nil || !ok {
		f.t.Fatalf("%q: ok=%v err=%v", data, ok, err)
	}
	return res
}

func (f *circleFx) send(p person, text string) reply {
	f.t.Helper()
	f.msg++
	r, ok, err := f.m.Message(context.Background(), Incoming{
		ChatID: p.tg, ChatType: "private", MessageID: f.msg, From: auth.TelegramUser{ID: p.tg}, Text: text,
	})
	if err != nil || !ok {
		f.t.Fatalf("%q: ok=%v err=%v", text, ok, err)
	}
	return r
}

// lastPayload is the newest notification of kind for p.
func (f *circleFx) lastPayload(p person, kind string) notify.Notification {
	f.t.Helper()
	var id int64
	var b []byte
	if err := f.st.Pool.QueryRow(context.Background(),
		"SELECT id, payload FROM notifications WHERE user_id = $1 AND kind = $2 ORDER BY id DESC LIMIT 1", p.user, kind).Scan(&id, &b); err != nil {
		f.t.Fatalf("no %s for %d: %v", kind, p.user, err)
	}
	return notify.Notification{ID: id, HouseholdID: p.hh, UserID: p.user, TelegramID: p.tg, Kind: kind, Payload: b, Locale: "uz"}
}

func (f *circleFx) notice(n notify.Notification) reply {
	f.t.Helper()
	r, err := f.m.Notice(context.Background(), n)
	if err != nil {
		f.t.Fatalf("notice %s: %v", n.Kind, err)
	}
	return r
}

func (f *circleFx) status(entryID int64) string {
	f.t.Helper()
	var s string
	if err := f.st.Pool.QueryRow(context.Background(), "SELECT confirm_status FROM circle_pot_entries WHERE id = $1", entryID).Scan(&s); err != nil {
		f.t.Fatal(err)
	}
	return s
}

// kbd lists a keyboard as "text|callback data|web app url".
func kbd(m *models.InlineKeyboardMarkup) []string {
	if m == nil {
		return nil
	}
	var out []string
	for _, row := range m.InlineKeyboard {
		for _, b := range row {
			u := ""
			if b.WebApp != nil {
				u = b.WebApp.URL
			}
			out = append(out, b.Text+"|"+b.CallbackData+"|"+u)
		}
	}
	return out
}

func callbackOf(t *testing.T, m *models.InlineKeyboardMarkup, prefix string) string {
	t.Helper()
	for _, b := range kbd(m) {
		parts := strings.Split(b, "|")
		if strings.HasPrefix(parts[1], prefix) {
			return parts[1]
		}
	}
	t.Fatalf("no %s button in %v", prefix, kbd(m))
	return ""
}

func hasCallback(m *models.InlineKeyboardMarkup, prefix string) bool {
	for _, b := range kbd(m) {
		if strings.HasPrefix(strings.Split(b, "|")[1], prefix) {
			return true
		}
	}
	return false
}

func hasURL(m *models.InlineKeyboardMarkup, url string) bool {
	for _, b := range kbd(m) {
		if strings.HasSuffix(b, "|"+url) {
			return true
		}
	}
	return false
}

func (f *circleFx) joinedRows(circleID, hh int64) int64 {
	return dbScalar(f.t, f.st, "SELECT count(*) FROM circle_households WHERE circle_id = $1 AND household_id = $2 AND left_at IS NULL", circleID, hh)
}

func TestCircleJoinFlow(t *testing.T) {
	f := newCircleFx(t)
	ctx := context.Background()
	a := f.owner("A")
	cid := f.circle("Aka-ukalar", a, "Oila A", nil)

	// One owned household: the circle's name, what others see, one confirm button.
	b := f.owner("B")
	token := f.invite(cid, a, 1)
	r := f.start(b, token)
	mustContain(t, r.Text, "«Aka-ukalar» oila doirasiga", "faqat umumiy ishlarni", "Hisoblaringiz, xarajatlaringiz va qarzlaringiz", "«Maxfiy uy B» xonadoni nomidan")
	if strings.Contains(r.Text, token) {
		t.Fatal("the token is shown")
	}
	join := callbackOf(t, r.Markup, cbCircleJoin+":")
	if join != "kj:"+token+":"+b36(b.hh) || len(kbd(r.Markup)) != 2 || !hasCallback(r.Markup, cbCircleDecline) || len(join) > maxCallbackData {
		t.Fatalf("buttons: %v", kbd(r.Markup))
	}
	// Pressed in another chat (a forwarded message): nothing.
	if res := f.pressIn(b, b.tg+1, join); res.Toast != T("uz", msgCircleNotYours) || res.Edit != nil || f.joinedRows(cid, b.hh) != 0 {
		t.Fatalf("foreign chat: %+v", res)
	}
	res := f.press(b, join)
	if res.Edit == nil || !strings.Contains(res.Edit.Text, "«Aka-ukalar» doirasiga qoʻshildi") || !strings.Contains(res.Edit.Text, "«Maxfiy uy B» nomi bilan") ||
		!hasURL(res.Edit.Markup, "https://r.example/circles/"+id64(cid)) {
		t.Fatalf("joined: %+v %v", res.Edit, kbd(res.Edit.Markup))
	}
	// A double tap joins once; the second tap says the household is in.
	res = f.press(b, join)
	if res.Edit == nil || res.Edit.Text != T("uz", msgCircleAlreadyIn) || f.joinedRows(cid, b.hh) != 1 {
		t.Fatalf("second tap: %+v", res.Edit)
	}
	// With a multi-use invite the second tap finds the household already in.
	c := f.owner("C")
	multi := f.invite(cid, a, 5)
	join = callbackOf(t, f.start(c, multi).Markup, cbCircleJoin+":")
	f.press(c, join)
	if res = f.press(c, join); res.Edit == nil || res.Edit.Text != T("uz", msgCircleAlreadyIn) || f.joinedRows(cid, c.hh) != 1 {
		t.Fatalf("second tap, multi-use: %+v", res.Edit)
	}
	// Opening the link again: already in.
	if r = f.start(c, multi); r.Text != T("uz", msgCircleAlreadyIn) || r.Markup != nil {
		t.Fatalf("again: %+v", r)
	}

	// Several owned households: one button each, then the choice joins that one.
	d := f.owner("D")
	d2 := dbScalar(t, f.st, "INSERT INTO households (name, created_by) VALUES ('Dacha', $1) RETURNING id", d.user)
	dm := dbScalar(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'D') RETURNING id", d2, d.user)
	if _, err := f.st.Pool.Exec(ctx, "SELECT seed_household_defaults($1, $2)", d2, dm); err != nil {
		t.Fatal(err)
	}
	r = f.start(d, multi)
	mustContain(t, r.Text, "Qaysi xonadoningiz nomidan")
	bs := kbd(r.Markup)
	if len(bs) != 3 || !slices.Contains(bs, "Maxfiy uy D|kj:"+multi+":"+b36(d.hh)+"|") || !slices.Contains(bs, "Dacha|kj:"+multi+":"+b36(d2)+"|") {
		t.Fatalf("choice: %v", bs)
	}
	f.press(d, "kj:"+multi+":"+b36(d2))
	if f.joinedRows(cid, d2) != 1 || f.joinedRows(cid, d.hh) != 0 {
		t.Fatal("the chosen household did not join")
	}
	// A crafted household the user does not own.
	if res = f.press(d, "kj:"+multi+":"+b36(a.hh+100000)); res.Edit == nil || res.Edit.Text != T("uz", msgCircleNotOwnerOf) {
		t.Fatalf("foreign household: %+v", res.Edit)
	}

	// No owned household: only a household's boshliq can join.
	adult := f.join(f.owner("E"), "adult", "Kattasi")
	if r = f.start(adult, multi); r.Text != T("uz", msgCircleNotOwner) || r.Markup != nil {
		t.Fatalf("not an owner: %+v", r)
	}

	// Not registered: register in the app first (the invite itself is valid).
	stranger := person{tg: dbTgSeq.Add(1)}
	r = f.start(stranger, multi)
	if r.Text != T("uz", msgCircleRegisterFirst) || !hasURL(r.Markup, "https://r.example") {
		t.Fatalf("unregistered: %+v", r)
	}
	if r = f.start(stranger, "nope"); r.Text != T("uz", msgCircleInviteNotFound) {
		t.Fatalf("unregistered, bad link: %+v", r)
	}

	// Each failure of the invite itself.
	g := f.owner("G")
	expired := f.invite(cid, a, 1)
	if _, err := f.st.Pool.Exec(ctx, "UPDATE circle_invites SET expires_at = now() - interval '1 hour' WHERE token_hash = $1", auth.HashToken(expired)); err != nil {
		t.Fatal(err)
	}
	revoked := f.invite(cid, a, 1)
	if _, err := f.st.Pool.Exec(ctx, "UPDATE circle_invites SET revoked_at = now() WHERE token_hash = $1", auth.HashToken(revoked)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ token, want string }{
		{"definitely-not-a-token", msgCircleInviteNotFound},
		{"bad token!", msgCircleInviteNotFound},
		{strings.Repeat("x", 80), msgCircleInviteNotFound},
		{expired, msgCircleInviteExpired},
		{revoked, msgCircleInviteRevoked},
		{token, msgCircleInviteUsedUp},
	} {
		if r := f.start(g, tc.token); r.Text != T("uz", tc.want) || r.Markup != nil {
			t.Errorf("%s: %q", tc.want, r.Text)
		}
	}
	// An invite that expires between the prompt and the press.
	late := f.invite(cid, a, 1)
	join = callbackOf(t, f.start(g, late).Markup, cbCircleJoin+":")
	if _, err := f.st.Pool.Exec(ctx, "UPDATE circle_invites SET expires_at = now() - interval '1 second' WHERE token_hash = $1", auth.HashToken(late)); err != nil {
		t.Fatal(err)
	}
	if res = f.press(g, join); res.Edit == nil || res.Edit.Text != T("uz", msgCircleInviteExpired) || f.joinedRows(cid, g.hh) != 0 {
		t.Fatalf("expired on press: %+v", res.Edit)
	}
	// The household is in 10 circles already: the limit.
	for i := range 10 {
		other := dbScalar(t, f.st, "INSERT INTO circles (name, created_by) VALUES ($1, $2) RETURNING id", "C"+id64(int64(i)), g.user)
		if _, err := f.st.Pool.Exec(ctx, "INSERT INTO circle_households (circle_id, household_id, label, is_admin) VALUES ($1, $2, 'G', true)", other, g.hh); err != nil {
			t.Fatal(err)
		}
	}
	join = callbackOf(t, f.start(g, f.invite(cid, a, 1)).Markup, cbCircleJoin+":")
	if res = f.press(g, join); res.Edit == nil || res.Edit.Text != T("uz", msgCircleHouseholdLimit) || f.joinedRows(cid, g.hh) != 0 {
		t.Fatalf("limit: %+v", res.Edit)
	}
	// Declining writes nothing.
	if res = f.press(g, cbCircleDecline); res.Edit == nil || res.Edit.Text != T("uz", msgJoinDeclined) {
		t.Fatalf("decline: %+v", res)
	}
	// Malformed data with a circle prefix.
	for _, bad := range []string{"kj:" + late, "kj:" + late + ":0", "kj:" + late + ":-1", "kj:a:b:c", "ka:1:2:3", "ka:1:2:3:4:5", "kf:1:2:3:ZZ", "kn:x"} {
		if res = f.press(g, bad); res.Toast != T("uz", msgStaleButton) || res.Edit != nil {
			t.Errorf("%q: %+v", bad, res)
		}
	}
}

// allowedQuotes: every «…» in a circle notification is one of the payload's
// own strings (or the button name the text refers to).
func allowedQuotes(t *testing.T, text string, allowed ...string) {
	t.Helper()
	allowed = append(allowed, "Berdim")
	for _, m := range regexp.MustCompile(`«([^»]*)»`).FindAllStringSubmatch(html.UnescapeString(text), -1) {
		if !slices.Contains(allowed, m[1]) {
			t.Errorf("«%s» is not from the payload:\n%s", m[1], text)
		}
	}
}

func circlePayload(t *testing.T, v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestCircleNoticeRendering(t *testing.T) {
	f := newCircleFx(t)
	b := f.owner("B")
	// Secrets the recipient's own database holds: never in a circle notice.
	secrets := []string{"Maxfiy uy", "Ega B", "Naqd pul"}
	to := int64(12)
	toLabel := "Oila B"
	entry := notify.CircleEntryPayload{
		CircleID: 3, CircleName: "Aka-ukalar", PotID: 7, PotTitle: "Toʻy <b>", PotKind: "event", EntryID: 99,
		Kind: "expense", FromHouseholdID: 11, FromLabel: "Oila A", AmountMinor: 50_000_000, Currency: "UZS",
		OccurredOn: "2026-11-10", Note: "osh & choy", CreatedByName: "Ali", RecipientHouseholdID: b.hh, RecipientLabel: "Oila B",
		Version: 1_763_000_000_123_456,
	}
	n := func(kind string, p any) notify.Notification {
		return notify.Notification{ID: 1, HouseholdID: b.hh, UserID: b.user, TelegramID: b.tg, Kind: kind, Payload: circlePayload(t, p), Locale: "uz"}
	}
	check := func(r reply, allowed ...string) {
		t.Helper()
		for _, s := range secrets {
			if strings.Contains(r.Text, s) {
				t.Errorf("%q in:\n%s", s, r.Text)
			}
		}
		if !r.HTML {
			t.Error("not HTML")
		}
		allowedQuotes(t, r.Text, allowed...)
	}
	potURL := "https://r.example/circles/3/pots/7"

	// circle_entry, an expense: who, in which pot, how much; a button into the pot.
	r := f.notice(n(notify.KindCircleEntry, entry))
	mustContain(t, r.Text, "👥 <b>Toʻy &lt;b&gt;</b> · «Aka-ukalar»", "Ali («Oila A» xonadoni) xarajat yozdi: <b>500 000 soʻm</b>.", "📝 osh &amp; choy", "10-noyabr")
	mustContain(t, r.Text, "Hammasini ilovada koʻring") // one notice per pot and 10 minutes
	check(r, "Aka-ukalar", "Oila A")
	if bs := kbd(r.Markup); len(bs) != 1 || !hasURL(r.Markup, potURL) {
		t.Fatalf("entry buttons: %v", bs)
	}
	// … a transfer between two other households, without an author name.
	tr := entry
	tr.Kind, tr.ToHouseholdID, tr.ToLabel, tr.CreatedByName, tr.Note = "transfer", &to, ptr("Oila C"), "", ""
	r = f.notice(n(notify.KindCircleEntry, tr))
	mustContain(t, r.Text, "«Oila A» xonadoni «Oila C» xonadoniga <b>500 000 soʻm</b> berganini yozdi.")
	check(r, "Aka-ukalar", "Oila A", "Oila C")

	// circle_transfer_request: the lead, Tasdiqlash / Rad etish on the payload's version, the pot.
	req := entry
	req.Kind, req.ToHouseholdID, req.ToLabel, req.Reason = "transfer", &to, &toLabel, notify.ReasonCreated
	r = f.notice(n(notify.KindCircleTransferRequest, req))
	mustContain(t, r.Text, "Oʻtkazmani tasdiqlang", "«Oila A» xonadoni sizga («Oila B») <b>500 000 soʻm</b> berganini yozdi.", "✍️ Yozgan: Ali")
	check(r, "Aka-ukalar", "Oila A", "Oila B")
	want := []string{
		T("uz", msgBtnAccept) + "|" + circleData(cbCircleAccept, 3, 7, 99, req.Version) + "|",
		T("uz", msgBtnReject) + "|" + circleData(cbCircleReject, 3, 7, 99, req.Version) + "|",
		"Umumiy ishni ochish||" + potURL,
	}
	if bs := kbd(r.Markup); !slices.Equal(bs, want) {
		t.Fatalf("request buttons: %v", bs)
	}
	req.Reason = notify.ReasonChanged
	r = f.notice(n(notify.KindCircleTransferRequest, req))
	mustContain(t, r.Text, "Oʻtkazma tuzatildi", "oʻtkazmani tuzatdi: endi sizga («Oila B») <b>500 000 soʻm</b>")

	// circle_transfer_rejected: the receiver rejected; correct it in the pot.
	rej := req
	rej.Reason = ""
	rej.ToLabel = ptr("Oila C")
	r = f.notice(n(notify.KindCircleTransferRejected, rej))
	mustContain(t, r.Text, "Oʻtkazma rad etildi", "«Oila C» xonadoni «Oila A» xonadoni yozgan <b>500 000 soʻm</b> oʻtkazmani rad etdi.", "tuzating yoki oʻchiring")
	check(r, "Aka-ukalar", "Oila A", "Oila C")
	if bs := kbd(r.Markup); len(bs) != 1 || !hasURL(r.Markup, potURL) {
		t.Fatalf("rejected buttons: %v", bs)
	}

	// circle_transfer_removed: text and the pot only (nothing to decide).
	rem := req
	rem.Reason = notify.ReasonDeleted
	r = f.notice(n(notify.KindCircleTransferRemoved, rem))
	mustContain(t, r.Text, "Oʻtkazma olib tashlandi", "«Oila A» xonadoni «Oila B» xonadoniga yozgan <b>500 000 soʻm</b> oʻtkazmani oʻchirdi.", "tasdiqlash shart emas")
	check(r, "Aka-ukalar", "Oila A", "Oila B")
	if bs := kbd(r.Markup); len(bs) != 1 || !hasURL(r.Markup, potURL) {
		t.Fatalf("removed buttons: %v", bs)
	}
	rem.Reason = notify.ReasonRetargeted
	r = f.notice(n(notify.KindCircleTransferRemoved, rem))
	mustContain(t, r.Text, "oʻtkazmani boshqa xonadonga oʻtkazdi.")
	if strings.Contains(r.Text, "Hammasini") {
		t.Fatal("the more-entries hint on a removed transfer")
	}

	// circle_fund_due: the amount, the shares, the keeper, "Berdim" and the pot.
	keeper := int64(11)
	fund := notify.CircleFundDuePayload{
		CircleID: 3, CircleName: "Aka-ukalar", PotID: 8, PotTitle: "Ota-onaga", CustodianHouseholdID: &keeper,
		CustodianLabel: ptr("Oila A"), HouseholdID: b.hh, Label: "Oila B", MonthlyMinor: 10_000_000, Weight: 2,
		AmountMinor: 20_000_000, Currency: "UZS", DueOn: "2026-11-05",
	}
	r = f.notice(n(notify.KindCircleFundDue, fund))
	mustContain(t, r.Text, "Oylik badal: Ota-onaga", "«Oila B» xonadonining badali: <b>200 000 soʻm</b> (2 ulush × 100 000 soʻm)",
		"Jamgʻarmani saqlaydi: «Oila A»", "Muddat: 5-noyabr", "«Berdim»ni bosing — «Oila A» xonadoniga")
	check(r, "Aka-ukalar", "Oila A", "Oila B")
	want = []string{"Berdim|" + circleData(cbCirclePaid, 3, 8, b.hh, 20261105) + "|", "Umumiy ishni ochish||https://r.example/circles/3/pots/8"}
	if bs := kbd(r.Markup); !slices.Equal(bs, want) {
		t.Fatalf("fund buttons: %v", bs)
	}
	// No keeper: no "Berdim".
	fund.CustodianHouseholdID, fund.CustodianLabel, fund.Weight, fund.AmountMinor = nil, nil, 1, 10_000_000
	r = f.notice(n(notify.KindCircleFundDue, fund))
	mustContain(t, r.Text, "saqlovchi xonadon belgilanmagan")
	if hasCallback(r.Markup, cbCirclePaid) || strings.Contains(r.Text, "ulush") || len(kbd(r.Markup)) != 1 {
		t.Fatalf("fund without keeper: %v", kbd(r.Markup))
	}

	// A payload for another household, a broken payload, an unknown kind:
	// permanent failures, nothing sent.
	other := entry
	other.RecipientHouseholdID = b.hh + 1
	for _, bad := range []notify.Notification{
		n(notify.KindCircleEntry, other),
		{ID: 1, HouseholdID: b.hh, UserID: b.user, Kind: notify.KindCircleTransferRequest, Payload: []byte(`{"occurredOn":`), Locale: "uz"},
		n("circle_future_kind", entry),
	} {
		if _, err := f.m.Notice(context.Background(), bad); !errors.Is(err, notify.ErrPermanent) {
			t.Errorf("%s: %v", bad.Kind, err)
		}
	}
	// A recipient who left the household: skipped.
	gone := n(notify.KindCircleEntry, entry)
	gone.HouseholdID = b.hh + 1
	if _, err := f.m.Notice(context.Background(), gone); !errors.Is(err, errNoticeSkip) {
		t.Errorf("not a member: %v", err)
	}
	// Never for a group.
	if _, err := f.m.GroupNotice(context.Background(), n(notify.KindCircleEntry, entry), b.user, "uz"); !errors.Is(err, notify.ErrPermanent) {
		t.Errorf("group: %v", err)
	}
}

func TestCircleConfirmFromButton(t *testing.T) {
	f := newCircleFx(t)
	ctx := context.Background()
	a, b := f.owner("A"), f.owner("B")
	cid := f.circle("Aka-ukalar", a, "Oila A", map[string]person{"Oila B": b})
	pot := f.pot(cid, a, circle.KindEvent, "Toʻy", "UZS", map[person]int32{a: 1, b: 1}, nil, nil)
	potRow := "Umumiy ishni ochish||https://r.example" + potPath(cid, pot)

	// The request the receiving household's owner got, rendered and confirmed.
	e := f.transfer(cid, pot, a, b, 50_000_000)
	n := f.lastPayload(b, notify.KindCircleTransferRequest)
	r := f.notice(n)
	mustContain(t, r.Text, "«Oila A» xonadoni sizga («Oila B») <b>500 000 soʻm</b> berganini yozdi.", "✍️ Yozgan: Ega A")
	accept := callbackOf(t, r.Markup, cbCircleAccept+":")
	if accept != circleData(cbCircleAccept, cid, pot, e.ID, e.Version()) {
		t.Fatalf("accept data %q", accept)
	}
	// Another member of the same household, pressing in the recipient's chat: not theirs.
	wife := f.join(b, "adult", "Zuhra")
	if res := f.pressIn(wife, b.tg, accept); res.Toast != T("uz", msgCircleNotYours) || res.Outcome != "" || f.status(e.ID) != circle.StatusPending {
		t.Fatalf("other user: %+v", res)
	}
	// A stranger with the same data in their own chat: not found, nothing decided.
	stranger := f.owner("X")
	if res := f.press(stranger, accept); res.Outcome != T("uz", msgCircleEntryGone) || f.status(e.ID) != circle.StatusPending {
		t.Fatalf("stranger: %+v", res)
	}
	res := f.press(b, accept)
	if res.Outcome != T("uz", msgCircleAccepted) || res.Toast != T("uz", msgCircleAcceptedToast) || !slices.Equal(kbd(res.Markup), []string{potRow}) {
		t.Fatalf("accepted: %+v %v", res, kbd(res.Markup))
	}
	if f.status(e.ID) != circle.StatusConfirmed {
		t.Fatal("not confirmed")
	}
	// Pressed again (or Rad etish after Tasdiqlash): already decided.
	for _, d := range []string{accept, circleData(cbCircleReject, cid, pot, e.ID, e.Version())} {
		if res = f.press(b, d); res.Outcome != T("uz", msgCircleDecided) || f.status(e.ID) != circle.StatusConfirmed {
			t.Fatalf("already decided: %+v", res)
		}
	}

	// Changed after the message was sent: nothing decided, the user is told.
	e2 := f.transfer(cid, pot, a, b, 10_000_000)
	old := callbackOf(t, f.notice(f.lastPayload(b, notify.KindCircleTransferRequest)).Markup, cbCircleAccept+":")
	amount := int64(12_000_000)
	if _, err := f.csvc.UpdateEntry(ctx, a.user, cid, pot, e2.ID, circle.EntryPatch{AmountMinor: &amount}); err != nil {
		t.Fatal(err)
	}
	if res = f.press(b, old); res.Outcome != T("uz", msgCircleChangedSince) || !slices.Equal(kbd(res.Markup), []string{potRow}) || f.status(e2.ID) != circle.StatusPending {
		t.Fatalf("changed: %+v", res)
	}
	// The new request (reason changed) decides it.
	r = f.notice(f.lastPayload(b, notify.KindCircleTransferRequest))
	mustContain(t, r.Text, "Oʻtkazma tuzatildi", "<b>120 000 soʻm</b>")
	if res = f.press(b, callbackOf(t, r.Markup, cbCircleReject+":")); res.Outcome != T("uz", msgCircleRejectedDone) || f.status(e2.ID) != circle.StatusRejected {
		t.Fatalf("rejected: %+v", res)
	}
	// The recording household hears of the rejection.
	r = f.notice(f.lastPayload(a, notify.KindCircleTransferRejected))
	mustContain(t, r.Text, "«Oila B» xonadoni «Oila A» xonadoni yozgan <b>120 000 soʻm</b> oʻtkazmani rad etdi.")
	allowedQuotes(t, r.Text, "Aka-ukalar", "Oila A", "Oila B")

	// Deleted meanwhile: gone, the buttons are removed.
	e3 := f.transfer(cid, pot, a, b, 1_000_000)
	d3 := circleData(cbCircleAccept, cid, pot, e3.ID, e3.Version())
	if err := f.csvc.DeleteEntry(ctx, a.user, cid, pot, e3.ID); err != nil {
		t.Fatal(err)
	}
	if res = f.press(b, d3); res.Outcome != T("uz", msgCircleEntryGone) || res.Markup != nil {
		t.Fatalf("deleted: %+v", res)
	}
	// The sender cannot decide their own transfer from a crafted button.
	e4 := f.transfer(cid, pot, a, b, 1_000_000)
	if res = f.press(a, circleData(cbCircleAccept, cid, pot, e4.ID, e4.Version())); res.Toast != T("uz", msgCircleNotYours) || f.status(e4.ID) != circle.StatusPending {
		t.Fatalf("sender: %+v", res)
	}
}

func TestCircleFundPaidOnce(t *testing.T) {
	f := newCircleFx(t)
	a, b := f.owner("A"), f.owner("B")
	cid := f.circle("Aka-ukalar", a, "Oila A", map[string]person{"Oila B": b})
	monthly := int64(10_000_000)
	fund := f.pot(cid, a, circle.KindFund, "Ota-onaga", "UZS", map[person]int32{a: 1, b: 2}, &a.hh, &monthly)
	second := f.join(b, "owner", "Ikkinchi ega")
	entries := func() int64 {
		return dbScalar(t, f.st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1 AND from_household_id = $2", fund, b.hh)
	}
	paid := circleData(cbCirclePaid, cid, fund, b.hh, 20261105)
	res := f.press(b, paid)
	if !strings.Contains(res.Outcome, "Saqlovchi xonadonga 200 000 soʻm oʻtkazma yozildi") || res.Toast != T("uz", msgFundRecordedToast) ||
		!slices.Equal(kbd(res.Markup), []string{"Umumiy ishni ochish||https://r.example" + potPath(cid, fund)}) {
		t.Fatalf("paid: %+v", res)
	}
	if n := dbScalar(t, f.st, `SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1 AND kind = 'transfer' AND from_household_id = $2
		AND to_household_id = $3 AND amount_minor = 20000000 AND confirm_status = 'pending'`, fund, b.hh, a.hh); n != 1 {
		t.Fatal("the contribution is not a pending transfer to the keeper")
	}
	// The keeper's owner is asked to confirm it.
	mustContain(t, f.notice(f.lastPayload(a, notify.KindCircleTransferRequest)).Text, "«Oila B» xonadoni sizga («Oila A») <b>200 000 soʻm</b>")
	// A second tap, and the other owner's tap: already recorded.
	for _, p := range []person{b, second} {
		if res = f.press(p, paid); res.Outcome != T("uz", msgFundAlready) || entries() != 1 {
			t.Fatalf("again by %s: %+v (%d entries)", p.name, res, entries())
		}
	}
	// Two owners at once, for the next month: one entry.
	next := circleData(cbCirclePaid, cid, fund, b.hh, 20261205)
	var wg sync.WaitGroup
	for _, p := range []person{b, second, b, second} {
		wg.Go(func() {
			if _, ok, err := f.m.CircleCallback(context.Background(), auth.TelegramUser{ID: p.tg}, p.tg, next); err != nil || !ok {
				t.Errorf("concurrent: %v", err)
			}
		})
	}
	wg.Wait()
	if entries() != 2 {
		t.Fatalf("concurrent presses: %d entries", entries())
	}
	// The keeper's own household owes nothing; a malformed date writes nothing.
	if res = f.press(a, circleData(cbCirclePaid, cid, fund, a.hh, 20261105)); res.Outcome != T("uz", msgFundNothing) {
		t.Fatalf("keeper: %+v", res)
	}
	if res = f.press(b, circleData(cbCirclePaid, cid, fund, b.hh, 20261341)); res.Toast != T("uz", msgStaleButton) || entries() != 2 {
		t.Fatalf("bad date: %+v", res)
	}
	// Someone outside the circle, and a viewer of B: nothing.
	viewer := f.join(b, "viewer", "Kuzatuvchi")
	for _, p := range []person{f.owner("X"), viewer} {
		if res = f.press(p, circleData(cbCirclePaid, cid, fund, b.hh, 20270105)); res.Outcome != T("uz", msgCircleEntryGone) {
			t.Fatalf("%s: %+v", p.name, res)
		}
	}
	// A closed pot records nothing.
	closed := true
	if _, err := f.csvc.UpdatePot(context.Background(), a.user, cid, fund, circle.PotPatch{Closed: &closed}); err != nil {
		t.Fatal(err)
	}
	if res = f.press(b, circleData(cbCirclePaid, cid, fund, b.hh, 20270105)); res.Outcome != T("uz", msgCircleClosed) || entries() != 2 {
		t.Fatalf("closed: %+v", res)
	}
}

func TestCirclesCommand(t *testing.T) {
	f := newCircleFx(t)
	a, b, c, d := f.owner("A"), f.owner("B"), f.owner("C"), f.owner("D")

	// No circle yet: what a circle is and how to make one.
	r := f.send(a, "/doira")
	mustContain(t, r.Text, "Doira — bir nechta xonadon", "hisoblari, xarajatlari va qarzlari koʻrinmaydi", "ilovada yaratadi")
	if !hasURL(r.Markup, "https://r.example/circles/new") {
		t.Fatalf("none: %v", kbd(r.Markup))
	}

	cid := f.circle("Aka-ukalar", a, "Oila A", map[string]person{"Oila B": b})
	toy := f.pot(cid, a, circle.KindEvent, "Toʻy", "UZS", map[person]int32{a: 1, b: 1}, nil, nil)
	trip := f.pot(cid, b, circle.KindEvent, "Safar", "USD", map[person]int32{a: 1, b: 1}, nil, nil)
	f.expense(cid, toy, a, 50_000_000, "")
	f.expense(cid, trip, b, 10_000, "")
	other := f.circle("Qudalar", c, "Oila C", map[string]person{"Oila D": d})
	f.pot(other, c, circle.KindEvent, "Maʼraka", "UZS", map[person]int32{c: 1, d: 1}, nil, nil)

	// Positive in soʻm, negative in dollars: per pot, never added together.
	r = f.send(a, "/doira")
	mustContain(t, r.Text, "<b>«Aka-ukalar»</b>", "• Toʻy — Sizga <b>250 000 soʻm</b> qaytishi kerak", "• Safar — Siz <b>50 USD</b> berishingiz kerak")
	if strings.Contains(r.Text, "Jami") || strings.Contains(r.Text, "Qudalar") || strings.Contains(r.Text, "Maxfiy") {
		t.Fatalf("a:\n%s", r.Text)
	}
	if !hasURL(r.Markup, "https://r.example/circles/"+id64(cid)) {
		t.Fatalf("buttons: %v", kbd(r.Markup))
	}
	r = f.send(b, "/doira")
	mustContain(t, r.Text, "• Toʻy — Siz <b>250 000 soʻm</b> berishingiz kerak", "• Safar — Sizga <b>50 USD</b> qaytishi kerak")
	// Zero: everybody is even.
	r = f.send(c, "/doira")
	mustContain(t, r.Text, "<b>«Qudalar»</b>", T("uz", msgCircleSettled))
	if strings.Contains(r.Text, "Aka-ukalar") {
		t.Fatalf("c sees another circle:\n%s", r.Text)
	}

	// Two soʻm pots: a total for the currency; a transfer awaiting B.
	party := f.pot(cid, a, circle.KindEvent, "Maʼraka", "UZS", map[person]int32{a: 1, b: 1}, nil, nil)
	f.expense(cid, party, a, 10_000_000, "")
	f.transfer(cid, toy, b, a, 5_000_000)
	f.transfer(cid, toy, a, b, 2_000_000)
	r = f.send(a, "/doira")
	// Toʻy: 500 000 paid + 20 000 sent − 50 000 received − 250 000 share = 220 000; Maʼraka: +50 000.
	mustContain(t, r.Text, "• Toʻy — Sizga <b>220 000 soʻm</b>", "• Maʼraka — Sizga <b>50 000 soʻm</b>", "Jami: sizga <b>270 000 soʻm</b> qaytishi kerak",
		"Tasdiqlashingizni kutmoqda", "• «Oila B» → 50 000 soʻm · Toʻy («Aka-ukalar»)")
	if strings.Contains(r.Text, "USD</b> qaytishi") || strings.Count(r.Text, "Jami") != 1 {
		t.Fatalf("totals:\n%s", r.Text)
	}

	// A household member who is not an adult: circles are for the adults.
	viewer := f.join(a, "viewer", "Kuzatuvchi")
	if r = f.send(viewer, "/doira"); r.Text != T("uz", msgCirclesAdultsOnly) {
		t.Fatalf("viewer: %q", r.Text)
	}
	// Not registered.
	if r = f.send(person{tg: dbTgSeq.Add(1)}, "/doira"); r.Text != T("uz", msgUnknownUser) {
		t.Fatalf("unknown: %q", r.Text)
	}
	// In a group: silence.
	for _, cmd := range []string{"/doira", "/toyona Akmal"} {
		if _, ok, _ := f.m.Message(context.Background(), Incoming{ChatID: -100, ChatType: "supergroup", MessageID: 1, From: auth.TelegramUser{ID: a.tg}, Text: cmd}); ok {
			t.Errorf("%s answered in a group", cmd)
		}
	}
}

func (f *circleFx) gift(p person, dir, name string, cpID *int64, amount int64, currency, occasion, on string) gift.Gift {
	f.t.Helper()
	day, err := time.Parse(time.DateOnly, on)
	if err != nil {
		f.t.Fatal(err)
	}
	in := gift.Input{Direction: &dir, AmountMinor: &amount, Currency: &currency, Occasion: &occasion, OccurredOn: &day}
	if cpID != nil {
		in.CounterpartyID = cpID
	} else {
		in.Counterparty = &ledger.CounterpartyInput{Name: &name}
	}
	g, _, err := f.gsvc.Create(context.Background(), p.user, p.hh, in)
	if err != nil {
		f.t.Fatalf("gift: %v", err)
	}
	return g
}

func TestGiftsCommand(t *testing.T) {
	f := newCircleFx(t)
	a := f.owner("A")
	g1 := f.gift(a, gift.Given, "Akmal aka", nil, 50_000_000, "UZS", "Toʻy", "2026-05-10")
	akmal := g1.CounterpartyID
	f.gift(a, gift.Received, "", &akmal, 30_000_000, "UZS", "Beshik toʻyi", "2026-08-01")
	f.gift(a, gift.Given, "", &akmal, 10_000, "USD", "", "2026-09-01")
	akmaljon := f.gift(a, gift.Given, "Akmaljon", nil, 20_000_000, "UZS", "Sunnat toʻyi", "2026-07-07").CounterpartyID
	bobur := f.gift(a, gift.Received, "Bobur", nil, 40_000_000, "UZS", "", "2026-03-03").CounterpartyID
	// A counterparty of a debt only: no gifts, not shown.
	if _, err := f.lsvc.CreateCounterparty(context.Background(), a.user, a.hh, ledger.CounterpartyInput{Name: ptr("Akmal qoʻshni")}); err != nil {
		t.Fatal(err)
	}
	// Another household's gifts never show.
	x := f.owner("X")
	f.gift(x, gift.Given, "Akmal", nil, 99_000_000, "UZS", "", "2026-01-01")

	// One match: totals each way, the last records, the person's page and a new record.
	r := f.send(a, "/toyona Bobur")
	mustContain(t, r.Text, "🎁 <b>Bobur</b>", "Biz berganmiz: hali yoʻq", "Ular berishgan: <b>400 000 soʻm</b>", "• 3-mart — ular berdi 400 000 soʻm")
	want := []string{
		"Bobur||https://r.example/gifts/people/" + id64(bobur),
		"➕ Yozish||https://r.example/gifts/new?counterpartyId=" + id64(bobur),
		"Toʻyona daftari||https://r.example/gifts",
	}
	if bs := kbd(r.Markup); !slices.Equal(bs, want) {
		t.Fatalf("buttons: %v", bs)
	}
	// Several matches (any script, any spelling), currencies never added.
	for _, q := range []string{"/toyona akmal", "/toyona Акмал", "/toyona@rozgor_bot AKMAL"} {
		r = f.send(a, q)
		mustContain(t, r.Text, "🎁 <b>Akmal aka</b>", "Biz berganmiz: <b>500 000 soʻm · 100 USD</b>", "Ular berishgan: <b>300 000 soʻm</b>",
			"• 1-sentyabr — biz berdik 100 USD", "• 1-avgust · Beshik toʻyi — ular berdi 300 000 soʻm", "• 10-may · Toʻy — biz berdik 500 000 soʻm",
			"🎁 <b>Akmaljon</b>", "Biz berganmiz: <b>200 000 soʻm</b>")
		if strings.Contains(r.Text, "qoʻshni") || strings.Contains(r.Text, "990 000") {
			t.Fatalf("%s:\n%s", q, r.Text)
		}
		if !hasURL(r.Markup, "https://r.example/gifts/people/"+id64(akmal)) || !hasURL(r.Markup, "https://r.example/gifts/people/"+id64(akmaljon)) {
			t.Fatalf("%s buttons: %v", q, kbd(r.Markup))
		}
	}
	// No match.
	r = f.send(a, "/toyona Zafar")
	mustContain(t, r.Text, "«Zafar» boʻyicha toʻyona yozuvi topilmadi.")
	if !slices.Equal(kbd(r.Markup), []string{"Toʻyona daftari||https://r.example/gifts", "➕ Yangi yozuv||https://r.example/gifts/new"}) {
		t.Fatalf("none buttons: %v", kbd(r.Markup))
	}
	// No name: how to use it, and the gift ledger.
	r = f.send(a, "/toyona")
	if r.Text != T("uz", msgGiftsUsage) || !slices.Equal(kbd(r.Markup), []string{"Toʻyona daftari||https://r.example/gifts"}) {
		t.Fatalf("usage: %+v", r)
	}
	// A viewer reads it, but gets no button to write.
	viewer := f.join(a, "viewer", "Kuzatuvchi")
	r = f.send(viewer, "/toyona bobur")
	mustContain(t, r.Text, "Ular berishgan: <b>400 000 soʻm</b>")
	for _, b := range kbd(r.Markup) {
		if strings.Contains(b, "/gifts/new") {
			t.Fatalf("viewer can add: %v", kbd(r.Markup))
		}
	}
	// A child does not read the ledger.
	child := f.join(a, "child", "Bola")
	mustContain(t, f.send(child, "/toyona bobur").Text, T("uz", msgChildNotForYou))
}

func TestQuickEntryGiftHint(t *testing.T) {
	f := newCircleFx(t)
	a := f.owner("A")
	hint := "Toʻyona daftariga yozish||https://r.example/gifts/new"
	for _, tc := range []struct {
		text string
		want bool
	}{
		{"toʻy 500 ming", true},
		{"sovgʻa 200 ming", true},
		{"bozor 150 ming", false},
		{"+5 mln oylik", false},
	} {
		r := f.send(a, tc.text)
		if got := slices.Contains(kbd(r.Markup), hint); got != tc.want {
			t.Errorf("%q: hint %v, buttons %v", tc.text, got, kbd(r.Markup))
		}
		if !strings.Contains(r.Text, "yozildi") {
			t.Errorf("%q not recorded:\n%s", tc.text, r.Text)
		}
	}
	// Without the gift ledger feature: no hint.
	f.m.Gifts = nil
	if r := f.send(a, "toʻy 300 ming"); slices.Contains(kbd(r.Markup), hint) {
		t.Fatal("hint without the gift ledger")
	}
}
