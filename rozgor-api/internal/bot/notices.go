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
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// errNoticeSkip: the notification is no longer worth sending (the
// transaction was deleted or decided, the recipient left the household).
// The notifier treats it as delivered.
var errNoticeSkip = errors.New("bot: notification no longer relevant")

// Notice renders one outbox notification for its recipient (n.UserID),
// reading everything as that user, so it shows only what they may see. A
// payload that cannot be decoded is a permanent failure; errNoticeSkip means
// there is nothing to send any more.
func (c *Money) Notice(ctx context.Context, n notify.Notification) (reply, error) {
	return c.notice(ctx, n, n.UserID, i18n.Normalize(n.Locale), false)
}

// GroupNotice renders a notification for the household's linked group, as
// actingUser (an owner of the household: planning.ActingOwner), so every
// read stays under that owner's RLS, in locale (that owner's language). Only
// the group kinds are accepted.
func (c *Money) GroupNotice(ctx context.Context, n notify.Notification, actingUser int64, locale string) (reply, error) {
	if !groupKind(n.Kind) {
		return reply{}, fmt.Errorf("bot: %s is not for a group: %w", n.Kind, notify.ErrPermanent)
	}
	return c.notice(ctx, n, actingUser, i18n.Normalize(locale), true)
}

func (c *Money) notice(ctx context.Context, n notify.Notification, userID int64, locale string, group bool) (reply, error) {
	m, err := c.membership(ctx, userID, n.HouseholdID)
	if errors.Is(err, access.ErrNotFound) {
		return reply{}, errNoticeSkip
	}
	if err != nil {
		return reply{}, err
	}
	if isPlanningKind(n.Kind) {
		return c.planningNotice(ctx, n, userID, m, locale, group)
	}
	if group {
		return reply{}, fmt.Errorf("bot: %s is not for a group: %w", n.Kind, notify.ErrPermanent)
	}
	if isPocketKind(n.Kind) {
		return c.pocketNotice(ctx, n, m, locale)
	}
	if isUtilityKind(n.Kind) {
		return c.utilityNotice(ctx, n, m, locale)
	}
	if isCircleKind(n.Kind) {
		return c.circleNotice(n, m, locale)
	}
	bad := func(err error) error {
		return fmt.Errorf("bot: %s payload: %v: %w", n.Kind, err, notify.ErrPermanent)
	}
	switch n.Kind {
	case notify.KindConfirmRequest:
		var p notify.ConfirmRequestPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		return c.confirmRequest(ctx, n.UserID, m, p, locale)
	case notify.KindConfirmRejected:
		var p notify.ConfirmRejectedPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		return c.confirmRejected(ctx, n.UserID, m, p, locale)
	case notify.KindDebtDue:
		var p notify.DebtDuePayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		return c.debtDue(m, p, locale)
	case notify.KindDebtPlan:
		var p notify.DebtPlanPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		return c.debtPlan(m, p, locale)
	case notify.KindEveningReminder:
		return c.eveningNotice(n, locale)
	}
	return reply{}, fmt.Errorf("bot: unknown notification kind %q: %w", n.Kind, notify.ErrPermanent)
}

// gone maps "this transaction is not visible any more" onto errNoticeSkip.
func gone(err error) error {
	if errors.Is(err, access.ErrNotFound) || errors.Is(err, access.ErrForbidden) {
		return errNoticeSkip
	}
	return err
}

func (c *Money) confirmRequest(ctx context.Context, userID int64, m Membership, p notify.ConfirmRequestPayload, locale string) (reply, error) {
	tx, err := c.Ledger.GetTransaction(ctx, userID, m.HouseholdID, p.TransactionID)
	if err != nil {
		return reply{}, gone(err)
	}
	if tx.ConfirmStatus != ledger.ConfirmPending || tx.ConfirmMemberID == nil || *tx.ConfirmMemberID != m.MemberID {
		return reply{}, errNoticeSkip
	}
	mode := cardRequest
	if p.Reason == "changed" {
		mode = cardChanged
	}
	return c.confirmCard(ctx, userID, m, tx, locale, mode, "")
}

