package bot

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// ── Bank lists: many messages at once, and the balance list ─────────────────
//
// A burst of forwarded bank messages (bank_collect.go) is answered as one:
// a single message as its usual draft, several as one list (draftBatch)
// with «Hammasini yozish» and a numbered button per message that opens it
// as a usual draft. Writing the list records each ready message through the
// ledger with its content-derived clientId, so a message recorded before
// (or opened and saved on its own) is found, not written again; a message
// without an account waits to be opened. Nothing is written before the press.
//
// A bank bot's balance list (smartentry.ParseBalances: cards and balances)
// is compared with the account of each card: the same, different, or no
// such account. It moves no money by itself. An owner or adult may set a
// different account to the bank's figure ("Balansni toʻgʻrilash": an
// `adjustment` from the bot), only while the list is fresh (balanceFresh
// after the bank sent it; a pasted text has no such time) and only while the
// account's balance is still the one shown (ledger.AdjustOptions.Expected).
// The list is kept as a draft (draftBalances: last four digits and amounts,
// never the text) for its buttons.

// Callback data of the list buttons (parseAction's strict format; <list> is
// the draft token, like a draft's).
//
//	"bw:<household>:<list>"           record every ready message
//	"bo:<household>:<list>:<n>"       open message n (1-based) as a usual draft
//	"bx:<household>:<list>"           close the list
//	"bv:<household>:<list>"           compare the balances again
//	"bj:<household>:<list>:<account>" set the account to the bank's balance
const (
	cbBatchSave   = "bw"
	cbBatchOpen   = "bo"
	cbBatchClose  = "bx"
	cbBalanceView = "bv"
	cbBalanceFix  = "bj"

	// balanceFresh: a balance list older than this is only compared.
	balanceFresh = 15 * time.Minute
	// batchPerRow: numbered buttons per keyboard row.
	batchPerRow = 5
)

func init() {
	for op, n := range map[string]int{cbBatchSave: 2, cbBatchOpen: 3, cbBatchClose: 2, cbBalanceView: 2, cbBalanceFix: 3} {
		fieldCount[op] = n
	}
}

func isBankListOp(op string) bool {
	switch op {
	case cbBatchSave, cbBatchOpen, cbBatchClose, cbBalanceView, cbBalanceFix:
		return true
	}
	return false
}

// batchItem is one bank message of a list: its draft (no token) and the
// transaction recorded from it (0: not yet).
type batchItem struct {
	draft smartDraft
	tx    int64
	done  bool // tx was written by this list (else it was found recorded)
	msgID int
}

// cardBalance is one card of a balance list and what was last shown for it:
// the account with that card (0: none) and its balance then.
type cardBalance struct {
	smartentry.CardBalance
	accountID int64
	seen      int64
}

// Burst answers forwarded bank messages that came together for household
// hh: one message as its usual draft, several as a list; a balance list
// among them is compared after the list (its own message).
func (c *Money) Burst(ctx context.Context, tg, hh int64, p *burst) ([]reply, error) {
	locale := p.locale
	u, rep, ok, err := c.user(ctx, tg, locale)
	if !ok {
		return []reply{rep}, err
	}
	m, err := c.membership(ctx, u.ID, hh)
	switch {
	case errors.Is(err, access.ErrNotFound):
		return []reply{{Text: T(locale, msgHouseholdGone)}}, nil
	case err != nil:
		return []reply{internalReply(locale)}, err
	case !(access.Membership{Role: m.Role}).Can(access.WriteWallet):
		return []reply{roleRefusal(locale, m, msgForbiddenWrite)}, nil
	}
	var out []reply
	add := func(r reply, replyTo int, e error) {
		if r.ReplyTo == 0 {
			r.ReplyTo = replyTo
		}
		out = append(out, r)
		err = cmp.Or(err, e)
	}
	switch {
	case len(p.items) == 1 && p.dropped == 0:
		r, e := c.showBankItem(ctx, u, m, tg, p.items[0], bankLists{}, locale)
		add(r, p.items[0].msgID, e)
	case len(p.items) > 0:
		r, e := c.openBatch(ctx, u, m, tg, p, locale)
		add(r, 0, e)
	}
	if p.balances != nil {
		r, e := c.balancesReply(ctx, u, m, tg, p.balances, p.balAt, locale)
		add(r, p.balMsg, e)
	}
	return out, err
}

// ── Many messages ───────────────────────────────────────────────────────────

