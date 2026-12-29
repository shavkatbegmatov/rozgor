package bot

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// Ledger is the part of ledger.Service the bot uses. Every call runs as the
// Telegram user (store.WithUser inside the service), so RLS and roles apply.
type Ledger interface {
	CreateTransaction(ctx context.Context, userID, householdID int64, in ledger.NewTransaction) (ledger.Transaction, bool, error)
	GetTransaction(ctx context.Context, userID, householdID, id int64) (ledger.Transaction, error)
	UpdateTransaction(ctx context.Context, userID, householdID, id int64, p ledger.TransactionPatch) (ledger.Transaction, error)
	DeleteTransaction(ctx context.Context, userID, householdID, id int64) error
	ListAccounts(ctx context.Context, userID, householdID int64, includeArchived bool) ([]ledger.Account, error)
	ListCategories(ctx context.Context, userID, householdID int64, includeArchived bool) ([]ledger.Category, error)
	ListTransactions(ctx context.Context, userID, householdID int64, f ledger.Filter) (ledger.Page, error)
	Summary(ctx context.Context, userID, householdID int64, from, to time.Time) (ledger.Summary, error)
	// 2-bosqich: debts and confirmations.
	ListDebts(ctx context.Context, userID, householdID int64, state string) ([]ledger.Debt, error)
	GetDebt(ctx context.Context, userID, householdID, id int64) (ledger.Debt, error)
	ListCounterparties(ctx context.Context, userID, householdID int64, includeArchived bool) ([]ledger.Counterparty, error)
	ConfirmTransactionVersion(ctx context.Context, userID, householdID, id int64, accept bool, version int64) (ledger.Transaction, error)
	// A bank's balance list: setting an account to the bank's balance.
	AdjustAccountWith(ctx context.Context, userID, householdID, id, actual int64, note string, o ledger.AdjustOptions) (ledger.Account, *ledger.Transaction, error)
}

// BotUser is the Telegram sender as a Roʻzgʻor user.
type BotUser struct {
	ID                 int64
	DefaultHouseholdID *int64
	Blocked            bool
	// Locale is the user's language (users.locale): every reply and
	// notification to them is in it ("" in fakes: their Telegram app's).
	Locale string
	// EveningReminderHour is the hour of the user's evening reminder
	// (users.evening_reminder_hour, 0–23); nil: off.
	EveningReminderHour *int
}

// Membership is one active membership of the user.
type Membership struct {
	HouseholdID   int64
	HouseholdName string
	MemberID      int64
	Role          string
	Timezone      string
	BaseCurrency  string
}

// ErrUnknownUser: no Roʻzgʻor user has this Telegram id.
var ErrUnknownUser = errors.New("bot: unknown telegram user")

// Data is the bot's own storage: who the sender is, their households and
// default, and the phrases a household taught the bot. Everything except User
// runs as the user (store.WithUser).
type Data interface {
	User(ctx context.Context, telegramID int64) (BotUser, error) // ErrUnknownUser
	Households(ctx context.Context, userID int64) ([]Membership, error)
	SetDefaultHousehold(ctx context.Context, userID int64, householdID *int64) error
	// SetLocale saves the user's language (/til; the app's settings save the same field).
	SetLocale(ctx context.Context, userID int64, locale string) error
	// SetEveningReminder sets the hour of the user's evening reminder (nil:
	// off) through the service the app's settings use (household.SetPreferences).
	SetEveningReminder(ctx context.Context, userID int64, hour *int) error
	// UseAlias returns the category taught for a normalized phrase and counts the use.
	UseAlias(ctx context.Context, userID, householdID int64, phrase string) (categoryID int64, ok bool, err error)
	// PeekAlias is UseAlias without counting: nothing is written (a secret
	// expense leaves no trace in the phrases, not even a use).
	PeekAlias(ctx context.Context, userID, householdID int64, phrase string) (categoryID int64, ok bool, err error)
	TeachAlias(ctx context.Context, userID, householdID int64, phrase string, categoryID int64) error
	LastBotAccount(ctx context.Context, userID, householdID, memberID int64) (accountID int64, ok bool, err error)
	// Members returns the display names of the household's active members by member id.
	Members(ctx context.Context, userID, householdID int64) (map[int64]string, error)
	// AskedMembers is Members without the virtual ones: whom the ledger asks
	// to confirm money coming to their account (ledger's confirmTarget).
	AskedMembers(ctx context.Context, userID, householdID int64) (map[int64]string, error)
}

