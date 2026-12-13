package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// ── Kechki eslatma ──────────────────────────────────────────────────────────
//
// The evening reminder (evening_reminder, notify/evening.go: the user
// recorded nothing today by their chosen hour) with «Eslatmani oʻchirish»,
// and /eslatma: the reminder's hour, chosen with buttons. Both change only
// the presser's own setting, through Data.SetEveningReminder — the service
// the app's settings write with (household.Service.SetPreferences).

// Callback data of the evening reminder buttons (the strict "<op>:<decimal>…"
// format of parseAction; at most 3+19+1+2 = 25 bytes):
//
//	"eh:<user>:<hour+1>"  set the reminder to that hour (1–24: the hour 0–23
//	                      shifted, the format has no zero); the /eslatma view
//	                      is drawn again
//	"eo:<user>:<from>"    turn it off; from 1: on the reminder (it becomes a
//	                      short note), 2: in the /eslatma view (drawn again)
//
// <user> is the Roʻzgʻor user the buttons were drawn for: the setting is the
// presser's own, so a press by anyone else (a forwarded copy) is a stale
// button. A second press, or one after a restart, writes the same value again.
const (
	cbEveningHour = "eh"
	cbEveningOff  = "eo"

	eveningFromNotice = 1
	eveningFromView   = 2
)

// eveningHours are the hours /eslatma offers, in two rows of three.
var eveningHours = []int{18, 19, 20, 21, 22, 23}

const eveningHoursPerRow = 3

func init() {
	fieldCount[cbEveningHour] = 2
	fieldCount[cbEveningOff] = 2
}

func isEveningOp(op string) bool { return op == cbEveningHour || op == cbEveningOff }

// hourLabel is "21:00".
func hourLabel(h int) string { return fmt.Sprintf("%02d:00", h) }

// eveningNotice renders the reminder for its recipient (n.UserID): what to
// do now, with buttons to turn it off and to open the app.
func (c *Money) eveningNotice(n notify.Notification, locale string) (reply, error) {
	var p notify.EveningReminderPayload
	if err := json.Unmarshal(n.Payload, &p); err != nil || p.Date == "" {
		return reply{}, fmt.Errorf("bot: %s payload %q: %w", n.Kind, n.Payload, notify.ErrPermanent)
	}
	text := strings.Join([]string{
		T(locale, msgEveningNoticeTitle),
		"",
		T(locale, msgEveningNoticeHow),
		T(locale, msgEveningNoticeMany),
		"",
		T(locale, msgEveningNoticeHint),
	}, "\n")
	rows := [][]models.InlineKeyboardButton{{
		{Text: T(locale, msgBtnEveningStop), CallbackData: cbData(cbEveningOff, n.UserID, eveningFromNotice)},
	}}
	if row := webRow(T(locale, msgOpenAppButton), c.AppURL, ""); row != nil {
		rows = append(rows, row)
	}
	return reply{Text: text, HTML: true, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}, nil
}

// eveningCommand is /eslatma for any registered user (a child too: it
// records into its own wallet).
func (c *Money) eveningCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	v, err := c.eveningView(ctx, u, locale)
	if err != nil {
		return internalReply(locale), true, err
	}
	return v, true, nil
}

// eveningView is /eslatma's message for u: whether the reminder is on and
// when, a warning when no household of theirs would send it (no role that
// records), and the hour buttons.
func (c *Money) eveningView(ctx context.Context, u BotUser, locale string) (reply, error) {
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return reply{}, err
	}
	records := slices.ContainsFunc(hs, func(m Membership) bool {
		return (access.Membership{Role: m.Role}).Can(access.WriteWallet)
	})
	return eveningReply(locale, u.ID, u.EveningReminderHour, records), nil
}

func eveningReply(locale string, userID int64, hour *int, records bool) reply {
	lines := []string{T(locale, msgEveningTitle), ""}
	if hour != nil {
		lines = append(lines, T(locale, msgEveningOn, hourLabel(*hour)))
	} else {
		lines = append(lines, T(locale, msgEveningOff))
	}
	lines = append(lines, T(locale, msgEveningAbout))
	if !records {
		lines = append(lines, "", T(locale, msgEveningNoHousehold))
	}
	lines = append(lines, "", T(locale, msgEveningPick))

	button := func(h int) models.InlineKeyboardButton {
		label := hourLabel(h)
		if hour != nil && *hour == h {
			label = "✅ " + label
		}
		return models.InlineKeyboardButton{Text: label, CallbackData: cbData(cbEveningHour, userID, int64(h)+1)}
	}
	var rows [][]models.InlineKeyboardButton
	if hour != nil && !slices.Contains(eveningHours, *hour) {
		// Chosen elsewhere (the app offers every hour): shown as the current one.
		rows = append(rows, []models.InlineKeyboardButton{button(*hour)})
	}
	for chunk := range slices.Chunk(eveningHours, eveningHoursPerRow) {
		row := make([]models.InlineKeyboardButton, 0, len(chunk))
		for _, h := range chunk {
			row = append(row, button(h))
		}
		rows = append(rows, row)
	}
	if hour != nil {
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: T(locale, msgBtnEveningOff), CallbackData: cbData(cbEveningOff, userID, eveningFromView)},
		})
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
}

// eveningAction runs an evening reminder button on the presser's own setting.
func (c *Money) eveningAction(ctx context.Context, u BotUser, a action, locale string) (callbackResult, error) {
	stale := callbackResult{Toast: T(locale, msgStaleButton)}
	if a.hh != u.ID {
		return stale, nil
	}
	var hour *int
	switch {
	case a.op == cbEveningHour && a.id >= 1 && a.id <= 24:
		h := int(a.id - 1)
		hour = &h
	case a.op == cbEveningOff && (a.id == eveningFromNotice || a.id == eveningFromView):
	default:
		return stale, nil
	}
	if err := c.Data.SetEveningReminder(ctx, u.ID, hour); err != nil {
		return callbackResult{}, err
	}
	if a.op == cbEveningOff && a.id == eveningFromNotice {
		return callbackResult{Toast: T(locale, msgEveningOffToast), Edit: &reply{Text: T(locale, msgEveningStopped)}}, nil
	}
	toast := T(locale, msgEveningOffToast)
	if hour != nil {
		toast = T(locale, msgEveningSetToast, hourLabel(*hour))
	}
	u.EveningReminderHour = hour
	v, err := c.eveningView(ctx, u, locale)
	if err != nil {
		return callbackResult{}, err
	}
	return callbackResult{Toast: toast, Edit: &v}, nil
}
