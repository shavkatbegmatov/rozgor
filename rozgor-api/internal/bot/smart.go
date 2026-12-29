package bot

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/receiptfetch"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// ── Aqlli kiritish (6-bosqich) ──────────────────────────────────────────────
//
// A bank notification (an SMS pasted, or a bank bot's message forwarded) or a
// fiscal receipt's QR link becomes a draft: the bot shows what it understood
// and records nothing until "Saqlash". The draft (smartDraft) keeps only the
// parsed fields — a bank message's in bot_drafts (draft_store.go), a
// receipt's in memory; the message's text is never stored, logged or put
// into an error. What reaches the ledger is the amount, the account, the
// category (or a transfer's other account: bank_moves.go), the time, the
// merchant as the note and the content-derived clientId / receiptRef.

// Smart is the part of ledger.Service that reads drafts (6-bosqich). It runs
// as the user (a child: its own wallet), like Ledger.
type Smart interface {
	DraftBankMessage(ctx context.Context, userID, householdID int64, text string) (ledger.BankDraft, error)
	DraftBankPDF(ctx context.Context, userID, householdID int64, pdf []byte) (ledger.BankDraft, error)
	// Entries that may be the drafted operations, written since (0: none).
	PossibleDuplicates(ctx context.Context, userID, householdID int64, qs []ledger.DuplicateQuery) ([]int64, error)
	DraftReceipt(ctx context.Context, userID, householdID int64, text string) (ledger.ReceiptDraft, error)
	// Chekdagi mahsulotlar: the receipt's total and lines from the tax
	// system, only when the user presses the button (ReceiptFetchEnabled).
	ReceiptFetchEnabled() bool
	FetchReceipt(ctx context.Context, userID, householdID int64, ref string) (ledger.ReceiptContent, error)
}

var _ Smart = (*ledger.Service)(nil)

// Callback data of the draft buttons (the strict "<op>:<decimal>…" format of
// parseAction). <draft> is the draft's random token (1..999 999 999), so the
// longest value, "sb:" with a 19-digit household, a 9-digit token and a
// 19-digit account, is 52 bytes.
//
//	"ss:<household>:<draft>"            save
//	"sd:<household>:<draft>:<tx>"       save although entry tx looks like the same operation
//	"sw:<household>:<draft>"            show that entry
//	"sv:<household>:<draft>"            back to the draft
//	"sc:<household>:<draft>:<page>"     category picker, page n (0-based)
//	"sk:<household>:<draft>:<category>" set the category
//	"sa:<household>:<draft>"            account picker
//	"sb:<household>:<draft>:<account>"  set the account
//	"sp:<household>:<draft>"            picker of a transfer's other account
//	"st:<household>:<draft>:<account>"  make it a transfer with that account (0: an ordinary entry)
//	"sm:<household>:<draft>:<account>"  save the transfer with that account
//	"sx:<household>:<draft>"            cancel (nothing is written)
//	"sf:<household>:<draft>"            a receipt's total and lines from the tax system
//
// A draft is found only among the pressing user's own drafts, by token and
// household together, so a forged or foreign token is "gone". A
// category or account id is accepted only from what the pressing user sees
// (ListCategories / ListAccounts as that user, an account further limited to
// their own and the shared ones in the draft's currency — a child's only to
// its own wallet); the ledger checks the same again when saving.
const (
	cbDraftSave           = "ss"
	cbDraftView           = "sv"
	cbDraftCats           = "sc"
	cbDraftSetCat         = "sk"
	cbDraftAccs           = "sa"
	cbDraftSetAcc         = "sb"
	cbDraftCashbackAccs   = "sq"
	cbDraftSetCashbackAcc = "sr"
	cbDraftCancel         = "sx"
	cbDraftFetch          = "sf"
	cbDraftSaveAnyway     = "sd" // its argument is the similar entry the draft was shown with
	cbDraftSimilar        = "sw"
	cbDraftMoves          = "sp"
	cbDraftSetMove        = "st"
	cbDraftSaveMove       = "sm" // its argument is the other account the draft was shown with
	draftMaxAccBtn        = 10
)

func init() {
	for op, n := range map[string]int{
		cbDraftSave: 2, cbDraftView: 2, cbDraftCats: 3, cbDraftSetCat: 3, cbDraftAccs: 2, cbDraftSetAcc: 3,
		cbDraftCashbackAccs: 2, cbDraftSetCashbackAcc: 3, cbDraftCancel: 2, cbDraftFetch: 2,
		cbDraftSaveAnyway: 3, cbDraftSimilar: 2, cbDraftMoves: 2, cbDraftSetMove: 3, cbDraftSaveMove: 3,
	} {
		fieldCount[op] = n
	}
}

func isDraftOp(op string) bool {
	switch op {
	case cbDraftSave, cbDraftView, cbDraftCats, cbDraftSetCat, cbDraftAccs, cbDraftSetAcc,
		cbDraftCashbackAccs, cbDraftSetCashbackAcc, cbDraftCancel, cbDraftFetch, cbDraftSaveAnyway, cbDraftSimilar,
		cbDraftMoves, cbDraftSetMove, cbDraftSaveMove:
		return true
	}
	return false
}

// ── Recognition ─────────────────────────────────────────────────────────────

// What makes a text look like a bank notification even when ParseBank cannot
// read it: a masked card number ("*1234", "8600 **** 1234", "xx1234"), a
// balance word, or a bank bot's line markers. Words a quick entry uses
// ("karta", "humo", "uzcard") are deliberately not signals.
var (
	cardMaskRe   = regexp.MustCompile(`(?:[*•●∗]+ ?\d{4}(?:\D|$))|(?:\d{4} ?[*•●∗]{2,})|(?:[xX]{2,}\d{4}(?:\D|$))`)
	balanceWords = []string{"balans", "ostatok", "qoldiq", "dostupn", "balance", "available"}
	bankEmoji    = []string{"💳", "💰", "🕓", "🕒", "📍", "💸"}
)

// bankLike reports whether text carries a bank signal of its own.
func bankLike(text string) bool {
	if cardMaskRe.MatchString(text) {
		return true
	}
	for _, e := range bankEmoji {
		if strings.Contains(text, e) {
			return true
		}
	}
	for _, w := range strings.Fields(quickentry.Normalize(text)) {
		for _, b := range balanceWords {
			if strings.HasPrefix(w, b) {
				return true
			}
		}
	}
	return false
}

// smartKind classifies a private text message.
type smartKind uint8

const (
	smartNone              smartKind = iota // not ours: quick entry goes on
	smartBank                               // a bank notification ParseBank reads
	smartBankUnreadable                     // looks like one, cannot be read
	smartBalances                           // a bank's list of card balances (bank_lists.go)
	smartReceipt                            // a fiscal receipt link
	smartReceiptUnreadable                  // an ofd.soliq.uz link that is not a receipt
	smartLinkOnly                           // only a link (not a receipt): never an entry
)

