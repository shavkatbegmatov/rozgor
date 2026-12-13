package bot

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Callback data of the 3-bosqich buttons (same strict "<op>:<decimal>…"
// format as the ledger buttons, parsed by parseAction; <date> is yyyymmdd).
// The longest value, "rp:" with two 19-digit ids and a date, is 51 bytes.
//
//	"ub:<household>:<service>:<date>"  record the payment of the bill of date's month (asks the amount)
//	"ur:<household>:<service>"         enter a meter reading (asks the value)
//	"uy:<household>:<service>"         the open reading below the previous one is a new meter
//	"un:<household>:<service>"         no: type the reading again
//	"rp:<household>:<rule>:<date>"     paid / received that due date (reminder: the result replaces it)
//	"rs:<household>:<rule>:<date>"     skip that due date (reminder)
//	"wp:<household>:<rule>:<date>"     as rp, pressed in /tolovlar (the result is a new message)
//	"ws:<household>:<rule>:<date>"     as rs, pressed in /tolovlar
//	"qx:<household>:<target>:<kind>"   cancel the open question about target (service or rule)
//
// Like every button, the data is untrusted: the ids are resolved by the
// services as the pressing user, and uy/un/qx act only on the presser's own
// open question with the same household and target.
const (
	cbBillPay   = "ub"
	cbReading   = "ur"
	cbResetYes  = "uy"
	cbResetNo   = "un"
	cbRulePay   = "rp"
	cbRuleSkip  = "rs"
	cbListPay   = "wp"
	cbListSkip  = "ws"
	cbCancelAsk = "qx"
)

func init() {
	for op, n := range map[string]int{
		cbBillPay: 3, cbReading: 2, cbResetYes: 2, cbResetNo: 2, cbRulePay: 3, cbRuleSkip: 3,
		cbListPay: 3, cbListSkip: 3, cbCancelAsk: 3,
	} {
		fieldCount[op] = n
	}
}

func isUtilityOp(op string) bool {
	switch op {
	case cbBillPay, cbReading, cbResetYes, cbResetNo, cbRulePay, cbRuleSkip, cbListPay, cbListSkip, cbCancelAsk:
		return true
	}
	return false
}

// utilityAction handles a 3-bosqich button as the pressing user.
func (c *Money) utilityAction(ctx context.Context, u BotUser, a action, cb Callback, locale string) (callbackResult, error) {
	if c.Utilities == nil {
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	}
	m, err := c.membership(ctx, u.ID, a.hh)
	if errors.Is(err, access.ErrNotFound) {
		text := T(locale, msgHouseholdGone)
		return callbackResult{Toast: text}, nil
	}
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	tg := cb.From.ID
	var due time.Time
	switch a.op {
	case cbBillPay, cbRulePay, cbRuleSkip, cbListPay, cbListSkip:
		var ok bool
		if due, ok = numDate(a.arg); !ok {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
	}
	if a.op != cbCancelAsk && !canWrite(m) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	var res callbackResult
	switch a.op {
	case cbBillPay:
		res, err = c.askBill(ctx, u, m, tg, a.id, due, locale)
	case cbReading:
		res, err = c.askReadingFor(ctx, u, m, tg, a.id, locale)
	case cbResetYes, cbResetNo:
		res, err = c.resetAnswer(ctx, u, m, tg, a, locale)
	case cbRulePay, cbListPay:
		res, err = c.payRule(ctx, u, m, tg, a.id, due, a.op == cbRulePay, locale)
	case cbRuleSkip, cbListSkip:
		res, err = c.skipRule(ctx, u, m, a.id, due, a.op == cbRuleSkip, locale)
	case cbCancelAsk:
		res = c.cancelAsk(tg, a, locale)
	}
	if err != nil {
		return c.utilityFailure(err, locale)
	}
	return res, nil
}

// utilityFailure explains a service error of a button press.
func (c *Money) utilityFailure(err error, locale string) (callbackResult, error) {
	switch {
	case errors.Is(err, errNoticeSkip), errors.Is(err, access.ErrNotFound):
		return callbackResult{Toast: T(locale, msgItemGone)}, nil
	case errors.Is(err, access.ErrForbidden):
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	text, known := ledgerErrorText(locale, err)
	if known {
		return callbackResult{Toast: text}, nil
	}
	return callbackResult{Toast: text}, err
}

// askFamily groups the kinds a cancel button may close.
func askFamily(k askKind) askKind {
	if k == askReadingReset {
		return askReading
	}
	return k
}

func cancelButton(locale string, hh, target int64, kind askKind) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{button(T(locale, msgBtnCancelAsk), cbData(cbCancelAsk, hh, target, int64(askFamily(kind))))}
}

// openQuestion remembers the question; false (with the reply to show) when
// no more questions fit in memory.
func (c *Money) openQuestion(tg int64, d dialog, locale string) (callbackResult, bool) {
	if !c.Dialogs.Open(tg, d) {
		return callbackResult{Toast: T(locale, msgDialogsFull)}, false
	}
	return callbackResult{}, true
}

// ── Utility bill ────────────────────────────────────────────────────────────

func (c *Money) askBill(ctx context.Context, u BotUser, m Membership, tg, serviceID int64, bill time.Time, locale string) (callbackResult, error) {
	svc, propName, err := c.activeService(ctx, u.ID, m.HouseholdID, serviceID)
	if err != nil {
		return callbackResult{}, err
	}
	_, now := c.civilToday(m)
	paid, ok, err := c.paidFor(ctx, u.ID, m.HouseholdID, svc.ID, bill)
	if err != nil {
		return callbackResult{}, err
	}
	if ok {
		text := T(locale, msgBillAlreadyPaid, esc(svc.Name), monthName(locale, bill.Month()),
			esc(money(locale, paid.AmountMinor, paid.Currency)), dayLabel(locale, paid.OccurredAt, now))
		return callbackResult{Toast: T(locale, msgBillAlreadyPaidToast), Send: &reply{Text: text, HTML: true}}, nil
	}
	if res, ok := c.openQuestion(tg, dialog{kind: askBillAmount, hh: m.HouseholdID, target: svc.ID, due: bill}, locale); !ok {
		return res, nil
	}
	lines := []string{T(locale, msgBillPrompt, esc(svc.Name), esc(propName)), ""}
	lines = append(lines, costLines(locale, svc)...)
	if last, ok, err := c.lastPayment(ctx, u.ID, m.HouseholdID, svc.ID); err != nil {
		return callbackResult{}, err
	} else if ok {
		lines = append(lines, T(locale, msgLastPaid, esc(money(locale, last.AmountMinor, last.Currency)), dayLabel(locale, last.OccurredAt, now)))
	}
	lines = append(lines, T(locale, msgAmountExample), "", T(locale, msgBillPromptWarn, esc(svc.Name)), T(locale, msgCancelHint))
	prompt := reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(cancelButton(locale, m.HouseholdID, svc.ID, askBillAmount))}
	return callbackResult{Toast: T(locale, msgAskToast), Send: &prompt}, nil
}

// recordBill records the answered amount as an expense linked to the service
// for the bill's month (d.due). The "already paid" check runs again at the
// moment of recording, under the ledger's per-service lock: when someone
// else recorded that month meanwhile, nothing is written and the answer
// says who and how much.
func (c *Money) recordBill(ctx context.Context, u BotUser, m Membership, in Incoming, d dialog, dr quickentry.Draft, locale string) (reply, error) {
	svc, propName, err := c.activeService(ctx, u.ID, m.HouseholdID, d.target)
	if err != nil {
		return c.answerGone(in.From.ID, err, locale)
	}
	if dr.Currency != "" && dr.Currency != svc.Currency {
		return c.stillOpen(locale, d, T(locale, msgAnswerCurrency, currencyLabel(locale, svc.Currency))), nil
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	cat := serviceCategory(cats, svc)
	if cat == nil {
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: T(locale, msgNoCategory)}, nil
	}
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	acc, rep, ok, err := c.chooseAccount(ctx, u, m, accs, svc.Currency, dr.Account, nil, locale)
	if !ok {
		c.Dialogs.Clear(in.From.ID)
		return rep, err
	}
	_, now := c.civilToday(m)
	occurred := now.AddDate(0, 0, -dr.DaysAgo)
	period := ledger.PeriodOf(d.due)
	tx, _, err := c.Ledger.CreateTransaction(ctx, u.ID, m.HouseholdID, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: dr.Amount, AccountID: acc.ID, CategoryID: cat.ID, OccurredAt: &occurred,
		Note: cleanNote(svc.Name), ClientID: clientID(in.ChatID, in.MessageID), Source: ledger.SourceBot,
		UtilityServiceID: svc.ID, UtilityPeriod: &period, UtilityOnce: true,
	})
	if errors.Is(err, ledger.ErrAlreadyPaid) && tx.ID != 0 {
		c.Dialogs.Clear(in.From.ID)
		names, nerr := c.Data.Members(ctx, u.ID, m.HouseholdID)
		if nerr != nil {
			return internalReply(locale), nerr
		}
		text := T(locale, msgBillPaidBy, esc(svc.Name), monthName(locale, d.due.Month()), esc(memberName(locale, names, tx.CreatedBy)),
			esc(money(locale, tx.AmountMinor, tx.Currency)), dayLabel(locale, tx.OccurredAt, now))
		return reply{Text: text, HTML: true, ReplyTo: in.MessageID}, nil
	}
	if err != nil && !(errors.Is(err, access.ErrConflict) && tx.ID != 0) {
		c.Dialogs.Clear(in.From.ID)
		return ledgerErrorReply(locale, err)
	}
	c.Dialogs.Clear(in.From.ID)
	names, err := c.names(ctx, u.ID, m.HouseholdID, tx)
	if err != nil {
		return internalReply(locale), err
	}
	lines := []string{
		T(locale, msgBillRecorded, esc(svc.Name)),
		T(locale, msgAnsweredBill, esc(svc.Name)),
		"",
		T(locale, msgLineAmount, esc(money(locale, tx.AmountMinor, tx.Currency))),
		T(locale, msgLineCategory, esc(names.cat)),
		T(locale, msgLineAccount, esc(names.acc)),
		T(locale, msgLineDay, dayLabel(locale, tx.OccurredAt, now)),
		T(locale, msgLinkedService, esc(svc.Name), esc(propName)),
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, ReplyTo: in.MessageID, Markup: entryButtons(locale, m.HouseholdID, tx)}, nil
}

