package bot

import (
	"context"
	"fmt"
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

// Document captions stay within Telegram's caption limit in every language,
// with the longest household name (the app allows 100 characters, escaped).
func TestCaptionsFitInEveryLanguage(t *testing.T) {
	name := esc(strings.Repeat("&🏦", 50))
	for _, locale := range i18n.Locales {
		date := fullDate(locale, time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC))
		for key, text := range map[string]string{
			msgBackupCaption:        T(locale, msgBackupCaption, name, date),
			msgBackupMonthlyCaption: T(locale, msgBackupMonthlyCaption, name, date),
			msgCSVCaption:           T(locale, msgCSVCaption, name, date, date),
			msgDBBackupCaption:      T(locale, msgDBBackupCaption, date+", 03:00"),
			msgDBBackupPartCaption:  T(locale, msgDBBackupPartCaption, date+", 03:00", 20),
		} {
			if n := utf16Len(text); n > maxCaptionUnits || strings.Contains(text, "%!") {
				t.Errorf("%s %s: %d units: %q", locale, key, n, text)
			}
		}
	}
}

// The command hints: one global list in Uzbek (never one per Telegram app
// language: a Russian Telegram app must not turn an Uzbek user's menu
// Russian); a user whose own language is not Uzbek gets their private chat's
// list in it on /start and /til, a child its short list in its language.
func TestCommandHintsFollowTheUsersLanguage(t *testing.T) {
	b, e, api := planBot(t)
	b.setup(context.Background())
	var global []string
	for _, c := range api.take("setMyCommands") {
		if c.fields["language_code"] != "" {
			t.Fatalf("a per-app-language list: %+v", c.fields)
		}
		global = append(global, c.fields["commands"])
	}
	if len(global) != 2 {
		t.Fatalf("global lists: %v", global)
	}
	mustContain(t, global[0], `"til"`, T("uz", msgCommandLanguage), T("uz", msgCommandToday))

	update := 0
	say := func(tg int64, text string) {
		t.Helper()
		update++
		b.webhook(t, fmt.Sprintf(`{"update_id":%d,"message":{"message_id":%d,"date":1,"chat":{"id":%d,"type":"private"},`+
			`"from":{"id":%d,"is_bot":false,"first_name":"A","language_code":"ru"},"text":%q}}`, update, update, tg, tg, text))
	}
	press := func(tg int64, data string) {
		t.Helper()
		update++
		b.webhook(t, fmt.Sprintf(`{"update_id":%d,"callback_query":{"id":"q%d","chat_instance":"c","data":%q,`+
			`"from":{"id":%d,"is_bot":false,"first_name":"A","language_code":"ru"},`+
			`"message":{"message_id":7,"date":1,"chat":{"id":%d,"type":"private"},"text":"x"}}}`, update, update, data, tg, tg))
	}
	// hints is what the update did to the chat's list: "set <commands>", "default" or "".
	hints := func(tg int64) string {
		t.Helper()
		chat := fmt.Sprintf(`"chat_id":%d`, tg)
		api.mu.Lock()
		calls := api.calls
		api.calls = nil
		api.mu.Unlock()
		out := ""
		for _, c := range calls {
			switch {
			case !strings.Contains(c.fields["scope"], chat):
			case c.method == "setMyCommands":
				out = "set " + c.fields["commands"]
			case c.method == "deleteMyCommands":
				out = "default"
			}
		}
		return out
	}

	// An Uzbek user with a Russian Telegram app: the default (Uzbek) list, as before.
	say(e.tg, "/start")
	if got := hints(e.tg); got != "default" {
		t.Fatalf("uz /start: %s", got)
	}
	say(e.tg, "/til")
	if got := hints(e.tg); got != "default" {
		t.Fatalf("uz /til: %s", got)
	}
	// Russian chosen: the chat's own list in Russian; back to Uzbek: the default again.
	press(e.tg, "lg:ru")
	if got := hints(e.tg); !strings.HasPrefix(got, "set ") || !strings.Contains(got, T("ru", msgCommandToday)) || !strings.Contains(got, `"balans"`) {
		t.Fatalf("lg:ru: %s", got)
	}
	say(e.tg, "/start")
	if got := hints(e.tg); !strings.Contains(got, T("ru", msgCommandLanguage)) {
		t.Fatalf("ru /start: %s", got)
	}
	say(e.tg, "150 ming bozor") // an ordinary message changes nothing
	if got := hints(e.tg); got != "" {
		t.Fatalf("message: %s", got)
	}
	press(e.tg, "lg:uz")
	if got := hints(e.tg); got != "default" {
		t.Fatalf("lg:uz: %s", got)
	}

	// A child: its short list, refreshed in the new language after /til.
	e.another(700, e.hh, "child")
	say(700, "/til")
	if got := hints(700); !strings.Contains(got, T("uz", msgCommandWallet)) || strings.Contains(got, `"balans"`) {
		t.Fatalf("child /til: %s", got)
	}
	press(700, "lg:uz-Cyrl")
	if got := hints(700); !strings.Contains(got, T("uz-Cyrl", msgCommandWallet)) || strings.Contains(got, `"balans"`) {
		t.Fatalf("child lg:uz-Cyrl: %s", got)
	}
}