// classifySmart decides whether a message is a bank notification or a
// receipt rather than a quick entry. A text ParseBank reads counts as a bank
// message only with a sign a typed entry does not have: a card, a balance, a
// date, a bank marker, or the message was forwarded. Without one ("xarid
// 50000 soʻm") it stays a quick entry. A receipt is exactly what
// smartentry.ParseReceipt accepts (https://ofd.soliq.uz only); any other text
// naming that host is refused rather than recorded as an entry.
func classifySmart(text string, forwarded bool) smartKind {
	if utf8.RuneCountInString(text) > smartentry.MaxBankText {
		return smartNone
	}
	if _, ok := smartentry.ParseReceipt(text); ok {
		return smartReceipt
	}
	if strings.Contains(strings.ToLower(text), smartentry.ReceiptHost) {
		return smartReceiptUnreadable
	}
	if linkOnly(text) {
		return smartLinkOnly
	}
	b, ok := smartentry.ParseBank(text, nil)
	like := bankLike(text)
	switch {
	case ok && (b.CardLast4 != "" || b.BalanceAfterMinor != nil || b.OccurredAt != nil || forwarded || like):
		return smartBank
	case !ok && like:
		if _, ok := smartentry.ParseBalances(text); ok {
			return smartBalances
		}
		return smartBankUnreadable
	}
	return smartNone
}

// smart handles a bank message or a receipt; handled is false for any other
// text (quick entry goes on).
func (c *Money) smart(ctx context.Context, in Incoming, text, locale string) (rep reply, handled bool, err error) {
	if c.Smart == nil && linkOnly(text) {
		return reply{Text: T(locale, msgLinkNotEntry), ReplyTo: in.MessageID}, true, nil // a link is never an entry
	}
	if c.Smart == nil {
		return reply{}, false, nil
	}
	kind := classifySmart(text, in.Forwarded)
	switch kind {
	case smartNone:
		return reply{}, false, nil
	case smartBankUnreadable:
		return reply{Text: T(locale, msgBankUnreadable), HTML: true, ReplyTo: in.MessageID}, true, nil
	case smartLinkOnly:
		return reply{Text: T(locale, msgLinkNotEntry), ReplyTo: in.MessageID}, true, nil
	case smartReceiptUnreadable:
		return reply{Text: T(locale, msgReceiptUnreadable), HTML: true, ReplyTo: in.MessageID}, true, nil
	}
	if !c.Limit.Allow(in.From.ID) {
		return reply{Text: T(locale, msgRateLimited)}, true, nil
	}
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	m, rep, ok, err := c.household(ctx, u, locale, in.MessageID)
	if !ok {
		return rep, true, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) {
		return roleRefusal(locale, m, msgForbiddenWrite), true, nil
	}
	// A forwarded bank message waits for the rest of its forward
	// (bank_collect.go): no reply now, the burst is answered as one.
	collect := func(f func(*burst)) bool {
		return in.Forwarded && c.Collect.Add(in.From.ID, m.HouseholdID, in.ChatID, locale, f)
	}
	switch kind {
	case smartReceipt:
		rep, err = c.receiptDraft(ctx, u, m, in, text, locale)
	case smartBalances:
		cards, _ := smartentry.ParseBalances(text)
		if collect(func(b *burst) { b.balances, b.balAt, b.balMsg = cards, in.ForwardedAt, in.MessageID }) {
			return reply{}, true, nil
		}
		rep, err = c.balancesReply(ctx, u, m, in.From.ID, cards, in.ForwardedAt, locale)
	default:
		it, lists, r, ok, rerr := c.readBank(ctx, u, m, text, locale)
		rep, err = r, rerr
		if !ok {
			break
		}
		it.msgID = in.MessageID
		if collect(func(b *burst) {
			if len(b.items) == maxBurstItems {
				b.dropped++
				return
			}
			b.items = append(b.items, it)
		}) {
			return reply{}, true, nil
		}
		rep, err = c.showItem(ctx, u, m, in.From.ID, it, lists, locale)
	}
	if rep.ReplyTo == 0 {
		rep.ReplyTo = in.MessageID
	}
	return rep, true, err
}

// smartError maps a draft service error: an unreadable text, a refusal or
// the usual ledger texts. The error returned for logging never carries the
// message text (the ledger's errors do not).
func smartError(locale string, err error, unreadable string) (reply, error) {
	var ve *access.ValidationError
	if errors.As(err, &ve) {
		return reply{Text: T(locale, unreadable), HTML: true}, nil
	}
	return ledgerErrorReply(locale, err)
}

// ── Bank message ────────────────────────────────────────────────────────────

// bankLists are the accounts and categories a bank message was read with.
type bankLists struct {
	accs []ledger.Account
	cats []ledger.Category
}

// smartPDF reads a PDF bank receipt into a draft or duplicate view.
func (c *Money) smartPDF(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	if c.Smart == nil {
		return reply{}, false, nil
	}
	if !c.Limit.Allow(in.From.ID) {
		return reply{Text: T(locale, msgRateLimited), ReplyTo: in.MessageID}, true, nil
	}
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	m, rep, ok, err := c.household(ctx, u, locale, in.MessageID)
	if !ok {
		return rep, true, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) {
		return roleRefusal(locale, m, msgForbiddenWrite), true, nil
	}
	d, derr := c.Smart.DraftBankPDF(ctx, u.ID, m.HouseholdID, in.PDF)
	it, lists, rep, ok, err := c.buildBankDraft(ctx, u, m, d, derr, msgPDFUnreadable, locale)
	if !ok {
		if rep.ReplyTo == 0 {
			rep.ReplyTo = in.MessageID
		}
		return rep, true, err
	}
	rep, err = c.showItem(ctx, u, m, in.From.ID, it, lists, locale)
	if rep.ReplyTo == 0 {
		rep.ReplyTo = in.MessageID
	}
	return rep, true, err
}

// PushBankDraft shows a bank notification received via POST /api/v1/ingest/bank
// (already parsed into d, no raw text) with send, as an interactive draft. A
// draft that could not be sent is closed: its message comes again, and drafts
// nobody has seen must not push out the ones that wait to be saved.
func (c *Money) PushBankDraft(ctx context.Context, tgID, userID, hh int64, locale string, d ledger.BankDraft, send func(reply) error) (bool, error) {
	if c.Smart == nil || c.Drafts == nil || tgID == 0 {
		return false, nil
	}
	m, err := c.membership(ctx, userID, hh)
	if errors.Is(err, access.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) {
		return false, nil
	}
	if locale == "" {
		locale = defaultLocale
	}
	u := BotUser{ID: userID, Locale: locale}
	it, lists, rep, ok, err := c.buildBankDraft(ctx, u, m, d, nil, msgBankUnreadable, locale)
	if err != nil {
		return false, err
	}
	var open smartDraft
	switch {
	case !ok:
	case it.tx != 0:
		rep, err = c.alreadyRecorded(ctx, u, m.HouseholdID, it.tx, T(locale, it.draft.alreadyKey()), locale)
	default:
		if it.draft, err = c.suggestMove(ctx, u, m, it.draft, lists.accs); err != nil {
			return false, err
		}
		if open, ok, err = c.openDraftOf(ctx, u, tgID, it.draft); err == nil && ok {
			rep = c.draftView(locale, m, open, lists.accs, lists.cats)
		} else if err == nil {
			rep = reply{Text: T(locale, msgDraftFull)}
		}
	}
	if err != nil {
		return false, err
	}
	if err := send(rep); err != nil {
		if open.token != 0 {
			cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = c.closeDraft(cctx, u, tgID, open) // else it is purged later
		}
		return false, err
	}
	return true, nil
}

