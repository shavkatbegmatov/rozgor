package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// Callback data of the ledger buttons. Every value is "<op>:" followed by
// decimal fields; ids are int64, so the longest value ("ts:" plus three
// 19-digit numbers and two colons) is 62 bytes, within Telegram's 64.
//
//	"hh:<household>:<message>"       use this household (message: the user's
//	                                  message to process after the choice, 0 = none)
//	"tv:<household>:<tx>"            back to the transaction view
//	"tc:<household>:<tx>:<page>"     category picker, page n (0-based)
//	"ts:<household>:<tx>:<category>" set the category (teaches the phrase)
//	"ta:<household>:<tx>"            account picker
//	"tb:<household>:<tx>:<account>"  set the account
//	"td:<household>:<tx>"            ask to delete
//	"ty:<household>:<tx>"            delete (confirmed)
//	"tx:<household>:<tx>"            multiply the amount by 1000
//	"ca:<household>:<tx>:<version>"  confirm a transaction (confirm_request)
//	"cr:<household>:<tx>:<version>"  reject it
//
// <version> is the transaction's updated_at in Unix microseconds when the
// buttons were drawn (16 digits until the year 2286), so a confirm button is
// at most 3+19+1+19+1+16 = 59 bytes; a larger value is rejected as malformed
// by the 64-byte bound.
//
// The data is untrusted: it is parsed strictly, and every id in it is
// resolved by the ledger as the pressing user, so a crafted household or
// transaction id is "not found" like any other foreign id.
const (
	cbHousehold  = "hh"
	cbView       = "tv"
	cbCategories = "tc"
	cbSetCat     = "ts"
	cbAccounts   = "ta"
	cbSetAcc     = "tb"
	cbDelete     = "td"
	cbConfirmDel = "ty"
	cbMultiply   = "tx"
	cbAccept     = "ca"
	cbReject     = "cr"

	categoriesPerPage = 10
	maxPage           = 99
)

// fieldCount is the number of numeric fields after each op.
var fieldCount = map[string]int{
	cbHousehold: 2, cbView: 2, cbCategories: 3, cbSetCat: 3, cbAccounts: 2,
	cbSetAcc: 3, cbDelete: 2, cbConfirmDel: 2, cbMultiply: 2,
	cbAccept: 3, cbReject: 3,
}

func cbData(op string, fields ...int64) string {
	var b strings.Builder
	b.WriteString(op)
	for _, f := range fields {
		b.WriteByte(':')
		b.WriteString(strconv.FormatInt(f, 10))
	}
	return b.String()
}

// action is parsed callback data.
type action struct {
	op  string
	hh  int64 // household
	id  int64 // transaction (message id for cbHousehold)
	arg int64 // page, category or account
}

// parseAction splits callback data. known is false for data that is not a
// ledger button (login and invite buttons); valid is false for malformed data
// with a ledger prefix.
func parseAction(data string) (a action, known, valid bool) {
	op, rest, found := strings.Cut(data, ":")
	n, ok := fieldCount[op]
	if !found || !ok {
		return a, false, false
	}
	if len(data) > maxCallbackData {
		return a, true, false
	}
	parts := strings.Split(rest, ":")
	if len(parts) != n {
		return a, true, false
	}
	nums := make([]int64, n)
	for i, p := range parts {
		if p == "" || len(p) > 19 || strings.Trim(p, "0123456789") != "" {
			return a, true, false
		}
		v, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			return a, true, false
		}
		nums[i] = v
	}
	a = action{op: op, hh: nums[0], id: nums[1]}
	if n == 3 {
		a.arg = nums[2]
	}
	switch {
	case a.hh <= 0:
		return a, true, false
	case op == cbHousehold:
		return a, true, a.id >= 0 && a.id <= 1<<31-1
	case a.id <= 0:
		return a, true, false
	case (isDraftOp(op) || isSecretOp(op) || isBankListOp(op)) && a.id >= maxDraftToken:
		return a, true, false
	case op == cbCategories || op == cbDraftCats:
		return a, true, a.arg <= maxPage
	case op == cbDraftSetCashbackAcc, op == cbDraftSetMove:
		return a, true, a.arg >= 0
	case n == 3:
		return a, true, a.arg > 0
	}
	return a, true, true
}