// serviceCategory is the category of a service's payments: its own (when
// active), else «Kommunal toʻlovlar» / «Aloqa va internet», else the catch-all.
func serviceCategory(cats []ledger.Category, svc utility.UtilityService) *ledger.Category {
	if svc.CategoryID != nil {
		if cc := categoryByID(cats, *svc.CategoryID); cc != nil && cc.Kind == ledger.TypeExpense && !cc.Archived {
			return cc
		}
	}
	key := "utilities"
	switch svc.Kind {
	case "internet", "phone", "tv":
		key = "telecom"
	}
	for _, k := range []string{key, sysOtherExpense} {
		if cc := categoryByKey(cats, ledger.TypeExpense, k); cc != nil {
			return cc
		}
	}
	for i := range cats {
		if cats[i].Kind == ledger.TypeExpense && !cats[i].Archived {
			return &cats[i]
		}
	}
	return nil
}

// chooseAccount picks the account of a payment in currency: preferred (a
// rule's account) when it is active and in that currency and no hint was
// given, otherwise as for a typed entry (pickAccount). ok false: rep explains.
func (c *Money) chooseAccount(ctx context.Context, u BotUser, m Membership, accs []ledger.Account, currency string, hint quickentry.AccountHint, preferred *int64, locale string) (ledger.Account, reply, bool, error) {
	if preferred != nil && hint == quickentry.AccountNone {
		if a := accountByID(accs, *preferred); a != nil && !a.Archived && a.Currency == currency {
			return *a, reply{}, true, nil
		}
	}
	var lastErr error
	acc, pick := pickAccount(accs, m.MemberID, m.BaseCurrency, currency, hint, func() (int64, bool) {
		id, ok, err := c.Data.LastBotAccount(ctx, u.ID, m.HouseholdID, m.MemberID)
		lastErr = err
		return id, ok && err == nil
	})
	if lastErr != nil {
		return acc, internalReply(locale), false, lastErr
	}
	if pick != pickOK {
		cur := currencyLabel(locale, currency)
		return acc, reply{Text: T(locale, msgNoCurrencyAccount, esc(m.HouseholdName), cur, cur), HTML: true}, false, nil
	}
	return acc, reply{}, true, nil
}