// Money is the bot's ledger core: recording, corrections and reports. It is
// pure decision logic over Data and Ledger; telegram.go does the I/O.
type Money struct {
	Data   Data
	Ledger Ledger
	Limit  *Limiter         // nil: unlimited
	Now    func() time.Time // nil: time.Now
	AppURL string           // public base URL, for "open the app" buttons
	// Utilities (3-bosqich): utility services, readings and recurring rules.
	// nil: no /kommunal, /tolovlar, reminders of those kinds or auto-links.
	Utilities Utilities
	// Dialogs remembers open follow-up questions (nil: none are asked).
	Dialogs *Dialogs
	// Planning (4-bosqich): budgets, goals, digests, exports and the linked
	// group. nil: no /byudjet, /maqsad, /nusxa, group commands or planning
	// notifications.
	Planning Planning
	// Rates (optional) gives the monthly report its "≈ soʻmda" line.
	Rates Rates
	// ExportLimit bounds /nusxa per Telegram user (nil: unlimited).
	ExportLimit *Limiter
	// Circles (5-bosqich): family circles. nil: no circle invites, /doira or
	// circle buttons (circle notifications are still rendered, from their
	// payload alone).
	Circles Circles
	// Gifts (5-bosqich): the gift ledger. nil: no /toyona and no gift hint
	// after a quick entry.
	Gifts Gifts
	// Smart (6-bosqich): drafts from bank messages and receipts, kept in
	// Stored (bank messages) or Drafts (the rest) until saved. nil: such
	// texts are treated as quick entries.
	Smart  Smart
	Drafts *Drafts
	// Stored keeps bank messages' drafts across restarts (draft_store.go).
	// nil: they are in Drafts too.
	Stored DraftStore
	// Collect gathers forwarded bank messages that arrive together into one
	// answer (bank_collect.go). nil: each is answered at once.
	Collect *Collector
	// Pocket (choʻntak puli): the pocket money rules. nil: no /chontak and no
	// pocket money buttons (the child's notice is still rendered).
	Pocket Pocket
	// Shopping (xarid roʻyxati): the household's shopping list. nil: no
	// /xarid and no list buttons.
	Shopping Shopping
}

func (c *Money) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Incoming is one Telegram message, reduced to what the core needs.
type Incoming struct {
	ChatID    int64
	ChatType  string
	MessageID int
	From      auth.TelegramUser
	Text      string
	// PhotoID is the file_id of the largest size of a photo message ("" for text).
	PhotoID string
	// PDF is the raw bytes of an attached .pdf document (nil when none).
	PDF []byte
	// PDFTooLarge is true when an attached .pdf exceeded smartentry.MaxPDFBytes.
	PDFTooLarge bool
	// ReplyText is the text of the bot's message this one replies to ("" when
	// it replies to nothing or to a user's message).
	ReplyText string
	// Forwarded: the message was forwarded from another chat (a bank bot's
	// notification, typically). ForwardedAt is when it was first sent there
	// (zero: unknown).
	Forwarded   bool
	ForwardedAt time.Time
}

// Limits of what the bot writes and shows.
const (
	// aliasMaxWords: notes of up to this many words are taught as phrases.
	aliasMaxWords = 3
	// aliasMaxRunes is entry_aliases.phrase's length limit.
	aliasMaxRunes = 60
	// smallSomLimit: a soʻm amount below 1000 soʻm (in tiyin) is probably a slip.
	smallSomLimit int64 = 1000 * 100
	slipFactor    int64 = 1000

	sysOtherExpense = "other_expense"
	sysOtherIncome  = "other_income"
)