// readBank reads a bank message into a list item: its draft with the
// account and category guessed, or, when the message was recorded already,
// that transaction (tx; nothing is guessed then). ok false: rep says why it
// cannot become a draft.
func (c *Money) readBank(ctx context.Context, u BotUser, m Membership, text, locale string) (it batchItem, l bankLists, rep reply, ok bool, err error) {
	d, err := c.Smart.DraftBankMessage(ctx, u.ID, m.HouseholdID, text)
	return c.buildBankDraft(ctx, u, m, d, err, msgBankUnreadable, locale)
}

func (c *Money) buildBankDraft(ctx context.Context, u BotUser, m Membership, d ledger.BankDraft, parseErr error, unreadableKey, locale string) (it batchItem, l bankLists, rep reply, ok bool, err error) {
	if parseErr != nil {
		rep, err = smartError(locale, parseErr, unreadableKey)
		return it, l, rep, false, err
	}
	draft := smartDraft{
		kind: draftBank, hh: m.HouseholdID, typ: d.Type, amount: d.AmountMinor, currency: d.Currency,
		occurredAt: d.OccurredAt, balanceAfter: d.BalanceAfterMinor, suggestedTransfer: d.SuggestedTransfer,
		assumed: d.DirectionAssumed, clientID: d.ClientID,
	}
	if d.OccurredAt == nil {
		at := c.now()
		draft.arrived = &at
	}
	if d.CashbackMinor != nil && *d.CashbackMinor > 0 && d.Type == ledger.TypeExpense && m.Role != access.RoleChild {
		draft.cashback = *d.CashbackMinor
	}
	if d.PossibleDuplicateID != nil {
		draft.possibleDupID = *d.PossibleDuplicateID
	}
	if d.CardLast4 != nil {
		draft.card = *d.CardLast4
	}
	if d.Merchant != nil {
		draft.merchant = cleanNote(*d.Merchant)
	}
	if d.ExistingTransactionID != nil {
		return batchItem{draft: draft, tx: *d.ExistingTransactionID}, l, reply{}, true, nil
	}
	if l.accs, err = c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false); err != nil {
		rep, err = ledgerErrorReply(locale, err)
		return it, l, rep, false, err
	}
	options := usableAccounts(l.accs, m.MemberID, d.Currency)
	if len(options) == 0 {
		return it, l, noDraftAccount(locale, m, d.Currency), false, nil
	}
	if l.cats, err = c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, false); err != nil {
		rep, err = ledgerErrorReply(locale, err)
		return it, l, rep, false, err
	}
	switch {
	case d.AccountID != nil && accountByID(options, *d.AccountID) != nil:
		draft.accountID = *d.AccountID
	case len(options) == 1:
		draft.accountID = options[0].ID
	}
	if draft.cashback > 0 {
		draft.cashbackAccountID = suggestCashbackAccount(options)
	}
	if d.CategoryID != nil && m.Role != access.RoleChild {
		if cc := categoryByID(l.cats, *d.CategoryID); cc != nil && cc.Kind == d.Type && !cc.Archived {
			draft.categoryID = cc.ID
			switch src := *d.CategorySource; src {
			case ledger.CategorySourcePhrase:
				draft.learned = true
			default:
				draft.catFrom = src
			}
		}
	}
	if d.RuleTransferAccountID != nil {
		draft.ruleTransfer = *d.RuleTransferAccountID
	}
	if draft.categoryID == 0 {
		draft.categoryID = guessCategory(l.cats, d.Type, draft.merchant)
	}
	return batchItem{draft: draft}, l, reply{}, true, nil
}

func suggestCashbackAccount(options []ledger.Account) int64 {
	var fallback int64
	for _, a := range options {
		low := strings.ToLower(a.Name)
		if !strings.Contains(low, "keshbek") && !strings.Contains(low, "cashback") && !strings.Contains(low, "кешбэк") {
			continue
		}
		if a.Type == "ewallet" {
			return a.ID
		}
		if fallback == 0 {
			fallback = a.ID
		}
	}
	return fallback
}

// showItem answers one bank message or one typed line of a list: the
// transaction it recorded already, or its draft (l: the lists it was read
// with; empty: listed anew).
func (c *Money) showItem(ctx context.Context, u BotUser, m Membership, tg int64, it batchItem, l bankLists, locale string) (reply, error) {
	if it.tx != 0 {
		return c.alreadyRecorded(ctx, u, m.HouseholdID, it.tx, T(locale, it.draft.alreadyKey()), locale)
	}
	var err error
	if l.accs == nil {
		if l.accs, err = c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false); err != nil {
			return ledgerErrorReply(locale, err)
		}
	}
	if len(usableAccounts(l.accs, m.MemberID, it.draft.currency)) == 0 {
		return noDraftAccount(locale, m, it.draft.currency), nil
	}
	if l.cats == nil {
		if l.cats, err = c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, false); err != nil {
			return ledgerErrorReply(locale, err)
		}
	}
	if it.draft, err = c.suggestMove(ctx, u, m, it.draft, l.accs); err != nil {
		return internalReply(locale), err
	}
	return c.openDraft(ctx, u, m, tg, it.draft, l.accs, l.cats, locale)
}

// guessCategory is the built-in keyword table's suggestion for a merchant
// ("KORZINKA" → food), 0 when there is none of that kind.
func guessCategory(cats []ledger.Category, kind, merchant string) int64 {
	words := strings.Fields(quickentry.Normalize(merchant))
	try := func(phrase string) int64 {
		key, ok := quickentry.CategoryFor(phrase)
		if !ok || quickentry.IsIncomeCategory(key) != (kind == ledger.TypeIncome) {
			return 0
		}
		if cc := categoryByKey(cats, kind, key); cc != nil && !isCatchAll(*cc) {
			return cc.ID
		}
		return 0
	}
	for i := range words {
		if i+1 < len(words) {
			if id := try(words[i] + " " + words[i+1]); id != 0 {
				return id
			}
		}
		if id := try(words[i]); id != 0 {
			return id
		}
	}
	return 0
}

func noDraftAccount(locale string, m Membership, currency string) reply {
	if m.Role == access.RoleChild {
		return reply{Text: T(locale, msgChildNoAccount)}
	}
	return reply{Text: T(locale, msgBankNoAccount, esc(m.HouseholdName), currencyLabel(locale, currency)), HTML: true}
}

// alreadyRecorded describes the transaction a repeated message or receipt
// recorded, with its usual correction buttons.
func (c *Money) alreadyRecorded(ctx context.Context, u BotUser, hh, txID int64, lead, locale string) (reply, error) {
	tx, err := c.Ledger.GetTransaction(ctx, u.ID, hh, txID)
	if err != nil {
		if errors.Is(err, access.ErrNotFound) || errors.Is(err, access.ErrForbidden) {
			return reply{Text: lead}, nil
		}
		return ledgerErrorReply(locale, err)
	}
	v, err := c.view(ctx, u, hh, tx, locale)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	v.Text = esc(lead) + "\n\n" + v.Text
	return v, nil
}

// ── Receipt ─────────────────────────────────────────────────────────────────