// entryButtons are the account and delete corrections of a recorded payment.
func entryButtons(locale string, hh int64, tx ledger.Transaction) *models.InlineKeyboardMarkup {
	return keyboard([]models.InlineKeyboardButton{
		button(T(locale, msgBtnAccount), cbData(cbAccounts, hh, tx.ID)),
		button(T(locale, msgBtnDelete), cbData(cbDelete, hh, tx.ID)),
	})
}

// ── Recurring rules ─────────────────────────────────────────────────────────

// ruleAt loads a rule for a press about due: ok false when the press cannot
// proceed (archived, paused, or that due date is closed); text explains.
func (c *Money) ruleAt(ctx context.Context, u BotUser, m Membership, ruleID int64, due time.Time, locale string) (utility.RecurringRule, string, bool, error) {
	rule, err := c.Utilities.GetRule(ctx, u.ID, m.HouseholdID, ruleID)
	if err != nil {
		return rule, "", false, err
	}
	_, now := c.civilToday(m)
	keys := ruleKeys(rule.Kind == ledger.TypeIncome)
	switch {
	case rule.Archived:
		return rule, T(locale, msgRuleArchived, esc(rule.Title)), false, nil
	case rule.Paused:
		return rule, T(locale, msgRulePaused, esc(rule.Title)), false, nil
	case rule.NextDueOn == due.Format(time.DateOnly):
		return rule, "", true, nil
	}
	next := c.nextDueLine(locale, rule, now)
	paid, ok, err := c.rulePayment(ctx, u.ID, m.HouseholdID, rule.ID, due)
	if err != nil {
		return rule, "", false, err
	}
	if ok {
		return rule, T(locale, keys.already, esc(rule.Title), dateLabel(locale, due, now), esc(money(locale, paid.AmountMinor, paid.Currency))) + "\n" + next, false, nil
	}
	return rule, T(locale, msgRuleMoved, esc(rule.Title), dateLabel(locale, due, now)) + "\n" + next, false, nil
}

func (c *Money) nextDueLine(locale string, rule utility.RecurringRule, now time.Time) string {
	if d, ok := parseDate(rule.NextDueOn); ok {
		return T(locale, msgNextDue, dateLabel(locale, d, now))
	}
	return ""
}