// Message handles a private-chat message other than /start. ok is false when
// the bot stays silent (group chats, non-text messages).
func (c *Money) Message(ctx context.Context, in Incoming) (rep reply, ok bool, err error) {
	if in.ChatType != string(models.ChatTypePrivate) {
		return reply{}, false, nil
	}
	ctx, locale := c.sender(ctx, in.From)
	if in.PhotoID != "" {
		return c.photo(ctx, in, locale)
	}
	if in.PDFTooLarge {
		return reply{Text: T(locale, msgPDFTooLarge), ReplyTo: in.MessageID}, true, nil
	}
	if len(in.PDF) > 0 {
		return c.smartPDF(ctx, in, locale)
	}
	text := strings.TrimSpace(in.Text)
	if text == "" {
		return reply{}, false, nil
	}
	if cmd, isCmd := parseCommand(text); isCmd {
		// Any command closes an open question first.
		cancelled := c.Dialogs.Clear(in.From.ID)
		rep, ok, err := c.command(ctx, in, cmd, cancelled, locale)
		if cancelled && cmd != "bekor" && cmd != "cancel" {
			rep.Text = T(locale, msgAskCancelledByCmd) + "\n\n" + rep.Text
		}
		return rep, ok, err
	}
	if c.Dialogs != nil {
		d, st := c.Dialogs.Get(in.From.ID)
		switch {
		case st == dialogOpen && d.answer != 0 && in.MessageID == d.answer:
			// Telegram delivered the message that gave a reading again: it
			// was handled the first time (recorded, or asked about).
			return reply{}, false, nil
		case st == dialogOpen && d.question():
			return c.answer(ctx, in, d, locale)
		case st == dialogOpen && c.Dialogs.photoOpen(d) && bareNumber(text):
			// A repeated or mistyped reading while its photo is awaited:
			// never an expense of that amount.
			return c.readingSaved(ctx, in, d, locale)
		case st == dialogOpen:
			c.Dialogs.Clear(in.From.ID) // a photo wait ends with any other text
		case st == dialogExpired && (bareNumber(text) || dateLike(text)):
			// A late answer must not become an expense of that amount.
			c.Dialogs.Clear(in.From.ID)
			return reply{Text: T(locale, msgAskExpired), HTML: true, ReplyTo: in.MessageID}, true, nil
		case strings.HasPrefix(in.ReplyText, T(locale, msgPromptMark)),
			c.Dialogs.RecentStart() && bareNumber(text):
			// A reply to a question the bot no longer remembers (restart,
			// expiry), or a bare number just after a restart: perhaps an answer.
			return reply{Text: T(locale, msgAskExpired), HTML: true, ReplyTo: in.MessageID}, true, nil
		}
	}
	// 6-bosqich: a bank notification or a receipt link becomes a draft, never
	// a quick entry.
	if rep, handled, err := c.smart(ctx, in, text, locale); handled {
		return rep, rep.Text != "", err // no text: a forwarded bank message waits for the rest of its burst
	}
	return c.entry(ctx, in, locale)
}

func (c *Money) command(ctx context.Context, in Incoming, cmd string, cancelled bool, locale string) (reply, bool, error) {
	// 6-bosqich: a child's own commands are /hamyon, /bugun, /oy (its wallet
	// only, as the ledger restricts it), /xonadon, /bekor and /yordam; /balans
	// and /maqsad show its wallet; every other command is one friendly line.
	if childRefused(cmd) {
		if rep, refused, err := c.childGate(ctx, in, locale); refused {
			return rep, true, err
		}
	}
	switch cmd {
	case "hamyon", "wallet":
		return c.reportAs(ctx, in, locale, c.wallet, c.wallet, access.ReadWallet)
	case "balans", "balance":
		return c.reportAs(ctx, in, locale, c.balance, c.wallet, access.ReadLedger)
	case "bugun", "today":
		return c.reportAs(ctx, in, locale, c.today, c.today, access.ReadLedger)
	case "oy", "month":
		return c.reportAs(ctx, in, locale, c.month, c.month, access.ReadLedger)
	case "yil", "year":
		if c.Planning != nil {
			return c.yearCommand(ctx, in, locale)
		}
	case "xonadon", "household":
		return c.householdCommand(ctx, in, locale)
	case "qarz", "qarzlar", "debts":
		return c.report(ctx, in, locale, c.debts)
	case "kommunal", "utilities":
		if c.Utilities != nil {
			return c.report(ctx, in, locale, c.utilitiesReport)
		}
	case "tolovlar", "payments":
		if c.Utilities != nil {
			return c.report(ctx, in, locale, c.paymentsReport)
		}
	case "byudjet", "budget":
		if c.Planning != nil {
			return c.report(ctx, in, locale, c.budgets)
		}
	case "maqsad", "maqsadlar", "goals":
		if c.Planning != nil {
			return c.reportAs(ctx, in, locale, c.goals, c.wallet, access.ReadLedger)
		}
	case "nusxa", "backup":
		if c.Planning != nil {
			return c.backupCommand(ctx, in, locale)
		}
	case "doira", "doiralar", "circles":
		if c.Circles != nil {
			return c.circlesCommand(ctx, in, locale)
		}
	case "gap", "gaplar", "gaps":
		if c.Circles != nil {
			return c.gapCommand(ctx, in, locale)
		}
	case "toyona", "gifts":
		if c.Gifts != nil {
			return c.giftsCommand(ctx, in, locale)
		}
	case "chontak", "pocket":
		if c.Pocket != nil {
			return c.report(ctx, in, locale, c.pocketReport)
		}
	case "xarid", "shopping":
		if c.Shopping != nil {
			return c.shoppingCommand(ctx, in, locale)
		}
	case "sirli", "secret":
		if c.Drafts != nil {
			return c.secretCommand(ctx, in, locale)
		}
	case "eslatma", "reminder":
		return c.eveningCommand(ctx, in, locale)
	case "til", "language", "lang":
		return c.languageCommand(ctx, in, locale)
	case "bekor", "cancel":
		if cancelled {
			return reply{Text: T(locale, msgAskCancelled)}, true, nil
		}
		return reply{Text: T(locale, msgNothingToCancel)}, true, nil
	}
	return c.help(ctx, in, locale), true, nil // /yordam, /help and anything unknown
}