func (c *Money) openBatch(ctx context.Context, u BotUser, m Membership, tg int64, p *burst, locale string) (reply, error) {
	items := slices.Clone(p.items)
	slices.SortStableFunc(items, func(a, b batchItem) int {
		switch at, bt := a.draft.occurredAt, b.draft.occurredAt; {
		case at != nil && bt != nil && !at.Equal(*bt):
			return at.Compare(*bt)
		case at != nil && bt == nil:
			return -1
		case at == nil && bt != nil:
			return 1
		}
		return cmp.Compare(a.msgID, b.msgID)
	})
	d, ok := c.Drafts.Open(tg, smartDraft{kind: draftBatch, hh: m.HouseholdID, batch: items, dropped: p.dropped})
	if !ok {
		return reply{Text: T(locale, msgDraftFull)}, nil
	}
	accs, cats, err := c.lists(ctx, u, m)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	return c.batchView(locale, m, d, accs, cats), nil
}

func (c *Money) lists(ctx context.Context, u BotUser, m Membership) ([]ledger.Account, []ledger.Category, error) {
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return nil, nil, err
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, false)
	return accs, cats, err
}

// itemReady reports whether a list item can be written as it is: not yet
// recorded, with an account the member may use.
func itemReady(it batchItem, accs []ledger.Account, m Membership) bool {
	return it.tx == 0 && accountByID(usableAccounts(accs, m.MemberID, it.draft.currency), it.draft.accountID) != nil
}

// itemCategory is the category a ready item is written with.
func itemCategory(d smartDraft, cats []ledger.Category) *ledger.Category {
	if cc := categoryByID(cats, d.categoryID); cc != nil && cc.Kind == d.typ && !cc.Archived {
		return cc
	}
	return fallbackCategory(cats, d.typ)
}

// batchView lists a draftBatch: one line per message with what will happen
// to it, «Hammasini yozish» while anything is ready, and a numbered button
// per message.
func (c *Money) batchView(locale string, m Membership, d smartDraft, accs []ledger.Account, cats []ledger.Category) reply {
	loc := location(m.Timezone)
	lines := []string{T(locale, msgBatchTitle, esc(m.HouseholdName), len(d.batch)), ""}
	ready, written, found, unset := 0, 0, 0, 0
	var nums []models.InlineKeyboardButton
	for i, it := range d.batch {
		dr := it.draft
		when := "—"
		if dr.occurredAt != nil {
			when = dr.occurredAt.In(loc).Format("02.01 15:04")
		}
		sign := "➖"
		if dr.typ == ledger.TypeIncome {
			sign = "➕"
		}
		line := strconv.Itoa(i+1) + ". " + when + " · " + sign + " " + esc(money(locale, dr.amount, dr.currency))
		if dr.merchant != "" {
			line += " · " + esc(clip(dr.merchant, 32))
		}
		label := strconv.Itoa(i + 1)
		switch {
		case it.done:
			written++
			line = "✅ " + line
		case it.tx != 0:
			found++
			line += " — " + T(locale, msgBatchFound)
		case !itemReady(it, accs, m):
			unset++
			line += " — ❔ " + T(locale, msgBatchNoAccount)
			label = "❔" + label
		default:
			ready++
			if cc := itemCategory(dr, cats); cc != nil {
				line += " → " + esc(cc.Name)
			}
		}
		lines = append(lines, line)
		nums = append(nums, models.InlineKeyboardButton{Text: label, CallbackData: cbData(cbBatchOpen, d.hh, d.token, int64(i+1))})
	}
	lines = append(lines, "")
	if written > 0 || found > 0 {
		lines = append(lines, T(locale, msgBatchDone, written, found))
	}
	if ready > 0 {
		lines = append(lines, T(locale, msgBatchHint, ready))
	}
	if unset > 0 {
		lines = append(lines, T(locale, msgBatchHintUnset))
	}
	if d.dropped > 0 {
		lines = append(lines, T(locale, msgBatchDropped, maxBurstItems, d.dropped))
	}
	lines = append(lines, T(locale, msgBatchHintOpen))
	var rows [][]models.InlineKeyboardButton
	if ready > 0 {
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBatchSave, ready), CallbackData: cbData(cbBatchSave, d.hh, d.token)}})
	}
	for len(nums) > 0 {
		n := min(batchPerRow, len(nums))
		rows = append(rows, nums[:n])
		nums = nums[n:]
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBatchClose), CallbackData: cbData(cbBatchClose, d.hh, d.token)}})
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
}