// payRule: "Toʻladim" / "Oldim". A fixed amount is recorded at once for that
// due date (a second press finds it and records nothing); otherwise the
// amount is asked.
func (c *Money) payRule(ctx context.Context, u BotUser, m Membership, tg, ruleID int64, due time.Time, edit bool, locale string) (callbackResult, error) {
	rule, text, ok, err := c.ruleAt(ctx, u, m, ruleID, due, locale)
	if err != nil {
		return callbackResult{}, err
	}
	if !ok {
		return outcome(text, T(locale, msgRuleClosedToast), edit), nil
	}
	keys := ruleKeys(rule.Kind == ledger.TypeIncome)
	_, now := c.civilToday(m)
	if rule.AmountMinor == nil {
		if res, ok := c.openQuestion(tg, dialog{kind: askRuleAmount, hh: m.HouseholdID, target: rule.ID, due: due}, locale); !ok {
			return res, nil
		}
		lines := []string{
			T(locale, keys.promptAsk, esc(rule.Title), dateLabel(locale, due, now)), "",
			T(locale, msgAmountExample), "",
			T(locale, keys.promptWarn, esc(rule.Title)), T(locale, msgCancelHint),
		}
		prompt := reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(cancelButton(locale, m.HouseholdID, rule.ID, askRuleAmount))}
		return callbackResult{Toast: T(locale, msgAskToast), Send: &prompt}, nil
	}
	rep, toast, err := c.recordRule(ctx, u, m, rule, due, *rule.AmountMinor, quickentry.AccountNone, 0, "", locale)
	if err != nil {
		return callbackResult{}, err
	}
	res := outcome(rep.Text, toast, edit)
	if res.Edit != nil {
		res.Edit.Markup = rep.Markup
	} else {
		res.Send.Markup = rep.Markup
	}
	return res, nil
}

// outcome shows text in place of the pressed reminder (edit) or as a new message.
func outcome(text, toast string, edit bool) callbackResult {
	r := &reply{Text: text, HTML: true}
	if edit {
		return callbackResult{Toast: toast, Edit: r}
	}
	return callbackResult{Toast: toast, Send: r}
}

// recordRule records a rule's due date paid (or received) with amount.
func (c *Money) recordRule(ctx context.Context, u BotUser, m Membership, rule utility.RecurringRule, due time.Time, amount int64, hint quickentry.AccountHint, daysAgo int, client, locale string) (reply, string, error) {
	keys := ruleKeys(rule.Kind == ledger.TypeIncome)
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, "", err
	}
	acc, rep, ok, err := c.chooseAccount(ctx, u, m, accs, rule.Currency, hint, rule.AccountID, locale)
	if !ok {
		return rep, "", err // no account in that currency: rep says so
	}
	names, err := c.Data.Members(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return reply{}, "", err
	}
	in := ledger.NewTransaction{
		Type: rule.Kind, AmountMinor: amount, AccountID: acc.ID, CategoryID: rule.CategoryID,
		Note: cleanNote(rule.Title), ClientID: client, Source: ledger.SourceBot,
		RecurringRuleID: rule.ID, RecurringDueOn: &due,
	}
	if _, active := names[rule.MemberID]; active {
		in.MemberID = &rule.MemberID // in whose name the rule records (else: the presser)
	}
	_, now := c.civilToday(m)
	occurred := now.AddDate(0, 0, -daysAgo)
	in.OccurredAt = &occurred
	tx, created, err := c.Ledger.CreateTransaction(ctx, u.ID, m.HouseholdID, in)
	switch {
	case errors.Is(err, access.ErrConflict) && tx.ID == 0:
		// The rule moved past that date without a payment (skipped or edited).
		fresh, gerr := c.Utilities.GetRule(ctx, u.ID, m.HouseholdID, rule.ID)
		if gerr != nil {
			return reply{}, "", gerr
		}
		text := T(locale, msgRuleMoved, esc(rule.Title), dateLabel(locale, due, now)) + "\n" + c.nextDueLine(locale, fresh, now)
		return reply{Text: text, HTML: true}, T(locale, msgRuleClosedToast), nil
	case errors.Is(err, access.ErrConflict):
		created = false // the same answer delivered again: it is that payment
	case err != nil:
		return reply{}, "", err
	}
	fresh, err := c.Utilities.GetRule(ctx, u.ID, m.HouseholdID, rule.ID)
	if err != nil {
		return reply{}, "", err
	}
	if !created {
		text := T(locale, keys.already, esc(rule.Title), dateLabel(locale, due, now), esc(money(locale, tx.AmountMinor, tx.Currency))) + "\n" + c.nextDueLine(locale, fresh, now)
		return reply{Text: text, HTML: true}, T(locale, msgRuleClosedToast), nil
	}
	tn, err := c.names(ctx, u.ID, m.HouseholdID, tx)
	if err != nil {
		return reply{}, "", err
	}
	lines := []string{
		T(locale, keys.recorded, esc(rule.Title)),
		"",
		T(locale, msgLineAmount, esc(money(locale, tx.AmountMinor, tx.Currency))),
		T(locale, msgLineCategory, esc(tn.cat)),
		T(locale, msgLineAccount, esc(tn.acc)),
		T(locale, msgRuleDuePaid, dateLabel(locale, due, now)),
		c.nextDueLine(locale, fresh, now),
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: entryButtons(locale, m.HouseholdID, tx)}, T(locale, msgRecordedToast), nil
}

