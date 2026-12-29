package bot

import (
	"context"
	"slices"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// ── A bank message as a transfer ────────────────────────────────────────────
//
// Money moved between two of the household's accounts comes as two messages,
// an expense of one card and an income of the other. Written as they read
// they leave the balances right and the month wrong: an expense and an income
// that never were. So a bank draft can be written as one transfer
// (smartDraft.other), and the bot says when it looks like one:
//
//   - a note rule of the household names the other account (moveRule);
//   - the other half has come as well (moveHalf): another account's message
//     with the same sum the other way within halfWithin — a draft that waits
//     to be saved (bot_drafts), or an item of the same list. When messages of
//     more than one account could be the other half, nothing is said;
//   - the user chooses the account («↔️ Oʻtkazma»: movePicked).
//
// The draft then shows both accounts and its own save button (cbDraftSaveMove
// names the other account, so a button drawn for an expense never writes a
// transfer, nor the reverse); one press makes it an ordinary entry again
// (moveNot: it is not suggested anew). Nothing is written before the press.
//
// The transfer is recorded once, with the pressed message's clientId. The
// other half's own draft or message then finds it as a similar entry
// (ledger/duplicate.go) and is not written without a warning.
//
// «Hammasini yozish» writes a pair of the list as one transfer and a rule's
// transfer between the member's own and the shared accounts; one with another
// member's account waits to be opened (its owner may be asked to confirm).
//
// A child writes no transfers.

// Who said that the draft is a transfer (smartDraft.moveBy; "": nobody).
const (
	moveRule   = "rule"
	moveHalf   = "half"
	movePicked = "user"
	moveNot    = "no" // the user said it is not one
)

// halfWithin: the two messages of one transfer come this close (as in the
// web: rozgor-web/src/lib/cardPairs.ts).
const halfWithin = twinWithin

// maxMoveBtn bounds the accounts offered as the other side.
const maxMoveBtn = 20

// otherSide is the account the draft is a transfer with; nil: it is an
// ordinary entry, or that account is not usable any more.
func (d smartDraft) otherSide(accs []ledger.Account) *ledger.Account {
	return partnerOf(d, d.other, accs)
}

// transferBy is the account a note rule says the money went to or came from
// (nil: no such rule, or the account is gone or archived since).
func (d smartDraft) transferBy(accs []ledger.Account) *ledger.Account {
	return partnerOf(d, d.ruleTransfer, accs)
}

// partnerOf is account id when a draft can be a transfer with it: active, in
// the draft's currency and not the draft's own.
func partnerOf(d smartDraft, id int64, accs []ledger.Account) *ledger.Account {
	if id == 0 || d.accountID == 0 || id == d.accountID {
		return nil
	}
	if a := accountByID(accs, id); a != nil && !a.Archived && a.Currency == d.currency {
		return a
	}
	return nil
}

// partners are the accounts a draft can be a transfer with: the member's own
// and the shared ones first, then the other members'.
func partners(d smartDraft, m Membership, accs []ledger.Account) []ledger.Account {
	if d.kind != draftBank || m.Role == access.RoleChild || d.accountID == 0 {
		return nil
	}
	var near, far []ledger.Account
	for _, a := range accs {
		switch {
		case partnerOf(d, a.ID, accs) == nil:
		case a.OwnerMemberID == nil || *a.OwnerMemberID == m.MemberID:
			near = append(near, a)
		default:
			far = append(far, a)
		}
	}
	return append(near, far...)
}

// way is where a transfer's money went: the names of both accounts.
func (d smartDraft) way(accs []ledger.Account, other *ledger.Account) (from, to string) {
	own := ""
	if a := accountByID(accs, d.accountID); a != nil {
		own = accountName(*a)
	}
	if d.typ == ledger.TypeIncome {
		return accountName(*other), own
	}
	return own, accountName(*other)
}

// suggestMove makes a bank draft about to be shown a transfer when a note
// rule says so or its other half waits to be saved, and looks for a similar
// entry again as one. A draft with a similar entry stays as it was read: that
// warning comes first.
func (c *Money) suggestMove(ctx context.Context, u BotUser, m Membership, d smartDraft, accs []ledger.Account) (smartDraft, error) {
	if d.kind != draftBank || m.Role == access.RoleChild || d.accountID == 0 || d.possibleDupID != 0 {
		return d, nil
	}
	if d.other == 0 && d.moveBy == "" {
		if to := d.transferBy(accs); to != nil {
			d.other, d.moveBy = to.ID, moveRule
		} else if half, err := c.halfOf(ctx, u, m, d, accs); err != nil {
			return d, err
		} else if half != nil {
			d.other, d.otherBalance, d.moveBy = half.accountID, half.balanceAfter, moveHalf
		}
	}
	if d.other == 0 {
		return d, nil
	}
	return c.reshaped(ctx, u, m, d, accs)
}

// reshaped is a draft that has just become a transfer, or stopped being one:
// the similar entry is looked for anew, and who will be asked.
func (c *Money) reshaped(ctx context.Context, u BotUser, m Membership, d smartDraft, accs []ledger.Account) (smartDraft, error) {
	d.possibleDupID = 0
	dups, err := c.duplicates(ctx, u, m.HouseholdID, []smartDraft{d}, nil)
	if err != nil {
		return d, err
	}
	d.possibleDupID = dups[0]
	d.asks, err = c.askedAbout(ctx, u, m, d, accs)
	return d, err
}

// halfOf is the waiting draft that is the other half of d (nil: none, or the
// drafts of several accounts could be).
func (c *Money) halfOf(ctx context.Context, u BotUser, m Membership, d smartDraft, accs []ledger.Account) (*smartDraft, error) {
	if c.Stored == nil || d.occurredAt == nil {
		return nil, nil
	}
	rows, err := c.Stored.HalfDrafts(ctx, u.ID, d.hh, bankBody(d), c.now())
	if err != nil {
		return nil, err
	}
	usable := usableAccounts(accs, m.MemberID, d.currency)
	var found *smartDraft
	for _, r := range rows {
		h, ok, err := decodeDraft(r)
		if err != nil {
			return nil, err
		}
		if !ok || !halves(d, h) || accountByID(usable, h.accountID) == nil {
			continue
		}
		switch {
		case found == nil:
			found = &h
		case found.accountID != h.accountID:
			return nil, nil
		case h.occurredAt.Sub(*d.occurredAt).Abs() < found.occurredAt.Sub(*d.occurredAt).Abs():
			found = &h
		}
	}
	return found, nil
}

// halves reports whether two bank messages can be the two sides of one
// transfer.
func halves(a, b smartDraft) bool {
	return a.typ != b.typ && a.amount == b.amount && a.currency == b.currency &&
		a.accountID != 0 && b.accountID != 0 && a.accountID != b.accountID &&
		a.occurredAt != nil && b.occurredAt != nil && a.occurredAt.Sub(*b.occurredAt).Abs() <= halfWithin
}

// askedAbout names the member the ledger will ask to confirm the draft's
// transfer: the owner of the account the money comes to ("": nobody).
func (c *Money) askedAbout(ctx context.Context, u BotUser, m Membership, d smartDraft, accs []ledger.Account) (string, error) {
	to := d.otherSide(accs)
	if to == nil || d.typ == ledger.TypeIncome || to.OwnerMemberID == nil || *to.OwnerMemberID == m.MemberID {
		return "", nil
	}
	names, err := c.Data.AskedMembers(ctx, u.ID, m.HouseholdID)
	return names[*to.OwnerMemberID], err
}

// ── Buttons ─────────────────────────────────────────────────────────────────

// moveRows are the buttons of a draft shown as a transfer, but for the last row.
func (d smartDraft) moveRows(locale string) [][]models.InlineKeyboardButton {
	from, to, plain := cbDraftAccs, cbDraftMoves, msgBtnPlainOut
	if d.typ == ledger.TypeIncome {
		from, to, plain = to, from, msgBtnPlainIn
	}
	return [][]models.InlineKeyboardButton{
		{
			button(T(locale, msgBtnMoveFrom), cbData(from, d.hh, d.token)),
			button(T(locale, msgBtnMoveTo), cbData(to, d.hh, d.token)),
		},
		{button(T(locale, plain), cbData(cbDraftSetMove, d.hh, d.token, 0))},
	}
}

// movePicker asks for the other account; owners are the names of the members
// (another member's account is shown with its owner's).
func movePicker(locale string, m Membership, d smartDraft, options []ledger.Account, owners map[int64]string) reply {
	var rows [][]models.InlineKeyboardButton
	for i, a := range options {
		if i == maxMoveBtn {
			break
		}
		label := accountName(a)
		if a.OwnerMemberID != nil && *a.OwnerMemberID != m.MemberID && owners[*a.OwnerMemberID] != "" {
			label = owners[*a.OwnerMemberID] + ": " + label
		}
		if a.ID == d.other {
			label = "✅ " + label
		}
		rows = append(rows, []models.InlineKeyboardButton{button(label, cbData(cbDraftSetMove, d.hh, d.token, a.ID))})
	}
	rows = append(rows, []models.InlineKeyboardButton{button(T(locale, msgBtnBack), cbData(cbDraftView, d.hh, d.token))})
	key := msgPickMoveTo
	if d.typ == ledger.TypeIncome {
		key = msgPickMoveFrom
	}
	return reply{Text: T(locale, key, money(locale, d.amount, d.currency)), Markup: keyboard(rows...)}
}

// setMove makes the draft a transfer with account id (0: an ordinary entry
// again) and says so; false: no such account.
func (c *Money) setMove(ctx context.Context, u BotUser, m Membership, d smartDraft, id int64, accs []ledger.Account, locale string) (smartDraft, string, bool, error) {
	toast := T(locale, msgPlainOutToast)
	if d.typ == ledger.TypeIncome {
		toast = T(locale, msgPlainInToast)
	}
	if id == 0 {
		d.other, d.otherBalance, d.moveBy = 0, nil, moveNot
	} else {
		if !slices.ContainsFunc(partners(d, m, accs), func(a ledger.Account) bool { return a.ID == id }) {
			return d, "", false, nil
		}
		if id != d.other {
			d.other, d.otherBalance, d.moveBy = id, nil, movePicked
		}
		from, to := d.way(accs, accountByID(accs, id))
		toast = T(locale, msgMoveSetToast, clip(from, 40), clip(to, 40))
	}
	d, err := c.reshaped(ctx, u, m, d, accs)
	return d, toast, true, err
}

// ── Writing ─────────────────────────────────────────────────────────────────

// entryOf is what a draft is recorded as: an expense or income in category
// cat, or a transfer (cat is not used). The bank's balance goes to the
// account it speaks of.
func (c *Money) entryOf(d smartDraft, cat *ledger.Category, m Membership) ledger.NewTransaction {
	in := ledger.NewTransaction{
		Type: d.typ, AmountMinor: d.amount, AccountID: d.accountID,
		Note: d.noteText(), ClientID: d.clientID, Source: ledger.SourceBot, OccurredAt: d.writtenAt(c.now()),
	}
	if m.Role != access.RoleChild { // a child states no balances
		in.StatedBalanceMinor, in.ToStatedBalanceMinor = d.balanceAfter, d.otherBalance
	}
	if d.other == 0 {
		in.CategoryID, in.ToStatedBalanceMinor = cat.ID, nil
		if l := d.linkFor(cat); l != nil {
			in.UtilityServiceID = l.ID
		}
	} else {
		in.Type, in.ToAccountID = ledger.TypeTransfer, d.other
		if d.typ == ledger.TypeIncome {
			in.AccountID, in.ToAccountID = in.ToAccountID, in.AccountID
			in.StatedBalanceMinor, in.ToStatedBalanceMinor = in.ToStatedBalanceMinor, in.StatedBalanceMinor
		}
	}
	if in.StatedBalanceMinor != nil || in.ToStatedBalanceMinor != nil {
		in.StatedBalanceSource = ledger.BalanceSourceBank
	}
	return in
}

// movedView shows a recorded transfer — and a debt entry, when it is the
// similar one a draft warns about — with where its money went and what the
// accounts held after it. A transfer can be deleted here; a child, who sees
// what came to its wallet, only looks.
func (c *Money) movedView(ctx context.Context, u BotUser, m Membership, tx ledger.Transaction, locale string, more ...string) (reply, error) {
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, true)
	if err != nil {
		return reply{}, err
	}
	title := msgRecordedDebt
	if tx.Type == ledger.TypeTransfer {
		title = msgRecordedMove
	}
	lines := []string{T(locale, title), "", T(locale, msgLineAmount, esc(money(locale, tx.AmountMinor, tx.Currency)))}
	from, to := moveNames(tx, accs)
	switch {
	case from != "" && to != "":
		lines = append(lines, T(locale, msgDraftMoveWay, esc(from), esc(to)))
	case from != "" || to != "": // a child does not see the parent's account
		lines = append(lines, T(locale, msgLineAccount, esc(from+to)))
	}
	loc := location(m.Timezone)
	lines = append(lines, T(locale, msgLineDay, dayLabel(locale, tx.OccurredAt.In(loc), c.now().In(loc))))
	if tx.Note != "" {
		lines = append(lines, T(locale, msgLineNote, esc(clip(tx.Note, 100))))
	}
	for _, b := range tx.Balances {
		a := accountByID(accs, b.AccountID)
		if a == nil {
			continue
		}
		name, held := esc(accountName(*a)), esc(money(locale, b.BalanceAfterMinor, b.Currency))
		if tag := balanceTag(locale, b.Status); tag != "" {
			lines = append(lines, T(locale, msgLineMoveBalanceTag, name, held, esc(tag)))
		} else {
			lines = append(lines, T(locale, msgLineMoveBalance, name, held))
		}
	}
	if tx.ConfirmStatus == ledger.ConfirmPending && tx.ConfirmMemberID != nil {
		names, err := c.Data.Members(ctx, u.ID, m.HouseholdID)
		if err != nil {
			return reply{}, err
		}
		if n := names[*tx.ConfirmMemberID]; n != "" {
			lines = append(lines, T(locale, msgMoveWaits, esc(n)))
		}
	}
	rep := reply{Text: strings.Join(append(lines, more...), "\n"), HTML: true}
	if tx.Type == ledger.TypeTransfer && m.Role != access.RoleChild {
		rep.Markup = keyboard([]models.InlineKeyboardButton{button(T(locale, msgBtnDelete), cbData(cbDelete, m.HouseholdID, tx.ID))})
	}
	return rep, nil
}

