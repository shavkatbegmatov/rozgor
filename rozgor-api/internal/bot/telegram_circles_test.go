package bot

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// circleBot is the real bot (webhook mode) on the fake Bot API, with the
// circle fixture's services.
func circleBot(t *testing.T, f *circleFx) (*Bot, *formAPI) {
	t.Helper()
	api, url := newFormAPI(t)
	b, err := New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: url},
		Services{Ledger: f.lsvc, Data: f.m.Data, Circles: f.csvc, Gifts: f.gsvc}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	b.money.Now = f.m.Now
	b.username = "rozgor_bot"
	b.ready.Store(true)
	return b, api
}

func privateText(from int64, text string) string {
	t, _ := json.Marshal(text)
	return `{"update_id":1,"message":{"message_id":5,"date":1,"chat":{"id":` + id64(from) + `,"type":"private"},"from":{"id":` +
		id64(from) + `,"is_bot":false,"first_name":"A"},"text":` + string(t) + `}}`
}

// pressUpdate is a callback press by from on a message in chat (type kind)
// whose text starts with a bold "Soʻrov" (length 5 in UTF-16).
func pressUpdate(from, chat int64, kind, data string) string {
	return `{"update_id":2,"callback_query":{"id":"q","from":{"id":` + id64(from) + `,"is_bot":false,"first_name":"B"},"chat_instance":"x","data":"` + data + `",
		"message":{"message_id":7,"date":1,"chat":{"id":` + id64(chat) + `,"type":"` + kind + `"},"text":"Soʻrov matni",
		"entities":[{"type":"bold","offset":0,"length":5}]}}}`
}

func callsTo(calls []apiCall, chat int64) []apiCall {
	var out []apiCall
	for _, c := range calls {
		if c.fields["chat_id"] == id64(chat) {
			out = append(out, c)
		}
	}
	return out
}