// skipRule: "Oʻtkazib yuborish" moves the rule past that due date without a
// payment; pressed again (or after paying) it changes nothing.
func (c *Money) skipRule(ctx context.Context, u BotUser, m Membership, ruleID int64, due time.Time, edit bool, locale string) (callbackResult, error) {
	rule, text, ok, err := c.ruleAt(ctx, u, m, ruleID, due, locale)
	if err != nil {
		return callbackResult{}, err
	}
	if !ok {
		return outcome(text, T(locale, msgRuleClosedToast), edit), nil
	}
	fresh, err := c.Utilities.SkipRule(ctx, u.ID, m.HouseholdID, rule.ID, &due)
	if err != nil {
		return callbackResult{}, err
	}
	_, now := c.civilToday(m)
	text = T(locale, msgRuleSkipped, esc(rule.Title), dateLabel(locale, due, now)) + "\n" + c.nextDueLine(locale, fresh, now)
	return outcome(text, T(locale, msgSkippedToast), edit), nil
}

// ── Meter readings ──────────────────────────────────────────────────────────

func (c *Money) askReadingFor(ctx context.Context, u BotUser, m Membership, tg, serviceID int64, locale string) (callbackResult, error) {
	svc, propName, err := c.activeService(ctx, u.ID, m.HouseholdID, serviceID)
	if err != nil {
		return callbackResult{}, err
	}
	if !svc.HasMeter {
		return callbackResult{Toast: T(locale, msgNoMeter)}, nil
	}
	rs, err := c.Utilities.ListReadings(ctx, u.ID, m.HouseholdID, svc.ID, 1)
	if err != nil {
		return callbackResult{}, err
	}
	today, now := c.civilToday(m)
	if len(rs) > 0 && rs[0].ReadingOn == today.Format(time.DateOnly) {
		text := T(locale, msgReadingToday, esc(svc.Name), esc(qtyUnit(locale, rs[0].Value, svc.Unit)))
		return callbackResult{Toast: T(locale, msgReadingTodayToast), Send: &reply{Text: text, HTML: true}}, nil
	}
	if res, ok := c.openQuestion(tg, dialog{kind: askReading, hh: m.HouseholdID, target: svc.ID}, locale); !ok {
		return res, nil
	}
	prompt := readingPrompt(locale, m.HouseholdID, svc, propName, rs, now)
	return callbackResult{Toast: T(locale, msgAskToast), Send: &prompt}, nil
}

func readingPrompt(locale string, hh int64, svc utility.UtilityService, propName string, rs []utility.MeterReading, now time.Time) reply {
	lines := []string{T(locale, msgReadingPrompt, esc(svc.Name), esc(propName)), ""}
	if len(rs) > 0 {
		d, _ := parseDate(rs[0].ReadingOn)
		lines = append(lines, T(locale, msgLastReading, esc(qtyUnit(locale, rs[0].Value, svc.Unit)), dateLabel(locale, d, now)))
	}
	lines = append(lines, T(locale, msgReadingExample), "", T(locale, msgReadingPromptWarn), T(locale, msgCancelHint))
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(cancelButton(locale, hh, svc.ID, askReading))}
}

// answerReading takes a typed value: below the previous reading it asks
// whether the meter was replaced; otherwise it records it.
func (c *Money) answerReading(ctx context.Context, u BotUser, m Membership, in Incoming, d dialog, locale string) (reply, error) {
	q, ok := parseReading(in.Text)
	if !ok {
		return c.stillOpen(locale, d, T(locale, msgAnswerBadReading)), nil
	}
	svc, _, err := c.activeService(ctx, u.ID, m.HouseholdID, d.target)
	if err != nil {
		return c.answerGone(in.From.ID, err, locale)
	}
	rs, err := c.Utilities.ListReadings(ctx, u.ID, m.HouseholdID, svc.ID, 1)
	if err != nil {
		return internalReply(locale), err
	}
	if len(rs) > 0 && q < rs[0].Value {
		if !c.Dialogs.Open(in.From.ID, dialog{kind: askReadingReset, hh: m.HouseholdID, target: svc.ID, value: q, answer: in.MessageID}) {
			return reply{Text: T(locale, msgDialogsFull)}, nil
		}
		_, now := c.civilToday(m)
		prev, _ := parseDate(rs[0].ReadingOn)
		text := T(locale, msgResetPrompt, esc(qtyUnit(locale, q, svc.Unit)), esc(qtyUnit(locale, rs[0].Value, svc.Unit)), dateLabel(locale, prev, now))
		return reply{Text: text, HTML: true, ReplyTo: in.MessageID, Markup: keyboard(
			[]models.InlineKeyboardButton{
				button(T(locale, msgBtnResetYes), cbData(cbResetYes, m.HouseholdID, svc.ID)),
				button(T(locale, msgBtnResetNo), cbData(cbResetNo, m.HouseholdID, svc.ID)),
			},
			cancelButton(locale, m.HouseholdID, svc.ID, askReadingReset),
		)}, nil
	}
	rep, err := c.storeReading(ctx, u, m, in.From.ID, svc, q, false, in.MessageID, locale)
	rep.ReplyTo = in.MessageID
	return rep, err
}

