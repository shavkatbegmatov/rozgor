package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
)

// ── Xarid roʻyxati ──────────────────────────────────────────────────────────
//
// /xarid (/shopping): the household's shopping list (migrations/0021_shopping.sql),
// in the private chat and in the linked group. "/xarid non, sut; tuxum" puts
// things on it first. Every item is a button: a press marks it bought by the
// presser, a second press takes the mark off. In the private chat «🧾 Yozish»
// records what was bought as one expense — the amount is asked, the draft
// (account, category) shown, and only «Saqlash» writes, through the list
// service (shopping.Service.Record: a plain expense via the ledger, the items
// done with it). «🧹 Tozalash» takes the bought items off without any money.
// A group sees the list and marks items; recording is the private chat's.
//
// Every call runs as the Telegram user through the service (roles and RLS
// apply): reading needs ReadLedger, every change WriteTransactions; a child
// has neither.

// Shopping is the part of shopping.Service the bot uses.
type Shopping interface {
	List(ctx context.Context, userID, householdID int64) (shopping.List, error)
	Add(ctx context.Context, userID, householdID int64, titles []string) ([]shopping.Item, error)
	Update(ctx context.Context, userID, householdID, itemID int64, p shopping.Patch) (shopping.Item, error)
	Record(ctx context.Context, userID, householdID int64, in shopping.RecordInput) (ledger.Transaction, bool, error)
	Clear(ctx context.Context, userID, householdID int64, itemIDs []int64) error
}

var _ Shopping = (*shopping.Service)(nil)

// Callback data of the list's buttons (the strict "<op>:<decimal>…" format of
// parseAction; at most 3+19+1+19 = 42 bytes):
//
//	"pb:<household>:<item>"  mark the item bought (the presser bought it)
//	"pu:<household>:<item>"  take the mark off
//	"pr:<household>:1"       draw the list again (the 1 fills the format's
//	                         second field)
//	"pw:<household>:<n>"     record the n bought items as one expense: asks
//	                         the amount (private chat)
//	"pc:<household>:<n>"     ask to take the n bought items off (private chat)
//	"py:<household>:<n>"     take them off (confirmed)
//
// <n> is how many items were bought when the buttons were drawn: when the
// list says otherwise now, the press changes nothing and the list is drawn
// again, so nothing is recorded or cleared that the presser did not see. The
// data is untrusted: the household and the item are resolved by the list
// service as the presser (a foreign id is "not found"); in a group the
// household must also be the one the group is linked to now.
const (
	cbShopBuy     = "pb"
	cbShopUnbuy   = "pu"
	cbShopRefresh = "pr"
	cbShopRecord  = "pw"
	cbShopClear   = "pc"
	cbShopClearOK = "py"
)

// Sizes of the list's message.
const (
	// shopButtons bounds the item buttons (Telegram allows 100 in all); the
	// rest are counted in the text ("+N — ilovada").
	shopButtons = 40
	// shopButtonRunes clips an item's title on its button.
	shopButtonRunes = 32
	// shopTitlesRunes clips the titles listed in one line (added, recorded).
	shopTitlesRunes = 300
	// shopToastRunes clips the title named in a toast.
	shopToastRunes = 40
)

func init() {
	for _, op := range []string{cbShopBuy, cbShopUnbuy, cbShopRefresh, cbShopRecord, cbShopClear, cbShopClearOK} {
		fieldCount[op] = 2
	}
}

func isShoppingOp(op string) bool {
	switch op {
	case cbShopBuy, cbShopUnbuy, cbShopRefresh, cbShopRecord, cbShopClear, cbShopClearOK:
		return true
	}
	return false
}

// splitTitles splits the argument of "/xarid" into titles: at commas,
// semicolons and line breaks — except a comma between two digits, a decimal
// one ("sut 2,5%" is one thing). Empty parts are dropped; the list service
// cleans and checks the rest.
func splitTitles(args string) []string {
	rs := []rune(args)
	var out []string
	start := 0
	cut := func(end int) {
		if t := strings.TrimSpace(string(rs[start:end])); t != "" {
			out = append(out, t)
		}
		start = end + 1
	}
	for i, r := range rs {
		switch r {
		case ';', '\n', '\r':
			cut(i)
		case ',':
			if i > 0 && i+1 < len(rs) && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1]) {
				continue
			}
			cut(i)
		}
	}
	cut(len(rs))
	return out
}

