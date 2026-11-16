package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// Xonadonlararo kommunal: the payment of a shared utility bill by another
// household of a family circle. The service's household is asked to confirm
// it (with buttons), the paying household hears of a rejection. Like the other
// circle notices, rendered from the payload alone.
//
// Callback data (circles.go's format, four base-36 fields):
//
//	"kv:<circle>:<share>:<payment>:<version>"   confirm the payment
//	"kw:<circle>:<share>:<payment>:<version>"   reject it
const (
	cbUtilityAccept = "kv"
	cbUtilityReject = "kw"
)

const (
	msgSharedPayTitle      = "shared_pay_title"
	msgSharedPayLead       = "shared_pay_lead"
	msgSharedPayHint       = "shared_pay_hint"
	msgSharedRejectedTitle = "shared_rejected_title"
	msgSharedRejectedLead  = "shared_rejected_lead"
	msgSharedRejectedHint  = "shared_rejected_hint"
	msgSharedPaidOn        = "shared_paid_on"
	msgSharedAccepted      = "shared_accepted"
	msgSharedAcceptedToast = "shared_accepted_toast"
	msgSharedRejectedDone  = "shared_rejected_done"
	msgSharedDecided       = "shared_decided"
	msgSharedGone          = "shared_gone"
	msgSharedArchived      = "shared_archived"
	msgSharedRemovedTitle  = "shared_removed_title"
	msgSharedRemovedLead   = "shared_removed_lead"
	msgSharedRemovedHint   = "shared_removed_hint"
)

// sharedUtilityCatalog: texts marked HTML are sent with Telegram's HTML parse
// mode; their %s arguments are escaped by the caller. Outcomes are plain text.
var sharedUtilityCatalog = map[string]map[string]string{
	"uz": {
		msgSharedPayTitle: "🧾 <b>Kommunal toʻlovini tasdiqlang</b>",
		// payer label, service name, property name, period, amount
		msgSharedPayLead: "«%s» xonadoni «%s» (%s) uchun %s hisobini toʻlaganini yozdi: <b>%s</b>.", // HTML
		msgSharedPayHint: "Pul yetkazib beruvchiga tushgan boʻlsa — tasdiqlang: shu oy hisobi toʻlangan hisoblanadi " +
			"va eslatma kelmaydi. Sizning hisoblaringizga hech narsa yozilmaydi.",
		msgSharedRejectedTitle: "❌ <b>Kommunal toʻlovi rad etildi</b>",
		// service household label, service name, property name, period, amount
		msgSharedRejectedLead: "«%s» xonadoni «%s» (%s) uchun %s hisobiga yozilgan <b>%s</b> toʻlovni rad etdi.", // HTML
		msgSharedRejectedHint: "Ular bilan gaplashing. Toʻlov xato yozilgan boʻlsa, xarajatni tarixdan oʻchiring — " +
			"doiradagi yozuv ham oʻchadi.",
		msgSharedPaidOn:        "📅 Toʻlangan: %s",
		msgSharedAccepted:      "✅ Tasdiqlandi. Shu oy hisobi toʻlangan.",
		msgSharedAcceptedToast: "Tasdiqlandi",
		msgSharedRejectedDone:  "❌ Rad etildi. Toʻlagan xonadonga xabar boradi.",
		msgSharedDecided:       "Bu toʻlov allaqachon koʻrib chiqilgan.",
		msgSharedGone:          "Bu toʻlov topilmadi — u oʻchirilgan yoki siz endi bu doirada emassiz.",
		msgSharedArchived:      "Doira arxivda — hech narsa oʻzgarmadi.",
		msgSharedRemovedTitle:  "🗑 <b>Tasdiqlangan kommunal toʻlovi olib tashlandi</b>",
		// payer label, service name, property name, period, amount
		msgSharedRemovedLead: "«%s» xonadoni «%s» (%s) uchun %s hisobiga yozgan <b>%s</b> toʻlovini oʻchirdi.", // HTML
		msgSharedRemovedHint: "Bu oy hisobi yana toʻlanmagan hisoblanadi. Toʻlov kerak boʻlsa, ular bilan gaplashing " +
			"yoki oʻzingiz toʻlang.",
	},
}

func init() {
	for locale, msgs := range sharedUtilityCatalog {
		if catalog[locale] == nil {
			catalog[locale] = map[string]string{}
		}
		for k, v := range msgs {
			if _, dup := catalog[locale][k]; dup {
				panic("bot: duplicate message key " + k)
			}
			catalog[locale][k] = v
		}
	}
}

func isSharedUtilityKind(kind string) bool {
	switch kind {
	case notify.KindCircleUtilityPayment, notify.KindCircleUtilityPaymentRejected, notify.KindCircleUtilityPaymentRemoved:
		return true
	}
	return false
}

// billMonthLabel is "noyabr" (with the year when it is not now's year) for a
// YYYY-MM period.
func billMonthLabel(locale, period string, now time.Time) (string, bool) {
	p, err := time.Parse("2006-01", period)
	if err != nil {
		return "", false
	}
	s := monthName(locale, p.Month())
	if p.Year() != now.Year() {
		s += " " + strconv.Itoa(p.Year())
	}
	return s, true
}

