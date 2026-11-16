package bot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// The bot answers in the user's own language (users.locale): uz, the uz-Cyrl
// generated from it, or ru.
func TestRepliesInTheUsersLanguage(t *testing.T) {
	for _, c := range []struct {
		locale string
		want   []string
	}{
		{"uz", []string{"✅ Xarajat yozildi", "💵 <b>150 000 soʻm</b>", "Bugun jami xarajat: 150 000 soʻm"}},
		{"uz-Cyrl", []string{"✅ Харажат ёзилди", "💵 <b>150 000 сўм</b>", "Бугун жами харажат: 150 000 сўм"}},
		{"ru", []string{"✅ Расход записан", "💵 <b>150 000 сум</b>", "150 000 сум"}},
	} {
		t.Run(c.locale, func(t *testing.T) {
			e := newEnv(t)
			e.w.users[e.tg].Locale = c.locale
			r := e.send("150 ming bozor")
			mustContain(t, r.Text, c.want...)
			if c.locale != "uz" && strings.Contains(r.Text, "Xarajat") {
				t.Fatalf("Uzbek Latin left:\n%s", r.Text)
			}
			if got := strings.Join(buttons(r), " "); c.locale == "ru" && !strings.Contains(got, T("ru", msgBtnDelete)) {
				t.Fatalf("buttons not in Russian: %s", got)
			}
		})
	}
}