func (c *Money) receiptDraft(ctx context.Context, u BotUser, m Membership, in Incoming, text, locale string) (reply, error) {
	d, err := c.Smart.DraftReceipt(ctx, u.ID, m.HouseholdID, text)
	if err != nil {
		return smartError(locale, err, msgReceiptUnreadable)
	}
	if d.Duplicate {
		if d.ExistingTransactionID != nil {
			return c.alreadyRecorded(ctx, u, m.HouseholdID, *d.ExistingTransactionID, T(locale, msgReceiptAlready), locale)
		}
		return reply{Text: T(locale, msgReceiptAlreadyElse)}, nil
	}
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	options := usableAccounts(accs, m.MemberID, d.Currency)
	if len(options) == 0 {
		return noDraftAccount(locale, m, d.Currency), nil
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	at := d.OccurredAt
	draft := smartDraft{
		kind: draftReceipt, hh: m.HouseholdID, typ: ledger.TypeExpense, currency: d.Currency, // no amount: the QR code has none
		occurredAt: &at, receiptRef: d.ReceiptRef, url: d.URL,
	}
	if len(options) == 1 {
		draft.accountID = options[0].ID
	} else {
		// The account last used through the bot, when it fits; else ask.
		id, ok, err := c.Data.LastBotAccount(ctx, u.ID, m.HouseholdID, m.MemberID)
		if err != nil {
			return internalReply(locale), err
		}
		if ok && accountByID(options, id) != nil {
			draft.accountID = id
		}
	}
	if draft.categoryID, err = c.receiptCategory(ctx, u, m, cats); err != nil {
		return internalReply(locale), err
	}
	return c.askReceiptSum(in.From.ID, m, draft, locale), nil
}

// receiptCategory suggests a receipt's category: the one of the member's
// last receipt, else food (most receipts are from shops), else none.
func (c *Money) receiptCategory(ctx context.Context, u BotUser, m Membership, cats []ledger.Category) (int64, error) {
	page, err := c.Ledger.ListTransactions(ctx, u.ID, m.HouseholdID, ledger.Filter{Type: ledger.TypeExpense, MemberID: m.MemberID, Limit: 50})
	if err != nil {
		return 0, err
	}
	for _, t := range page.Items {
		if t.ReceiptRef != nil && t.CategoryID != nil {
			if cc := categoryByID(cats, *t.CategoryID); cc != nil && cc.Kind == ledger.TypeExpense && !cc.Archived {
				return cc.ID, nil
			}
		}
	}
	if cc := categoryByKey(cats, ledger.TypeExpense, "food"); cc != nil {
		return cc.ID, nil
	}
	return 0, nil
}

// ── The draft ───────────────────────────────────────────────────────────────

func (c *Money) openDraft(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, accs []ledger.Account, cats []ledger.Category, locale string) (reply, error) {
	d, ok, err := c.openDraftOf(ctx, u, tg, d)
	if err != nil {
		return internalReply(locale), err
	}
	if !ok {
		return reply{Text: T(locale, msgDraftFull)}, nil
	}
	return c.draftView(locale, m, d, accs, cats), nil
}

// draftView describes a draft with its buttons. Without an account the
// accounts to choose from are the buttons, and there is no "Saqlash" yet.
func (c *Money) draftView(locale string, m Membership, d smartDraft, accs []ledger.Account, cats []ledger.Category) reply {
	loc := location(m.Timezone)
	now := c.now().In(loc)
	title := msgBankTitle
	switch d.kind {
	case draftReceipt:
		title = msgReceiptTitle
	case draftTyped:
		title = msgTypedTitle
	case draftShopping:
		title = msgShopDraftTitle
	}
	acc := accountByID(accs, d.accountID)
	move := d.otherSide(accs) // a transfer: both accounts instead of the card, the account and the category
	amountKey := msgDraftExpense
	switch {
	case move != nil:
		amountKey = msgDraftMove
	case d.typ == ledger.TypeIncome:
		amountKey = msgDraftIncome
	}
	lines := []string{T(locale, title, esc(m.HouseholdName)), "", T(locale, amountKey, esc(money(locale, d.amount, d.currency)))}
	if d.assumed {
		lines = append(lines, T(locale, msgDraftAssumed))
	}
	if d.kind == draftTyped && d.small {
		lines = append(lines, T(locale, msgTypedSmall, esc(money(locale, d.amount, d.currency)), esc(money(locale, d.amount*slipFactor, d.currency))))
	}
	switch {
	case move != nil:
		from, to := d.way(accs, move)
		lines = append(lines, T(locale, msgDraftMoveWay, esc(from), esc(to)))
	case d.card != "" && acc != nil:
		lines = append(lines, T(locale, msgDraftCardAccount, esc(d.card), esc(accountName(*acc))))
	case d.card != "":
		lines = append(lines, T(locale, msgDraftCardChoose, esc(d.card)))
	case acc != nil:
		lines = append(lines, T(locale, msgDraftAccount, esc(accountName(*acc))))
	default:
		lines = append(lines, T(locale, msgDraftChooseAccount))
	}
	switch {
	case d.kind == draftTyped && d.note != "":
		lines = append(lines, T(locale, msgLineNote, esc(clip(d.note, 100))))
	case d.merchant != "":
		lines = append(lines, T(locale, msgDraftMerchant, esc(clip(d.merchant, 100))))
	case d.shop != "":
		lines = append(lines, T(locale, msgDraftMerchant, esc(clip(d.shop, 100))))
	}
	if len(d.items) > 0 {
		lines = append(lines, T(locale, msgDraftItems, len(d.items)))
	}
	if d.kind == draftShopping {
		lines = append(lines, T(locale, msgShopDraftItems, len(d.listTitles), esc(titleList(d.listTitles))))
	}
	// A purchase from the shopping list has no catch-all: its category is chosen.
	needCat := d.kind == draftShopping && !draftCategoryOK(d, cats)
	switch cc := categoryByID(cats, d.categoryID); {
	case move != nil:
	case needCat:
		lines = append(lines, T(locale, msgShopDraftNoCategory))
	case cc != nil && d.learned:
		lines = append(lines, T(locale, msgDraftCategoryLearn, esc(cc.Name)))
	case cc != nil && d.catFrom == ledger.CategorySourceRule:
		lines = append(lines, T(locale, msgDraftCategoryRule, esc(cc.Name)))
	case cc != nil && d.catFrom == ledger.CategorySourceHistory:
		lines = append(lines, T(locale, msgDraftCategoryUsual, esc(cc.Name)))
	case cc != nil:
		lines = append(lines, T(locale, msgDraftCategory, esc(cc.Name)))
	default:
		name := ""
		if fb := fallbackCategory(cats, d.typ); fb != nil {
			name = fb.Name
		}
		lines = append(lines, T(locale, msgDraftCategoryNone, esc(name)))
	}
	// A typed line's utility link holds while the category allows it.
	if l := d.linkFor(itemCategory(d, cats)); l != nil {
		lines = append(lines, T(locale, msgTypedLink, esc(l.Name)))
	}
	if at := d.shownAt(now); at != nil {
		t := at.In(loc)
		lines = append(lines, T(locale, msgDraftTime, dayLabel(locale, t, now)+", "+t.Format("15:04")))
	}
	canMove := len(partners(d, m, accs)) > 0
	switch to := d.transferBy(accs); {
	case move != nil && d.moveBy == moveRule:
		lines = append(lines, T(locale, msgDraftMoveRule))
	case move != nil && d.moveBy == moveHalf:
		lines = append(lines, T(locale, msgDraftMoveHalf, esc(accountName(*move))))
	case move != nil:
	case to != nil && canMove:
		key := msgDraftRuleMoveOut
		if d.typ == ledger.TypeIncome {
			key = msgDraftRuleMoveIn
		}
		lines = append(lines, T(locale, key, esc(accountName(*to))))
	case d.suggestedTransfer && canMove && d.moveBy != moveNot:
		lines = append(lines, T(locale, msgDraftP2PHint))
	}
	if move != nil && d.asks != "" {
		lines = append(lines, T(locale, msgDraftMoveAsks, esc(d.asks)))
	}
	cashback := d.cashback > 0 && d.typ == ledger.TypeExpense && move == nil
	if cashback {
		dest := T(locale, msgDraftCashbackSkip)
		if cbAcc := accountByID(accs, d.cashbackAccountID); cbAcc != nil {
			dest = accountName(*cbAcc)
		}
		lines = append(lines, T(locale, msgDraftCashback, esc(money(locale, d.cashback, d.currency)), esc(dest)))
	}
	if d.possibleDupID != 0 {
		lines = append(lines, T(locale, msgDraftPossibleDup))
	}
	lines = append(lines, "")
	hint := msgDraftHint
	save := models.InlineKeyboardButton{Text: T(locale, msgBtnSave), CallbackData: cbData(cbDraftSave, d.hh, d.token)}
	if move != nil {
		save.CallbackData = cbData(cbDraftSaveMove, d.hh, d.token, move.ID)
	}
	var rows [][]models.InlineKeyboardButton
	if d.possibleDupID != 0 {
		hint = msgDraftHintDup
		save = models.InlineKeyboardButton{Text: T(locale, msgBtnSaveAnyway), CallbackData: cbData(cbDraftSaveAnyway, d.hh, d.token, d.possibleDupID)}
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnDraftSimilar), CallbackData: cbData(cbDraftSimilar, d.hh, d.token)}})
	}
	switch {
	case move != nil:
		lines = append(lines, T(locale, hint))
		rows = append(rows, []models.InlineKeyboardButton{save})
		rows = append(rows, d.moveRows(locale)...)
	case acc != nil && d.amount > 0 && needCat:
		lines = append(lines, T(locale, msgShopDraftHintCategory))
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: T(locale, msgBtnDraftCategory), CallbackData: cbData(cbDraftCats, d.hh, d.token, 0)},
			{Text: T(locale, msgBtnDraftAccount), CallbackData: cbData(cbDraftAccs, d.hh, d.token)},
		})
	case acc != nil && d.amount > 0:
		lines = append(lines, T(locale, hint))
		rows = append(rows, []models.InlineKeyboardButton{save})
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: T(locale, msgBtnDraftCategory), CallbackData: cbData(cbDraftCats, d.hh, d.token, 0)},
			{Text: T(locale, msgBtnDraftAccount), CallbackData: cbData(cbDraftAccs, d.hh, d.token)},
		})
		if canMove {
			rows = append(rows, []models.InlineKeyboardButton{button(T(locale, msgBtnDraftMove), cbData(cbDraftMoves, d.hh, d.token))})
		}
	default:
		lines = append(lines, T(locale, msgDraftHintAccount))
		rows = append(rows, draftAccountRows(d, usableAccounts(accs, m.MemberID, d.currency))...)
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnDraftCategory), CallbackData: cbData(cbDraftCats, d.hh, d.token, 0)}})
	}
	if cashback && m.Role != access.RoleChild {
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnDraftCashback), CallbackData: cbData(cbDraftCashbackAccs, d.hh, d.token)}})
	}
	last := []models.InlineKeyboardButton{{Text: T(locale, msgBtnDraftCancel), CallbackData: cbData(cbDraftCancel, d.hh, d.token)}}
	if d.url != "" {
		last = append(last, models.InlineKeyboardButton{Text: T(locale, msgBtnOpenReceipt), URL: d.url})
	}
	rows = append(rows, last)
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
}