// Callback is a button press, reduced to what the core needs.
type Callback struct {
	From auth.TelegramUser
	Data string
	// ReplyTo is the user's message the pressed message replied to, if any
	// (the household prompt replies to the message it was asked about).
	ReplyTo *Incoming
}

// callbackResult says what to do after a press: a short notice on the
// button, the new content of the pressed message, and an optional new message.
type callbackResult struct {
	Toast string
	Edit  *reply
	Send  *reply
	// Scope sets the presser's private chat command hints in ScopeLocale
	// (a new language chosen with /til).
	Scope       cmdScope
	ScopeLocale string
}

// Callback handles a ledger button. ok is false when data is not a ledger button.
func (c *Money) Callback(ctx context.Context, cb Callback) (res callbackResult, ok bool, err error) {
	if res, ok, err := c.languageCallback(ctx, cb); ok {
		return res, true, err
	}
	a, known, valid := parseAction(cb.Data)
	if !known {
		return res, false, nil
	}
	ctx, locale := c.sender(ctx, cb.From)
	if !valid {
		return callbackResult{Toast: T(locale, msgStaleButton)}, true, nil
	}
	u, rep, okUser, err := c.user(ctx, cb.From.ID, locale)
	if !okUser {
		return callbackResult{Toast: rep.Text}, true, err
	}
	if a.op == cbHousehold {
		res, err = c.chooseHousehold(ctx, u, a, cb, locale)
		return res, true, err
	}
	switch {
	case isUtilityOp(a.op):
		res, err = c.utilityAction(ctx, u, a, cb, locale)
	case isPocketOp(a.op):
		res, err = c.pocketAction(ctx, u, a, locale)
	case isShoppingOp(a.op):
		res, err = c.shoppingAction(ctx, u, a, cb, locale)
	case isDraftOp(a.op):
		res, err = c.draftAction(ctx, u, a, cb, locale)
	case isSecretOp(a.op):
		res, err = c.secretAction(ctx, u, a, cb, locale)
	case isBankListOp(a.op):
		res, err = c.bankListAction(ctx, u, a, cb, locale)
	case isEveningOp(a.op):
		res, err = c.eveningAction(ctx, u, a, locale)
	case a.op == cbAccept || a.op == cbReject:
		res, err = c.confirmAction(ctx, u, a, locale)
	default:
		res, err = c.txAction(ctx, u, a, locale)
	}
	if err != nil {
		text, known := ledgerErrorText(locale, err)
		res = callbackResult{Toast: text}
		if known {
			if errors.Is(err, access.ErrNotFound) {
				res.Edit = &reply{Text: text}
			}
			err = nil
		}
	}
	return res, true, err
}

func (c *Money) chooseHousehold(ctx context.Context, u BotUser, a action, cb Callback, locale string) (callbackResult, error) {
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	var chosen *Membership
	for i := range hs {
		if hs[i].HouseholdID == a.hh {
			chosen = &hs[i]
		}
	}
	if chosen == nil {
		text := T(locale, msgHouseholdGone)
		return callbackResult{Toast: text, Edit: &reply{Text: text}}, nil
	}
	if err := c.Data.SetDefaultHousehold(ctx, u.ID, &chosen.HouseholdID); err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	text := T(locale, msgHouseholdChosen, esc(chosen.HouseholdName))
	res := callbackResult{Toast: text, Edit: &reply{Text: text, HTML: true}}
	// Process the message that prompted the question, now that the household is known.
	if r := cb.ReplyTo; a.id > 0 && r != nil && r.MessageID == int(a.id) && r.From.ID == cb.From.ID {
		rep, ok, err := c.Message(forgetSender(ctx), *r) // the sender's default changed
		if ok {
			res.Send = &rep
		}
		return res, err
	}
	return res, nil
}