// resetAnswer: "Ha, yangi hisoblagich" records the pending lower value as a
// meter replacement; "Qayta yozaman" asks for the value again. Only the
// presser's own open question about that service is acted on.
func (c *Money) resetAnswer(ctx context.Context, u BotUser, m Membership, tg int64, a action, locale string) (callbackResult, error) {
	d, st := c.Dialogs.Get(tg)
	if st != dialogOpen || d.kind != askReadingReset || d.hh != a.hh || d.target != a.id {
		text := T(locale, msgAskClosed)
		return callbackResult{Toast: text, Edit: &reply{Text: text}}, nil
	}
	svc, propName, err := c.activeService(ctx, u.ID, m.HouseholdID, d.target)
	if err != nil {
		c.Dialogs.Clear(tg)
		return callbackResult{}, err
	}
	if a.op == cbResetNo {
		if res, ok := c.openQuestion(tg, dialog{kind: askReading, hh: d.hh, target: d.target}, locale); !ok {
			return res, nil
		}
		rs, err := c.Utilities.ListReadings(ctx, u.ID, m.HouseholdID, svc.ID, 1)
		if err != nil {
			return callbackResult{}, err
		}
		_, now := c.civilToday(m)
		prompt := readingPrompt(locale, m.HouseholdID, svc, propName, rs, now)
		return callbackResult{Toast: T(locale, msgAskToast), Edit: &prompt}, nil
	}
	rep, err := c.storeReading(ctx, u, m, tg, svc, d.value, true, d.answer, locale)
	if err != nil {
		return callbackResult{}, err
	}
	return callbackResult{Toast: T(locale, msgRecordedToast), Edit: &rep}, nil
}

// storeReading records the reading and answers with the period it closes:
// consumption, days, daily average, expected cost with the tiers. answer is
// the message that gave the value: while the photo is awaited it is
// recognised if Telegram delivers it again (nothing is recorded twice, and it
// never becomes an expense).
func (c *Money) storeReading(ctx context.Context, u BotUser, m Membership, tg int64, svc utility.UtilityService, q meter.Quantity, reset bool, answer int, locale string) (reply, error) {
	r, err := c.Utilities.CreateReading(ctx, u.ID, m.HouseholdID, svc.ID, utility.ReadingInput{Value: &q, Reset: &reset})
	var ve *access.ValidationError
	switch {
	case errors.Is(err, access.ErrConflict):
		c.Dialogs.Clear(tg)
		return reply{Text: T(locale, msgReadingTodayShort, esc(svc.Name)), HTML: true}, nil
	case errors.As(err, &ve):
		c.Dialogs.Clear(tg)
		return reply{Text: T(locale, msgReadingRefused)}, nil
	case err != nil:
		c.Dialogs.Clear(tg)
		text, known := ledgerErrorText(locale, err)
		if known {
			return reply{Text: text}, nil
		}
		return reply{Text: text}, err
	}
	fresh, propName, err := c.activeService(ctx, u.ID, m.HouseholdID, svc.ID)
	if err != nil {
		c.Dialogs.Clear(tg)
		return internalReply(locale), err
	}
	photo := c.Dialogs.Open(tg, dialog{kind: awaitPhoto, hh: m.HouseholdID, target: svc.ID, reading: r.ID, value: r.Value, answer: answer})
	if !photo {
		c.Dialogs.Clear(tg)
	}
	return reply{Text: readingResult(locale, fresh, propName, r, reset, photo, c.now().In(location(m.Timezone))), HTML: true}, nil
}