// draftCategoryOK reports whether the draft's category is one of the active
// categories of its kind.
func draftCategoryOK(d smartDraft, cats []ledger.Category) bool {
	cc := categoryByID(cats, d.categoryID)
	return cc != nil && cc.Kind == d.typ && !cc.Archived
}

// draftAccountRows are one button per account (at most draftMaxAccBtn).
func draftAccountRows(d smartDraft, options []ledger.Account) [][]models.InlineKeyboardButton {
	var rows [][]models.InlineKeyboardButton
	for i, a := range options {
		if i == draftMaxAccBtn {
			break
		}
		label := accountName(a)
		if a.ID == d.accountID {
			label = "✅ " + label
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: cbData(cbDraftSetAcc, d.hh, d.token, a.ID)}})
	}
	return rows
}

// fallbackCategory is the catch-all of the kind (or its first category).
func fallbackCategory(cats []ledger.Category, kind string) *ledger.Category {
	other := sysOtherExpense
	if kind == ledger.TypeIncome {
		other = sysOtherIncome
	}
	if cc := categoryByKey(cats, kind, other); cc != nil {
		return cc
	}
	for i := range cats {
		if cats[i].Kind == kind && !cats[i].Archived {
			return &cats[i]
		}
	}
	return nil
}

// ── Draft buttons ───────────────────────────────────────────────────────────