func (c *Money) confirmRejected(ctx context.Context, userID int64, m Membership, p notify.ConfirmRejectedPayload, locale string) (reply, error) {
	tx, err := c.Ledger.GetTransaction(ctx, userID, m.HouseholdID, p.TransactionID)
	if err != nil {
		return reply{}, gone(err)
	}
	if tx.ConfirmStatus != ledger.ConfirmRejected {
		return reply{}, errNoticeSkip // fixed (pending again) or deleted meanwhile
	}
	names, err := c.Data.Members(ctx, userID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	d, err := c.cardDetails(ctx, userID, m, tx, names, locale)
	if err != nil {
		return reply{}, err
	}
	lines := []string{
		T(locale, msgRejectedTitle, esc(m.HouseholdName)),
		T(locale, msgRejectedLead, esc(memberName(locale, names, p.RejectedByMemberID))),
		"",
	}
	lines = append(lines, d...)
	lines = append(lines, "", T(locale, msgRejectedHint))
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
}

// cardMode selects the header and the buttons of a confirmation card.
type cardMode int

const (
	cardRequest cardMode = iota // a new request: lead, explanation, buttons
	cardChanged                 // a request after a change: lead, explanation, buttons
	cardRetry                   // the pressed message was outdated: notice on top, buttons
	cardDone                    // the outcome replaces the buttons
)

// confirmCard describes a transaction awaiting (or after) the reader's
// decision. outcome is the closing line of a cardDone card.
func (c *Money) confirmCard(ctx context.Context, userID int64, m Membership, tx ledger.Transaction, locale string, mode cardMode, outcome string) (reply, error) {
	names, err := c.Data.Members(ctx, userID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	if kidCard(m, tx) {
		return c.kidConfirmCard(ctx, userID, m, tx, names, locale, mode, outcome)
	}
	d, err := c.cardDetails(ctx, userID, m, tx, names, locale)
	if err != nil {
		return reply{}, err
	}
	author := esc(memberName(locale, names, tx.CreatedBy))
	var lines []string
	switch mode {
	case cardRequest:
		lines = []string{T(locale, msgConfirmNewTitle, esc(m.HouseholdName)), T(locale, msgConfirmNewLead, author)}
	case cardChanged:
		lines = []string{T(locale, msgConfirmChgTitle, esc(m.HouseholdName)), T(locale, msgConfirmChgLead, author)}
	case cardRetry:
		lines = []string{T(locale, msgConfirmChanged), "", T(locale, msgConfirmCardTitle, author, esc(m.HouseholdName))}
	default:
		lines = []string{T(locale, msgConfirmCardTitle, author, esc(m.HouseholdName))}
	}
	lines = append(lines, "")
	lines = append(lines, d...)
	rep := reply{HTML: true}
	if mode == cardDone {
		lines = append(lines, "", outcome)
	} else {
		lines = append(lines, "", T(locale, msgConfirmExplain, author))
		rep.Markup = &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: T(locale, msgBtnAccept), CallbackData: cbData(cbAccept, m.HouseholdID, tx.ID, tx.Version())},
			{Text: T(locale, msgBtnReject), CallbackData: cbData(cbReject, m.HouseholdID, tx.ID, tx.Version())},
		}}}
	}
	rep.Text = strings.Join(lines, "\n")
	return rep, nil
}

func memberName(locale string, names map[int64]string, id int64) string {
	if n, ok := names[id]; ok && n != "" {
		return n
	}
	return T(locale, msgSomeMember)
}

// readerName is a member's name, or "siz" for the reader.
func readerName(locale string, names map[int64]string, id, me int64) string {
	if id == me {
		return T(locale, msgYou)
	}
	return memberName(locale, names, id)
}

// accountLabel names an account with whose it is, from the reader's side:
// "Naqd pul (sizniki)", "Humo ·1234 (Ali)", "Uy kassasi (umumiy)". Escaped.
func accountLabel(locale string, a *ledger.Account, names map[int64]string, me int64) string {
	if a == nil {
		return "—"
	}
	name := esc(accountName(*a))
	switch {
	case a.OwnerMemberID == nil:
		return T(locale, msgAccountShared, name)
	case *a.OwnerMemberID == me:
		return T(locale, msgAccountMine, name)
	}
	return T(locale, msgAccountOf, name, esc(memberName(locale, names, *a.OwnerMemberID)))
}

func purposeName(locale, p string) string {
	switch p {
	case "household":
		return T(locale, msgPurposeHousehold)
	case "allowance":
		return T(locale, msgPurposeAllowance)
	case "gift":
		return T(locale, msgPurposeGift)
	}
	return T(locale, msgPurposeOther)
}