func TestTelegramCircleFlows(t *testing.T) {
	f := newCircleFx(t)
	b, api := circleBot(t, f)
	a, o := f.owner("A"), f.owner("B")
	cid := f.circle("Aka-ukalar", a, "Oila A", nil)
	token := f.invite(cid, a, 1)

	// The commands are registered.
	b.setup(context.Background())
	cmds := api.take("setMyCommands")
	if len(cmds) == 0 || !strings.Contains(cmds[0].fields["commands"], `"doira"`) || !strings.Contains(cmds[0].fields["commands"], `"toyona"`) {
		t.Fatalf("commands: %+v", cmds)
	}

	// In a group: neither the invite nor the commands answer.
	for _, text := range []string{"/start circle_" + token, "/doira", "/toyona Akmal"} {
		b.webhook(t, groupUpdate(o.tg, text))
	}
	if c := api.take("sendMessage"); len(c) != 0 {
		t.Fatalf("answered in a group: %+v", c)
	}
	// The invite in the private chat: the prompt with its buttons.
	b.webhook(t, privateText(o.tg, "/start circle_"+token))
	c := api.take("sendMessage")
	if len(c) != 1 || c[0].fields["chat_id"] != id64(o.tg) || !strings.Contains(c[0].fields["text"], "«Aka-ukalar» oila doirasiga") ||
		c[0].fields["parse_mode"] != "HTML" || !strings.Contains(c[0].fields["reply_markup"], `"kj:`+token+":"+b36(o.hh)+`"`) {
		t.Fatalf("prompt: %+v", c)
	}
	// A join button pressed in a group joins nothing.
	join := "kj:" + token + ":" + b36(o.hh)
	b.webhook(t, pressUpdate(o.tg, testGroup, "supergroup", join))
	if f.joinedRows(cid, o.hh) != 0 || len(api.take("editMessageText")) != 0 {
		t.Fatal("joined from a group")
	}
	// Pressed in the private chat: joined, the prompt replaced, a button into the circle.
	b.webhook(t, pressUpdate(o.tg, o.tg, "private", join))
	e := api.take("editMessageText")
	if f.joinedRows(cid, o.hh) != 1 || len(e) != 1 || !strings.Contains(e[0].fields["text"], "doirasiga qoʻshildi") ||
		!strings.Contains(e[0].fields["reply_markup"], `"url":"https://r.example/circles/`+id64(cid)+`"`) {
		t.Fatalf("joined: %+v", e)
	}

	// A transfer request delivered by the scheduler, then decided from its button.
	pot := f.pot(cid, a, circle.KindEvent, "Toʻy", "UZS", map[person]int32{a: 1, o: 1}, nil, nil)
	entry := f.transfer(cid, pot, a, o, 50_000_000)
	sched := &notify.Scheduler{Store: f.st, Notifier: b}
	api.take("sendMessage")
	for range 5 {
		if _, _, err := sched.Deliver(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	sent := callsTo(api.take("sendMessage"), o.tg)
	accept := circleData(cbCircleAccept, cid, pot, entry.ID, entry.Version())
	// (B joined through the bot, so its label is its own name by default.)
	if len(sent) != 1 || !strings.Contains(sent[0].fields["text"], "«Oila A» xonadoni sizga («Maxfiy uy B»)") ||
		!strings.Contains(sent[0].fields["reply_markup"], `"`+accept+`"`) || strings.Contains(sent[0].fields["text"], "Maxfiy uy A") {
		t.Fatalf("delivered: %+v", sent)
	}
	// Another user pressing in that chat: nothing changes, nothing is edited.
	b.webhook(t, pressUpdate(a.tg, o.tg, "private", accept))
	if f.status(entry.ID) != circle.StatusPending || len(api.take("editMessageText")) != 0 {
		t.Fatal("decided by another user")
	}
	// The recipient: confirmed; the outcome is appended (formatting kept), the buttons replaced.
	b.webhook(t, pressUpdate(o.tg, o.tg, "private", accept))
	e = api.take("editMessageText")
	if f.status(entry.ID) != circle.StatusConfirmed || len(e) != 1 || e[0].fields["text"] != "Soʻrov matni\n\n"+T("uz", msgCircleAccepted) ||
		!strings.Contains(e[0].fields["entities"], `"bold"`) || e[0].fields["parse_mode"] != "" ||
		strings.Contains(e[0].fields["reply_markup"], `"ka:`) || !strings.Contains(e[0].fields["reply_markup"], potPath(cid, pot)) {
		t.Fatalf("decided: %+v", e)
	}

	// A fund reminder from the outbox is delivered with its "Berdim" button;
	// an unknown kind is tried once and dropped, nothing sent.
	monthly := int64(10_000_000)
	fund := f.pot(cid, a, circle.KindFund, "Ota-onaga", "UZS", map[person]int32{a: 1, o: 1}, &a.hh, &monthly)
	due := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	p := notify.CircleFundDuePayload{
		CircleID: cid, CircleName: "Aka-ukalar", PotID: fund, PotTitle: "Ota-onaga", CustodianHouseholdID: &a.hh, CustodianLabel: ptr("Oila A"),
		HouseholdID: o.hh, Label: "Maxfiy uy B", MonthlyMinor: monthly, Weight: 1, AmountMinor: monthly, Currency: "UZS", DueOn: "2026-11-05",
	}
	if err := f.st.WithSystem(context.Background(), func(tx *store.Tx) error {
		if _, err := notify.Enqueue(context.Background(), tx, o.hh, o.user, notify.KindCircleFundDue, p, notify.FundDueKey(fund, o.hh, due), time.Now()); err != nil {
			return err
		}
		_, err := notify.Enqueue(context.Background(), tx, o.hh, o.user, "circle_from_the_future", p, "future:1", time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if _, _, err := sched.Deliver(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	sent = callsTo(api.take("sendMessage"), o.tg)
	paid := circleData(cbCirclePaid, cid, fund, o.hh, 20261105)
	if len(sent) != 1 || !strings.Contains(sent[0].fields["text"], "Oylik badal: Ota-onaga") || !strings.Contains(sent[0].fields["reply_markup"], `"`+paid+`"`) {
		t.Fatalf("fund reminder: %+v", sent)
	}
	if _, _, err := sched.Deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := dbScalar(t, f.st, `SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'circle_from_the_future'
		AND attempts >= $2 AND last_error LIKE '%unknown notification kind%'`, o.user, notify.DefaultMaxAttempts); n != 1 {
		t.Fatal("unknown kind not dropped after one try")
	}
	b.webhook(t, pressUpdate(o.tg, o.tg, "private", paid))
	b.webhook(t, pressUpdate(o.tg, o.tg, "private", paid))
	e = api.take("editMessageText")
	if len(e) != 2 || !strings.Contains(e[0].fields["text"], "100 000 soʻm oʻtkazma yozildi") || !strings.Contains(e[1].fields["text"], T("uz", msgFundAlready)) {
		t.Fatalf("Berdim: %+v", e)
	}
	if n := dbScalar(t, f.st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", fund); n != 1 {
		t.Fatalf("Berdim twice: %d entries", n)
	}
}
