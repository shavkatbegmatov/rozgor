package bot

import (
	"html"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// maxMessageUnits is Telegram's limit for one message: 4096 characters after
// entity parsing, counted in UTF-16 code units. A longer text is refused and
// nothing is sent. Measured on the HTML source, which is never shorter than
// the parsed text, the bound is safe.
const maxMessageUnits = 4096

// utf16Len is the length of s in UTF-16 code units (what Telegram counts).
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// fitLines renders a report that grows with data so that it fits in one
// message: render(k) lists at most k entries per group (and says how many
// more there are); k goes down from maxK until the text fits. If even k = 0
// does not fit, the text is cut by whole lines (capText).
func fitLines(maxK int, render func(k int) []string) string {
	for k := maxK; ; k-- {
		text := strings.Join(render(k), "\n")
		if k <= 0 || utf16Len(text) <= maxMessageUnits {
			return capText(text)
		}
	}
}

// capText drops whole lines from the end of text (each line is complete
// HTML) until it fits in one message with a closing "…" line.
func capText(text string) string {
	if utf16Len(text) <= maxMessageUnits {
		return text
	}
	const ellipsis = "\n…"
	budget := maxMessageUnits - utf16Len(ellipsis)
	lines := strings.Split(text, "\n")
	n := 0
	for i, l := range lines {
		w := utf16Len(l)
		if i > 0 {
			w++ // the newline before it
		}
		if n+w > budget {
			return strings.Join(lines[:i], "\n") + ellipsis
		}
		n += w
	}
	return text
}

// esc escapes user-provided text for Telegram's HTML parse mode.
func esc(s string) string { return html.EscapeString(s) }

// clip shortens s to n characters with an ellipsis.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// money renders an amount with its currency: "150 000 soʻm", "12,50 USD".
func money(locale string, minor int64, currency string) string {
	return quickentry.FormatAmount(minor) + " " + currencyLabel(locale, currency)
}

func currencyLabel(locale, currency string) string {
	if currency == quickentry.CurrencyUZS {
		return T(locale, msgCurrencyUZS)
	}
	return currency
}

// accountName is the account's name with its card's last digits, unless the
// name has them already («Humo *1234»).
func accountName(a ledger.Account) string {
	if a.CardLast4 != nil && !strings.Contains(a.Name, *a.CardLast4) {
		return a.Name + " ·" + *a.CardLast4
	}
	return a.Name
}

var monthKeys = [12]string{
	msgMonth01, msgMonth02, msgMonth03, msgMonth04, msgMonth05, msgMonth06,
	msgMonth07, msgMonth08, msgMonth09, msgMonth10, msgMonth11, msgMonth12,
}

// monthName is the month on its own: "noyabr", "ноябрь".
func monthName(locale string, m time.Month) string { return T(locale, monthKeys[m-1]) }

// monthAfterDay is the month as it follows a day number: in Russian the
// genitive ("ноября"), elsewhere monthName.
func monthAfterDay(locale string, m time.Month) string {
	if locale == i18n.RU {
		return i18n.GenitiveRu(monthName(locale, m))
	}
	return monthName(locale, m)
}

// beforeSuffix is s as the template glues an Uzbek suffix to it ("%sgacha"):
// in Cyrillic a final soft sign goes ("15-ноябрь" → "15-ноябргача"), the
// same rule as the transliteration's (i18n/translit.go).
func beforeSuffix(locale, s string) string {
	if locale == i18n.UZCyrl {
		return strings.TrimSuffix(s, "ь")
	}
	return s
}

// dayMonth is "15-noyabr", "15-ноябрь", "15 ноября".
func dayMonth(locale string, day int, m time.Month) string {
	return i18n.DayMonth(locale, day, monthName(locale, m))
}

// dateLabel is "15-noyabr" (with the year when it is not now's year).
func dateLabel(locale string, t, now time.Time) string {
	s := dayMonth(locale, t.Day(), t.Month())
	if t.Year() != now.Year() {
		s += " " + strconv.Itoa(t.Year())
	}
	return s
}

// dayLabel is "bugun", "kecha" or a date, in now's location.
func dayLabel(locale string, t, now time.Time) string {
	t = t.In(now.Location())
	today, _ := dayBounds(now)
	switch day, _ := dayBounds(t); {
	case day.Equal(today):
		return T(locale, msgToday)
	case day.Equal(today.AddDate(0, 0, -1)):
		return T(locale, msgYesterday)
	}
	return dateLabel(locale, t, now)
}

// appButton opens the Mini App (Telegram allows web_app buttons only over https).
func appButton(locale, appURL string) *models.InlineKeyboardMarkup {
	if !strings.HasPrefix(appURL, "https://") {
		return nil
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
		{Text: T(locale, msgOpenAppButton), WebApp: &models.WebAppInfo{URL: appURL}},
	}}}
}

// recordedView describes a recorded transaction with its correction buttons.
// extra lines (already escaped) follow the note.
func recordedView(locale string, hh int64, tx ledger.Transaction, catName, accName string, now time.Time, loc *time.Location, todayTotal int64, fallback, small bool, extra ...string) reply {
	now = now.In(loc)
	small = small && !tx.Secret // its ×1000 button is not offered
	title, totalKey := msgRecordedExpense, msgTodayExpense
	if tx.Type == ledger.TypeIncome {
		title, totalKey = msgRecordedIncome, msgTodayIncome
	}
	lines := []string{
		T(locale, title),
		"",
		T(locale, msgLineAmount, esc(money(locale, tx.AmountMinor, tx.Currency))),
	}
	if small {
		lines = append(lines, T(locale, msgSmallAmount,
			esc(money(locale, tx.AmountMinor, tx.Currency)), esc(money(locale, tx.AmountMinor*slipFactor, tx.Currency))))
	}
	if fallback {
		lines = append(lines, T(locale, msgLineCategoryFallback, esc(catName)))
	} else {
		lines = append(lines, T(locale, msgLineCategory, esc(catName)))
	}
	lines = append(lines,
		T(locale, msgLineAccount, esc(accName)),
		T(locale, msgLineDay, dayLabel(locale, tx.OccurredAt, now)),
	)
	if tx.Note != "" {
		lines = append(lines, T(locale, msgLineNote, esc(clip(tx.Note, 100))))
	}
	lines = append(lines, extra...)
	lines = append(lines, "", T(locale, totalKey, esc(money(locale, todayTotal, tx.Currency))))

	if tx.Secret { // sealed: changed in the app only (secret.go)
		return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(
			[]models.InlineKeyboardButton{{Text: T(locale, msgBtnDelete), CallbackData: cbData(cbDelete, hh, tx.ID)}})}
	}
	catButton := msgBtnCategory
	if fallback {
		catButton = msgBtnChooseCategory
	}
	var rows [][]models.InlineKeyboardButton
	if small {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text:         T(locale, msgBtnMultiply, money(locale, tx.AmountMinor*slipFactor, tx.Currency)),
			CallbackData: cbData(cbMultiply, hh, tx.ID),
		}})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{
			{Text: T(locale, catButton), CallbackData: cbData(cbCategories, hh, tx.ID, 0)},
			{Text: T(locale, msgBtnAccount), CallbackData: cbData(cbAccounts, hh, tx.ID)},
		},
		[]models.InlineKeyboardButton{{Text: T(locale, msgBtnDelete), CallbackData: cbData(cbDelete, hh, tx.ID)}},
	)
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
}