func readingResult(locale string, svc utility.UtilityService, propName string, r utility.MeterReading, reset, photo bool, now time.Time) string {
	on, _ := parseDate(r.ReadingOn)
	value := T(locale, msgReadingValue, esc(qtyUnit(locale, r.Value, svc.Unit)), dayLabel(locale, on, now))
	if reset {
		value += " " + T(locale, msgReadingNewMeter)
	}
	lines := []string{T(locale, msgReadingRecorded, esc(svc.Name), esc(propName)), T(locale, msgAnsweredReading), "", value}
	st := svc.Status
	isLast := st.LastReading != nil && st.LastReading.ID == r.ID
	switch {
	case !isLast || st.PreviousReading == nil || st.Consumption == nil || st.Days == nil:
		lines = append(lines, T(locale, msgFirstReading))
	default:
		prev, _ := parseDate(st.PreviousReading.ReadingOn)
		lines = append(lines,
			T(locale, msgReadingPrev, esc(qtyUnit(locale, st.PreviousReading.Value, svc.Unit)), dateLabel(locale, prev, now)),
			T(locale, msgReadingUsed, esc(qtyUnit(locale, *st.Consumption, svc.Unit)), *st.Days),
		)
		if st.DailyAverage != nil {
			lines = append(lines, T(locale, msgReadingDaily, esc(qtyUnit(locale, *st.DailyAverage, svc.Unit))))
		}
		if st.ExpectedCostMinor != nil {
			lines = append(lines, T(locale, msgReadingCost, esc(money(locale, *st.ExpectedCostMinor, svc.Currency))))
			parts := tierBreakdown(svc.Tariff, *st.Consumption, *st.Days)
			for _, p := range parts {
				if len(parts) < 2 {
					break
				}
				lines = append(lines, T(locale, msgTierLine, esc(qtyUnit(locale, p.qty, svc.Unit)),
					esc(money(locale, p.price, svc.Currency)), esc(money(locale, p.cost, svc.Currency))))
			}
		} else if len(svc.Tariff) == 0 {
			lines = append(lines, T(locale, msgNoTariff))
		}
		if st.AnomalyPercent != nil {
			lines = append(lines, T(locale, msgReadingAnomaly, *st.AnomalyPercent))
		}
	}
	if photo {
		lines = append(lines, "", T(locale, msgPhotoInvite))
	}
	return strings.Join(lines, "\n")
}

// ── Open questions: answers, cancel, photos ─────────────────────────────────

// stillOpen explains why an answer was not taken; the question stays open.
func (c *Money) stillOpen(locale string, d dialog, why string) reply {
	return reply{Text: why + "\n\n" + T(locale, msgStillOpen), HTML: true, Markup: keyboard(cancelButton(locale, d.hh, d.target, d.kind))}
}

// answerGone closes a question whose subject went away.
func (c *Money) answerGone(tg int64, err error, locale string) (reply, error) {
	c.Dialogs.Clear(tg)
	if errors.Is(err, errNoticeSkip) || errors.Is(err, access.ErrNotFound) || errors.Is(err, access.ErrForbidden) {
		return reply{Text: T(locale, msgItemGone)}, nil
	}
	return internalReply(locale), err
}

// answer takes the user's text as the answer to their open question.
func (c *Money) answer(ctx context.Context, in Incoming, d dialog, locale string) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		c.Dialogs.Clear(in.From.ID)
		return rep, true, err
	}
	m, err := c.membership(ctx, u.ID, d.hh)
	if err != nil {
		c.Dialogs.Clear(in.From.ID)
		if errors.Is(err, access.ErrNotFound) {
			return reply{Text: T(locale, msgHouseholdGone)}, true, nil
		}
		return internalReply(locale), true, err
	}
	// A receipt's sum is a child's answer too (its own wallet, 6-bosqich).
	if !canWrite(m) && !(d.kind == askReceiptAmount && (access.Membership{Role: m.Role}).Can(access.WriteWallet)) {
		c.Dialogs.Clear(in.From.ID)
		return roleRefusal(locale, m, msgForbiddenWrite), true, nil
	}
	if !c.Limit.Allow(in.From.ID) {
		return reply{Text: T(locale, msgRateLimited)}, true, nil
	}
	switch d.kind {
	case askReceiptAmount:
		rep, err = c.answerReceiptAmount(ctx, u, m, in, d, locale)
		return rep, true, err
	case askSecretDate:
		rep, err = c.answerSecretDate(ctx, u, m, in, d, locale)
		return rep, true, err
	case askShoppingAmount:
		rep, err = c.answerShoppingAmount(ctx, u, m, in, d, locale)
		return rep, true, err
	case askReading, askReadingReset:
		rep, err = c.answerReading(ctx, u, m, in, d, locale)
		return rep, true, err
	}
	dr, perr := quickentry.Parse(in.Text)
	switch {
	case perr != nil:
		return c.stillOpen(locale, d, T(locale, msgAnswerBadAmount)), true, nil
	case dr.Note != "":
		return c.stillOpen(locale, d, T(locale, msgAnswerExtraWords, esc(clip(dr.Note, 40)))), true, nil
	}
	if d.kind == askBillAmount {
		rep, err = c.recordBill(ctx, u, m, in, d, dr, locale)
		return rep, true, err
	}
	rule, text, ok, err := c.ruleAt(ctx, u, m, d.target, d.due, locale)
	if err != nil {
		rep, err = c.answerGone(in.From.ID, err, locale)
		return rep, true, err
	}
	if !ok {
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: text, HTML: true}, true, nil
	}
	if dr.Currency != "" && dr.Currency != rule.Currency {
		return c.stillOpen(locale, d, T(locale, msgAnswerCurrency, currencyLabel(locale, rule.Currency))), true, nil
	}
	rep, toast, err := c.recordRule(ctx, u, m, rule, d.due, dr.Amount, dr.Account, dr.DaysAgo, clientID(in.ChatID, in.MessageID), locale)
	c.Dialogs.Clear(in.From.ID)
	if err != nil {
		rep, err = ledgerErrorReply(locale, err)
		return rep, true, err
	}
	if toast == T(locale, msgRecordedToast) {
		keys := ruleKeys(rule.Kind == ledger.TypeIncome)
		rep.Text = T(locale, keys.answered, esc(rule.Title)) + "\n\n" + rep.Text
	}
	rep.ReplyTo = in.MessageID
	return rep, true, nil
}