// txAction runs a transaction button as the pressing user.
func (c *Money) txAction(ctx context.Context, u BotUser, a action, locale string) (callbackResult, error) {
	tx, err := c.Ledger.GetTransaction(ctx, u.ID, a.hh, a.id)
	if err != nil {
		return callbackResult{}, err
	}
	// A transfer (from a bank message: bank_moves.go) is shown and deleted
	// here; the rest of it, and every other type, is changed in the app.
	if tx.Type == ledger.TypeTransfer && (a.op == cbView || a.op == cbDelete || a.op == cbConfirmDel) {
		return c.moveAction(ctx, u, a, tx, locale)
	}
	if tx.Type != ledger.TypeExpense && tx.Type != ledger.TypeIncome {
		return callbackResult{}, errNotEntry
	}
	// A sealed secret expense is changed in the app (where its author sees
	// it); here it may only be looked at and deleted (secret.go).
	if tx.Secret && a.op != cbView && a.op != cbDelete && a.op != cbConfirmDel {
		return callbackResult{Toast: T(locale, msgSecretEditInApp)}, nil
	}
	switch a.op {
	case cbView:
		v, err := c.view(ctx, u, a.hh, tx, locale)
		return callbackResult{Edit: &v}, err

	case cbCategories:
		cats, err := c.Ledger.ListCategories(ctx, u.ID, a.hh, false)
		if err != nil {
			return callbackResult{}, err
		}
		v := categoryPicker(locale, a.hh, tx, cats, int(a.arg))
		return callbackResult{Edit: &v}, nil

	case cbSetCat:
		cats, err := c.Ledger.ListCategories(ctx, u.ID, a.hh, false)
		if err != nil {
			return callbackResult{}, err
		}
		cat := categoryByID(cats, a.arg)
		if cat == nil || cat.Kind != tx.Type {
			return callbackResult{}, errNotFoundCategory
		}
		if tx, err = c.Ledger.UpdateTransaction(ctx, u.ID, a.hh, tx.ID, ledger.TransactionPatch{CategoryID: &cat.ID}); err != nil {
			return callbackResult{}, err
		}
		toast := T(locale, msgCategoryChanged, cat.Name)
		m, err := c.membership(ctx, u.ID, a.hh)
		if err != nil {
			return callbackResult{}, err
		}
		// A child's corrections teach nothing (it cannot read the phrases).
		if phrase, ok := aliasPhrase(tx.Note); ok && m.Role != access.RoleChild {
			if err := c.Data.TeachAlias(ctx, u.ID, a.hh, phrase, cat.ID); err != nil {
				return callbackResult{}, err
			}
			toast = T(locale, msgCategoryTaught, clip(tx.Note, 40), cat.Name)
		}
		v, err := c.view(ctx, u, a.hh, tx, locale)
		return callbackResult{Toast: toast, Edit: &v}, err

	case cbAccounts:
		m, err := c.membership(ctx, u.ID, a.hh)
		if err != nil {
			return callbackResult{}, err
		}
		accs, err := c.Ledger.ListAccounts(ctx, u.ID, a.hh, false)
		if err != nil {
			return callbackResult{}, err
		}
		options := usableAccounts(accs, m.MemberID, tx.Currency)
		if len(options) == 0 || (len(options) == 1 && options[0].ID == tx.Account()) {
			return callbackResult{Toast: T(locale, msgNoOtherAccount, currencyLabel(locale, tx.Currency))}, nil
		}
		v := accountPicker(locale, a.hh, tx, options)
		return callbackResult{Edit: &v}, nil

	case cbSetAcc:
		m, err := c.membership(ctx, u.ID, a.hh)
		if err != nil {
			return callbackResult{}, err
		}
		accs, err := c.Ledger.ListAccounts(ctx, u.ID, a.hh, false)
		if err != nil {
			return callbackResult{}, err
		}
		acc := accountByID(usableAccounts(accs, m.MemberID, tx.Currency), a.arg)
		if acc == nil {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		if tx, err = c.Ledger.UpdateTransaction(ctx, u.ID, a.hh, tx.ID, ledger.TransactionPatch{AccountID: &acc.ID}); err != nil {
			return callbackResult{}, err
		}
		v, err := c.view(ctx, u, a.hh, tx, locale)
		return callbackResult{Toast: T(locale, msgAccountChanged, accountName(*acc)), Edit: &v}, err

	case cbDelete:
		names, err := c.names(ctx, u.ID, a.hh, tx)
		if err != nil {
			return callbackResult{}, err
		}
		v := reply{
			Text: T(locale, msgConfirmDelete, esc(money(locale, tx.AmountMinor, tx.Currency)), esc(names.cat), esc(names.acc)),
			HTML: true,
			Markup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
				{Text: T(locale, msgBtnConfirmDelete), CallbackData: cbData(cbConfirmDel, a.hh, tx.ID)},
				{Text: T(locale, msgBtnKeep), CallbackData: cbData(cbView, a.hh, tx.ID)},
			}}},
		}
		return callbackResult{Edit: &v}, nil

	case cbConfirmDel:
		names, err := c.names(ctx, u.ID, a.hh, tx)
		if err != nil {
			return callbackResult{}, err
		}
		if err := c.Ledger.DeleteTransaction(ctx, u.ID, a.hh, tx.ID); err != nil {
			return callbackResult{}, err
		}
		text := T(locale, msgDeleted, esc(money(locale, tx.AmountMinor, tx.Currency)), esc(names.cat))
		return callbackResult{Toast: T(locale, msgDeletedToast), Edit: &reply{Text: text, HTML: true}}, nil

	case cbMultiply:
		toast := T(locale, msgAlreadyMultiplied)
		if isSmallSom(tx) {
			amount := tx.AmountMinor * slipFactor
			if tx, err = c.Ledger.UpdateTransaction(ctx, u.ID, a.hh, tx.ID, ledger.TransactionPatch{AmountMinor: &amount}); err != nil {
				return callbackResult{}, err
			}
			toast = T(locale, msgMultiplied, money(locale, tx.AmountMinor, tx.Currency))
		}
		v, err := c.view(ctx, u, a.hh, tx, locale)
		return callbackResult{Toast: toast, Edit: &v}, err
	}
	return callbackResult{Toast: T(locale, msgStaleButton)}, nil
}