// sharedUtilityNotice renders a payment notice for m's household (the
// payload must speak for it).
func (c *Money) sharedUtilityNotice(n notify.Notification, m Membership, locale string) (reply, error) {
	bad := func(err error) error {
		return fmt.Errorf("bot: %s payload: %v: %w", n.Kind, err, notify.ErrPermanent)
	}
	var p notify.CircleUtilityPaymentPayload
	if err := json.Unmarshal(n.Payload, &p); err != nil {
		return reply{}, bad(err)
	}
	if p.RecipientHouseholdID != m.HouseholdID {
		return reply{}, bad(errors.New("not the recipient's household"))
	}
	now := c.now().In(location(m.Timezone))
	period, ok := billMonthLabel(locale, p.Period, now)
	if !ok {
		return reply{}, bad(fmt.Errorf("period %q", p.Period))
	}
	paidOn, ok := parseDate(p.PaidOn)
	if !ok {
		return reply{}, bad(fmt.Errorf("date %q", p.PaidOn))
	}
	amount := esc(money(locale, p.AmountMinor, p.Currency))
	head := T(locale, msgCircleHead, esc(p.ServiceName), esc(p.CircleName))
	details := []string{}
	if p.CreatedByName != "" {
		details = append(details, T(locale, msgCircleWrittenBy, esc(p.CreatedByName)))
	}
	details = append(details, T(locale, msgSharedPaidOn, dateLabel(locale, paidOn, now)))
	if p.Note != "" {
		details = append(details, T(locale, msgCircleNote, esc(clip(p.Note, 200))))
	}
	open := webRow(T(locale, msgBtnOpenCircle), c.AppURL, circlePath(p.CircleID))
	var lines []string
	var markup *models.InlineKeyboardMarkup
	switch n.Kind {
	case notify.KindCircleUtilityPayment:
		lines = append([]string{T(locale, msgSharedPayTitle), head, "",
			T(locale, msgSharedPayLead, esc(p.PayerLabel), esc(p.ServiceName), esc(p.PropertyName), period, amount)}, details...)
		lines = append(lines, "", T(locale, msgSharedPayHint))
		f := []int64{p.CircleID, p.ShareID, p.PaymentID, p.Version}
		var decide []models.InlineKeyboardButton
		if validFields(f) {
			decide = []models.InlineKeyboardButton{
				{Text: T(locale, msgBtnAccept), CallbackData: circleData(cbUtilityAccept, f...)},
				{Text: T(locale, msgBtnReject), CallbackData: circleData(cbUtilityReject, f...)},
			}
		}
		markup = keyboard(decide, open)
	case notify.KindCircleUtilityPaymentRemoved:
		lines = append([]string{T(locale, msgSharedRemovedTitle), head, "",
			T(locale, msgSharedRemovedLead, esc(p.PayerLabel), esc(p.ServiceName), esc(p.PropertyName), period, amount)}, details...)
		lines = append(lines, "", T(locale, msgSharedRemovedHint))
		markup = keyboard(open)
	default:
		lines = append([]string{T(locale, msgSharedRejectedTitle), head, "",
			T(locale, msgSharedRejectedLead, esc(p.ServiceLabel), esc(p.ServiceName), esc(p.PropertyName), period, amount)}, details...)
		lines = append(lines, "", T(locale, msgSharedRejectedHint))
		markup = keyboard(open)
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: markup}, nil
}

// utilityDecide confirms or rejects a shared utility payment as the pressing
// user, on the version the message was made for.
func (c *Money) utilityDecide(ctx context.Context, u BotUser, a circleAction, locale string) (circleResult, error) {
	circleID, paymentID := a.fields[0], a.fields[2]
	version := time.UnixMicro(a.fields[3]).UTC()
	accept := a.op == cbUtilityAccept
	_, err := c.Circles.ConfirmUtilityPayment(ctx, u.ID, circleID, paymentID, circle.UtilityDecision{Accept: accept, Version: &version})
	open := keyboard(webRow(T(locale, msgBtnOpenCircle), c.AppURL, circlePath(circleID)))
	text := ""
	switch {
	case err == nil && accept:
		return circleResult{Toast: T(locale, msgSharedAcceptedToast), Outcome: T(locale, msgSharedAccepted), Markup: open}, nil
	case err == nil:
		return circleResult{Toast: T(locale, msgCircleRejectedToast), Outcome: T(locale, msgSharedRejectedDone), Markup: open}, nil
	case errors.Is(err, access.ErrConflict):
		text = T(locale, msgSharedDecided)
	case errors.Is(err, access.ErrArchived):
		text = T(locale, msgSharedArchived)
	case errors.Is(err, access.ErrNotFound):
		text = T(locale, msgSharedGone)
		return circleResult{Toast: text, Outcome: text}, nil
	case errors.Is(err, access.ErrForbidden):
		return circleResult{Toast: T(locale, msgCircleNotYours)}, nil
	default:
		return circleResult{Toast: T(locale, msgInternalError)}, err
	}
	return circleResult{Toast: text, Outcome: text, Markup: open}, nil
}