// parseCommand recognises "/name", "/name@bot" and "/name args" (the
// arguments may also start on the next line); name is lower-cased.
func parseCommand(text string) (string, bool) {
	if !strings.HasPrefix(text, "/") {
		return "", false
	}
	cmd, _ := cutCommand(text)
	name, _, _ := strings.Cut(cmd[1:], "@")
	return strings.ToLower(name), true
}

// cutCommand splits a command message into "/name[@bot]" and its arguments
// (trimmed), at the first space or line break.
func cutCommand(text string) (cmd, args string) {
	i := strings.IndexFunc(text, unicode.IsSpace)
	if i < 0 {
		return text, ""
	}
	return text[:i], strings.TrimSpace(text[i:])
}

func helpReply(locale string) reply {
	return reply{Text: T(locale, msgHelp), HTML: true}
}

// ── Who and where ───────────────────────────────────────────────────────────

// user resolves the sender; ok is false when rep should be sent instead.
func (c *Money) user(ctx context.Context, telegramID int64, locale string) (BotUser, reply, bool, error) {
	u, err := c.lookupUser(ctx, telegramID)
	switch {
	case errors.Is(err, ErrUnknownUser):
		return u, reply{Text: T(locale, msgUnknownUser), Markup: appButton(locale, c.AppURL)}, false, nil
	case err != nil:
		return u, internalReply(locale), false, err
	case u.Blocked:
		return u, reply{Text: T(locale, msgUserBlocked)}, false, nil
	}
	return u, reply{}, true, nil
}

// household picks where the user's message goes: the default household if
// they are still an active member of it (a stale default is cleared), else
// their only household, else a choice (remembered; replyTo is the message
// to re-process after the choice).
func (c *Money) household(ctx context.Context, u BotUser, locale string, replyTo int) (Membership, reply, bool, error) {
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return Membership{}, internalReply(locale), false, err
	}
	if u.DefaultHouseholdID != nil {
		for _, h := range hs {
			if h.HouseholdID == *u.DefaultHouseholdID {
				return h, reply{}, true, nil
			}
		}
		if err := c.Data.SetDefaultHousehold(ctx, u.ID, nil); err != nil {
			return Membership{}, internalReply(locale), false, err
		}
	}
	switch len(hs) {
	case 0:
		return Membership{}, reply{Text: T(locale, msgNoHousehold), Markup: appButton(locale, c.AppURL)}, false, nil
	case 1:
		return hs[0], reply{}, true, nil
	}
	return Membership{}, householdChoice(locale, T(locale, msgChooseHousehold), hs, 0, replyTo), false, nil
}

func householdChoice(locale, text string, hs []Membership, current int64, replyTo int) reply {
	var rows [][]models.InlineKeyboardButton
	for _, h := range hs {
		label := h.HouseholdName
		if h.HouseholdID == current {
			label = "✅ " + label
		}
		rows = append(rows, []models.InlineKeyboardButton{{
			Text: label, CallbackData: cbData(cbHousehold, h.HouseholdID, int64(replyTo)),
		}})
	}
	return reply{Text: text, HTML: true, ReplyTo: replyTo, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}
}

func (c *Money) householdCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return internalReply(locale), true, err
	}
	switch len(hs) {
	case 0:
		return reply{Text: T(locale, msgNoHousehold), Markup: appButton(locale, c.AppURL)}, true, nil
	case 1:
		return reply{Text: T(locale, msgOnlyHousehold, esc(hs[0].HouseholdName)), HTML: true}, true, nil
	}
	text := T(locale, msgChooseHousehold)
	var current int64
	if u.DefaultHouseholdID != nil {
		for _, h := range hs {
			if h.HouseholdID == *u.DefaultHouseholdID {
				current = h.HouseholdID
				text = T(locale, msgCurrentHousehold, esc(h.HouseholdName)) + "\n\n" + text
			}
		}
	}
	return householdChoice(locale, text, hs, current, 0), true, nil
}

func roleRefusal(locale string, m Membership, key string) reply {
	return reply{Text: T(locale, key, esc(m.HouseholdName), roleName(locale, m.Role)), HTML: true}
}

// ── Recording ───────────────────────────────────────────────────────────────

func parseErrorReply(locale string, err error) reply {
	key := msgNoAmount
	switch {
	case errors.Is(err, quickentry.ErrAmbiguousAmount):
		key = msgAmbiguousAmount
	case errors.Is(err, quickentry.ErrInvalidAmount):
		key = msgInvalidAmount
	case errors.Is(err, quickentry.ErrTooLarge):
		key = msgTooLarge
	case errors.Is(err, quickentry.ErrTooLong):
		key = msgTooLong
	}
	return reply{Text: T(locale, key), HTML: true}
}

