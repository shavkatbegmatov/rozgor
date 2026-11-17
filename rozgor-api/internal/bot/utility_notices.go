package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// isUtilityKind reports whether kind is one of the 3-bosqich notifications.
func isUtilityKind(kind string) bool {
	switch kind {
	case notify.KindUtilityBill, notify.KindUtilityReading, notify.KindRecurringDue,
		notify.KindUtilityAnomaly, notify.KindReadingPhoto:
		return true
	}
	return false
}

// utilityNotice renders a 3-bosqich notification for its recipient, re-reading
// everything as them: what no longer applies (paid, entered, moved on,
// archived, deleted, not visible) is errNoticeSkip.
func (c *Money) utilityNotice(ctx context.Context, n notify.Notification, m Membership, locale string) (reply, error) {
	if c.Utilities == nil {
		return reply{}, fmt.Errorf("bot: %s without the utility service: %w", n.Kind, notify.ErrPermanent)
	}
	if !(access.Membership{Role: m.Role}).Can(access.ReadLedger) {
		return reply{}, errNoticeSkip
	}
	decode := func(v any) error {
		if err := json.Unmarshal(n.Payload, v); err != nil {
			return fmt.Errorf("bot: %s payload: %v: %w", n.Kind, err, notify.ErrPermanent)
		}
		return nil
	}
	var (
		rep reply
		err error
	)
	switch n.Kind {
	case notify.KindUtilityBill:
		var p notify.UtilityBillPayload
		if err := decode(&p); err != nil {
			return reply{}, err
		}
		rep, err = c.billNotice(ctx, n.UserID, m, p, locale)
	case notify.KindUtilityReading:
		var p notify.UtilityReadingPayload
		if err := decode(&p); err != nil {
			return reply{}, err
		}
		rep, err = c.readingNotice(ctx, n.UserID, m, p, locale)
	case notify.KindRecurringDue:
		var p notify.RecurringDuePayload
		if err := decode(&p); err != nil {
			return reply{}, err
		}
		rep, err = c.ruleNotice(ctx, n.UserID, m, p, locale)
	case notify.KindUtilityAnomaly:
		var p notify.UtilityAnomalyPayload
		if err := decode(&p); err != nil {
			return reply{}, err
		}
		rep, err = c.anomalyNotice(ctx, n.UserID, m, p, locale)
	case notify.KindReadingPhoto:
		var p notify.ReadingPhotoPayload
		if err := decode(&p); err != nil {
			return reply{}, err
		}
		rep, err = c.photoNotice(ctx, n.UserID, m, p, locale)
	}
	if err != nil {
		return reply{}, gone(err)
	}
	return rep, nil
}

func badPayload(kind, what string) error {
	return fmt.Errorf("bot: %s %s: %w", kind, what, notify.ErrPermanent)
}

// activeService loads a service that reminders may be about: visible, not
// archived, on an active property. It returns the property's name too.
func (c *Money) activeService(ctx context.Context, userID, hh, id int64) (utility.UtilityService, string, error) {
	svc, err := c.Utilities.GetService(ctx, userID, hh, id)
	if err != nil {
		return svc, "", err
	}
	props, err := c.propertyNames(ctx, userID, hh)
	if err != nil {
		return svc, "", err
	}
	p, ok := props[svc.PropertyID]
	if svc.Archived || !ok || p.Archived {
		return svc, "", errNoticeSkip
	}
	return svc, p.Name, nil
}

func canWrite(m Membership) bool {
	return (access.Membership{Role: m.Role}).Can(access.WriteTransactions)
}