// draftAction runs a draft button for the pressing Telegram user.
func (c *Money) draftAction(ctx context.Context, u BotUser, a action, cb Callback, locale string) (callbackResult, error) {
	gone := callbackResult{Toast: T(locale, msgDraftGone), Edit: &reply{Text: T(locale, msgDraftGone)}}
	d, ok, err := c.getDraft(ctx, u, cb.From.ID, a.hh, a.id)
	if err != nil {
		return callbackResult{}, err
	}
	// A secret is saved only sealed (secret.go), a list by its own buttons.
	if !ok || (d.kind != draftBank && d.kind != draftReceipt && d.kind != draftTyped && d.kind != draftShopping) {
		return gone, nil
	}
	m, err := c.membership(ctx, u.ID, a.hh)
	if errors.Is(err, access.ErrNotFound) {
		return gone, c.closeDraft(ctx, u, cb.From.ID, d)
	}
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) || (d.kind == draftShopping && !canWrite(m)) {
		return callbackResult{Toast: T(locale, msgForbiddenShort)}, nil
	}
	if d.kind == draftShopping && d.savedTx != 0 {
		// Saved already (a second press, or one of two at once that lost).
		v, err := c.alreadyRecorded(ctx, u, a.hh, d.savedTx, T(locale, msgShopAlready), locale)
		return callbackResult{Toast: T(locale, msgShopAlready), Edit: &v}, err
	}
	if a.op == cbDraftCancel {
		if err := c.closeDraft(ctx, u, cb.From.ID, d); err != nil {
			return callbackResult{}, err
		}
		return callbackResult{Toast: T(locale, msgDraftCancelToast), Edit: &reply{Text: T(locale, msgDraftCancelled)}}, nil
	}
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, a.hh, false)
	if err != nil {
		return callbackResult{}, err
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, a.hh, false)
	if err != nil {
		return callbackResult{}, err
	}
	options := usableAccounts(accs, m.MemberID, d.currency)
	if d.other != 0 && d.otherSide(accs) == nil {
		// The other account went away since: the draft reads as it came, and
		// a save button drawn for the transfer (below) does not write it so.
		d.other, d.otherBalance, d.moveBy = 0, nil, ""
		if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
			return gone, err
		}
	}
	if d.asks, err = c.askedAbout(ctx, u, m, d, accs); err != nil {
		return callbackResult{}, err
	}
	switch a.op {
	case cbDraftMoves:
		accounts := partners(d, m, accs)
		if len(accounts) == 0 {
			return callbackResult{Toast: T(locale, msgNoOtherAccount, currencyLabel(locale, d.currency))}, nil
		}
		owners, err := c.Data.Members(ctx, u.ID, a.hh)
		if err != nil {
			return callbackResult{}, err
		}
		v := movePicker(locale, m, d, accounts, owners)
		return callbackResult{Edit: &v}, nil

	case cbDraftSetMove:
		d, toast, ok, err := c.setMove(ctx, u, m, d, a.arg, accs, locale)
		if err != nil {
			return callbackResult{}, err
		}
		if !ok {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
			return gone, err
		}
		v := c.draftView(locale, m, d, accs, cats)
		return callbackResult{Toast: toast, Edit: &v}, nil

	case cbDraftView:
		v := c.draftView(locale, m, d, accs, cats)
		return callbackResult{Edit: &v}, nil

	case cbDraftCats:
		v := pickerReply(locale, d.typ, d.categoryID, cats, int(a.arg),
			func(id int64) string { return cbData(cbDraftSetCat, d.hh, d.token, id) },
			func(p int) string { return cbData(cbDraftCats, d.hh, d.token, int64(p)) },
			cbData(cbDraftView, d.hh, d.token))
		return callbackResult{Edit: &v}, nil

	case cbDraftSetCat:
		cat := categoryByID(cats, a.arg)
		if cat == nil || cat.Kind != d.typ || cat.Archived {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		d.categoryID, d.learned, d.catFrom, d.picked = cat.ID, false, "", true
		if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
			return gone, err
		}
		v := c.draftView(locale, m, d, accs, cats)
		return callbackResult{Toast: T(locale, msgCategoryChanged, cat.Name), Edit: &v}, nil

	case cbDraftAccs:
		if len(options) == 0 || (len(options) == 1 && options[0].ID == d.accountID) {
			return callbackResult{Toast: T(locale, msgNoOtherAccount, currencyLabel(locale, d.currency))}, nil
		}
		rows := draftAccountRows(d, options)
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBack), CallbackData: cbData(cbDraftView, d.hh, d.token)}})
		v := reply{Text: T(locale, msgPickAccount, currencyLabel(locale, d.currency)), Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
		return callbackResult{Edit: &v}, nil

	case cbDraftSetAcc:
		acc := accountByID(options, a.arg)
		if acc == nil {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		if acc.ID != d.accountID {
			d.ruleTransfer = 0 // a transfer rule speaks of one account's messages
			if d.other != 0 && (acc.ID == d.other || d.moveBy != movePicked) {
				d.other, d.otherBalance, d.moveBy = 0, nil, "" // so did what made it a transfer
			}
		}
		d.accountID = acc.ID
		if d.other != 0 {
			if d, err = c.reshaped(ctx, u, m, d, accs); err != nil {
				return callbackResult{}, err
			}
		}
		if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
			return gone, err
		}
		v := c.draftView(locale, m, d, accs, cats)
		return callbackResult{Toast: T(locale, msgAccountChanged, accountName(*acc)), Edit: &v}, nil

	case cbDraftCashbackAccs:
		if d.cashback <= 0 || d.typ != ledger.TypeExpense || m.Role == access.RoleChild {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		var rows [][]models.InlineKeyboardButton
		for i, acc := range options {
			if i == draftMaxAccBtn {
				break
			}
			label := accountName(acc)
			if acc.ID == d.cashbackAccountID {
				label = "✅ " + label
			}
			rows = append(rows, []models.InlineKeyboardButton{{Text: label, CallbackData: cbData(cbDraftSetCashbackAcc, d.hh, d.token, acc.ID)}})
		}
		skipLabel := T(locale, msgDraftCashbackSkip)
		if d.cashbackAccountID == 0 {
			skipLabel = "✅ " + skipLabel
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: skipLabel, CallbackData: cbData(cbDraftSetCashbackAcc, d.hh, d.token, 0)}})
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgBtnBack), CallbackData: cbData(cbDraftView, d.hh, d.token)}})
		v := reply{Text: T(locale, msgPickCashbackAcc, money(locale, d.cashback, d.currency)), Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
		return callbackResult{Edit: &v}, nil

	case cbDraftSetCashbackAcc:
		if d.cashback <= 0 || d.typ != ledger.TypeExpense || m.Role == access.RoleChild {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		var toast string
		if a.arg == 0 {
			d.cashbackAccountID = 0
			toast = T(locale, msgCashbackSkipped)
		} else {
			acc := accountByID(options, a.arg)
			if acc == nil {
				return callbackResult{Toast: T(locale, msgStaleButton)}, nil
			}
			d.cashbackAccountID = acc.ID
			toast = T(locale, msgCashbackAccChanged, accountName(*acc))
		}
		if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
			return gone, err
		}
		v := c.draftView(locale, m, d, accs, cats)
		return callbackResult{Toast: toast, Edit: &v}, nil

	case cbDraftFetch:
		if d.kind != draftReceipt || d.fetched {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		content, err := c.Smart.FetchReceipt(ctx, u.ID, a.hh, d.receiptRef)
		if err != nil {
			return receiptFetchFailed(locale, err)
		}
		d.fetched, d.amount = true, content.TotalMinor
		if smartentry.LinesFit(content.TotalMinor, content.ItemsTotalMinor) {
			d.items = content.Inputs() // lines that do not explain the total are not kept
		}
		if content.Merchant != nil {
			d.shop = *content.Merchant
		}
		if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
			return gone, err
		}
		// The sum is answered: the question about it closes.
		if q, st := c.Dialogs.Get(cb.From.ID); st == dialogOpen && q.kind == askReceiptAmount && q.target == d.token {
			c.Dialogs.Clear(cb.From.ID)
		}
		v := c.draftView(locale, m, d, accs, cats)
		return callbackResult{Toast: T(locale, msgReceiptFetched), Edit: &v}, nil

	case cbDraftSimilar:
		if d.possibleDupID == 0 {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		tx, err := c.Ledger.GetTransaction(ctx, u.ID, a.hh, d.possibleDupID)
		if errors.Is(err, access.ErrNotFound) || errors.Is(err, access.ErrForbidden) {
			// Deleted meanwhile: nothing to be warned about (saving looks again).
			d.possibleDupID = 0
			if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
				return gone, err
			}
			v := c.draftView(locale, m, d, accs, cats)
			return callbackResult{Toast: T(locale, msgDraftSimilarGone), Edit: &v}, nil
		}
		if err != nil {
			return callbackResult{}, err
		}
		v, err := c.view(ctx, u, a.hh, tx, locale)
		if err != nil {
			return callbackResult{}, err
		}
		v.Text = esc(T(locale, msgDraftSimilarLead)) + "\n\n" + v.Text
		return callbackResult{Send: &v}, nil

	case cbDraftSave, cbDraftSaveAnyway, cbDraftSaveMove:
		if d.amount <= 0 {
			return callbackResult{Toast: T(locale, msgReceiptNeedAmount)}, nil
		}
		if accountByID(options, d.accountID) == nil {
			d.accountID = 0
			if _, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil {
				return callbackResult{}, err
			}
			v := c.draftView(locale, m, d, accs, cats)
			return callbackResult{Toast: T(locale, msgDraftChooseFirst), Edit: &v}, nil
		}
		if d.cashbackAccountID != 0 && accountByID(options, d.cashbackAccountID) == nil {
			// The cashback's account went away since: shown without it first.
			d.cashbackAccountID = 0
			if _, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil {
				return callbackResult{}, err
			}
			v := c.draftView(locale, m, d, accs, cats)
			return callbackResult{Toast: T(locale, msgCashbackSkipped), Edit: &v}, nil
		}
		if d.kind == draftShopping {
			return c.saveShopping(ctx, u, m, cb.From.ID, d, accs, cats, locale)
		}
		// «Saqlash» writes what it was drawn for: an expense or income, or a
		// transfer with that very account. Else the draft is shown as it is now.
		if (a.op == cbDraftSave && d.other != 0) || (a.op == cbDraftSaveMove && a.arg != d.other) {
			v := c.draftView(locale, m, d, accs, cats)
			return callbackResult{Toast: T(locale, msgDraftChanged), Edit: &v}, nil
		}
		// The other half of a transfer came after this draft was drawn: said
		// once, before an expense and an income are written for one transfer.
		if a.op == cbDraftSave && d.kind == draftBank && d.moveBy == "" {
			if d, err = c.suggestMove(ctx, u, m, d, accs); err != nil {
				return callbackResult{}, err
			}
			if d.other != 0 {
				if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
					return gone, err
				}
				v := c.draftView(locale, m, d, accs, cats)
				return callbackResult{Toast: T(locale, msgMoveFoundToast), Edit: &v}, nil
			}
		}
		// An entry written since (by hand, from the receipt) may be this very
		// operation. The draft is shown again with it, and only the button
		// that names it saves: a second tap on the old one does not.
		warn := d.possibleDupID != 0 && (a.op != cbDraftSaveAnyway || a.arg != d.possibleDupID)
		if !warn {
			dups, err := c.duplicates(ctx, u, a.hh, []smartDraft{d}, nil)
			if err != nil {
				return callbackResult{}, err
			}
			if dups[0] != 0 {
				warn, d.possibleDupID = true, dups[0]
				if ok, err := c.putDraft(ctx, u, cb.From.ID, d); err != nil || !ok {
					return gone, err
				}
			}
		}
		if warn {
			v := c.draftView(locale, m, d, accs, cats)
			return callbackResult{Toast: T(locale, msgDraftSimilarToast), Edit: &v}, nil
		}
		return c.saveDraft(ctx, u, m, cb.From.ID, d, cats, locale)
	}
	return callbackResult{Toast: T(locale, msgStaleButton)}, nil
}

