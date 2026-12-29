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
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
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

// batchItem is one bank message (or typed line: entry_lists.go) of a list:
// its draft (no token) and the transaction recorded from it (0: not yet).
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
		r, e := c.showItem(ctx, u, m, tg, p.items[0], bankLists{}, locale)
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
	d, ok, err := c.openDraftOf(ctx, u, tg, smartDraft{kind: draftBatch, hh: m.HouseholdID, batch: items, dropped: p.dropped})
	if err != nil {
		return internalReply(locale), err
	}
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

// twinWithin: a bank that tells about one operation twice does it at once.
const twinWithin = 2 * time.Minute

// isTwin reports whether item i of a list is a second message about the money
// of another one: it does not say the direction (smartDraft.assumed), and a
// message that does has the same card, sum and currency at the same time.
func isTwin(items []batchItem, i int) bool {
	d := items[i].draft
	return d.assumed && d.occurredAt != nil && slices.ContainsFunc(items, func(it batchItem) bool {
		o := it.draft
		return !o.assumed && o.occurredAt != nil && o.typ == d.typ && o.amount == d.amount && o.currency == d.currency &&
			o.card == d.card && o.occurredAt.Sub(*d.occurredAt).Abs() <= twinWithin
	})
}

// itemCategory is the category a ready item is written with.
func itemCategory(d smartDraft, cats []ledger.Category) *ledger.Category {
	if cc := categoryByID(cats, d.categoryID); cc != nil && cc.Kind == d.typ && !cc.Archived {
		return cc
	}
	return fallbackCategory(cats, d.typ)
}

// itemState is where a list item stands.
type itemState uint8

const (
	stateReady    itemState = iota // written by «Hammasini yozish»
	stateWritten                   // written by this list
	stateFound                     // found recorded before
	stateUnset                     // no account: waits to be opened
	stateSimilar                   // a similar entry exists: waits to be opened
	stateTwin                      // a second message about another item's money (isTwin)
	stateTransfer                  // a note rule's transfer with another member's account: waits to be opened
	stateHalf                      // written with its other half as one transfer (bank_moves.go)
)

// listCounts counts a list's items by state; ready: the messages written by
// «Hammasini yozish» (a transfer's both halves), of them assumed: whose
// message does not say the direction, moves: the transfers they make.
type listCounts struct{ ready, written, found, unset, similar, twin, transfer, assumed, moves int }

// listPlan is where the items of a list stand and what will be written.
type listPlan struct {
	states []itemState
	moves  []itemMove // of each item: the transfer it is written as, if one
	n      listCounts
}

// planList works out the state of each item of a list. An item is ready when
// it is not recorded yet, has no similar entry to look at first, is not a
// second message about the same money, and has an account the member may use.
func planList(d smartDraft, accs []ledger.Account, m Membership) listPlan {
	p := listPlan{states: make([]itemState, len(d.batch)), moves: make([]itemMove, len(d.batch))}
	child := m.Role == access.RoleChild
	var free []int
	for i, it := range d.batch {
		p.moves[i].half = -1
		usable := usableAccounts(accs, m.MemberID, it.draft.currency)
		by := it.draft.transferBy(accs)
		switch {
		case it.done:
			p.states[i] = stateWritten
			p.n.written++
		case it.tx != 0, halfRecorded(d.batch, i):
			p.states[i] = stateFound
			p.n.found++
		case it.draft.possibleDupID != 0:
			p.states[i] = stateSimilar
			p.n.similar++
		case isTwin(d.batch, i):
			p.states[i] = stateTwin
			p.n.twin++
		case accountByID(usable, it.draft.accountID) == nil:
			p.states[i] = stateUnset
			p.n.unset++
		default:
			free = append(free, i) // stateReady, unless the rule's transfer below
			if by != nil && !child {
				p.moves[i].other, p.moves[i].by = by, moveRule
				if accountByID(usable, by.ID) == nil {
					p.states[i] = stateTransfer
				}
			}
		}
	}
	if d.kind == draftBatch && !child {
		// The other half's message outweighs a rule: it says where the money went.
		for i, j := range pairHalves(d.batch, free) {
			other := d.batch[j].draft
			p.moves[i] = itemMove{other: accountByID(accs, other.accountID), balance: other.balanceAfter, by: moveHalf, half: j}
			p.states[i] = stateReady
			if d.batch[i].draft.typ == ledger.TypeIncome {
				p.states[i] = stateHalf // the message of the money that left is the one recorded
			}
		}
	}
	for _, i := range free {
		if p.states[i] == stateTransfer {
			p.n.transfer++
			continue
		}
		p.n.ready++
		if d.batch[i].draft.assumed {
			p.n.assumed++
		}
		if p.states[i] == stateReady && p.moves[i].other != nil {
			p.n.moves++
		}
	}
	return p
}