// errNotEntry and errNotFoundCategory read as "not found" to the user.
var (
	errNotEntry         = notFound("bot: not an expense or income")
	errNotFoundCategory = notFound("bot: category not usable")
)

func notFound(msg string) error { return fmt.Errorf("%s: %w", msg, access.ErrNotFound) }

// membership is the user's active membership in householdID (ErrNotFound otherwise).
func (c *Money) membership(ctx context.Context, userID, householdID int64) (Membership, error) {
	hs, err := c.Data.Households(ctx, userID)
	if err != nil {
		return Membership{}, err
	}
	for _, h := range hs {
		if h.HouseholdID == householdID {
			return h, nil
		}
	}
	return Membership{}, notFound("bot: not a member")
}

type txNames struct{ cat, acc string }

// names are the category and account names of tx (archived ones included).
func (c *Money) names(ctx context.Context, userID, hh int64, tx ledger.Transaction) (txNames, error) {
	var out txNames
	cats, err := c.Ledger.ListCategories(ctx, userID, hh, true)
	if err != nil {
		return out, err
	}
	accs, err := c.Ledger.ListAccounts(ctx, userID, hh, true)
	if err != nil {
		return out, err
	}
	if tx.CategoryID != nil {
		if cc := categoryByID(cats, *tx.CategoryID); cc != nil {
			out.cat = cc.Name
		}
	}
	if a := accountByID(accs, tx.Account()); a != nil {
		out.acc = accountName(*a)
	}
	return out, nil
}