// receiptFetchFailed answers a failed "Chekdan olish": the question about the
// sum stays open, so the user types it as before.
func receiptFetchFailed(locale string, err error) (callbackResult, error) {
	var le *receiptfetch.LimitError
	var ve *access.ValidationError
	switch {
	case errors.As(err, &le):
		return callbackResult{Toast: T(locale, msgReceiptFetchBusy)}, nil
	case errors.Is(err, access.ErrNotFound), errors.Is(err, access.ErrForbidden), errors.As(err, &ve):
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	case errors.Is(err, receiptfetch.ErrDisabled), errors.Is(err, receiptfetch.ErrUnavailable),
		errors.Is(err, smartentry.ErrPageUnreadable), errors.Is(err, smartentry.ErrPageMismatch), errors.Is(err, smartentry.ErrPageRefund),
		errors.Is(err, smartentry.ErrPageNotSale):
		return callbackResult{Toast: T(locale, msgReceiptFetchFailed)}, nil
	}
	return callbackResult{Toast: T(locale, msgInternalError)}, err
}

// duplicates looks for entries that may be the operations of ds, written after
// the one each has been shown with (0: none). Only a bank message and a
// receipt tell of an operation that can be known another way; except are
// entries known to be other operations.
func (c *Money) duplicates(ctx context.Context, u BotUser, hh int64, ds []smartDraft, except []int64) ([]int64, error) {
	found := make([]int64, len(ds))
	var qs []ledger.DuplicateQuery
	var of []int
	for i, d := range ds {
		if d.kind != draftBank && d.kind != draftReceipt {
			continue
		}
		q := ledger.DuplicateQuery{Type: d.typ, AmountMinor: d.amount, Currency: d.currency, At: c.now(),
			BalanceAfterMinor: d.balanceAfter, ClientID: d.clientID, ReceiptRef: d.receiptRef, After: d.possibleDupID, Except: except}
		if at := d.when(); at != nil {
			q.At = *at
		}
		if d.accountID != 0 {
			q.AccountID = &ds[i].accountID
			if d.other != 0 {
				q.OtherAccountID = &ds[i].other
			}
		}
		qs, of = append(qs, q), append(of, i)
	}
	if len(qs) == 0 || c.Smart == nil {
		return found, nil
	}
	ids, err := c.Smart.PossibleDuplicates(ctx, u.ID, hh, qs)
	if err != nil {
		return nil, err
	}
	for k, i := range of {
		found[i] = ids[k]
	}
	return found, nil
}