func (c *Money) entry(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	// Several entries, one per line: one list, nothing written before a press
	// (entry_lists.go). Asked before the message is read as one entry: a list
	// may be longer than one entry may be.
	if lines, dropped, ok := quickentry.Lines(in.Text); ok && c.Drafts != nil {
		rep, err := c.entryList(ctx, in, lines, dropped, locale)
		return rep, true, err
	}
	d, perr := quickentry.Parse(in.Text)
	if perr != nil {
		return parseErrorReply(locale, perr), true, nil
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
	// A child records into its own wallet (6-bosqich).
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) {
		return roleRefusal(locale, m, msgForbiddenWrite), true, nil
	}
	rep, err = c.record(ctx, u, m, in, d, locale)
	return rep, true, err
}

// entryChoice is what a parsed entry resolves to in a household: its
// category and account, picked from cats and accs (the active ones).
type entryChoice struct {
	cats     []ledger.Category
	accs     []ledger.Account
	note     string // cleanNote of the parsed note
	cat      ledger.Category
	fallback bool // the catch-all: nothing named a category
	acc      ledger.Account
}

// aliasLookup finds the category taught for a normalized phrase (Data.UseAlias
// counts the use, Data.PeekAlias writes nothing).
type aliasLookup func(ctx context.Context, userID, householdID int64, phrase string) (int64, bool, error)

// resolveEntry picks the category and account of a parsed entry the way a
// quick entry does (pickEntry over the household's active categories and
// accounts). ok is false when rep (with err to report) says why nothing can
// be recorded.
func (c *Money) resolveEntry(ctx context.Context, u BotUser, m Membership, d quickentry.Draft, alias aliasLookup, locale string) (ch entryChoice, rep reply, ok bool, err error) {
	accs, cats, err := c.lists(ctx, u, m)
	if err != nil {
		rep, err = ledgerErrorReply(locale, err)
		return ch, rep, false, err
	}
	var lastErr error
	ch, found, pick, err := c.pickEntry(ctx, u, m, d, cats, accs, alias, c.lastBotAccount(ctx, u, m, &lastErr))
	switch {
	case err != nil:
		return ch, internalReply(locale), false, err
	case !found:
		return ch, reply{Text: T(locale, msgNoCategory)}, false, nil
	case lastErr != nil:
		return ch, internalReply(locale), false, lastErr
	}
	switch pick {
	case pickNone, pickNoCurrency:
		if m.Role == access.RoleChild {
			return ch, reply{Text: T(locale, msgChildNoAccount)}, false, nil
		}
		if pick == pickNoCurrency {
			return ch, reply{Text: T(locale, msgNoCurrencyAccount, esc(m.HouseholdName), d.Currency, d.Currency), HTML: true}, false, nil
		}
		return ch, reply{Text: T(locale, msgNoAccount, esc(m.HouseholdName)), HTML: true}, false, nil
	}
	return ch, reply{}, true, nil
}

// pickEntry picks the category and the account of a parsed entry among the
// household's active categories and accounts, as a quick entry does:
// pickCategory with alias, then pickAccount with last (the account last used
// through the bot). It writes nothing. found is false when the household has
// no category of the entry's kind (the account is not picked then); pick
// says whether an account was found (ch.acc).
func (c *Money) pickEntry(ctx context.Context, u BotUser, m Membership, d quickentry.Draft, cats []ledger.Category, accs []ledger.Account, alias aliasLookup, last func() (int64, bool)) (ch entryChoice, found bool, pick pickResult, err error) {
	ch.cats, ch.accs = cats, accs
	ch.note = cleanNote(d.Note)
	ch.cat, ch.fallback, found, err = c.pickCategory(ctx, u, m, string(d.Kind), d.Category, ch.note, cats, alias)
	if err != nil || !found {
		return ch, found, pickNone, err
	}
	ch.acc, pick = pickAccount(accs, m.MemberID, m.BaseCurrency, d.Currency, d.Account, last)
	return ch, true, pick, nil
}

// lastBotAccount is pickAccount's last for the member: the account they last
// used through the bot, read at most once however many entries ask. A failed
// read counts as none and leaves its error in *errp.
func (c *Money) lastBotAccount(ctx context.Context, u BotUser, m Membership, errp *error) func() (int64, bool) {
	var (
		done, ok bool
		id       int64
	)
	return func() (int64, bool) {
		if !done {
			var err error
			id, ok, err = c.Data.LastBotAccount(ctx, u.ID, m.HouseholdID, m.MemberID)
			done, ok = true, ok && err == nil
			if err != nil {
				*errp = err
			}
		}
		return id, ok
	}
}