// moveNames are the accounts a transaction took money from and brought it to
// ("": none, or the user does not see it).
func moveNames(tx ledger.Transaction, accs []ledger.Account) (from, to string) {
	if a := accountByID(accs, tx.Account()); a != nil {
		from = accountName(*a)
	}
	if tx.ToAccountID != nil {
		if a := accountByID(accs, *tx.ToAccountID); a != nil {
			to = accountName(*a)
		}
	}
	return from, to
}

// moveAction runs a recorded transfer's button: show it, ask to delete it, or
// delete it (the ledger decides whether the user may).
func (c *Money) moveAction(ctx context.Context, u BotUser, a action, tx ledger.Transaction, locale string) (callbackResult, error) {
	if a.op == cbView {
		v, err := c.view(ctx, u, a.hh, tx, locale)
		return callbackResult{Edit: &v}, err
	}
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, a.hh, true)
	if err != nil {
		return callbackResult{}, err
	}
	from, to := moveNames(tx, accs)
	key := msgConfirmDelMove
	if a.op == cbConfirmDel {
		if err := c.Ledger.DeleteTransaction(ctx, u.ID, a.hh, tx.ID); err != nil {
			return callbackResult{}, err
		}
		key = msgDeletedMove
	}
	v := reply{Text: T(locale, key, esc(money(locale, tx.AmountMinor, tx.Currency)), esc(from), esc(to)), HTML: true}
	if a.op == cbConfirmDel {
		return callbackResult{Toast: T(locale, msgDeletedToast), Edit: &v}, nil
	}
	v.Markup = keyboard([]models.InlineKeyboardButton{
		button(T(locale, msgBtnConfirmDelete), cbData(cbConfirmDel, a.hh, tx.ID)),
		button(T(locale, msgBtnKeep), cbData(cbView, a.hh, tx.ID)),
	})
	return callbackResult{Edit: &v}, nil
}

