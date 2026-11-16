package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

func isCircleKind(kind string) bool {
	switch kind {
	case notify.KindCircleEntry, notify.KindCircleTransferRequest, notify.KindCircleTransferRejected, notify.KindCircleFundDue,
		notify.KindCircleTransferRemoved:
		return true
	}
	return isGapKind(kind) || isSharedUtilityKind(kind)
}

// circleNotice renders a circle notification from its payload alone: the
// circle's name, the pot's title, household labels, the author's display
// name, amounts, dates and the note. Nothing is looked up about another
// household (the payload is all the recipient's circle shows them); m is
// the recipient's own membership, used only for their time zone. The
// payload must speak for m's household (the scheduler checks that too).
func (c *Money) circleNotice(n notify.Notification, m Membership, locale string) (reply, error) {
	bad := func(err error) error {
		return fmt.Errorf("bot: %s payload: %v: %w", n.Kind, err, notify.ErrPermanent)
	}
	if isGapKind(n.Kind) {
		return c.gapNotice(n, m, locale)
	}
	if isSharedUtilityKind(n.Kind) {
		return c.sharedUtilityNotice(n, m, locale)
	}
	now := c.now().In(location(m.Timezone))
	if n.Kind == notify.KindCircleFundDue {
		var p notify.CircleFundDuePayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		if p.HouseholdID != m.HouseholdID {
			return reply{}, bad(errors.New("not the recipient's household"))
		}
		return c.fundDue(p, now, locale)
	}
	var p notify.CircleEntryPayload
	if err := json.Unmarshal(n.Payload, &p); err != nil {
		return reply{}, bad(err)
	}
	if p.RecipientHouseholdID != m.HouseholdID {
		return reply{}, bad(errors.New("not the recipient's household"))
	}
	on, ok := parseDate(p.OccurredOn)
	if !ok {
		return reply{}, bad(fmt.Errorf("date %q", p.OccurredOn))
	}
	amount := esc(money(locale, p.AmountMinor, p.Currency))
	head := T(locale, msgCircleHead, esc(p.PotTitle), esc(p.CircleName))
	details := func() []string {
		var out []string
		if p.CreatedByName != "" && n.Kind != notify.KindCircleEntry {
			out = append(out, T(locale, msgCircleWrittenBy, esc(p.CreatedByName)))
		}
		out = append(out, T(locale, msgCircleOn, dateLabel(locale, on, now)))
		if p.Note != "" {
			out = append(out, T(locale, msgCircleNote, esc(clip(p.Note, 200))))
		}
		return out
	}
	pot := c.potRowOf(locale, p.CircleID, p.PotID, p.PotKind)
	var lines []string
	var markup *models.InlineKeyboardMarkup
	switch n.Kind {
	case notify.KindCircleEntry:
		var lead string
		switch {
		case p.Kind == circle.KindTransfer && p.ToLabel != nil && p.CreatedByName != "":
			lead = T(locale, msgCircleTransferBy, esc(p.CreatedByName), esc(p.FromLabel), esc(*p.ToLabel), amount)
		case p.Kind == circle.KindTransfer && p.ToLabel != nil:
			lead = T(locale, msgCircleTransfer, esc(p.FromLabel), esc(*p.ToLabel), amount)
		case p.Kind == circle.KindExpense && p.CreatedByName != "":
			lead = T(locale, msgCircleExpenseBy, esc(p.CreatedByName), esc(p.FromLabel), amount)
		case p.Kind == circle.KindExpense:
			lead = T(locale, msgCircleExpense, esc(p.FromLabel), amount)
		default:
			return reply{}, bad(fmt.Errorf("entry kind %q", p.Kind))
		}
		lines = append([]string{head, "", lead}, details()...)
		lines = append(lines, "", T(locale, msgCircleEntryHint))
		if p.Kind == circle.KindExpense {
			// Expense notices are one per pot and 10 minutes: more may follow.
			lines = append(lines, T(locale, msgCircleExpenseMore))
		}
		markup = keyboard(pot)

	case notify.KindCircleTransferRequest:
		if p.Kind != circle.KindTransfer {
			return reply{}, bad(fmt.Errorf("entry kind %q", p.Kind))
		}
		title, lead := msgCircleRequestTitle, msgCircleRequestLead
		if p.Reason == notify.ReasonChanged {
			title, lead = msgCircleChangedTitle, msgCircleChangedLead
		}
		lines = append([]string{T(locale, title), head, "", T(locale, lead, esc(p.FromLabel), esc(p.RecipientLabel), amount)}, details()...)
		lines = append(lines, "", T(locale, msgCircleRequestHint))
		f := []int64{p.CircleID, p.PotID, p.EntryID, p.Version}
		var decide []models.InlineKeyboardButton
		if validFields(f) {
			decide = []models.InlineKeyboardButton{
				{Text: T(locale, msgBtnAccept), CallbackData: circleData(cbCircleAccept, f...)},
				{Text: T(locale, msgBtnReject), CallbackData: circleData(cbCircleReject, f...)},
			}
		}
		markup = keyboard(decide, pot)

	case notify.KindCircleTransferRejected:
		to := ""
		if p.ToLabel != nil {
			to = *p.ToLabel
		}
		lines = append([]string{T(locale, msgCircleRejectedTitle), head, "", T(locale, msgCircleRejectedLead, esc(to), esc(p.FromLabel), amount)}, details()...)
		lines = append(lines, "", T(locale, msgCircleRejectedHint))
		markup = keyboard(pot)

	case notify.KindCircleTransferRemoved:
		// Text only, and the pot: there is nothing left to decide.
		if p.Kind != circle.KindTransfer {
			return reply{}, bad(fmt.Errorf("entry kind %q", p.Kind))
		}
		lead := msgCircleRemovedDeleted
		if p.Reason == notify.ReasonRetargeted {
			lead = msgCircleRemovedMoved
		}
		lines = append([]string{T(locale, msgCircleRemovedTitle), head, "", T(locale, lead, esc(p.FromLabel), esc(p.RecipientLabel), amount)}, details()...)
		lines = append(lines, "", T(locale, msgCircleRemovedHint))
		markup = keyboard(pot)
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: markup}, nil
}