func (c *Money) record(ctx context.Context, u BotUser, m Membership, in Incoming, d quickentry.Draft, locale string) (reply, error) {
	loc := location(m.Timezone)
	now := c.now().In(loc)
	// 6-bosqich: a child writes into its own wallet only (ListAccounts shows
	// it nothing else), without taught phrases, utility links, budgets or the
	// gift hint — none of which it may see.
	child := m.Role == access.RoleChild
	ch, why, ok, err := c.resolveEntry(ctx, u, m, d, c.Data.UseAlias, locale)
	if !ok {
		return why, err
	}
	// 3-bosqich: a utility bill's words link the expense (entryLink).
	link, linkErr := entryLink(c.serviceLinker(ctx, u.ID, m.HouseholdID), d.Kind, child, &ch)
	cats, accs, note := ch.cats, ch.accs, ch.note
	cat, fallback, acc := ch.cat, ch.fallback, ch.acc
	var linkID int64
	if link != nil {
		linkID = link.ID
	}
	occurred := now.AddDate(0, 0, -d.DaysAgo)
	tx, _, err := c.Ledger.CreateTransaction(ctx, u.ID, m.HouseholdID, ledger.NewTransaction{
		Type: string(d.Kind), AmountMinor: d.Amount, AccountID: acc.ID, CategoryID: cat.ID,
		OccurredAt: &occurred, Note: note, ClientID: clientID(in.ChatID, in.MessageID), Source: ledger.SourceBot,
		UtilityServiceID: linkID,
	})
	// A redelivered message returns the transaction recorded the first time.
	// If the user corrected it since (or this message's guess differs), the
	// ledger reports a conflict but still returns the stored transaction.
	if err != nil && !(errors.Is(err, access.ErrConflict) && tx.ID != 0) {
		return ledgerErrorReply(locale, err)
	}
	// It is described as it is now (category and account may differ from
	// this message's guess).
	if tx.CategoryID != nil && *tx.CategoryID != cat.ID {
		if cc := categoryByID(cats, *tx.CategoryID); cc != nil {
			cat, fallback = *cc, isCatchAll(*cc)
		}
	}
	if tx.Account() != acc.ID {
		if aa := accountByID(accs, tx.Account()); aa != nil {
			acc = *aa
		}
	}
	total, err := c.todayTotal(ctx, u.ID, m.HouseholdID, tx.Type, tx.Currency, now)
	if err != nil {
		return internalReply(locale), err
	}
	small := isSmallSom(tx) && typedPlain(in.Text, tx.AmountMinor)
	var extra []string
	switch {
	case tx.UtilityServiceID != nil && link != nil && *tx.UtilityServiceID == link.ID:
		extra = append(extra, T(locale, msgLinkedTo, esc(link.Name)))
	case tx.UtilityServiceID != nil:
		if l := c.linkLine(ctx, u.ID, m.HouseholdID, tx.UtilityServiceID, locale); l != "" {
			extra = append(extra, l)
		}
	}
	// 4-bosqich: a budget warning and today's safe-to-spend, when they matter.
	var budgetLines []string
	var budgetErr error
	if !child {
		budgetLines, budgetErr = c.afterExpense(ctx, u, m, tx, cats, locale)
	}
	extra = append(extra, budgetLines...)
	rep := recordedView(locale, m.HouseholdID, tx, cat.Name, accountName(acc), now, loc, total, fallback, small, extra...)
	// 5-bosqich: a celebration or a gift is probably worth a line in the
	// gift ledger — one button into its form, nothing more.
	if c.Gifts != nil && !child && tx.Type == ledger.TypeExpense && giftCategory(cat) && rep.Markup != nil {
		if row := webRow(T(locale, msgBtnGiftHint), c.AppURL, "/gifts/new"); row != nil {
			rep.Markup.InlineKeyboard = append(rep.Markup.InlineKeyboard, row)
		}
	}
	return rep, errors.Join(linkErr, budgetErr)
}

// cleanNote drops control characters and bounds the note to the ledger's limit.
func cleanNote(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > ledger.MaxNoteRunes {
		s = string([]rune(s)[:ledger.MaxNoteRunes])
	}
	return s
}

// aliasPhrase is the normalized form of a short note (1–3 words, at most 60
// characters), the key of entry_aliases; ok is false for other notes.
func aliasPhrase(note string) (string, bool) {
	p := quickentry.Normalize(note)
	n := len(strings.Fields(p))
	if n == 0 || n > aliasMaxWords || utf8.RuneCountInString(p) > aliasMaxRunes {
		return "", false
	}
	return p, true
}

func isCatchAll(c ledger.Category) bool {
	return c.SystemKey != nil && (*c.SystemKey == sysOtherExpense || *c.SystemKey == sysOtherIncome)
}