// titleList joins titles into one line, clipped.
func titleList(titles []string) string {
	return clip(strings.Join(titles, ", "), shopTitlesRunes)
}

func boughtItems(items []shopping.Item) []shopping.Item {
	var out []shopping.Item
	for _, it := range items {
		if it.Bought() {
			out = append(out, it)
		}
	}
	return out
}

func canRead(m Membership) bool {
	return (access.Membership{Role: m.Role}).Can(access.ReadLedger)
}

// ── /xarid ──────────────────────────────────────────────────────────────────

// shoppingCommand is /xarid in the private chat: the list of the user's
// household, after putting the command's titles on it (if any).
func (c *Money) shoppingCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	m, rep, ok, err := c.household(ctx, u, locale, in.MessageID)
	if !ok {
		return rep, true, err
	}
	switch {
	case m.Role == access.RoleChild:
		return childRefusal(locale), true, nil
	case !canRead(m):
		return roleRefusal(locale, m, msgForbiddenRead), true, nil
	}
	_, args := cutCommand(strings.TrimSpace(in.Text))
	rep, err = c.shoppingAddAndShow(ctx, u, m, in.From.ID, splitTitles(args), false, locale)
	return rep, true, err
}

// groupShopping is /xarid in a group, for a member of the linked household
// whose role reads the ledger; silent for everyone else (as groupRead).
func (c *Money) groupShopping(ctx context.Context, u BotUser, in GroupIncoming, arg, locale string) (reply, bool, error) {
	hh, linked, err := c.Planning.ChatHousehold(ctx, u.ID, in.ChatID)
	if err != nil || !linked {
		return reply{}, true, err
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return reply{}, true, err
	}
	m, ok := findMembership(hs, hh)
	if !ok || !canRead(m) {
		return reply{}, true, nil
	}
	rep, err := c.shoppingAddAndShow(ctx, u, m, in.From.ID, splitTitles(arg), true, locale)
	return rep, false, err
}

// shoppingAddAndShow puts titles (if any) on m's list and shows the list. The
// rate limit applies to adding only (a group command is limited already).
func (c *Money) shoppingAddAndShow(ctx context.Context, u BotUser, m Membership, tg int64, titles []string, group bool, locale string) (reply, error) {
	var lead string
	if len(titles) > 0 {
		if !canWrite(m) {
			return roleRefusal(locale, m, msgForbiddenWrite), nil
		}
		if rep, ok := shoppingTitlesCheck(titles, locale); !ok {
			return rep, nil
		}
		if !group && !c.Limit.Allow(tg) {
			return reply{Text: T(locale, msgRateLimited)}, nil
		}
		items, err := c.Shopping.Add(ctx, u.ID, m.HouseholdID, titles)
		if err != nil {
			return shoppingAddFailure(locale, err)
		}
		names := make([]string, len(items))
		for i, it := range items {
			names[i] = it.Title
		}
		lead = T(locale, msgShopAdded, esc(titleList(names)))
	}
	return c.shoppingView(ctx, u, m, group, lead, locale)
}

// shoppingTitlesCheck explains, before anything is written, a title the list
// service would refuse (too many at once, too long, a control character).
func shoppingTitlesCheck(titles []string, locale string) (reply, bool) {
	if len(titles) > shopping.MaxTitles {
		return reply{Text: T(locale, msgShopTooMany, shopping.MaxTitles)}, false
	}
	for _, t := range titles {
		switch _, reason := shopping.CleanTitle(t); reason {
		case "":
		case httpx.ReasonTooLong:
			return reply{Text: T(locale, msgShopTitleLong, esc(clip(t, shopToastRunes)), shopping.MaxTitleRunes), HTML: true}, false
		default:
			return reply{Text: T(locale, msgShopTitleInvalid, esc(clip(t, shopToastRunes))), HTML: true}, false
		}
	}
	return reply{}, true
}

// shoppingAddFailure maps an error of Add: the list is full, a title refused
// (checked before, so only a race or a rule changed), the usual ledger texts.
func shoppingAddFailure(locale string, err error) (reply, error) {
	var le *access.LimitError
	var ve *access.ValidationError
	switch {
	case errors.As(err, &le):
		return reply{Text: T(locale, msgShopListFull, le.Max)}, nil
	case errors.As(err, &ve):
		return reply{Text: T(locale, msgShopAddInvalid, shopping.MaxTitleRunes, shopping.MaxTitles)}, nil
	}
	return ledgerErrorReply(locale, err)
}

// ── The list ────────────────────────────────────────────────────────────────