// itemLine marks an item's line with its state; ready is what a ready item
// will be written with.
func itemLine(locale string, st itemState, line string, ready func() string) string {
	switch st {
	case stateWritten:
		return "✅ " + line
	case stateFound:
		return line + " — " + T(locale, msgBatchFound)
	case stateUnset:
		return line + " — ❔ " + T(locale, msgBatchNoAccount)
	case stateSimilar:
		return line + " — ⚠️ " + T(locale, msgBatchDup)
	case stateTwin:
		return line + " — ⚠️ " + T(locale, msgBatchTwin)
	case stateTransfer:
		return line + " — ↔️ " + T(locale, msgBatchMove)
	}
	return line + ready()
}

// listFooter is what a list says under its items: what was written, what
// «Hammasini yozish» does, what was left out. unread (a list of typed lines:
// the lines that are not entries) and small (some amount looks like a slip)
// are said only when set.
func listFooter(locale string, d smartDraft, n listCounts, unread string, small bool) []string {
	k := listKeysOf(d.kind)
	var lines []string
	if n.written > 0 || n.found > 0 {
		lines = append(lines, T(locale, msgBatchDone, n.written, n.found))
	}
	if unread != "" {
		lines = append(lines, unread)
	}
	if n.ready > 0 {
		lines = append(lines, T(locale, k.hint, n.ready))
	}
	if n.assumed > 0 {
		lines = append(lines, T(locale, msgBatchAssumed, n.assumed))
	}
	if n.unset > 0 {
		lines = append(lines, T(locale, k.hintUnset))
	}
	if n.similar > 0 {
		lines = append(lines, T(locale, msgBatchHintDup))
	}
	if n.twin > 0 {
		lines = append(lines, T(locale, msgBatchHintTwin))
	}
	if n.moves > 0 {
		lines = append(lines, T(locale, msgBatchHintPair))
	}
	if n.transfer > 0 {
		lines = append(lines, T(locale, msgBatchHintMove))
	}
	if small {
		lines = append(lines, T(locale, msgLinesSmall, esc(money(locale, smallSomLimit, quickentry.CurrencyUZS))))
	}
	if d.dropped > 0 {
		lines = append(lines, T(locale, k.dropped, k.max, d.dropped))
	}
	return append(lines, T(locale, k.hintOpen))
}

// listKeys are the texts in which a list of typed lines differs from a list
// of bank messages, and how many items a list holds.
type listKeys struct {
	hint, hintUnset, hintOpen, dropped string
	max                                int
}

func listKeysOf(k draftKind) listKeys {
	if k == draftLines {
		return listKeys{msgLinesHint, msgLinesHintUnset, msgLinesHintOpen, msgLinesDropped, quickentry.MaxLines}
	}
	return listKeys{msgBatchHint, msgBatchHintUnset, msgBatchHintOpen, msgBatchDropped, maxBurstItems}
}

// batchView lists a draftBatch or a draftLines (linesText): one line per
// item with what will happen to it, «Hammasini yozish» while anything is
// ready, and a numbered button per item.
func (c *Money) batchView(locale string, m Membership, d smartDraft, accs []ledger.Account, cats []ledger.Category) reply {
	p := planList(d, accs, m)
	states, n := p.states, p.n
	var text string
	if d.kind == draftLines {
		text = c.linesText(locale, m, d, states, n, accs, cats)
	} else {
		now := c.now().In(location(m.Timezone))
		lines := []string{T(locale, msgBatchTitle, esc(m.HouseholdName), len(d.batch)), ""}
		for i, it := range d.batch {
			dr := it.draft
			when := "—"
			if at := dr.shownAt(now); at != nil {
				when = at.In(now.Location()).Format("02.01 15:04")
			}
			line := strconv.Itoa(i+1) + ". " + when + " · " + signOf(dr.typ) + " " + esc(money(locale, dr.amount, dr.currency))
			if dr.merchant != "" {
				line += " · " + esc(clip(dr.merchant, 32))
			}
			lines = append(lines, itemLine(locale, states[i], line, func() string {
				if mv := p.moves[i]; states[i] == stateHalf {
					return " — ↔️ " + T(locale, msgBatchHalf, mv.half+1)
				} else if mv.other != nil {
					from, to := dr.way(accs, mv.other)
					return " — ↔️ " + T(locale, msgBatchMoveWay, esc(clip(from, 20)), esc(clip(to, 20)))
				}
				if cc := itemCategory(dr, cats); cc != nil {
					return " → " + esc(cc.Name)
				}
				return ""
			}))
		}
		lines = append(lines, "")
		text = strings.Join(append(lines, listFooter(locale, d, n, "", false)...), "\n")
	}
	var rows [][]models.InlineKeyboardButton
	if n.ready > 0 {
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBatchSave, n.ready), CallbackData: cbData(cbBatchSave, d.hh, d.token)}})
	}
	nums := make([]models.InlineKeyboardButton, len(d.batch))
	for i := range d.batch {
		label := strconv.Itoa(i + 1)
		switch states[i] {
		case stateUnset:
			label = "❔" + label
		case stateSimilar, stateTwin:
			label = "⚠️" + label
		case stateTransfer:
			label = "↔️" + label
		}
		nums[i] = models.InlineKeyboardButton{Text: label, CallbackData: cbData(cbBatchOpen, d.hh, d.token, int64(i+1))}
	}
	for len(nums) > 0 {
		k := min(batchPerRow, len(nums))
		rows = append(rows, nums[:k])
		nums = nums[k:]
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBatchClose), CallbackData: cbData(cbBatchClose, d.hh, d.token)}})
	return reply{Text: text, HTML: true, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
}