// pickCategory: a phrase the household taught (looked up by alias), then the
// parser's guess by system_key, then the catch-all of the kind (fallback =
// true). cats holds only active categories.
func (c *Money) pickCategory(ctx context.Context, u BotUser, m Membership, kind, guess, note string, cats []ledger.Category, alias aliasLookup) (cat ledger.Category, fallback, found bool, err error) {
	if phrase, ok := aliasPhrase(note); ok && m.Role != access.RoleChild {
		id, ok, err := alias(ctx, u.ID, m.HouseholdID, phrase)
		if err != nil {
			return cat, false, false, err
		}
		if cc := categoryByID(cats, id); ok && cc != nil && cc.Kind == kind {
			return *cc, false, true, nil
		}
	}
	if guess != "" {
		if cc := categoryByKey(cats, kind, guess); cc != nil {
			return *cc, false, true, nil
		}
	}
	other := sysOtherExpense
	if kind == ledger.TypeIncome {
		other = sysOtherIncome
	}
	if cc := categoryByKey(cats, kind, other); cc != nil {
		return *cc, true, true, nil
	}
	for _, cc := range cats {
		if cc.Kind == kind {
			return cc, true, true, nil
		}
	}
	return cat, false, false, nil
}

func categoryByID(cats []ledger.Category, id int64) *ledger.Category {
	for i := range cats {
		if cats[i].ID == id {
			return &cats[i]
		}
	}
	return nil
}

func categoryByKey(cats []ledger.Category, kind, key string) *ledger.Category {
	for i := range cats {
		if cats[i].Kind == kind && cats[i].SystemKey != nil && *cats[i].SystemKey == key && !cats[i].Archived {
			return &cats[i]
		}
	}
	return nil
}

func accountByID(accs []ledger.Account, id int64) *ledger.Account {
	for i := range accs {
		if accs[i].ID == id {
			return &accs[i]
		}
	}
	return nil
}

type pickResult int

const (
	pickOK pickResult = iota
	pickNone
	pickNoCurrency
)