// Dates and plurals follow the language: "15-noyabr", "15-ноябрь", "15 ноября".
func TestReportsInTheUsersLanguage(t *testing.T) {
	for locale, want := range map[string]string{
		"uz":      "📅 <b>Bugun, 15-noyabr</b>",
		"uz-Cyrl": "📅 <b>Бугун, 15-ноябрь</b>",
		"ru":      "📅 <b>Сегодня, 15 ноября</b>",
	} {
		e := newEnv(t)
		e.w.users[e.tg].Locale = locale
		mustContain(t, e.send("/bugun").Text, want)
	}
	if got := dateLabel(i18n.RU, time.Date(2025, 5, 2, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); got != "2 мая 2025" {
		t.Fatalf("ru date with year: %q", got)
	}
	if got := T(i18n.RU, msgDueDateLeft, "20 ноября", 3); got != "Срок возврата: <b>20 ноября</b> (через 3 дня)." {
		t.Fatalf("ru plural: %q", got)
	}
	if got := T(i18n.RU, msgDueDateLeft, "20 ноября", 5); !strings.Contains(got, "через 5 дней") {
		t.Fatalf("ru plural: %q", got)
	}
}

// /til shows the three languages (each in its own name, the current one
// marked); a press saves the choice and the bot speaks it from then on.
func TestLanguageCommand(t *testing.T) {
	e := newEnv(t)
	r := e.send("/til")
	if r.Text != T("uz", msgLanguagePrompt) {
		t.Fatalf("/til: %q", r.Text)
	}
	if got := strings.Join(buttons(r), " "); got != "✅ Oʻzbekcha|lg:uz Ўзбекча|lg:uz-Cyrl Русский|lg:ru" {
		t.Fatalf("buttons: %s", got)
	}

	res := e.press("lg:ru")
	if e.w.users[e.tg].Locale != "ru" {
		t.Fatalf("locale not saved: %q", e.w.users[e.tg].Locale)
	}
	if res.Toast != T("ru", msgLanguageToast) || res.Edit == nil || res.Edit.Text != T("ru", msgLanguageChanged) {
		t.Fatalf("press: %+v", res)
	}
	if got := strings.Join(buttons(*res.Edit), " "); got != "Oʻzbekcha|lg:uz Ўзбекча|lg:uz-Cyrl ✅ Русский|lg:ru" {
		t.Fatalf("buttons after: %s", got)
	}
	mustContain(t, e.send("150 ming bozor").Text, "✅ Расход записан")
	mustContain(t, e.send("/yordam").Text, "/til")

	e.press("lg:uz-Cyrl")
	mustContain(t, e.send("/bugun").Text, "Бугун")

	// A forged or stale button changes nothing.
	if res := e.press("lg:en"); res.Toast != T("uz-Cyrl", msgStaleButton) || e.w.users[e.tg].Locale != "uz-Cyrl" {
		t.Fatalf("bad locale: %+v, %q", res, e.w.users[e.tg].Locale)
	}
}

// Someone the bot does not know yet is answered in their Telegram app's
// language; /til first needs an account, like every command.
func TestUnknownUserLanguage(t *testing.T) {
	e := newEnv(t)
	for code, want := range map[string]string{"ru": T("ru", msgUnknownUser), "uz": T("uz", msgUnknownUser), "en": T("uz", msgUnknownUser)} {
		in := Incoming{ChatID: 9, ChatType: "private", MessageID: 1, From: auth.TelegramUser{ID: 9, LanguageCode: code}, Text: "150 ming bozor"}
		r, ok, err := e.m.Message(context.Background(), in)
		if err != nil || !ok || r.Text != want {
			t.Fatalf("%s: %q %v %v", code, r.Text, ok, err)
		}
	}
	in := Incoming{ChatID: 9, ChatType: "private", MessageID: 2, From: auth.TelegramUser{ID: 9, LanguageCode: "ru"}, Text: "/til"}
	if r, _, _ := e.m.Message(context.Background(), in); r.Text != T("ru", msgUnknownUser) {
		t.Fatalf("/til unknown: %q", r.Text)
	}
	// A registered user's own choice wins over their Telegram app.
	e.w.users[e.tg].Locale = "uz"
	in = e.incoming("/bugun")
	in.From.LanguageCode = "ru"
	if r, _, _ := e.m.Message(context.Background(), in); !strings.Contains(r.Text, "Bugun") {
		t.Fatalf("stored locale lost: %q", r.Text)
	}
}

// A notification is rendered in its recipient's language (the outbox row
// carries it); the same row for two people in two languages.
func TestNoticePerRecipientLanguage(t *testing.T) {
	f := newFamily(t)
	p := notify.DebtDuePayload{Stage: notify.StageBefore, DueOn: "2026-11-18", Direction: ledger.DebtLent, Currency: "UZS",
		BalanceMinor: 30_000_000, CounterpartyName: "Akmal", Title: "Telefon"}
	n := func(user int64, locale string) string {
		t.Helper()
		r, err := f.m.Notice(context.Background(), notify.Notification{ID: 1, HouseholdID: f.hh, UserID: user, TelegramID: 1,
			Locale: locale, Kind: notify.KindDebtDue, Payload: payload(t, p)})
		if err != nil {
			t.Fatal(err)
		}
		return r.Text
	}
	mustContain(t, n(f.user, "uz"), "Qarz muddati yaqinlashmoqda", "18-noyabr", "3 kun qoldi", "300 000 soʻm")
	mustContain(t, n(f.wifeUser, "ru"), "Приближается срок долга", "18 ноября", "через 3 дня", "300 000 сум")
	mustContain(t, n(f.user, "uz-Cyrl"), "Қарз муддати яқинлашмоқда", "18-ноябрь", "3 кун қолди", "300 000 сўм")
	mustContain(t, n(f.user, "xx"), "Qarz muddati yaqinlashmoqda") // an unknown locale falls back to uz
}

// In a group a command is answered in the language of whoever wrote it; what
// the bot posts there on its own is in the language of the household's acting
// owner (whose view it renders); its welcome in the language of who added it.
func TestGroupLanguage(t *testing.T) {
	b, e, api := planBot(t)
	pw := e.w.plan()
	pw.chatOf[testGroup], pw.hhChat[e.hh] = e.hh, testGroup
	wife := e.another(601, e.hh, "adult")
	for _, u := range e.w.users {
		if u.ID == wife {
			u.Locale = "ru"
		}
	}
	if r, ok := e.group(601, "/yordam"); !ok || !strings.Contains(r.Text, "Roʻzgʻor в группе") {
		t.Fatalf("ru member's /yordam: %v %q", ok, r.Text)
	}
	if r, _ := e.group(e.tg, "/yordam"); !strings.Contains(r.Text, "Roʻzgʻor guruhda") {
		t.Fatalf("uz owner's /yordam: %q", r.Text)
	}

	// The owner reads Cyrillic: the budget alert goes to the group in it.
	e.w.users[e.tg].Locale = "uz-Cyrl"
	if err := b.Notify(context.Background(), groupRow(e, testGroup)); err != nil {
		t.Fatal(err)
	}
	if c := api.take("sendMessage"); len(c) != 1 || !strings.Contains(c[0].fields["text"], "Бюджет лимити тугади") {
		t.Fatalf("group alert: %+v", c)
	}
	e.w.users[e.tg].Locale = "ru"
	if err := b.Notify(context.Background(), groupRow(e, testGroup)); err != nil {
		t.Fatal(err)
	}
	if c := api.take("sendMessage"); len(c) != 1 || !strings.Contains(c[0].fields["text"], "Лимит бюджета исчерпан") {
		t.Fatalf("group alert: %+v", c)
	}

	// Added to a group by a Russian-speaking member: the welcome is in Russian.
	b.webhook(t, `{"update_id":5,"my_chat_member":{"chat":{"id":-100555,"type":"supergroup","title":"Oila"},"from":{"id":601,"is_bot":false,"first_name":"Z"},"date":1,
		"old_chat_member":{"status":"left","user":{"id":2,"is_bot":true,"first_name":"B"}},"new_chat_member":{"status":"member","user":{"id":2,"is_bot":true,"first_name":"B"}}}}`)
	if c := api.take("sendMessage"); len(c) != 1 || c[0].fields["text"] != T("ru", msgGroupWelcome) {
		t.Fatalf("welcome: %+v", c)
	}
}

// The command hints are registered in Uzbek and, for Telegram apps in
// Russian, in Russian; /til is among them.
func TestCommandHintsPerLanguage(t *testing.T) {
	b, _, api := planBot(t)
	b.setup(context.Background())
	var uz, ru string
	for _, c := range api.take("setMyCommands") {
		if strings.Contains(c.fields["scope"], "all_group_chats") {
			continue
		}
		switch c.fields["language_code"] {
		case "":
			uz = c.fields["commands"]
		case "ru":
			ru = c.fields["commands"]
		}
	}
	mustContain(t, uz, `"til"`, T("uz", msgCommandLanguage), T("uz", msgCommandToday))
	mustContain(t, ru, `"til"`, T("ru", msgCommandLanguage), T("ru", msgCommandToday))
}