// view re-renders the transaction view after a change; more lines (already
// escaped) follow the note.
func (c *Money) view(ctx context.Context, u BotUser, hh int64, tx ledger.Transaction, locale string, more ...string) (reply, error) {
	m, err := c.membership(ctx, u.ID, hh)
	if err != nil {
		return reply{}, err
	}
	if tx.Type != ledger.TypeExpense && tx.Type != ledger.TypeIncome {
		return c.movedView(ctx, u, m, tx, locale, more...)
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, hh, true)
	if err != nil {
		return reply{}, err
	}
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, hh, true)
	if err != nil {
		return reply{}, err
	}
	var catName, accName string
	fallback := false
	if tx.CategoryID != nil {
		if cc := categoryByID(cats, *tx.CategoryID); cc != nil {
			catName, fallback = cc.Name, isCatchAll(*cc)
		}
	}
	if a := accountByID(accs, tx.Account()); a != nil {
		accName = accountName(*a)
	}
	loc := location(m.Timezone)
	now := c.now().In(loc)
	total, err := c.todayTotal(ctx, u.ID, hh, tx.Type, tx.Currency, now)
	if err != nil {
		return reply{}, err
	}
	var extra []string
	if l := balanceAfterLine(tx, locale); l != "" {
		extra = append(extra, l)
	}
	if l := c.linkLine(ctx, u.ID, hh, tx.UtilityServiceID, locale); l != "" {
		extra = append(extra, l)
	}
	extra = append(extra, more...)
	return recordedView(locale, hh, tx, catName, accName, now, loc, total, fallback, isSmallSom(tx), extra...), nil
}

func balanceAfterLine(tx ledger.Transaction, locale string) string {
	for _, b := range tx.Balances {
		if b.AccountID != tx.Account() {
			continue
		}
		amt := esc(money(locale, b.BalanceAfterMinor, b.Currency))
		if tag := balanceTag(locale, b.Status); tag != "" {
			return T(locale, msgLineBalanceStatus, amt, esc(tag))
		}
		return T(locale, msgLineBalanceAfter, amt)
	}
	return ""
}

// balanceTag says how a balance agrees with the bank or a check ("": nothing to say).
func balanceTag(locale, status string) string {
	switch status {
	case ledger.BalanceStatusMatched:
		return T(locale, msgBalanceTagMatched)
	case ledger.BalanceStatusVerified:
		return T(locale, msgBalanceTagVerified)
	case ledger.BalanceStatusMismatch:
		return T(locale, msgBalanceTagMismatch)
	case ledger.BalanceStatusBroken:
		return T(locale, msgBalanceTagBroken)
	}
	return ""
}

// categoryPicker lists the active categories of the transaction's kind, paged.
func categoryPicker(locale string, hh int64, tx ledger.Transaction, cats []ledger.Category, page int) reply {
	var current int64
	if tx.CategoryID != nil {
		current = *tx.CategoryID
	}
	return pickerReply(locale, tx.Type, current, cats, page,
		func(id int64) string { return cbData(cbSetCat, hh, tx.ID, id) },
		func(p int) string { return cbData(cbCategories, hh, tx.ID, int64(p)) },
		cbData(cbView, hh, tx.ID))
}

// accountPicker lists the member's own and shared accounts in the transaction's currency.
func accountPicker(locale string, hh int64, tx ledger.Transaction, accs []ledger.Account) reply {
	var rows [][]models.InlineKeyboardButton
	for _, a := range accs {
		label := accountName(a)
		if a.ID == tx.Account() {
			label = "✅ " + label
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: cbData(cbSetAcc, hh, tx.ID, a.ID)}})
	}
	rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBack), CallbackData: cbData(cbView, hh, tx.ID)}})
	return reply{
		Text:   T(locale, msgPickAccount, currencyLabel(locale, tx.Currency)),
		Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows},
	}
}