// bankListAction runs a list button for the pressing Telegram user.
func (c *Money) bankListAction(ctx context.Context, u BotUser, a action, cb Callback, locale string) (callbackResult, error) {
	tg := cb.From.ID
	gone := callbackResult{Toast: T(locale, msgDraftGone), Edit: &reply{Text: T(locale, msgDraftGone)}}
	want := draftBatch
	if a.op == cbBalanceView || a.op == cbBalanceFix {
		want = draftBalances
	}
	d, ok := c.Drafts.Get(tg, a.hh, a.id)
	if !ok || d.kind != want {
		return gone, nil
	}
	m, err := c.membership(ctx, u.ID, a.hh)
	if errors.Is(err, access.ErrNotFound) {
		c.Drafts.Close(tg, d.token)
		return gone, nil
	}
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	switch a.op {
	case cbBatchClose:
		c.Drafts.Close(tg, d.token)
		return callbackResult{Toast: T(locale, msgDraftCancelToast), Edit: &reply{Text: T(locale, msgBatchClosed)}}, nil
	case cbBatchOpen:
		i := int(a.arg) - 1
		if i < 0 || i >= len(d.batch) {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		r, err := c.showBankItem(ctx, u, m, tg, d.batch[i], bankLists{}, locale)
		return callbackResult{Send: &r}, err
	case cbBatchSave:
		return c.saveBatch(ctx, u, m, tg, d, locale)
	case cbBalanceView:
		v, err := c.balancesView(ctx, u, m, tg, d, locale)
		return callbackResult{Edit: &v}, err
	case cbBalanceFix:
		return c.fixBalance(ctx, u, m, tg, d, a.arg, locale)
	}
	return callbackResult{Toast: T(locale, msgStaleButton)}, nil
}

// saveBatch records every ready message of the list, as the user, each once
// (its clientId): one found recorded is marked, not written again. What was
// written stays marked in the list, so a second press writes nothing more.
func (c *Money) saveBatch(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, locale string) (callbackResult, error) {
	accs, cats, err := c.lists(ctx, u, m)
	if err != nil {
		return callbackResult{}, err
	}
	d.batch = slices.Clone(d.batch) // the stored draft changes only through Put
	written := 0
	var failed error
	for i := range d.batch {
		it := &d.batch[i]
		if !itemReady(*it, accs, m) {
			continue
		}
		dr := it.draft
		cat := itemCategory(dr, cats)
		if cat == nil {
			continue
		}
		in := ledger.NewTransaction{
			Type: dr.typ, AmountMinor: dr.amount, AccountID: dr.accountID, CategoryID: cat.ID,
			Note: dr.merchant, ClientID: dr.clientID, Source: ledger.SourceBot,
		}
		if dr.occurredAt != nil && !dr.occurredAt.After(c.now().Add(time.Hour)) {
			at := *dr.occurredAt
			in.OccurredAt = &at
		}
		tx, created, err := c.Ledger.CreateTransaction(ctx, u.ID, m.HouseholdID, in)
		var ve *access.ValidationError
		switch {
		case errors.Is(err, access.ErrConflict), errors.As(err, &ve):
			it.tx = tx.ID // recorded already (another draft of it), else left to be opened
		case err != nil:
			failed = err
		case created:
			it.tx, it.done = tx.ID, true
			written++
		default:
			it.tx = tx.ID
		}
		if failed != nil {
			break
		}
	}
	if !c.Drafts.Put(tg, d) && failed == nil {
		return callbackResult{Toast: T(locale, msgDraftGone), Edit: &reply{Text: T(locale, msgDraftGone)}}, nil
	}
	if failed != nil {
		return callbackResult{}, failed
	}
	v := c.batchView(locale, m, d, accs, cats)
	return callbackResult{Toast: T(locale, msgBatchSavedToast, written), Edit: &v}, nil
}

// ── Balance list ────────────────────────────────────────────────────────────

// balancesReply keeps a bank's balance list (draftBalances) and compares it;
// at is when the bank sent it (zero: unknown).
func (c *Money) balancesReply(ctx context.Context, u BotUser, m Membership, tg int64, cards []smartentry.CardBalance, at time.Time, locale string) (reply, error) {
	d := smartDraft{kind: draftBalances, hh: m.HouseholdID}
	if !at.IsZero() {
		d.occurredAt = &at
	}
	for _, cb := range cards {
		d.balances = append(d.balances, cardBalance{CardBalance: cb})
	}
	d, ok := c.Drafts.Open(tg, d)
	if !ok {
		return reply{Text: T(locale, msgDraftFull)}, nil
	}
	return c.balancesView(ctx, u, m, tg, d, locale)
}

// cardAccount is the one active account with this card and currency (a
// child: one of its own) — the ledger's rule for a bank message's account;
// nil when there is none or several.
func cardAccount(accs []ledger.Account, m Membership, last4, currency string) *ledger.Account {
	var found *ledger.Account
	for i := range accs {
		a := &accs[i]
		if a.Archived || a.CardLast4 == nil || *a.CardLast4 != last4 || a.Currency != currency {
			continue
		}
		if m.Role == access.RoleChild && (a.OwnerMemberID == nil || *a.OwnerMemberID != m.MemberID) {
			continue
		}
		if found != nil {
			return nil
		}
		found = a
	}
	return found
}

// balanceFixable reports whether d's figures may still be set: the bank
// sent them balanceFresh ago at most.
func (c *Money) balanceFixable(d smartDraft) bool {
	if d.occurredAt == nil {
		return false
	}
	age := c.now().Sub(*d.occurredAt)
	return age >= -time.Minute && age <= balanceFresh
}

// balancesView compares the list with the accounts now and remembers what it
// showed (the "toʻgʻrilash" button holds to it).
func (c *Money) balancesView(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, locale string) (reply, error) {
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	loc := location(m.Timezone)
	now := c.now().In(loc)
	lines := []string{T(locale, msgBalancesTitle, esc(m.HouseholdName))}
	if d.occurredAt != nil {
		t := d.occurredAt.In(loc)
		lines = append(lines, T(locale, msgBalancesAt, dayLabel(locale, t, now)+", "+t.Format("15:04")))
	}
	lines = append(lines, "")
	manage := (access.Membership{Role: m.Role}).Can(access.ManageLedger)
	fixable := manage && c.balanceFixable(d)
	differ, missing := 0, 0
	d.balances = slices.Clone(d.balances) // the stored draft changes only through Put
	var rows [][]models.InlineKeyboardButton
	for i := range d.balances {
		b := &d.balances[i]
		b.accountID, b.seen = 0, 0
		bank := esc(money(locale, b.AmountMinor, b.Currency))
		acc := cardAccount(accs, m, b.CardLast4, b.Currency)
		if acc == nil {
			missing++
			lines = append(lines, T(locale, msgBalancesNoAccount, esc(b.CardLast4), bank))
			continue
		}
		b.accountID, b.seen = acc.ID, acc.BalanceMinor
		if acc.BalanceMinor == b.AmountMinor {
			lines = append(lines, T(locale, msgBalancesSame, esc(accountName(*acc)), bank))
			continue
		}
		differ++
		diff, sign := b.AmountMinor-acc.BalanceMinor, "+"
		if diff < 0 {
			diff, sign = -diff, "−"
		}
		lines = append(lines, T(locale, msgBalancesDiffer, esc(accountName(*acc)), bank,
			esc(money(locale, acc.BalanceMinor, acc.Currency)), sign+esc(money(locale, diff, b.Currency))))
		if fixable {
			rows = append(rows, []models.InlineKeyboardButton{{
				Text: T(locale, msgBtnBalanceFix, accountName(*acc)), CallbackData: cbData(cbBalanceFix, d.hh, d.token, acc.ID),
			}})
		}
	}
	lines = append(lines, "")
	switch {
	case differ == 0 && missing == 0:
		lines = append(lines, T(locale, msgBalancesAllSame))
	case differ > 0:
		lines = append(lines, T(locale, msgBalancesDiffHint))
		switch {
		case fixable:
			lines = append(lines, T(locale, msgBalancesFixHint))
		case manage:
			lines = append(lines, T(locale, msgBalancesFixStale, int(balanceFresh/time.Minute)))
		}
	}
	if missing > 0 && manage {
		lines = append(lines, T(locale, msgBalancesLinkHint))
	}
	if differ > 0 {
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBalanceRefresh), CallbackData: cbData(cbBalanceView, d.hh, d.token)}})
	}
	c.Drafts.Put(tg, d)
	rep := reply{Text: strings.Join(lines, "\n"), HTML: true}
	if len(rows) > 0 {
		rep.Markup = &models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	return rep, nil
}

