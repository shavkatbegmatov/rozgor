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
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
)

// ── Choʻntak puli ───────────────────────────────────────────────────────────
//
// The parents' reminder of a pocket money rule's due date (pocket_due) with
// «Oʻtkazish» and «Oʻtkazib yuborish», /chontak, and the child's
// "pocket money arrived" notice (pocket_money). The money moves only on a
// press: pocket.Service.Pay → ledger.Service.PayPocketMoney, as the presser.

// Pocket is the part of pocket.Service the bot uses. Every call runs as the
// Telegram user: the roles and RLS apply (a child reads nothing of it).
type Pocket interface {
	List(ctx context.Context, userID, householdID int64, includeArchived bool) ([]pocket.Rule, error)
	Get(ctx context.Context, userID, householdID, id int64) (pocket.Rule, error)
	Pay(ctx context.Context, userID, householdID, id int64, due time.Time, source string) (pocket.Payment, error)
	PayLatest(ctx context.Context, userID, householdID, id int64, due time.Time, source string) (pocket.Payment, error)
	Skip(ctx context.Context, userID, householdID, id int64, due time.Time) (pocket.Rule, error)
}

var _ Pocket = (*pocket.Service)(nil)

// Callback data of the pocket money buttons (the strict "<op>:<decimal>…"
// format of parseAction; <date> is yyyymmdd; at most 51 bytes):
//
//	"zp:<household>:<rule>:<date>"  pay that due date (reminder: the result replaces it)
//	"zs:<household>:<rule>:<date>"  skip that due date (reminder)
//	"zq:<household>:<rule>:<date>"  as zp, pressed in /chontak (the result is a new message)
//	"zt:<household>:<rule>:<date>"  as zs, pressed in /chontak
//	"zr:<household>:<rule>:<date>"  /chontak, a rule behind by several periods:
//	                                pay that (its latest) date, skip the earlier ones
//
// The data is untrusted: the rule is resolved by the pocket service as the
// presser (another household's id is not found), and the date only selects
// which due date the press meant — a press for a date that is closed changes
// nothing.
const (
	cbPocketPay      = "zp"
	cbPocketSkip     = "zs"
	cbPocketListPay  = "zq"
	cbPocketListSkip = "zt"
	cbPocketLatest   = "zr"
	// pocketListButtons bounds the due rules given buttons in /chontak.
	pocketListButtons = 5
	maxPocketNote     = 120
)

func init() {
	for _, op := range []string{cbPocketPay, cbPocketSkip, cbPocketListPay, cbPocketListSkip, cbPocketLatest} {
		fieldCount[op] = 3
	}
}

func isPocketOp(op string) bool {
	switch op {
	case cbPocketPay, cbPocketSkip, cbPocketListPay, cbPocketListSkip, cbPocketLatest:
		return true
	}
	return false
}

func isPocketKind(kind string) bool {
	return kind == notify.KindPocketDue || kind == notify.KindPocketMoney
}

func canManage(m Membership) bool {
	return (access.Membership{Role: m.Role}).Can(access.ManageLedger)
}

// scheduleText is "🗓 Har hafta, juma" / "🗓 Har oy, 5-sanada".
func scheduleText(locale string, r pocket.Rule) string {
	if r.Weekday != nil && *r.Weekday >= 1 && *r.Weekday <= 7 {
		return T(locale, msgPocketWeekly, T(locale, weekdayKeys[*r.Weekday-1]))
	}
	if r.DayOfMonth != nil {
		return T(locale, msgPocketMonthly, *r.DayOfMonth)
	}
	return ""
}

// pocketNames are the display names a pocket message needs.
type pocketNames struct {
	members  map[int64]string
	accounts []ledger.Account
}

func (c *Money) pocketNames(ctx context.Context, userID, hh int64) (pocketNames, error) {
	names, err := c.Data.Members(ctx, userID, hh)
	if err != nil {
		return pocketNames{}, err
	}
	accs, err := c.Ledger.ListAccounts(ctx, userID, hh, true)
	return pocketNames{members: names, accounts: accs}, err
}

func (n pocketNames) account(id int64) string {
	if a := accountByID(n.accounts, id); a != nil {
		return accountName(*a)
	}
	return "—"
}

func (n pocketNames) child(locale string, r pocket.Rule) string {
	if r.ChildMemberID == nil {
		return T(locale, msgPocketNoChild)
	}
	return memberName(locale, n.members, *r.ChildMemberID)
}