// usableAccounts are the member's own and the shared active accounts,
// optionally of one currency.
func usableAccounts(accs []ledger.Account, memberID int64, currency string) []ledger.Account {
	var out []ledger.Account
	for _, a := range accs {
		own := a.OwnerMemberID != nil && *a.OwnerMemberID == memberID
		if a.Archived || (a.OwnerMemberID != nil && !own) || (currency != "" && a.Currency != currency) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// pickAccount chooses the account of a new entry among the member's own and
// the shared active accounts (in the named currency, if any):
//
//   - a cash/card hint: the member's own account of that type, else a shared one;
//   - otherwise the account the member last used through the bot (last is
//     only called then), else their own first account, else the first shared.
//
// Without a named currency, accounts in the household's base currency are
// preferred within each step, so a stray foreign-currency card does not
// silently turn "25000" into dollars. The last-used account counts then only
// if it is in the base currency: after "100$ sovgʻa" landed on a dollar
// account, "taksi 25000" must not become 25 000 dollars.
func pickAccount(accs []ledger.Account, memberID int64, base, currency string, hint quickentry.AccountHint, last func() (int64, bool)) (ledger.Account, pickResult) {
	usable := usableAccounts(accs, memberID, currency)
	if len(usable) == 0 {
		if currency != "" {
			return ledger.Account{}, pickNoCurrency
		}
		return ledger.Account{}, pickNone
	}
	pref := func(match func(a ledger.Account) bool) (ledger.Account, bool) {
		var fallback *ledger.Account
		for i, a := range usable {
			if !match(a) {
				continue
			}
			if currency != "" || a.Currency == base {
				return a, true
			}
			if fallback == nil {
				fallback = &usable[i]
			}
		}
		if fallback != nil {
			return *fallback, true
		}
		return ledger.Account{}, false
	}
	own := func(a ledger.Account) bool { return a.OwnerMemberID != nil }
	shared := func(a ledger.Account) bool { return a.OwnerMemberID == nil }
	if hint != quickentry.AccountNone {
		typ := string(hint) // AccountCash = "cash", AccountCard = "card": the account types
		if a, ok := pref(func(a ledger.Account) bool { return own(a) && a.Type == typ }); ok {
			return a, pickOK
		}
		if a, ok := pref(func(a ledger.Account) bool { return shared(a) && a.Type == typ }); ok {
			return a, pickOK
		}
	}
	if id, ok := last(); ok {
		for _, a := range usable {
			if a.ID == id && (currency != "" || a.Currency == base) {
				return a, pickOK
			}
		}
	}
	if a, ok := pref(own); ok {
		return a, pickOK
	}
	a, _ := pref(shared)
	return a, pickOK
}

// clientID derives the transaction's idempotency key from the Telegram chat
// and message: a redelivered update maps to the same key. It is a UUID
// (version 8, RFC 9562) built from SHA-256.
func clientID(chatID int64, messageID int) string {
	return uuidOf("rozgor/bot/v1:" + strconv.FormatInt(chatID, 10) + ":" + strconv.Itoa(messageID))
}

// lineClientID is the idempotency key of one line (quickentry.Line.No) of a
// message of several entries: the same for the same message (a redelivered
// one finds its lines written), unlike the message's own key (clientID) and
// every other line's.
func lineClientID(chatID int64, messageID, line int) string {
	return uuidOf("rozgor/bot/v1:" + strconv.FormatInt(chatID, 10) + ":" + strconv.Itoa(messageID) + ":line:" + strconv.Itoa(line))
}

// uuidOf is a version 8 UUID (RFC 9562) built from the SHA-256 of seed.
func uuidOf(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x80
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// isSmallSom: a whole soʻm amount under 1000 soʻm, which in practice is a
// slip for thousands.
func isSmallSom(tx ledger.Transaction) bool {
	return tx.Currency == quickentry.CurrencyUZS && tx.AmountMinor > 0 &&
		tx.AmountMinor < smallSomLimit && tx.AmountMinor%100 == 0
}

// typedPlain reports whether the text contains the amount's whole number as a
// bare run of digits ("bozor 150"), i.e. it was not written with a multiplier
// ("0.5 ming") or decimals.
func typedPlain(text string, minor int64) bool {
	want := strconv.FormatInt(minor/100, 10)
	for _, f := range strings.FieldsFunc(text, func(r rune) bool { return r < '0' || r > '9' }) {
		if f == want {
			return true
		}
	}
	return false
}

func (c *Money) todayTotal(ctx context.Context, userID, householdID int64, kind, currency string, now time.Time) (int64, error) {
	from, to := dayBounds(now)
	s, err := c.Ledger.Summary(ctx, userID, householdID, from, to)
	if err != nil {
		return 0, err
	}
	for _, t := range s.Totals {
		if t.Currency == currency {
			if kind == ledger.TypeIncome {
				return t.IncomeMinor, nil
			}
			return t.ExpenseMinor, nil
		}
	}
	return 0, nil
}

// ── Time ────────────────────────────────────────────────────────────────────

const defaultTimezone = "Asia/Tashkent"

func location(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil && tz != "" {
		return loc
	}
	if loc, err := time.LoadLocation(defaultTimezone); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// dayBounds is [midnight, next midnight) of now's day in now's location.
func dayBounds(now time.Time) (time.Time, time.Time) {
	y, m, d := now.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	return start, start.AddDate(0, 0, 1)
}

// monthBounds is [first of the month, first of the next month) in now's location.
func monthBounds(now time.Time) (time.Time, time.Time) {
	y, m, _ := now.Date()
	start := time.Date(y, m, 1, 0, 0, 0, 0, now.Location())
	return start, start.AddDate(0, 1, 0)
}

// ── Errors ──────────────────────────────────────────────────────────────────

func internalReply(locale string) reply { return reply{Text: T(locale, msgInternalError)} }

// ledgerErrorText maps a ledger error onto a calm text; known is false for
// unexpected errors (which are reported).
func ledgerErrorText(locale string, err error) (string, bool) {
	var ve *access.ValidationError
	switch {
	case errors.Is(err, access.ErrNotFound):
		return T(locale, msgTxNotFound), true
	case errors.Is(err, access.ErrForbidden):
		return T(locale, msgForbiddenShort), true
	case errors.Is(err, access.ErrArchived):
		var ae *access.ArchivedError
		if errors.As(err, &ae) {
			switch ae.Field {
			case "accountId", "toAccountId":
				return T(locale, msgArchivedAccount), true
			case "categoryId":
				return T(locale, msgArchivedCategory), true
			case "debtId":
				return T(locale, msgArchivedDebt), true
			}
		}
		return T(locale, msgArchived), true
	case errors.As(err, &ve):
		for _, reason := range ve.Fields {
			if reason == access.ReasonOutOfRange {
				return T(locale, msgOutOfRange), true
			}
		}
		return T(locale, msgStaleButton), true
	case errors.Is(err, access.ErrCurrencyMismatch), errors.Is(err, access.ErrConflict):
		// Someone changed the transaction since the buttons were drawn.
		return T(locale, msgStaleButton), true
	}
	return T(locale, msgInternalError), false
}

func ledgerErrorReply(locale string, err error) (reply, error) {
	text, known := ledgerErrorText(locale, err)
	if known {
		return reply{Text: text}, nil
	}
	return reply{Text: text}, err
}