// amountLabel is the amount, with what arrived for a cross-currency transfer.
func amountLabel(locale string, tx ledger.Transaction) string {
	s := money(locale, tx.AmountMinor, tx.Currency)
	if tx.ToCurrency != nil && tx.ToAmountMinor != nil && *tx.ToCurrency != tx.Currency {
		s += " → " + money(locale, *tx.ToAmountMinor, *tx.ToCurrency)
	}
	return s
}

// cardDetails are the lines that describe tx: amount and kind, accounts,
// category and for whom, purpose, the family debt after it, day and note.
func (c *Money) cardDetails(ctx context.Context, userID int64, m Membership, tx ledger.Transaction, names map[int64]string, locale string) ([]string, error) {
	accs, err := c.Ledger.ListAccounts(ctx, userID, m.HouseholdID, true)
	if err != nil {
		return nil, err
	}
	var lines []string
	switch tx.Type {
	case ledger.TypeTransfer:
		lines = append(lines,
			T(locale, msgLineTransfer, esc(amountLabel(locale, tx))),
			T(locale, msgLineFrom, accountLabel(locale, accountByID(accs, tx.Account()), names, m.MemberID)),
		)
		if tx.ToAccountID != nil {
			lines = append(lines, T(locale, msgLineTo, accountLabel(locale, accountByID(accs, *tx.ToAccountID), names, m.MemberID)))
		}
		if tx.Purpose != nil {
			lines = append(lines, T(locale, msgLinePurpose, purposeName(locale, *tx.Purpose)))
		}
	default:
		cats, err := c.Ledger.ListCategories(ctx, userID, m.HouseholdID, true)
		if err != nil {
			return nil, err
		}
		lines = append(lines, T(locale, msgLineExpense, esc(money(locale, tx.AmountMinor, tx.Currency))))
		if tx.CategoryID != nil {
			if cc := categoryByID(cats, *tx.CategoryID); cc != nil {
				lines = append(lines, T(locale, msgLineCategory, esc(cc.Name)))
			}
		}
		lines = append(lines,
			T(locale, msgLineAccount, accountLabel(locale, accountByID(accs, tx.Account()), names, m.MemberID)),
			T(locale, msgLineForWhom, esc(readerName(locale, names, tx.MemberID, m.MemberID))),
		)
	}
	if tx.DebtID != nil {
		d, err := c.Ledger.GetDebt(ctx, userID, m.HouseholdID, *tx.DebtID)
		switch {
		case errors.Is(err, access.ErrForbidden):
			// A child (6-bosqich) cannot read debts; its card goes without the line.
		case err != nil:
			return nil, err
		case d.Kind == ledger.DebtInternal:
			lines = append(lines, T(locale, msgLineFamilyDebt, familyLine(locale, d, names, m.MemberID, cardFamilyKeys)))
		}
	}
	now := c.now().In(location(m.Timezone))
	lines = append(lines, T(locale, msgLineDay, dayLabel(locale, tx.OccurredAt, now)))
	if tx.Note != "" {
		lines = append(lines, T(locale, msgLineNote, esc(clip(tx.Note, 200))))
	}
	return lines, nil
}

// familyKeys are the phrasings of an internal pair's balance: the reader is
// owed, the reader owes, two other members, nobody owes.
type familyKeys struct{ owesMe, iOwe, owes, settled string }

var (
	listFamilyKeys = familyKeys{msgFamilyOwesMe, msgFamilyIOwe, msgFamilyOwes, msgFamilySettled}
	cardFamilyKeys = familyKeys{msgCardOwesMe, msgCardIOwe, msgCardOwes, msgCardSettled}
)

// familyLine phrases an internal pair's balance (positive: B owes A) from
// the reader's side when they are one of the pair, neutrally otherwise.
// Escaped.
func familyLine(locale string, d ledger.Debt, names map[int64]string, me int64, k familyKeys) string {
	if d.BalanceMinor == 0 || d.MemberAID == nil || d.MemberBID == nil {
		return T(locale, k.settled)
	}
	debtor, creditor, amount := *d.MemberBID, *d.MemberAID, d.BalanceMinor
	if amount < 0 {
		debtor, creditor, amount = creditor, debtor, -amount
	}
	sum := esc(money(locale, amount, d.Currency))
	switch me {
	case creditor:
		return T(locale, k.owesMe, esc(memberName(locale, names, debtor)), sum)
	case debtor:
		return T(locale, k.iOwe, esc(memberName(locale, names, creditor)), sum)
	}
	return T(locale, k.owes, esc(memberName(locale, names, debtor)), esc(memberName(locale, names, creditor)), sum)
}