// ── Lists ───────────────────────────────────────────────────────────────────

// itemMove is the transfer a list's item is written as (other nil: none).
type itemMove struct {
	other   *ledger.Account
	balance *int64 // what the other half says of the other account
	by      string
	half    int // the item that is its other half (-1: none in the list)
}

// moveOf is item i's draft with the transfer the list found for it.
func (p listPlan) moveOf(items []batchItem, i int) smartDraft {
	d := items[i].draft
	if mv := p.moves[i]; mv.other != nil {
		d.other, d.otherBalance, d.moveBy = mv.other.ID, mv.balance, mv.by
	}
	return d
}

// pairHalves finds the items of a list that are two halves of one transfer:
// of the ones still to be written, the messages that could be each other's
// halves are taken together, and they are pairs only when they are all of two
// accounts, as many out as in (in the order of their times). Anything else is
// left as it reads: which is the other half, nothing says. free are the items
// to look among; the result maps each half to the other.
func pairHalves(items []batchItem, free []int) map[int]int {
	pairs := map[int]int{}
	seen := map[int]bool{}
	for _, start := range free {
		if seen[start] {
			continue
		}
		together := []int{start}
		seen[start] = true
		for k := 0; k < len(together); k++ {
			for _, j := range free {
				if !seen[j] && halves(items[together[k]].draft, items[j].draft) {
					seen[j] = true
					together = append(together, j)
				}
			}
		}
		slices.SortFunc(together, func(a, b int) int {
			if n := items[a].draft.occurredAt.Compare(*items[b].draft.occurredAt); n != 0 {
				return n
			}
			return a - b
		})
		var out, in []int
		accounts := map[int64]bool{}
		for _, i := range together {
			accounts[items[i].draft.accountID] = true
			if items[i].draft.typ == ledger.TypeIncome {
				in = append(in, i)
			} else {
				out = append(out, i)
			}
		}
		if len(out) != len(in) || len(accounts) != 2 {
			continue
		}
		for k := range out {
			if halves(items[out[k]].draft, items[in[k]].draft) {
				pairs[out[k]], pairs[in[k]] = in[k], out[k]
			}
		}
	}
	return pairs
}

// halfRecorded reports whether item i's similar entry is the transfer found
// recorded for its other half in the same list: a chat forwarded once more.
func halfRecorded(items []batchItem, i int) bool {
	d := items[i].draft
	return d.possibleDupID != 0 && slices.ContainsFunc(items, func(it batchItem) bool {
		return it.tx == d.possibleDupID && it.draft.typ != d.typ && it.draft.card != d.card &&
			it.draft.amount == d.amount && it.draft.occurredAt != nil && d.occurredAt != nil &&
			it.draft.occurredAt.Sub(*d.occurredAt).Abs() <= halfWithin
	})
}