// shoppingView reads m's list and draws it; lead (escaped) follows the title.
func (c *Money) shoppingView(ctx context.Context, u BotUser, m Membership, group bool, lead, locale string) (reply, error) {
	list, err := c.Shopping.List(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	return c.shoppingViewOf(ctx, u, m, list.Items, group, lead, locale)
}

func (c *Money) shoppingViewOf(ctx context.Context, u BotUser, m Membership, items []shopping.Item, group bool, lead, locale string) (reply, error) {
	names, err := c.Data.Members(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	mode := listMode{group: group, write: canWrite(m), record: c.Drafts != nil && c.Dialogs != nil}
	return shoppingReply(locale, m, items, names, mode, lead), nil
}

// listMode is where a list is drawn and what can be done with it there.
type listMode struct {
	group  bool // in the linked group: only the marks and the refresh
	write  bool // the reader's role changes the list (private: «🧹 Tozalash», «🧾 Yozish»)
	record bool // a purchase can be recorded (drafts and questions are kept)
}

// shoppingReply draws the list: the title, the counts, the bought items with
// who bought them, one button per item (the first shopButtons, in the list's
// order: what is still to buy first) and the actions — in the private chat,
// while something is bought and the reader's role writes, «🧾 Yozish» and
// «🧹 Tozalash»; in a group only the refresh. The marks are drawn for every
// reader (in a group anyone may press them; a press is checked as the presser).
func shoppingReply(locale string, m Membership, items []shopping.Item, names map[int64]string, mode listMode, lead string) reply {
	group := mode.group
	bought := boughtItems(items)
	head := []string{T(locale, msgShopTitle, esc(m.HouseholdName))}
	if lead != "" {
		head = append(head, lead)
	}
	head = append(head, "")
	var tail []string
	if len(items) == 0 {
		head = append(head, T(locale, msgShopEmpty))
	} else {
		head = append(head, T(locale, msgShopCounts, len(items)-len(bought), len(bought)))
		if hidden := len(items) - shopButtons; hidden > 0 {
			tail = append(tail, "", T(locale, msgShopMoreInApp, hidden))
		}
		tail = append(tail, "", T(locale, msgShopHowTo))
	}
	tail = append(tail, T(locale, msgShopAddHint))
	if group {
		tail = append(tail, T(locale, msgShopGroupRecord))
	}
	entries := make([]string, len(bought))
	for i, it := range bought {
		who := T(locale, msgSomeMember)
		if it.BoughtBy != nil {
			who = memberName(locale, names, *it.BoughtBy)
		}
		entries[i] = T(locale, msgShopBoughtLine, esc(it.Title), esc(who))
	}
	text := fitLines(len(entries), func(k int) []string {
		lines := append([]string(nil), head...)
		if len(entries) > 0 {
			lines = append(lines, "", T(locale, msgShopBoughtHead))
			lines = cappedLines(lines, entries, k, func(n int) string { return T(locale, msgShopMoreBought, n) })
		}
		return append(lines, tail...)
	})

	hh := m.HouseholdID
	var rows [][]models.InlineKeyboardButton
	for i, it := range items {
		if i == shopButtons {
			break
		}
		label, op := "⬜ ", cbShopBuy
		if it.Bought() {
			label, op = "✅ ", cbShopUnbuy
		}
		rows = append(rows, []models.InlineKeyboardButton{button(label+clip(it.Title, shopButtonRunes), cbData(op, hh, it.ID))})
	}
	refresh := button(T(locale, msgBtnShopRefresh), cbData(cbShopRefresh, hh, 1))
	switch n := int64(len(bought)); {
	case group || n == 0 || !mode.write:
		rows = append(rows, []models.InlineKeyboardButton{refresh})
	case mode.record:
		rows = append(rows,
			[]models.InlineKeyboardButton{button(T(locale, msgBtnShopRecord, n), cbData(cbShopRecord, hh, n))},
			[]models.InlineKeyboardButton{button(T(locale, msgBtnShopClear), cbData(cbShopClear, hh, n)), refresh})
	default:
		rows = append(rows, []models.InlineKeyboardButton{button(T(locale, msgBtnShopClear), cbData(cbShopClear, hh, n)), refresh})
	}
	return reply{Text: text, HTML: true, Markup: keyboard(rows...)}
}

// ── Buttons ─────────────────────────────────────────────────────────────────

// shoppingAction runs a list button pressed in the private chat.
func (c *Money) shoppingAction(ctx context.Context, u BotUser, a action, cb Callback, locale string) (callbackResult, error) {
	if c.Shopping == nil {
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	}
	m, err := c.membership(ctx, u.ID, a.hh)
	if errors.Is(err, access.ErrNotFound) {
		text := T(locale, msgHouseholdGone)
		return callbackResult{Toast: text, Edit: &reply{Text: text}}, nil
	}
	if err != nil {
		return callbackResult{}, err
	}
	return c.shoppingPress(ctx, u, m, a, cb.From.ID, false, locale)
}

// shoppingGroupPress runs a list button pressed in a group: only marking an
// item and the refresh are drawn there, and only for the household the group
// is linked to now; the presser must be its member (a toast says why not).
func (c *Money) shoppingGroupPress(ctx context.Context, u BotUser, lookupErr error, cb GroupCallback, a action, valid bool, locale string) (callbackResult, error) {
	stale := callbackResult{Toast: T(locale, msgStaleButton)}
	if !valid || c.Shopping == nil || c.Planning == nil {
		return stale, nil
	}
	switch a.op {
	case cbShopBuy, cbShopUnbuy, cbShopRefresh:
	default:
		return stale, nil // never drawn in a group
	}
	switch {
	case errors.Is(lookupErr, ErrUnknownUser):
		return callbackResult{Toast: T(locale, msgShopGroupNotMember)}, nil
	case lookupErr != nil:
		return callbackResult{Toast: T(locale, msgInternalError)}, lookupErr
	case u.Blocked:
		return callbackResult{Toast: T(locale, msgUserBlocked)}, nil
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	m, member := findMembership(hs, a.hh)
	if !member {
		return callbackResult{Toast: T(locale, msgShopGroupNotMember)}, nil
	}
	hh, linked, err := c.Planning.ChatHousehold(ctx, u.ID, cb.ChatID)
	switch {
	case err != nil:
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	case !linked || hh != a.hh:
		return stale, nil // the group was unlinked or linked to another household since
	}
	res, err := c.shoppingPress(ctx, u, m, a, cb.From.ID, true, locale)
	if err != nil {
		text, known := ledgerErrorText(locale, err)
		if !known {
			return callbackResult{Toast: text}, err
		}
		return callbackResult{Toast: text}, nil
	}
	return res, nil
}

// shoppingPress runs a list button for m's member u (tg: the presser's
// Telegram id; group: pressed in the linked group).
func (c *Money) shoppingPress(ctx context.Context, u BotUser, m Membership, a action, tg int64, group bool, locale string) (callbackResult, error) {
	if !canRead(m) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	view := func(toast, lead string) (callbackResult, error) {
		v, err := c.shoppingView(ctx, u, m, group, lead, locale)
		if err != nil {
			return callbackResult{}, err
		}
		return callbackResult{Toast: toast, Edit: &v}, nil
	}
	if a.op == cbShopRefresh {
		return view(T(locale, msgShopRefreshed), "")
	}
	if !canWrite(m) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	switch a.op {
	case cbShopBuy, cbShopUnbuy:
		buy := a.op == cbShopBuy
		it, err := c.Shopping.Update(ctx, u.ID, m.HouseholdID, a.id, shopping.Patch{Bought: &buy})
		switch {
		case errors.Is(err, access.ErrNotFound):
			// Recorded, cleared or deleted meanwhile: the list as it is now.
			return view(T(locale, msgShopItemGone), "")
		case err != nil:
			return callbackResult{}, err
		case buy:
			return view(T(locale, msgShopBoughtToast, clip(it.Title, shopToastRunes)), "")
		}
		return view(T(locale, msgShopUnboughtToast, clip(it.Title, shopToastRunes)), "")
	}
	if group {
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	}
	// «🧾 Yozish» and «🧹 Tozalash»: about exactly the bought items drawn.
	list, err := c.Shopping.List(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return callbackResult{}, err
	}
	bought := boughtItems(list.Items)
	if len(bought) == 0 || int64(len(bought)) != a.id {
		key := msgShopChanged
		if len(bought) == 0 {
			key = msgShopNothingBought
		}
		v, err := c.shoppingViewOf(ctx, u, m, list.Items, false, "", locale)
		if err != nil {
			return callbackResult{}, err
		}
		return callbackResult{Toast: T(locale, key), Edit: &v}, nil
	}
	switch a.op {
	case cbShopRecord:
		if c.Drafts == nil || c.Dialogs == nil {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		return c.askShoppingTotal(tg, m, bought, locale), nil
	case cbShopClear:
		titles := make([]string, len(bought))
		for i, it := range bought {
			titles[i] = it.Title
		}
		n := int64(len(bought))
		text := T(locale, msgShopClearAsk, esc(m.HouseholdName), n, esc(titleList(titles)))
		return callbackResult{Edit: &reply{Text: text, HTML: true, Markup: keyboard([]models.InlineKeyboardButton{
			button(T(locale, msgBtnShopClearYes), cbData(cbShopClearOK, m.HouseholdID, n)),
			button(T(locale, msgBtnBack), cbData(cbShopRefresh, m.HouseholdID, 1)),
		})}}, nil
	case cbShopClearOK:
		ids := make([]int64, len(bought))
		for i, it := range bought {
			ids[i] = it.ID
		}
		err := c.Shopping.Clear(ctx, u.ID, m.HouseholdID, ids)
		var ic *access.ItemsChangedError
		switch {
		case errors.As(err, &ic):
			return view(T(locale, msgShopChanged), "")
		case err != nil:
			return callbackResult{}, err
		}
		return view(T(locale, msgShopClearedToast, len(ids)), "")
	}
	return callbackResult{Toast: T(locale, msgStaleButton)}, nil
}

// ── «🧾 Yozish» ─────────────────────────────────────────────────────────────

// askShoppingTotal keeps the bought items in a draft and asks for the total
// paid in the next message (the list's message becomes the question).
func (c *Money) askShoppingTotal(tg int64, m Membership, bought []shopping.Item, locale string) callbackResult {
	d := smartDraft{kind: draftShopping, hh: m.HouseholdID, typ: ledger.TypeExpense}
	for _, it := range bought {
		d.listItems = append(d.listItems, it.ID)
		d.listTitles = append(d.listTitles, it.Title)
	}
	d, ok := c.Drafts.Open(tg, d)
	if !ok {
		return callbackResult{Toast: T(locale, msgDraftFull)}
	}
	// The draft's own key: a second «Saqlash» (or two at once) records once.
	d.clientID = shoppingClientID(tg, d.hh, d.token, c.now().UnixNano())
	if !c.Drafts.Put(tg, d) || !c.Dialogs.Open(tg, dialog{kind: askShoppingAmount, hh: m.HouseholdID, target: d.token}) {
		c.Drafts.Close(tg, d.token)
		return callbackResult{Toast: T(locale, msgDialogsFull)}
	}
	text := T(locale, msgShopAskAmount, esc(m.HouseholdName), len(d.listTitles), esc(titleList(d.listTitles))) +
		"\n\n" + T(locale, msgCancelHint)
	return callbackResult{Toast: T(locale, msgAskToast), Edit: &reply{
		Text: text, HTML: true, Markup: keyboard(cancelButton(locale, m.HouseholdID, d.token, askShoppingAmount)),
	}}
}

// shoppingClientID is the idempotency key of one purchase's draft: the same
// for every press of its «Saqlash», different for every draft.
func shoppingClientID(tg, hh, token, at int64) string {
	return uuidOf("rozgor/bot/v1:shopping:" + strconv.FormatInt(tg, 10) + ":" + strconv.FormatInt(hh, 10) + ":" +
		strconv.FormatInt(token, 10) + ":" + strconv.FormatInt(at, 10))
}

// answerShoppingAmount takes the total of a purchase's draft and shows the
// draft. The account: a cash/card word typed with the amount, else the one of
// the member's last purchase from the list, else the quick entry's rule; the
// category: the last purchase's, else food, else the user picks one.
func (c *Money) answerShoppingAmount(ctx context.Context, u BotUser, m Membership, in Incoming, d dialog, locale string) (reply, error) {
	dr, perr := quickentry.Parse(in.Text)
	switch {
	case perr != nil:
		return c.stillOpen(locale, d, T(locale, msgAnswerBadAmount)), nil
	case dr.Note != "":
		return c.stillOpen(locale, d, T(locale, msgAnswerExtraWords, esc(clip(dr.Note, 40)))), nil
	}
	draft, ok := c.Drafts.Get(in.From.ID, d.hh, d.target)
	if !ok || draft.kind != draftShopping || draft.savedTx != 0 {
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: T(locale, msgDraftGone)}, nil
	}
	list, err := c.Shopping.List(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	var lastErr error
	acc, pick := pickAccount(accs, m.MemberID, m.BaseCurrency, dr.Currency, dr.Account, func() (int64, bool) {
		if lr := list.LastRecord; lr != nil {
			if a := accountByID(usableAccounts(accs, m.MemberID, dr.Currency), lr.AccountID); a != nil &&
				(dr.Currency != "" || a.Currency == m.BaseCurrency) {
				return a.ID, true
			}
		}
		id, ok, err := c.Data.LastBotAccount(ctx, u.ID, m.HouseholdID, m.MemberID)
		lastErr = err
		return id, ok && err == nil
	})
	switch {
	case lastErr != nil:
		return internalReply(locale), lastErr
	case pick == pickNoCurrency:
		// Another currency may still be typed: the question stays.
		cur := currencyLabel(locale, dr.Currency)
		return c.stillOpen(locale, d, T(locale, msgNoCurrencyAccount, esc(m.HouseholdName), cur, cur)), nil
	case pick == pickNone:
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: T(locale, msgNoAccount, esc(m.HouseholdName)), HTML: true}, nil
	}
	draft.amount, draft.accountID, draft.currency = dr.Amount, acc.ID, acc.Currency
	draft.categoryID = 0
	if lr := list.LastRecord; lr != nil {
		if cc := categoryByID(cats, lr.CategoryID); cc != nil && cc.Kind == ledger.TypeExpense && !cc.Archived {
			draft.categoryID = cc.ID
		}
	}
	if draft.categoryID == 0 {
		if cc := categoryByKey(cats, ledger.TypeExpense, "food"); cc != nil {
			draft.categoryID = cc.ID
		}
	}
	if dr.DaysAgo > 0 {
		at := c.now().In(location(m.Timezone)).AddDate(0, 0, -dr.DaysAgo)
		draft.occurredAt = &at
	}
	if !c.Drafts.Put(in.From.ID, draft) {
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: T(locale, msgDraftGone)}, nil
	}
	c.Dialogs.Clear(in.From.ID)
	v := c.draftView(locale, m, draft, accs, cats)
	v.ReplyTo = in.MessageID
	return v, nil
}

// saveShopping records a purchase's draft through the list service, as the
// user: one expense, its items done with it. The draft stays (savedTx) until
// it expires, so a second press shows the recorded expense; two presses at
// once share the draft's key and record once. An item no longer on the list
// (recorded, cleared or deleted by someone meanwhile) records nothing: the
// list is drawn again. One unmarked meanwhile is still recorded — the user
// says it was bought, and the service marks it bought by them.
func (c *Money) saveShopping(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, accs []ledger.Account, cats []ledger.Category, locale string) (callbackResult, error) {
	if !draftCategoryOK(d, cats) {
		d.categoryID = 0
		c.Drafts.Put(tg, d)
		v := c.draftView(locale, m, d, accs, cats)
		return callbackResult{Toast: T(locale, msgShopPickCategory), Edit: &v}, nil
	}
	in := shopping.RecordInput{
		ItemIDs: d.listItems, AmountMinor: d.amount, AccountID: d.accountID, CategoryID: d.categoryID,
		ClientID: d.clientID, Source: ledger.SourceBot,
	}
	if d.occurredAt != nil && !d.occurredAt.After(c.now()) {
		at := *d.occurredAt
		in.OccurredAt = &at
	}
	tx, created, err := c.Shopping.Record(ctx, u.ID, m.HouseholdID, in)
	var ic *access.ItemsChangedError
	var ve *access.ValidationError
	switch {
	case errors.As(err, &ic):
		c.Drafts.Close(tg, d.token)
		v, err := c.shoppingView(ctx, u, m, false, T(locale, msgShopRecordChanged), locale)
		return callbackResult{Toast: T(locale, msgShopChanged), Edit: &v}, err
	case errors.As(err, &ve), errors.Is(err, access.ErrConflict):
		// An account or category that cannot take it now, or the draft's key
		// used for a different expense: nothing was written.
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	case err != nil:
		return callbackResult{}, err
	}
	d.savedTx = tx.ID
	c.Drafts.Put(tg, d)
	lead, toast := T(locale, msgShopRecorded, len(d.listItems)), T(locale, msgDraftSavedToast)
	if !created {
		lead, toast = T(locale, msgShopAlready), T(locale, msgShopAlready)
	}
	v, err := c.view(ctx, u, m.HouseholdID, tx, locale)
	if err != nil {
		return callbackResult{}, err
	}
	v.Text = esc(lead) + "\n\n" + v.Text
	return callbackResult{Toast: toast, Edit: &v}, nil
}