// pocketNotice renders a pocket money notification for its recipient.
func (c *Money) pocketNotice(ctx context.Context, n notify.Notification, m Membership, locale string) (reply, error) {
	decode := func(v any) error {
		if err := json.Unmarshal(n.Payload, v); err != nil {
			return fmt.Errorf("bot: %s payload: %v: %w", n.Kind, err, notify.ErrPermanent)
		}
		return nil
	}
	if n.Kind == notify.KindPocketMoney {
		var p notify.PocketMoneyPayload
		if err := decode(&p); err != nil {
			return reply{}, err
		}
		rep, err := c.pocketArrived(ctx, n.UserID, m, p, locale)
		return rep, gone(err)
	}
	var p notify.PocketDuePayload
	if err := decode(&p); err != nil {
		return reply{}, err
	}
	if c.Pocket == nil {
		return reply{}, fmt.Errorf("bot: %s without the pocket service: %w", n.Kind, notify.ErrPermanent)
	}
	rep, err := c.pocketDue(ctx, n.UserID, m, p, locale)
	return rep, gone(err)
}

// pocketDue is the parents' reminder, re-read as the recipient: a rule that
// is no longer due on that date (paid, skipped, edited), paused, archived,
// ended, whose wallet is no longer a child's or that cannot be paid (an
// archived account, a source that became a child's wallet) is not sent.
func (c *Money) pocketDue(ctx context.Context, userID int64, m Membership, p notify.PocketDuePayload, locale string) (reply, error) {
	due, ok := parseDate(p.DueOn)
	if !ok {
		return reply{}, badPayload(notify.KindPocketDue, "date")
	}
	if p.Stage != notify.StageDue && p.Stage != notify.StageOverdue {
		return reply{}, badPayload(notify.KindPocketDue, "stage "+p.Stage)
	}
	if !canManage(m) {
		return reply{}, errNoticeSkip
	}
	r, err := c.Pocket.Get(ctx, userID, m.HouseholdID, p.RuleID)
	if err != nil {
		return reply{}, err
	}
	if r.Paused || r.Archived || r.Ended || r.Blocked || r.ChildMemberID == nil || r.NextDueOn != p.DueOn {
		return reply{}, errNoticeSkip
	}
	names, err := c.pocketNames(ctx, userID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	today, now := c.civilToday(m)
	child := esc(names.child(locale, r))
	when := T(locale, msgPocketDueToday, child, dateLabel(locale, due, now))
	if due.Before(today) {
		when = T(locale, msgPocketDueOverdue, child, dateLabel(locale, due, now), max(daysBetween(due, today), 1))
	}
	lines := []string{
		T(locale, msgPocketTitle, esc(m.HouseholdName)), "", when,
		T(locale, msgPocketAmount, esc(money(locale, r.AmountMinor, r.Currency))),
		T(locale, msgPocketRoute, esc(names.account(r.AccountID)), esc(names.account(r.ToAccountID))),
		scheduleText(locale, r),
	}
	if r.Note != "" {
		lines = append(lines, T(locale, msgPocketNote, esc(clip(r.Note, maxPocketNote))))
	}
	lines = append(lines, "", T(locale, msgPocketHint))
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard([]models.InlineKeyboardButton{
		button(T(locale, msgBtnPocketPay), cbData(cbPocketPay, m.HouseholdID, r.ID, dateNum(due))),
		button(T(locale, msgBtnPocketSkip), cbData(cbPocketSkip, m.HouseholdID, r.ID, dateNum(due))),
	})}, nil
}