// fixBalance sets an account to the bank's figure, as an adjustment from the
// bot, while the list is fresh and the balance is still the one shown.
func (c *Money) fixBalance(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, accountID int64, locale string) (callbackResult, error) {
	if !(access.Membership{Role: m.Role}).Can(access.ManageLedger) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	if !c.balanceFixable(d) {
		return callbackResult{Toast: T(locale, msgBalancesStaleToast)}, nil
	}
	i := slices.IndexFunc(d.balances, func(b cardBalance) bool { return b.accountID == accountID })
	if i < 0 {
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	}
	b := d.balances[i]
	seen := b.seen
	toast := T(locale, msgBalanceFixed)
	_, _, err := c.Ledger.AdjustAccountWith(ctx, u.ID, m.HouseholdID, accountID, b.AmountMinor, T(locale, msgBalanceFixNote),
		ledger.AdjustOptions{Source: ledger.SourceBot, Expected: &seen})
	var ce *access.ConflictError
	switch {
	case errors.As(err, &ce) && ce.Reason == ledger.ReasonBalanceChanged:
		toast = T(locale, msgBalanceChanged) // the list is shown anew with the balance now
	case err != nil:
		return callbackResult{}, err
	}
	v, err := c.balancesView(ctx, u, m, tg, d, locale)
	return callbackResult{Toast: toast, Edit: &v}, err
}