// signOf marks an expense ➖ and an income ➕ in a list.
func signOf(typ string) string {
	if typ == ledger.TypeIncome {
		return "➕"
	}
	return "➖"
}

// bankListAction runs a list button for the pressing Telegram user: a list
// of bank messages or of typed lines (the same buttons), or a balance list.
func (c *Money) bankListAction(ctx context.Context, u BotUser, a action, cb Callback, locale string) (callbackResult, error) {
	tg := cb.From.ID
	gone := callbackResult{Toast: T(locale, msgDraftGone), Edit: &reply{Text: T(locale, msgDraftGone)}}
	d, ok, err := c.getDraft(ctx, u, tg, a.hh, a.id)
	if err != nil {
		return callbackResult{}, err
	}
	balances := a.op == cbBalanceView || a.op == cbBalanceFix
	if !ok || balances != (d.kind == draftBalances) || (!balances && d.kind != draftBatch && d.kind != draftLines) {
		return gone, nil
	}
	m, err := c.membership(ctx, u.ID, a.hh)
	if errors.Is(err, access.ErrNotFound) {
		return gone, c.closeDraft(ctx, u, tg, d)
	}
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	switch a.op {
	case cbBatchClose:
		if err := c.closeDraft(ctx, u, tg, d); err != nil {
			return callbackResult{}, err
		}
		return callbackResult{Toast: T(locale, msgDraftCancelToast), Edit: &reply{Text: T(locale, msgBatchClosed)}}, nil
	case cbBatchOpen:
		i := int(a.arg) - 1
		if i < 0 || i >= len(d.batch) {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		it, l := d.batch[i], bankLists{}
		if d.kind == draftBatch {
			accs, cats, err := c.lists(ctx, u, m)
			if err != nil {
				return callbackResult{}, err
			}
			it.draft, l = planList(d, accs, m).moveOf(d.batch, i), bankLists{accs, cats}
		}
		r, err := c.showItem(ctx, u, m, tg, it, l, locale)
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

// saveBatch records every ready message (typed line) of the list, as the
// user, each once (its clientId): one found recorded is marked, not written
// again. What was written stays marked in the list, so a second press writes
// nothing more. A message whose operation may have been recorded another way
// meanwhile is marked and left to be opened: all are looked up before the
// first one is written, so the list's own entries do not count. The two
// messages of a transfer are written as one and both marked. Unlike a
// single entry, a list teaches no phrase and adds no budget lines or gift
// button to its answer (one answer for many entries; the scheduler's budget
// alerts still come).
func (c *Money) saveBatch(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, locale string) (callbackResult, error) {
	accs, cats, err := c.lists(ctx, u, m)
	if err != nil {
		return callbackResult{}, err
	}
	d.batch = slices.Clone(d.batch) // the stored draft changes only through Put
	p := planList(d, accs, m)
	var ready []int
	var drafts []smartDraft
	var own []int64
	for i, it := range d.batch {
		switch p.states[i] {
		case stateWritten:
			own = append(own, it.tx)
		case stateReady:
			ready, drafts = append(ready, i), append(drafts, p.moveOf(d.batch, i))
		}
	}
	dups, err := c.duplicates(ctx, u, m.HouseholdID, drafts, own)
	if err != nil {
		return callbackResult{}, err
	}
	written := 0
	var failed error
	for k, i := range ready {
		it, half := &d.batch[i], p.moves[i].half
		if dups[k] != 0 {
			it.draft.possibleDupID = dups[k]
			if half >= 0 {
				d.batch[half].draft.possibleDupID = dups[k]
			}
			continue
		}
		dr := drafts[k]
		cat := itemCategory(dr, cats)
		if cat == nil && dr.other == 0 {
			continue
		}
		tx, created, err := c.createDraft(ctx, u.ID, m.HouseholdID, c.entryOf(dr, cat, m))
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
		if half >= 0 && it.tx != 0 && tx.Type == ledger.TypeTransfer {
			d.batch[half].tx, d.batch[half].done = it.tx, it.done
			if it.done {
				written++
			}
		}
		if failed != nil {
			break
		}
	}
	// Marks that could not be stored (perr) change nothing: what was written
	// is written, and the next press finds it by its clientId.
	if ok, perr := c.putDraft(ctx, u, tg, d); !ok && perr == nil && failed == nil {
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