func keyboard(rows ...[]models.InlineKeyboardButton) *models.InlineKeyboardMarkup {
	var out [][]models.InlineKeyboardButton
	for _, r := range rows {
		if len(r) > 0 {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: out}
}

func button(text, data string) models.InlineKeyboardButton {
	return models.InlineKeyboardButton{Text: text, CallbackData: data}
}

// ── utility_bill ────────────────────────────────────────────────────────────

func (c *Money) billNotice(ctx context.Context, userID int64, m Membership, p notify.UtilityBillPayload, locale string) (reply, error) {
	bill, ok := parseDate(p.BillingOn)
	if !ok {
		return reply{}, badPayload(notify.KindUtilityBill, "billing date")
	}
	title := msgBillBeforeTitle
	switch p.Stage {
	case notify.StageBefore:
	case notify.StageDay:
		title = msgBillDayTitle
	default:
		return reply{}, badPayload(notify.KindUtilityBill, "stage "+p.Stage)
	}
	svc, propName, err := c.activeService(ctx, userID, m.HouseholdID, p.ServiceID)
	if err != nil {
		return reply{}, err
	}
	if svc.BillingDay == nil {
		return reply{}, errNoticeSkip
	}
	if _, paid, err := c.paidFor(ctx, userID, m.HouseholdID, svc.ID, bill); err != nil || paid {
		if err == nil {
			err = errNoticeSkip
		}
		return reply{}, err
	}
	last, hasLast, err := c.lastPayment(ctx, userID, m.HouseholdID, svc.ID)
	if err != nil {
		return reply{}, err
	}
	_, now := c.civilToday(m)
	lines := []string{T(locale, title, esc(svc.Name), esc(m.HouseholdName)), "", T(locale, msgLineProperty, esc(propName))}
	lines = append(lines, providerLines(locale, svc)...)
	lines = append(lines, T(locale, msgBillDate, dateLabel(locale, bill, now)))
	if hasLast {
		lines = append(lines, T(locale, msgLastPaid, esc(money(locale, last.AmountMinor, last.Currency)), dayLabel(locale, last.OccurredAt, now)))
	} else {
		lines = append(lines, T(locale, msgLastPaidNone))
	}
	lines = append(lines, costLines(locale, svc)...)
	rep := reply{HTML: true}
	if canWrite(m) {
		lines = append(lines, "", T(locale, msgBillHint))
		rep.Markup = keyboard([]models.InlineKeyboardButton{button(T(locale, msgBtnBillPaid), cbData(cbBillPay, m.HouseholdID, svc.ID, dateNum(bill)))})
	} else {
		lines = append(lines, "", T(locale, msgViewerHint))
	}
	rep.Text = strings.Join(lines, "\n")
	return rep, nil
}

// providerLines are the provider and the personal account number (in <code>
// so a tap copies it into a payment app).
func providerLines(locale string, svc utility.UtilityService) []string {
	var out []string
	if svc.Provider != "" {
		out = append(out, T(locale, msgLineProvider, esc(svc.Provider)))
	}
	if svc.AccountNumber != "" {
		out = append(out, T(locale, msgLineAccountNumber, esc(svc.AccountNumber)))
	}
	return out
}

// costLines are the expected cost from the readings and a prepaid balance.
func costLines(locale string, svc utility.UtilityService) []string {
	var out []string
	st := svc.Status
	if st.ExpectedCostMinor != nil && st.Consumption != nil {
		out = append(out, T(locale, msgExpectedCost, esc(money(locale, *st.ExpectedCostMinor, svc.Currency)), esc(qtyUnit(locale, *st.Consumption, svc.Unit))))
	}
	if svc.Prepaid && st.PrepaidBalanceMinor != nil {
		line := T(locale, msgPrepaidBalance, esc(money(locale, *st.PrepaidBalanceMinor, svc.Currency)))
		if st.PrepaidDaysLeft != nil {
			line += " " + T(locale, msgPrepaidDays, *st.PrepaidDaysLeft)
		}
		out = append(out, line)
	}
	return out
}

// ── utility_reading ─────────────────────────────────────────────────────────

func (c *Money) readingNotice(ctx context.Context, userID int64, m Membership, p notify.UtilityReadingPayload, locale string) (reply, error) {
	day, ok := parseDate(p.ReadingOn)
	if !ok {
		return reply{}, badPayload(notify.KindUtilityReading, "date")
	}
	if p.Stage != notify.StageDay {
		return reply{}, badPayload(notify.KindUtilityReading, "stage "+p.Stage)
	}
	svc, propName, err := c.activeService(ctx, userID, m.HouseholdID, p.ServiceID)
	if err != nil {
		return reply{}, err
	}
	if !svc.HasMeter || svc.ReadingDay == nil {
		return reply{}, errNoticeSkip
	}
	rs, err := c.Utilities.ListReadings(ctx, userID, m.HouseholdID, svc.ID, 1)
	if err != nil {
		return reply{}, err
	}
	_, now := c.civilToday(m)
	lines := []string{T(locale, msgReadingTitle, esc(svc.Name), esc(m.HouseholdName)), "", T(locale, msgLineProperty, esc(propName))}
	if len(rs) > 0 {
		last, _ := parseDate(rs[0].ReadingOn)
		if !last.Before(day) {
			return reply{}, errNoticeSkip // entered already
		}
		lines = append(lines, T(locale, msgLastReading, esc(qtyUnit(locale, rs[0].Value, svc.Unit)), dateLabel(locale, last, now)))
	} else {
		lines = append(lines, T(locale, msgNoReadingYet))
	}
	rep := reply{HTML: true}
	if canWrite(m) {
		lines = append(lines, "", T(locale, msgReadingHint))
		rep.Markup = keyboard([]models.InlineKeyboardButton{button(T(locale, msgBtnReading), cbData(cbReading, m.HouseholdID, svc.ID))})
	} else {
		lines = append(lines, "", T(locale, msgViewerHint))
	}
	rep.Text = strings.Join(lines, "\n")
	return rep, nil
}

// ── recurring_due ───────────────────────────────────────────────────────────

func (c *Money) ruleNotice(ctx context.Context, userID int64, m Membership, p notify.RecurringDuePayload, locale string) (reply, error) {
	due, ok := parseDate(p.DueOn)
	if !ok {
		return reply{}, badPayload(notify.KindRecurringDue, "date")
	}
	switch p.Stage {
	case notify.StageBefore, notify.StageDue, notify.StageOverdue:
	default:
		return reply{}, badPayload(notify.KindRecurringDue, "stage "+p.Stage)
	}
	rule, err := c.Utilities.GetRule(ctx, userID, m.HouseholdID, p.RuleID)
	if err != nil {
		return reply{}, err
	}
	if rule.Archived || rule.Paused || rule.NextDueOn != p.DueOn {
		return reply{}, errNoticeSkip // paid, skipped, edited, paused or archived meanwhile
	}
	income := rule.Kind == ledger.TypeIncome
	keys := ruleKeys(income)
	today, now := c.civilToday(m)
	var title, when string
	switch p.Stage {
	case notify.StageBefore:
		title = keys.before
		when = T(locale, msgRuleDate, dateLabel(locale, due, now))
		if n := daysBetween(today, due); n > 0 {
			when = T(locale, msgRuleDateLeft, dateLabel(locale, due, now), n)
		}
	case notify.StageDue:
		title, when = keys.due, T(locale, msgRuleDateToday, dateLabel(locale, due, now))
	default:
		title, when = keys.overdue, T(locale, msgRuleDateOverdue, dateLabel(locale, due, now), max(daysBetween(due, today), 1))
	}
	lines := []string{T(locale, title, esc(rule.Title), esc(m.HouseholdName)), "", ruleAmountLine(locale, rule), when}
	if rule.AccountID != nil {
		accs, err := c.Ledger.ListAccounts(ctx, userID, m.HouseholdID, true)
		if err != nil {
			return reply{}, err
		}
		names, err := c.Data.Members(ctx, userID, m.HouseholdID)
		if err != nil {
			return reply{}, err
		}
		lines = append(lines, T(locale, msgLineAccount, accountLabel(locale, accountByID(accs, *rule.AccountID), names, m.MemberID)))
	}
	rep := reply{HTML: true}
	if canWrite(m) {
		hint := keys.hintFixed
		if rule.AmountMinor == nil {
			hint = keys.hintAsk
		}
		lines = append(lines, "", T(locale, hint))
		rep.Markup = ruleButtons(locale, m.HouseholdID, rule, due, cbRulePay, cbRuleSkip)
	} else {
		lines = append(lines, "", T(locale, msgViewerHint))
	}
	rep.Text = strings.Join(lines, "\n")
	return rep, nil
}

// ruleTexts are the phrasings of a rule: paying (expense) or receiving (income).
type ruleTexts struct {
	before, due, overdue, hintFixed, hintAsk, payBtn, amountAsk string
	recorded, already, promptAsk, promptWarn, answered          string
}

func ruleKeys(income bool) ruleTexts {
	if income {
		return ruleTexts{
			before: msgIncBeforeTitle, due: msgIncDueTitle, overdue: msgIncOverdueTitle,
			hintFixed: msgIncHintFixed, hintAsk: msgIncHintAsk, payBtn: msgBtnReceived, amountAsk: msgIncAmountAsk,
			recorded: msgIncRecorded, already: msgIncAlready, promptAsk: msgIncPrompt, promptWarn: msgIncPromptWarn,
			answered: msgIncAnswered,
		}
	}
	return ruleTexts{
		before: msgRuleBeforeTitle, due: msgRuleDueTitle, overdue: msgRuleOverdueTitle,
		hintFixed: msgRuleHintFixed, hintAsk: msgRuleHintAsk, payBtn: msgBtnPaid, amountAsk: msgRuleAmountAsk,
		recorded: msgRuleRecorded, already: msgRuleAlready, promptAsk: msgRulePrompt, promptWarn: msgRulePromptWarn,
		answered: msgRuleAnswered,
	}
}

func ruleAmountLine(locale string, rule utility.RecurringRule) string {
	if rule.AmountMinor == nil {
		return T(locale, ruleKeys(rule.Kind == ledger.TypeIncome).amountAsk)
	}
	return T(locale, msgRuleAmount, esc(money(locale, *rule.AmountMinor, rule.Currency)))
}

// ruleButtons are "Toʻladim"/"Oldim" and "Oʻtkazib yuborish" for a due date.
func ruleButtons(locale string, hh int64, rule utility.RecurringRule, due time.Time, payOp, skipOp string) *models.InlineKeyboardMarkup {
	return keyboard([]models.InlineKeyboardButton{
		button(T(locale, ruleKeys(rule.Kind == ledger.TypeIncome).payBtn), cbData(payOp, hh, rule.ID, dateNum(due))),
		button(T(locale, msgBtnSkip), cbData(skipOp, hh, rule.ID, dateNum(due))),
	})
}

// daysBetween is the number of calendar days from a to b (civil dates).
func daysBetween(a, b time.Time) int { return int(meter.DaysBetween(a, b)) }

// ── utility_anomaly ─────────────────────────────────────────────────────────

func (c *Money) anomalyNotice(ctx context.Context, userID int64, m Membership, p notify.UtilityAnomalyPayload, locale string) (reply, error) {
	on, ok := parseDate(p.ReadingOn)
	if !ok || p.Days <= 0 {
		return reply{}, badPayload(notify.KindUtilityAnomaly, "reading")
	}
	svc, propName, err := c.activeService(ctx, userID, m.HouseholdID, p.ServiceID)
	if err != nil {
		return reply{}, err
	}
	rs, err := c.Utilities.ListReadings(ctx, userID, m.HouseholdID, svc.ID, 3)
	if err != nil {
		return reply{}, err
	}
	found := false
	for _, r := range rs {
		found = found || r.ID == p.ReadingID
	}
	if !found {
		return reply{}, errNoticeSkip // deleted, or no longer one of the recent readings
	}
	names, err := c.Data.Members(ctx, userID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	_, now := c.civilToday(m)
	lines := []string{
		T(locale, msgAnomalyTitle, esc(svc.Name), esc(m.HouseholdName)), "",
		T(locale, msgLineProperty, esc(propName)), "",
		T(locale, msgAnomalyLead, beforeSuffix(locale, dateLabel(locale, on, now)), p.Days, esc(qtyUnit(locale, p.DailyAverage, svc.Unit)),
			esc(qtyUnit(locale, p.PreviousDailyAverage, svc.Unit)), p.Percent),
		T(locale, msgAnomalyTotal, esc(qtyUnit(locale, p.Consumption, svc.Unit))),
	}
	if extra, ok := extraCost(svc.Tariff, p); ok {
		lines = append(lines, T(locale, msgAnomalyCost, esc(money(locale, extra, svc.Currency))))
	}
	lines = append(lines, T(locale, msgAnomalyBy, esc(memberName(locale, names, p.RecordedByMemberID))), "", T(locale, msgAnomalyHint))
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
}

// extraCost is what the period's consumption above the previous daily
// average (over the same days) roughly costs with the tariff.
func extraCost(t meter.Tariff, p notify.UtilityAnomalyPayload) (int64, bool) {
	baseline := meter.Quantity(int64(p.PreviousDailyAverage) * p.Days)
	if p.PreviousDailyAverage <= 0 || baseline >= p.Consumption || baseline < 0 {
		return 0, false
	}
	all, ok1 := t.CostMinor(p.Consumption, p.Days)
	base, ok2 := t.CostMinor(baseline, p.Days)
	if !ok1 || !ok2 || all <= base {
		return 0, false
	}
	return all - base, true
}

// ── reading_photo ───────────────────────────────────────────────────────────

func (c *Money) photoNotice(ctx context.Context, userID int64, m Membership, p notify.ReadingPhotoPayload, locale string) (reply, error) {
	on, ok := parseDate(p.ReadingOn)
	if !ok || p.PhotoFileID == "" {
		return reply{}, badPayload(notify.KindReadingPhoto, "photo")
	}
	svc, err := c.Utilities.GetService(ctx, userID, m.HouseholdID, p.ServiceID)
	if err != nil {
		return reply{}, err
	}
	props, err := c.propertyNames(ctx, userID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	photo, value := p.PhotoFileID, p.Value
	rs, err := c.Utilities.ListReadings(ctx, userID, m.HouseholdID, svc.ID, utility.MaxReadingsLimit)
	if err != nil {
		return reply{}, err
	}
	for _, r := range rs {
		if r.ID != p.ReadingID {
			continue
		}
		if r.PhotoFileID == nil {
			return reply{}, errNoticeSkip // the photo was removed
		}
		photo, value = *r.PhotoFileID, r.Value
		on, _ = parseDate(r.ReadingOn)
	}
	_, now := c.civilToday(m)
	lines := []string{
		T(locale, msgPhotoCaptionTitle, esc(svc.Name), esc(props[svc.PropertyID].Name)),
		T(locale, msgPhotoCaptionValue, dateLabel(locale, on, now), esc(qtyUnit(locale, value, svc.Unit))),
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Photo: photo}, nil
}