func validFields(f []int64) bool {
	for _, v := range f {
		if v <= 0 {
			return false
		}
	}
	return true
}

// dateNumber is a civil date as YYYYMMDD (the "Berdim" button's due date).
func dateNumber(t time.Time) int64 {
	y, m, d := t.Date()
	return int64(y)*10000 + int64(m)*100 + int64(d)
}

func dateFromNumber(v int64) (time.Time, bool) {
	y, m, d := int(v/10000), time.Month(v/100%100), int(v%100)
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return t, t.Year() == y && t.Month() == m && t.Day() == d && y >= 1900 && y <= 2200
}

// fundDue is the monthly contribution reminder: the amount (with the shares
// when there are several), the keeper and a "Berdim" button that records the
// transfer to the keeper; without a keeper there is nothing to record.
func (c *Money) fundDue(p notify.CircleFundDuePayload, now time.Time, locale string) (reply, error) {
	due, ok := parseDate(p.DueOn)
	if !ok {
		return reply{}, fmt.Errorf("bot: circle_fund_due date %q: %w", p.DueOn, notify.ErrPermanent)
	}
	amount := T(locale, msgFundAmount, esc(p.Label), esc(money(locale, p.AmountMinor, p.Currency)))
	if p.Weight > 1 {
		amount += " " + T(locale, msgFundShares, p.Weight, esc(money(locale, p.MonthlyMinor, p.Currency)))
	}
	lines := []string{T(locale, msgFundTitle, esc(p.PotTitle), esc(p.CircleName)), "", amount}
	var paid []models.InlineKeyboardButton
	if p.CustodianLabel != nil && p.CustodianHouseholdID != nil {
		lines = append(lines, T(locale, msgFundKeeper, esc(*p.CustodianLabel)))
	}
	lines = append(lines, T(locale, msgFundDue, dateLabel(locale, due, now)), "")
	f := []int64{p.CircleID, p.PotID, p.HouseholdID, dateNumber(due)}
	if p.CustodianLabel != nil && p.CustodianHouseholdID != nil && validFields(f) {
		lines = append(lines, T(locale, msgFundHint, esc(*p.CustodianLabel)))
		paid = []models.InlineKeyboardButton{{Text: T(locale, msgBtnFundPaid), CallbackData: circleData(cbCirclePaid, f...)}}
	} else {
		lines = append(lines, T(locale, msgFundNoKeeper))
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(paid, c.potRow(locale, p.CircleID, p.PotID))}, nil
}