// cancelAsk closes the presser's open question when the button is its own.
func (c *Money) cancelAsk(tg int64, a action, locale string) callbackResult {
	d, st := c.Dialogs.Get(tg)
	if st == dialogOpen && d.question() && d.hh == a.hh && d.target == a.id && int64(askFamily(d.kind)) == a.arg {
		c.Dialogs.Clear(tg)
		text := T(locale, msgAskCancelled)
		return callbackResult{Toast: text, Edit: &reply{Text: text}}
	}
	text := T(locale, msgAskClosed)
	return callbackResult{Toast: text, Edit: &reply{Text: text}}
}

// readingSaved answers a bare number typed while a just-saved reading awaits
// its photo: a repeated or mistyped reading, not an expense. Nothing is
// recorded; the reply says what to type if it really is an expense.
func (c *Money) readingSaved(ctx context.Context, in Incoming, d dialog, locale string) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	svc, err := c.Utilities.GetService(ctx, u.ID, d.hh, d.target)
	if err != nil {
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: T(locale, msgItemGone)}, true, nil
	}
	text := T(locale, msgReadingSavedNumber, esc(svc.Name), esc(qtyUnit(locale, d.value, svc.Unit)))
	return reply{Text: text, HTML: true, ReplyTo: in.MessageID}, true, nil
}

// bareNumber reports whether text is only a number (an amount or a meter
// value) — what an answer to a question looks like.
func bareNumber(text string) bool {
	if _, ok := parseReading(text); ok {
		return true
	}
	d, err := quickentry.Parse(text)
	return err == nil && d.Note == ""
}

// photo handles a photo message: attached to the reading just recorded.
func (c *Money) photo(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	if c.Dialogs == nil || c.Utilities == nil {
		return reply{}, false, nil
	}
	d, st := c.Dialogs.Get(in.From.ID)
	switch {
	case st == dialogOpen && d.kind == awaitPhoto && d.reading != 0 && c.Dialogs.photoOpen(d):
	case st == dialogOpen && (d.kind == awaitPhoto || d.kind == answered):
		return reply{Text: T(locale, msgPhotoUnknown), ReplyTo: in.MessageID}, true, nil
	case st == dialogOpen && d.kind == askSecretDate:
		return reply{Text: T(locale, msgSecretPhoto), ReplyTo: in.MessageID}, true, nil
	case st == dialogOpen && (d.kind == askReading || d.kind == askReadingReset):
		return reply{Text: T(locale, msgPhotoBeforeValue), ReplyTo: in.MessageID}, true, nil
	case st == dialogOpen:
		return reply{Text: T(locale, msgPhotoDuringAmount), ReplyTo: in.MessageID}, true, nil
	default:
		return reply{Text: T(locale, msgPhotoUnknown), ReplyTo: in.MessageID}, true, nil
	}
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	// One photo per reading; the reading's message is still recognised.
	done := d
	done.reading, done.photoUntil = 0, c.now()
	if !c.Dialogs.Open(in.From.ID, done) {
		c.Dialogs.Clear(in.From.ID)
	}
	r, err := c.Utilities.AttachReadingPhoto(ctx, u.ID, d.hh, d.target, d.reading, in.PhotoID)
	if err != nil {
		if errors.Is(err, access.ErrNotFound) {
			return reply{Text: T(locale, msgItemGone)}, true, nil
		}
		text, known := ledgerErrorText(locale, err)
		if known {
			return reply{Text: text}, true, nil
		}
		return reply{Text: text}, true, err
	}
	svc, err := c.Utilities.GetService(ctx, u.ID, d.hh, d.target)
	if err != nil {
		return internalReply(locale), true, err
	}
	m, err := c.membership(ctx, u.ID, d.hh)
	if err != nil {
		return internalReply(locale), true, err
	}
	on, _ := parseDate(r.ReadingOn)
	_, now := c.civilToday(m)
	text := T(locale, msgPhotoAttached, esc(svc.Name), dayLabel(locale, on, now), esc(qtyUnit(locale, r.Value, svc.Unit)))
	return reply{Text: text, HTML: true, ReplyTo: in.MessageID}, true, nil
}
