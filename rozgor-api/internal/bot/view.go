package bot

import (
	"html"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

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

func accountName(a ledger.Account) string {
	if a.CardLast4 != nil {
		return a.Name + " ·" + *a.CardLast4
	}
	return a.Name
}

var monthKeys = [12]string{
	msgMonth01, msgMonth02, msgMonth03, msgMonth04, msgMonth05, msgMonth06,
	msgMonth07, msgMonth08, msgMonth09, msgMonth10, msgMonth11, msgMonth12,
}

func monthName(locale string, m time.Month) string { return T(locale, monthKeys[m-1]) }

// dateLabel is "15-noyabr" (with the year when it is not now's year).
func dateLabel(locale string, t, now time.Time) string {
	s := strconv.Itoa(t.Day()) + "-" + monthName(locale, t.Month())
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
func recordedView(locale string, hh int64, tx ledger.Transaction, catName, accName string, now time.Time, loc *time.Location, todayTotal int64, fallback, small bool) reply {
	now = now.In(loc)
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
	lines = append(lines, "", T(locale, totalKey, esc(money(locale, todayTotal, tx.Currency))))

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