// ── Presses ─────────────────────────────────────────────────────────────────

// circleDecide confirms or rejects a transfer as the pressing user, on the
// version the message was made for: a transfer edited since is not decided
// (the user is told, and a new request follows from the edit).
func (c *Money) circleDecide(ctx context.Context, u BotUser, a circleAction, locale string) (circleResult, error) {
	circleID, potID, entryID := a.fields[0], a.fields[1], a.fields[2]
	version := time.UnixMicro(a.fields[3]).UTC()
	accept := a.op == cbCircleAccept
	_, err := c.Circles.ConfirmEntry(ctx, u.ID, circleID, potID, entryID, circle.Decision{
		Accept: accept, Version: &version, Source: ledger.SourceBot,
	})
	pot := keyboard(c.potRow(locale, circleID, potID))
	switch {
	case err == nil && accept:
		return circleResult{Toast: T(locale, msgCircleAcceptedToast), Outcome: T(locale, msgCircleAccepted), Markup: pot}, nil
	case err == nil:
		return circleResult{Toast: T(locale, msgCircleRejectedToast), Outcome: T(locale, msgCircleRejectedDone), Markup: pot}, nil
	case errors.Is(err, circle.ErrChanged):
		return circleResult{Toast: T(locale, msgCircleChangedToast), Outcome: T(locale, msgCircleChangedSince), Markup: pot}, nil
	case errors.Is(err, access.ErrConflict):
		text := T(locale, msgCircleDecided)
		return circleResult{Toast: text, Outcome: text, Markup: pot}, nil
	}
	return c.circleFailure(err, locale)
}

// circlePaid records the fund contribution of the "Berdim" button: once per
// pot, household and due date, whoever of the household presses it and
// however often.
func (c *Money) circlePaid(ctx context.Context, u BotUser, a circleAction, locale string) (circleResult, error) {
	circleID, potID, householdID := a.fields[0], a.fields[1], a.fields[2]
	due, ok := dateFromNumber(a.fields[3])
	if !ok {
		return circleResult{Toast: T(locale, msgStaleButton)}, nil
	}
	e, created, err := c.Circles.ContributeDue(ctx, u.ID, circleID, potID, householdID, due, ledger.SourceBot)
	pot := keyboard(c.potRow(locale, circleID, potID))
	switch {
	case err == nil && created:
		return circleResult{
			Toast:   T(locale, msgFundRecordedToast),
			Outcome: T(locale, msgFundRecorded, money(locale, e.AmountMinor, e.Currency)),
			Markup:  pot,
		}, nil
	case err == nil:
		text := T(locale, msgFundAlready)
		return circleResult{Toast: text, Outcome: text, Markup: pot}, nil
	case errors.Is(err, circle.ErrNoContribution):
		text := T(locale, msgFundNothing)
		return circleResult{Toast: text, Outcome: text, Markup: pot}, nil
	case errors.Is(err, access.ErrArchived):
		text := T(locale, msgCircleClosed)
		return circleResult{Toast: text, Outcome: text, Markup: pot}, nil
	}
	var ve *access.ValidationError
	if errors.As(err, &ve) {
		text := T(locale, msgCircleInvalidForButton)
		return circleResult{Toast: text, Outcome: text, Markup: pot}, nil
	}
	return c.circleFailure(err, locale)
}

// circleFailure explains the remaining errors of a press: gone (deleted, or
// the user left the circle) replaces the buttons; not theirs to decide
// changes nothing.
func (c *Money) circleFailure(err error, locale string) (circleResult, error) {
	switch {
	case errors.Is(err, access.ErrNotFound):
		text := T(locale, msgCircleEntryGone)
		return circleResult{Toast: text, Outcome: text}, nil
	case errors.Is(err, access.ErrForbidden):
		return circleResult{Toast: T(locale, msgCircleNotYours)}, nil
	}
	return circleResult{Toast: T(locale, msgInternalError)}, err
}