// saveDraft records the draft through the ledger, as the user: the bank
// message or the typed line once (its clientId), the receipt once per
// household (receiptRef).
func (c *Money) saveDraft(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, cats []ledger.Category, locale string) (callbackResult, error) {
	cat := categoryByID(cats, d.categoryID)
	if cat == nil || cat.Kind != d.typ {
		if cat = fallbackCategory(cats, d.typ); cat == nil && d.other == 0 {
			return callbackResult{Toast: T(locale, msgNoCategory)}, nil
		}
	}
	in := c.entryOf(d, cat, m)
	in.ReceiptRef, in.ReceiptItems = d.receiptRef, d.items
	if d.cashback > 0 && d.cashbackAccountID != 0 && d.typ == ledger.TypeExpense && d.other == 0 && m.Role != access.RoleChild {
		in.CashbackMinor = d.cashback
		in.CashbackAccountID = d.cashbackAccountID
	}
	// A category chosen by hand is learned for the merchant — or for a typed
	// note short enough to be a phrase a quick entry looks up.
	phrase := d.merchant
	if d.kind == draftTyped {
		if _, ok := aliasPhrase(d.note); ok {
			phrase = d.note
		}
	}
	remember := d.picked && phrase != "" && d.other == 0 && m.Role != access.RoleChild
	if remember {
		in.RememberPhrase = phrase
	}
	tx, created, err := c.createDraft(ctx, u.ID, m.HouseholdID, in)
	var dup *access.DuplicateReceiptError
	switch {
	case errors.As(err, &dup):
		c.Drafts.Close(tg, d.token) // a receipt's: in memory
		if dup.TransactionID == nil {
			return callbackResult{Toast: T(locale, msgReceiptAlreadyElse), Edit: &reply{Text: T(locale, msgReceiptAlreadyElse)}}, nil
		}
		v, err := c.alreadyRecorded(ctx, u, m.HouseholdID, *dup.TransactionID, T(locale, msgReceiptAlready), locale)
		return callbackResult{Toast: T(locale, msgReceiptAlready), Edit: &v}, err
	case errors.Is(err, access.ErrConflict) && tx.ID != 0:
		// The message was recorded already (another draft of it, corrected since).
		created = false
	case err != nil:
		var ve *access.ValidationError
		if errors.As(err, &ve) {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		return callbackResult{}, err
	}
	// The entry is recorded: a draft that could not be closed changes nothing
	// (its next "Saqlash" finds the entry by clientId) and is purged later.
	_ = c.closeDraft(ctx, u, tg, d)
	var extra []string
	toast := T(locale, msgDraftSavedToast)
	if !created {
		toast = T(locale, d.alreadyKey())
	} else {
		if remember && tx.CategoryID != nil && *tx.CategoryID == cat.ID {
			extra = append(extra, T(locale, msgDraftRemembered, esc(clip(phrase, 40)), esc(cat.Name)))
		}
		if l, err := c.balanceDiffLine(ctx, u, m, d, locale); err != nil {
			return callbackResult{}, err
		} else if l != "" {
			extra = append(extra, l)
		}
	}
	v, err := c.view(ctx, u, m.HouseholdID, tx, locale, extra...)
	if err != nil {
		return callbackResult{}, err
	}
	if !created {
		v.Text = esc(T(locale, d.alreadyKey())) + "\n\n" + v.Text
	}
	return callbackResult{Toast: toast, Edit: &v}, nil
}

// balanceLineFresh: how old an operation may be for balanceDiffLine.
const balanceLineFresh = time.Hour

// balanceDiffLine compares the balance the bank reported after the operation
// with the account's balance now that it is recorded: one quiet line when
// they differ. Nothing is adjusted. Only for a fresh operation: a draft may be
// saved days later, when the balance now has moved on and setting it to the
// bank's old figure would be wrong (the view's own balance line still says
// whether the entry agrees with the bank).
func (c *Money) balanceDiffLine(ctx context.Context, u BotUser, m Membership, d smartDraft, locale string) (string, error) {
	if at := d.when(); d.balanceAfter == nil || (at != nil && c.now().Sub(*at) > balanceLineFresh) {
		return "", nil
	}
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return "", err
	}
	acc := accountByID(accs, d.accountID)
	if acc == nil || acc.Currency != d.currency {
		return "", nil
	}
	diff := *d.balanceAfter - acc.BalanceMinor
	if diff == 0 {
		return "", nil
	}
	sign := "+"
	if diff < 0 {
		sign = "−"
		diff = -diff
	}
	return T(locale, msgBalanceDiff,
		esc(money(locale, *d.balanceAfter, d.currency)), esc(money(locale, acc.BalanceMinor, acc.Currency)),
		sign+esc(money(locale, diff, d.currency))), nil
}

// pickerReply lists the active categories of a kind, paged, with set and
// page callbacks and a back button (shared by the transaction and the draft
// category pickers).
func pickerReply(locale, kind string, current int64, cats []ledger.Category, page int, set func(int64) string, pageCb func(int) string, back string) reply {
	var list []ledger.Category
	for _, c := range cats {
		if c.Kind == kind && !c.Archived {
			list = append(list, c)
		}
	}
	pages := max(1, (len(list)+categoriesPerPage-1)/categoriesPerPage)
	page = min(max(page, 0), pages-1)
	var rows [][]models.InlineKeyboardButton
	var row []models.InlineKeyboardButton
	for _, c := range list[page*categoriesPerPage : min(len(list), (page+1)*categoriesPerPage)] {
		label := c.Name
		if current == c.ID {
			label = "✅ " + label
		}
		row = append(row, models.InlineKeyboardButton{Text: label, CallbackData: set(c.ID)})
		if len(row) == 2 {
			rows, row = append(rows, row), nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	var nav []models.InlineKeyboardButton
	if page > 0 {
		nav = append(nav, models.InlineKeyboardButton{Text: T(locale, msgBtnPrev), CallbackData: pageCb(page - 1)})
	}
	nav = append(nav, models.InlineKeyboardButton{Text: T(locale, msgBtnBack), CallbackData: back})
	if page < pages-1 {
		nav = append(nav, models.InlineKeyboardButton{Text: T(locale, msgBtnNext), CallbackData: pageCb(page + 1)})
	}
	rows = append(rows, nav)
	text := T(locale, msgPickCategory)
	if pages > 1 {
		text = T(locale, msgPickCategoryPage, page+1, pages)
	}
	return reply{Text: text, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
}

// ── Receipt amount ──────────────────────────────────────────────────────────

// askReceiptSum keeps a receipt's draft (it has no amount: the QR code
// carries none) and asks for the sum in the next message, with the official
// receipt page one button away. Duplicates were refused before this.
func (c *Money) askReceiptSum(tg int64, m Membership, draft smartDraft, locale string) reply {
	d, ok := c.Drafts.Open(tg, draft)
	if !ok {
		return reply{Text: T(locale, msgDraftFull)}
	}
	if !c.Dialogs.Open(tg, dialog{kind: askReceiptAmount, hh: m.HouseholdID, target: d.token}) {
		c.Drafts.Close(tg, d.token)
		return reply{Text: T(locale, msgDialogsFull)}
	}
	rows := [][]models.InlineKeyboardButton{{{Text: T(locale, msgBtnOpenReceipt), URL: d.url}}}
	if c.Smart.ReceiptFetchEnabled() {
		// Only on the user's press: nothing is fetched in the background.
		rows = append([][]models.InlineKeyboardButton{{{Text: T(locale, msgBtnFetchReceipt), CallbackData: cbData(cbDraftFetch, d.hh, d.token)}}}, rows...)
	}
	rows = append(rows, cancelButton(locale, m.HouseholdID, d.token, askReceiptAmount))
	return reply{Text: T(locale, msgReceiptAskAmount, esc(m.HouseholdName)), HTML: true, Markup: keyboard(rows...)}
}

// answerReceiptAmount takes the sum of a receipt's draft and shows the draft
// (account, category, "Saqlash") as for a bank message.
func (c *Money) answerReceiptAmount(ctx context.Context, u BotUser, m Membership, in Incoming, d dialog, locale string) (reply, error) {
	dr, perr := quickentry.Parse(in.Text)
	switch {
	case perr != nil:
		return c.stillOpen(locale, d, T(locale, msgAnswerBadAmount)), nil
	case dr.Note != "":
		return c.stillOpen(locale, d, T(locale, msgAnswerExtraWords, esc(clip(dr.Note, 40)))), nil
	}
	draft, ok := c.Drafts.Get(in.From.ID, d.hh, d.target)
	if !ok || draft.kind != draftReceipt {
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: T(locale, msgDraftGone)}, nil
	}
	if dr.Currency != "" && dr.Currency != draft.currency {
		return c.stillOpen(locale, d, T(locale, msgAnswerCurrency, currencyLabel(locale, draft.currency))), nil
	}
	draft.amount = dr.Amount
	if !c.Drafts.Put(in.From.ID, draft) {
		c.Dialogs.Clear(in.From.ID)
		return reply{Text: T(locale, msgDraftGone)}, nil
	}
	c.Dialogs.Clear(in.From.ID)
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	v := c.draftView(locale, m, draft, accs, cats)
	v.ReplyTo = in.MessageID
	return v, nil
}

// linkOnly reports whether text is a single http(s) link and nothing else.
func linkOnly(text string) bool {
	f := strings.Fields(text)
	if len(f) != 1 {
		return false
	}
	l := strings.ToLower(f[0])
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}