// pocketArrived is the child's notice, read as the child: the transfer must
// still go into its own account. It names who gave the money and where it
// went, never the account it came from.
func (c *Money) pocketArrived(ctx context.Context, userID int64, m Membership, p notify.PocketMoneyPayload, locale string) (reply, error) {
	tx, err := c.Ledger.GetTransaction(ctx, userID, m.HouseholdID, p.TransactionID)
	if err != nil {
		return reply{}, err
	}
	if tx.Type != ledger.TypeTransfer || tx.ToAccountID == nil || *tx.ToAccountID != p.ToAccountID {
		return reply{}, errNoticeSkip
	}
	names, err := c.pocketNames(ctx, userID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	to := accountByID(names.accounts, p.ToAccountID)
	if to == nil || to.OwnerMemberID == nil || *to.OwnerMemberID != m.MemberID {
		return reply{}, errNoticeSkip // not (any more) the recipient's own account
	}
	amount, currency := tx.AmountMinor, tx.Currency
	if tx.ToAmountMinor != nil && tx.ToCurrency != nil {
		amount, currency = *tx.ToAmountMinor, *tx.ToCurrency
	}
	lines := []string{
		T(locale, msgPocketKidTitle), "",
		T(locale, msgPocketKidLead, esc(memberName(locale, names.members, tx.CreatedBy)), esc(money(locale, amount, currency))),
		T(locale, msgPocketKidTo, esc(accountName(*to))),
		T(locale, msgPocketKidBalance, esc(money(locale, to.BalanceMinor, to.Currency))),
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
}

// pocketAction handles a pocket money button as the presser (owner, adult).
func (c *Money) pocketAction(ctx context.Context, u BotUser, a action, locale string) (callbackResult, error) {
	if c.Pocket == nil {
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	}
	m, err := c.membership(ctx, u.ID, a.hh)
	if errors.Is(err, access.ErrNotFound) {
		return callbackResult{Toast: T(locale, msgHouseholdGone)}, nil
	}
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	due, ok := numDate(a.arg)
	if !ok {
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	}
	if !canManage(m) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	edit := a.op == cbPocketPay || a.op == cbPocketSkip
	var res callbackResult
	switch a.op {
	case cbPocketPay, cbPocketListPay, cbPocketLatest:
		res, err = c.payPocket(ctx, u, m, a.id, due, a.op == cbPocketLatest, edit, locale)
	default:
		res, err = c.skipPocket(ctx, u, m, a.id, due, edit, locale)
	}
	if err != nil {
		return c.utilityFailure(err, locale)
	}
	return res, nil
}

func (c *Money) pocketNext(locale string, r pocket.Rule, now time.Time) string {
	if r.Archived || r.Ended {
		return T(locale, msgPocketNoNext)
	}
	d, ok := parseDate(r.NextDueOn)
	if !ok {
		return ""
	}
	return T(locale, msgPocketNext, dateLabel(locale, d, now))
}

// payPocket: «Oʻtkazish». One transfer for that due date; a second press (or
// a press after someone else paid it) finds that transfer and pays nothing.
// latest: «Faqat oxirgisi» — the earlier due dates are skipped with it.
func (c *Money) payPocket(ctx context.Context, u BotUser, m Membership, id int64, due time.Time, latest, edit bool, locale string) (callbackResult, error) {
	_, now := c.civilToday(m)
	day := dateLabel(locale, due, now)
	pay := c.Pocket.Pay
	if latest {
		pay = c.Pocket.PayLatest
	}
	p, err := pay(ctx, u.ID, m.HouseholdID, id, due, ledger.SourceBot)
	var ce *access.ConflictError
	var ve *access.ValidationError
	switch {
	case errors.As(err, &ce):
		key := map[string]string{
			ledger.PocketPaused: msgPocketPaused, ledger.PocketArchived: msgPocketArchived, ledger.PocketEnded: msgPocketEnded,
		}[ce.Reason]
		text := T(locale, msgPocketMoved, day)
		if key != "" {
			text = T(locale, key)
		}
		if r, gerr := c.Pocket.Get(ctx, u.ID, m.HouseholdID, id); gerr == nil && key != msgPocketArchived {
			text += "\n" + c.pocketNext(locale, r, now)
		}
		return outcome(text, T(locale, msgPocketClosedToast), edit), nil
	case errors.As(err, &ve) && ve.Fields["toAccountId"] == ledger.ReasonNotChild:
		return outcome(T(locale, msgPocketNotChild), T(locale, msgPocketClosedToast), edit), nil
	case errors.As(err, &ve) && ve.Fields["accountId"] == ledger.ReasonChildWallet:
		return outcome(T(locale, msgPocketSourceChild), T(locale, msgPocketClosedToast), edit), nil
	case err != nil:
		return callbackResult{}, err
	}
	if !p.Created {
		text := T(locale, msgPocketAlready, day, esc(money(locale, p.Transaction.AmountMinor, p.Transaction.Currency))) +
			"\n" + c.pocketNext(locale, p.Rule, now)
		return outcome(text, T(locale, msgPocketClosedToast), edit), nil
	}
	names, err := c.pocketNames(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return callbackResult{}, err
	}
	lines := []string{
		T(locale, msgPocketPaid), "",
		T(locale, msgPocketPaidLine, esc(names.child(locale, p.Rule)), esc(money(locale, p.Transaction.AmountMinor, p.Transaction.Currency)),
			esc(names.account(p.Rule.ToAccountID))),
		T(locale, msgPocketRoute, esc(names.account(p.Rule.AccountID)), esc(names.account(p.Rule.ToAccountID))),
		T(locale, msgPocketDuePaid, day),
	}
	if p.Skipped > 0 {
		lines = append(lines, T(locale, msgPocketSkippedEarlier, p.Skipped))
	}
	lines = append(lines, c.pocketNext(locale, p.Rule, now))
	res := outcome(strings.Join(lines, "\n"), T(locale, msgPocketPaidToast), edit)
	markup := entryButtons(locale, m.HouseholdID, p.Transaction)
	if res.Edit != nil {
		res.Edit.Markup = markup
	} else {
		res.Send.Markup = markup
	}
	return res, nil
}

// skipPocket: «Oʻtkazib yuborish» moves the rule past that due date without
// a transfer; pressed again (or after paying) it changes nothing.
func (c *Money) skipPocket(ctx context.Context, u BotUser, m Membership, id int64, due time.Time, edit bool, locale string) (callbackResult, error) {
	_, now := c.civilToday(m)
	day := dateLabel(locale, due, now)
	before, err := c.Pocket.Get(ctx, u.ID, m.HouseholdID, id)
	if err != nil {
		return callbackResult{}, err
	}
	refused := func(reason string) (callbackResult, error) {
		key := map[string]string{
			ledger.PocketPaused: msgPocketPaused, ledger.PocketArchived: msgPocketArchived, ledger.PocketEnded: msgPocketEnded,
		}[reason]
		if key == "" {
			key = msgPocketArchived
		}
		return outcome(T(locale, key), T(locale, msgPocketClosedToast), edit), nil
	}
	switch {
	case before.Archived:
		return refused(ledger.PocketArchived)
	case before.Paused:
		return refused(ledger.PocketPaused)
	case before.NextDueOn != due.Format(time.DateOnly):
		text := T(locale, msgPocketMoved, day) + "\n" + c.pocketNext(locale, before, now)
		return outcome(text, T(locale, msgPocketClosedToast), edit), nil
	}
	r, err := c.Pocket.Skip(ctx, u.ID, m.HouseholdID, id, due)
	var ce *access.ConflictError
	if errors.As(err, &ce) {
		return refused(ce.Reason)
	}
	if err != nil {
		return callbackResult{}, err
	}
	text := T(locale, msgPocketSkipped, day) + "\n" + c.pocketNext(locale, r, now)
	return outcome(text, T(locale, msgSkippedToast), edit), nil
}

// pocketReport is /chontak: the household's active rules with their next due
// date, and buttons for the due ones (owner, adult).
func (c *Money) pocketReport(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	rules, err := c.Pocket.List(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	title := T(locale, msgPocketListTitle, esc(m.HouseholdName))
	if len(rules) == 0 {
		return reply{Text: title + "\n\n" + T(locale, msgPocketListNone), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
	}
	names, err := c.pocketNames(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	today, now := c.civilToday(m)
	lines := []string{title, ""}
	var rows [][]models.InlineKeyboardButton
	for _, r := range rules {
		child := names.child(locale, r)
		lines = append(lines, T(locale, msgPocketListLine, esc(child), esc(money(locale, r.AmountMinor, r.Currency)),
			strings.TrimPrefix(scheduleText(locale, r), "🗓 ")))
		due, _ := parseDate(r.NextDueOn)
		switch {
		case r.Paused:
			lines = append(lines, T(locale, msgPocketListPaused))
		case r.Ended:
			lines = append(lines, T(locale, msgPocketListEnded))
		case due.Equal(today):
			lines = append(lines, T(locale, msgPocketListDue))
		case r.DueCount > 1:
			lines = append(lines, T(locale, msgPocketListBehind, r.DueCount, dateLabel(locale, due, now)))
		case due.Before(today):
			lines = append(lines, T(locale, msgPocketListLate, dateLabel(locale, due, now)))
		default:
			lines = append(lines, T(locale, msgPocketListNext, dateLabel(locale, due, now)))
		}
		if canManage(m) && !r.Paused && !r.Ended && !r.Blocked && r.ChildMemberID != nil && !due.After(today) && len(rows) < pocketListButtons {
			rows = append(rows, []models.InlineKeyboardButton{
				button(T(locale, msgBtnPocketPayOf, clip(child, buttonTitleRune)), cbData(cbPocketListPay, m.HouseholdID, r.ID, dateNum(due))),
				button(T(locale, msgBtnPocketSkip), cbData(cbPocketListSkip, m.HouseholdID, r.ID, dateNum(due))),
			})
			if r.DueCount > 1 && r.LatestDueOn != nil {
				if latest, ok := parseDate(*r.LatestDueOn); ok {
					rows = append(rows, []models.InlineKeyboardButton{
						button(T(locale, msgBtnPocketPayLatest, clip(child, buttonTitleRune), dateLabel(locale, latest, now)),
							cbData(cbPocketLatest, m.HouseholdID, r.ID, dateNum(latest))),
					})
				}
			}
		}
	}
	lines = append(lines, "", T(locale, msgPocketListHint))
	return reply{Text: capText(strings.Join(lines, "\n")), HTML: true, Markup: keyboard(rows...)}, nil
}