// ── Reminders ───────────────────────────────────────────────────────────────

// counterpartyLabel is "Akmal" or "Akmal (Telefon uchun)", escaped.
func counterpartyLabel(locale, name, title string) string {
	if title == "" {
		return esc(name)
	}
	return T(locale, msgDebtTitled, esc(name), esc(title))
}

func parseDate(s string) (time.Time, bool) {
	t, err := time.Parse(time.DateOnly, s)
	return t, err == nil
}

// daysUntil is the number of calendar days from today (in loc) to date.
func daysUntil(date time.Time, now time.Time) int {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return int(date.Sub(today).Hours() / 24)
}

func (c *Money) debtDue(m Membership, p notify.DebtDuePayload, locale string) (reply, error) {
	due, ok := parseDate(p.DueOn)
	if !ok {
		return reply{}, fmt.Errorf("bot: debt_due date %q: %w", p.DueOn, notify.ErrPermanent)
	}
	now := c.now().In(location(m.Timezone))
	date := dateLabel(locale, due, now)
	var title, when string
	switch p.Stage {
	case notify.StageBefore:
		title = msgDueBeforeTitle
		if n := daysUntil(due, now); n > 0 {
			when = T(locale, msgDueDateLeft, date, n)
		} else {
			when = T(locale, msgDueDate, date)
		}
	case notify.StageDue:
		title, when = msgDueTodayTitle, T(locale, msgDueDateToday, date)
	case notify.StageOverdue:
		title, when = msgDueOverdueTitle, T(locale, msgDueDateOverdue, date, max(p.OverdueWeek, 1))
	default:
		return reply{}, fmt.Errorf("bot: debt_due stage %q: %w", p.Stage, notify.ErrPermanent)
	}
	who, hint := msgDueWhoLent, msgDueHintLent
	if p.Direction == ledger.DebtBorrowed {
		who, hint = msgDueWhoBorrowed, msgDueHintBorrowed
	}
	lines := []string{
		T(locale, title, esc(m.HouseholdName)),
		"",
		T(locale, who, counterpartyLabel(locale, p.CounterpartyName, p.Title), esc(money(locale, p.BalanceMinor, p.Currency))),
		when,
		"",
		T(locale, hint),
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
}

func (c *Money) debtPlan(m Membership, p notify.DebtPlanPayload, locale string) (reply, error) {
	day, ok := parseDate(p.PaymentOn)
	if !ok {
		return reply{}, fmt.Errorf("bot: debt_plan date %q: %w", p.PaymentOn, notify.ErrPermanent)
	}
	now := c.now().In(location(m.Timezone))
	var title string
	switch p.Stage {
	case notify.StageBefore:
		title = msgPlanBeforeTitle
	case notify.StageDay:
		title = msgPlanDayTitle
	default:
		return reply{}, fmt.Errorf("bot: debt_plan stage %q: %w", p.Stage, notify.ErrPermanent)
	}
	who, hint := msgDueWhoLent, msgPlanHintLent
	if p.Direction == ledger.DebtBorrowed {
		who, hint = msgDueWhoBorrowed, msgPlanHintBorrowed
	}
	lines := []string{
		T(locale, title, esc(m.HouseholdName)),
		"",
		T(locale, who, counterpartyLabel(locale, p.CounterpartyName, p.Title), esc(money(locale, p.BalanceMinor, p.Currency))),
		T(locale, msgPlanAmount, esc(money(locale, p.PlanAmountMinor, p.Currency)), dateLabel(locale, day, now)),
		"",
		T(locale, hint),
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
}

// ── Confirm buttons ─────────────────────────────────────────────────────────

// confirmAction handles Tasdiqlash / Rad etish as the pressing user. The
// button carries the version it was drawn for: a transaction changed since
// is shown again with fresh buttons instead of being decided blindly.
func (c *Money) confirmAction(ctx context.Context, u BotUser, a action, locale string) (callbackResult, error) {
	accept := a.op == cbAccept
	m, err := c.membership(ctx, u.ID, a.hh)
	if err != nil {
		return callbackResult{}, err // not a member: "not found"
	}
	tx, err := c.Ledger.GetTransaction(ctx, u.ID, a.hh, a.id)
	if err != nil {
		return c.confirmFailure(err, locale)
	}
	if res, done, err := c.confirmState(ctx, u, m, tx, a, locale); done {
		return res, err
	}
	tx, err = c.Ledger.ConfirmTransactionVersion(ctx, u.ID, a.hh, a.id, accept, a.arg)
	if errors.Is(err, access.ErrConflict) {
		// Changed or decided concurrently: explain from the current state.
		if tx, err = c.Ledger.GetTransaction(ctx, u.ID, a.hh, a.id); err != nil {
			return c.confirmFailure(err, locale)
		}
		res, _, err := c.confirmState(ctx, u, m, tx, action{op: a.op, hh: a.hh, id: a.id, arg: -1}, locale)
		return res, err
	}
	if err != nil {
		return c.confirmFailure(err, locale)
	}
	names, err := c.Data.Members(ctx, u.ID, a.hh)
	if err != nil {
		return callbackResult{}, err
	}
	outcome, toast := T(locale, msgAccepted), T(locale, msgAcceptedToast)
	if !accept {
		outcome = T(locale, msgRejected, esc(memberName(locale, names, tx.CreatedBy)))
		toast = T(locale, msgRejectedToast)
	}
	if kidCard(m, tx) {
		outcome = T(locale, msgKidAccepted)
		if !accept {
			outcome = T(locale, msgKidRejected, esc(memberName(locale, names, tx.CreatedBy)))
		}
	}
	card, err := c.confirmCard(ctx, u.ID, m, tx, locale, cardDone, outcome)
	return callbackResult{Toast: toast, Edit: &card}, err
}

// confirmState explains a transaction that cannot be decided as pressed:
// not the reader's to decide, no longer needing a decision, already
// decided, or changed since the button was drawn (a.arg is that version;
// -1: changed for sure). done is false when the press can be applied.
func (c *Money) confirmState(ctx context.Context, u BotUser, m Membership, tx ledger.Transaction, a action, locale string) (callbackResult, bool, error) {
	if tx.ConfirmMemberID == nil {
		card, err := c.confirmCard(ctx, u.ID, m, tx, locale, cardDone, T(locale, msgConfirmNotNeeded))
		return callbackResult{Toast: T(locale, msgConfirmNotNeeded), Edit: &card}, true, err
	}
	if *tx.ConfirmMemberID != m.MemberID {
		return callbackResult{Toast: T(locale, msgConfirmNotYours)}, true, nil
	}
	switch tx.ConfirmStatus {
	case ledger.ConfirmConfirmed, ledger.ConfirmRejected:
		text := T(locale, msgAlreadyConfirmed)
		if tx.ConfirmStatus == ledger.ConfirmRejected {
			text = T(locale, msgAlreadyRejected)
		}
		card, err := c.confirmCard(ctx, u.ID, m, tx, locale, cardDone, text)
		return callbackResult{Toast: text, Edit: &card}, true, err
	case ledger.ConfirmPending:
		if tx.Version() == a.arg {
			return callbackResult{}, false, nil
		}
		card, err := c.confirmCard(ctx, u.ID, m, tx, locale, cardRetry, "")
		return callbackResult{Toast: T(locale, msgConfirmChangedTst), Edit: &card}, true, err
	}
	card, err := c.confirmCard(ctx, u.ID, m, tx, locale, cardDone, T(locale, msgConfirmNotNeeded))
	return callbackResult{Toast: T(locale, msgConfirmNotNeeded), Edit: &card}, true, err
}

// confirmFailure explains a ledger error of a confirm press.
func (c *Money) confirmFailure(err error, locale string) (callbackResult, error) {
	switch {
	case errors.Is(err, access.ErrNotFound):
		text := T(locale, msgConfirmDeleted)
		return callbackResult{Toast: text, Edit: &reply{Text: text}}, nil
	case errors.Is(err, access.ErrForbidden):
		return callbackResult{Toast: T(locale, msgConfirmNotYours)}, nil
	}
	text, known := ledgerErrorText(locale, err)
	if known {
		return callbackResult{Toast: text}, nil
	}
	return callbackResult{Toast: text}, err
}
