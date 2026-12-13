package bot

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// ── Bolalar rejimi (6-bosqich) ──────────────────────────────────────────────
//
// A child (access.RoleChild) talks to the bot about its own wallet only: it
// records expenses and income into its own accounts (the ledger lists it
// nothing else and refuses anything else), sees /hamyon, today's and this
// month's entries of its wallet, and confirms the pocket money a parent
// gives it. Everything else answers one friendly line. Adults get /hamyon
// for their own personal accounts.

// Sizes of /hamyon.
const (
	walletRecent      = 5
	walletAccountsMax = 5 // an adult's accounts read for the recent entries
)

// childCommands are the hints of a child's private chat (setMyCommands with
// a chat scope); the help text lists the same.
var childCommands = []string{"hamyon", "bugun", "oy", "eslatma", "til", "yordam"}

// childCommandText is the description key of each of childCommands.
var childCommandText = map[string]string{
	"hamyon": msgCommandWallet, "bugun": msgCommandToday, "oy": msgCommandMonth, "eslatma": msgCommandEvening,
	"til": msgCommandLanguage, "yordam": msgCommandHelp,
}

// childRefused: the commands a child is answered with childRefusal before
// their own handler runs (the reports refuse a child in reportAs).
func childRefused(cmd string) bool {
	switch cmd {
	case "nusxa", "backup", "doira", "doiralar", "circles", "toyona", "gifts", "gap", "gaplar", "gaps",
		"sirli", "secret", // parents keep seeing what a child spends on (the ledger refuses it too)
		"xarid", "shopping": // the list is the household's (the service refuses a child too)
		return true
	}
	return false
}

func childRefusal(locale string) reply {
	return reply{Text: T(locale, msgChildNotForYou), Scope: scopeChild}
}

// quietMembership is the household a message of the user would go to, when
// that is already settled (the default household, or the only one) — no
// question is asked and nothing is changed. ok is false otherwise (unknown
// or blocked user, no household, a choice to make, an error).
func (c *Money) quietMembership(ctx context.Context, telegramID int64) (BotUser, Membership, bool) {
	u, err := c.lookupUser(ctx, telegramID)
	if err != nil || u.Blocked {
		return u, Membership{}, false
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return u, Membership{}, false
	}
	if u.DefaultHouseholdID != nil {
		for _, h := range hs {
			if h.HouseholdID == *u.DefaultHouseholdID {
				return u, h, true
			}
		}
	}
	if len(hs) == 1 {
		return u, hs[0], true
	}
	return u, Membership{}, false
}

// childGate answers a child with the friendly line; refused is false for
// everyone else (and when the household is not settled yet: the command's
// own handler asks).
func (c *Money) childGate(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	if _, m, ok := c.quietMembership(ctx, in.From.ID); ok && m.Role == access.RoleChild {
		return childRefusal(locale), true, nil
	}
	return reply{}, false, nil
}

// help is /yordam: the child's own help for a child.
func (c *Money) help(ctx context.Context, in Incoming, locale string) reply {
	if _, m, ok := c.quietMembership(ctx, in.From.ID); ok && m.Role == access.RoleChild {
		return reply{Text: T(locale, msgHelpChild), HTML: true, Scope: scopeChild}
	}
	rep := helpReply(locale)
	rep.Scope = scopeKeep
	return rep
}

// Start is /start without a payload: the greeting, for a child with its own
// short how-to; the reply also sets the chat's command hints.
func (c *Money) Start(ctx context.Context, from auth.TelegramUser, publicURL string) reply {
	ctx, locale := c.sender(ctx, from)
	rep := startReply(locale, from.FirstName, publicURL)
	rep.Scope = scopeAdult
	if _, m, ok := c.quietMembership(ctx, from.ID); ok && m.Role == access.RoleChild {
		name := from.FirstName
		if name == "" {
			name = "!"
		}
		rep.Text = T(locale, msgGreeting, name) + "\n\n" + T(locale, msgStartChild)
		if rep.Markup == nil {
			rep.Text += "\n\n" + T(locale, msgOpenInBrowser, publicURL)
		}
		rep.Scope = scopeChild
	}
	return rep
}

// wallet (/hamyon): the member's own accounts with balances, the goals on
// them with progress and what is left, the last few entries and a button
// into the Mini App. For a child this is its whole view of the household.
func (c *Money) wallet(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	child := m.Role == access.RoleChild
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	var own []ledger.Account
	ownIDs := map[int64]bool{}
	for _, a := range accs {
		if a.OwnerMemberID != nil && *a.OwnerMemberID == m.MemberID && !a.Archived {
			own = append(own, a)
			ownIDs[a.ID] = true
		}
	}
	scope := scopeKeep
	title := T(locale, msgWalletTitle, esc(m.HouseholdName))
	if child {
		scope, title = scopeChild, T(locale, msgWalletTitleChild)
	}
	if len(own) == 0 {
		if child {
			return reply{Text: title + "\n\n" + esc(T(locale, msgWalletEmptyChild)), HTML: true, Scope: scope}, nil
		}
		return reply{Text: title + "\n\n" + T(locale, msgWalletEmpty, esc(m.HouseholdName)), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
	}
	lines := []string{title, ""}
	for _, a := range own {
		lines = append(lines, T(locale, msgWalletLine, esc(accountName(a)), esc(money(locale, a.BalanceMinor, a.Currency))))
	}

	if c.Planning != nil {
		goals, err := c.Planning.ListGoals(ctx, u.ID, m.HouseholdID, false)
		if err != nil {
			return reply{}, err
		}
		var mine []string
		for _, g := range goals {
			if !ownIDs[g.AccountID] || g.Archived {
				continue
			}
			line := T(locale, msgWalletGoal, esc(clip(g.Title, 60)), pair(locale, g.SavedMinor, g.TargetMinor, g.Currency), g.Percent)
			if g.Achieved || g.SavedMinor >= g.TargetMinor {
				line += "\n" + T(locale, msgWalletGoalDone)
			} else {
				line += "\n" + T(locale, msgWalletGoalLeft, esc(money(locale, g.TargetMinor-g.SavedMinor, g.Currency)))
			}
			mine = append(mine, line)
		}
		switch {
		case len(mine) > 0:
			lines = append(lines, "")
			lines = append(lines, mine...)
		case child:
			lines = append(lines, "", T(locale, msgWalletNoGoal))
		}
	}

	recent, err := c.recentEntries(ctx, u, m, own, child)
	if err != nil {
		return reply{}, err
	}
	lines = append(lines, "", T(locale, msgWalletRecent))
	if len(recent) == 0 {
		lines = append(lines, T(locale, msgWalletNoRecent))
	} else {
		cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, true)
		if err != nil {
			return reply{}, err
		}
		names, err := c.Data.Members(ctx, u.ID, m.HouseholdID)
		if err != nil {
			return reply{}, err
		}
		now := c.now().In(location(m.Timezone))
		for _, t := range recent {
			lines = append(lines, walletEntry(locale, t, ownIDs, cats, names, now))
		}
	}
	if child {
		lines = append(lines, "", T(locale, msgWalletHint))
	}
	return reply{Text: capText(strings.Join(lines, "\n")), HTML: true, Markup: appButton(locale, c.AppURL), Scope: scope}, nil
}

// recentEntries are the newest expense, income and transfer entries touching
// the member's own accounts. A child's history is its wallet already; an
// adult's is read per own account (at most walletAccountsMax of them).
func (c *Money) recentEntries(ctx context.Context, u BotUser, m Membership, own []ledger.Account, child bool) ([]ledger.Transaction, error) {
	keep := func(t ledger.Transaction) bool {
		return t.Type == ledger.TypeExpense || t.Type == ledger.TypeIncome || t.Type == ledger.TypeTransfer
	}
	var out []ledger.Transaction
	seen := map[int64]bool{}
	add := func(items []ledger.Transaction) {
		for _, t := range items {
			if keep(t) && !seen[t.ID] {
				seen[t.ID] = true
				out = append(out, t)
			}
		}
	}
	if child {
		page, err := c.Ledger.ListTransactions(ctx, u.ID, m.HouseholdID, ledger.Filter{Limit: 20})
		if err != nil {
			return nil, err
		}
		add(page.Items)
	} else {
		for i, a := range own {
			if i == walletAccountsMax {
				break
			}
			page, err := c.Ledger.ListTransactions(ctx, u.ID, m.HouseholdID, ledger.Filter{AccountID: a.ID, Limit: walletRecent * 2})
			if err != nil {
				return nil, err
			}
			add(page.Items)
		}
	}
	slices.SortStableFunc(out, func(a, b ledger.Transaction) int {
		if c := b.OccurredAt.Compare(a.OccurredAt); c != 0 {
			return c
		}
		return cmp.Compare(b.ID, a.ID)
	})
	if len(out) > walletRecent {
		out = out[:walletRecent]
	}
	return out, nil
}

// kidCard: a confirmation card for a child is the money a parent gave it.
func kidCard(m Membership, tx ledger.Transaction) bool {
	return m.Role == access.RoleChild && tx.Type == ledger.TypeTransfer
}

// kidConfirmCard is the confirmation card worded for a child: who gave how
// much into which of its accounts ("Dadam sizga 20 000 soʻm berdi"), with
// "Oldim" / "Olmadim". Nothing is said about the account the money came from.
func (c *Money) kidConfirmCard(ctx context.Context, userID int64, m Membership, tx ledger.Transaction, names map[int64]string, locale string, mode cardMode, outcome string) (reply, error) {
	accs, err := c.Ledger.ListAccounts(ctx, userID, m.HouseholdID, true)
	if err != nil {
		return reply{}, err
	}
	author := esc(memberName(locale, names, tx.CreatedBy))
	amount := tx.AmountMinor
	currency := tx.Currency
	if tx.ToAmountMinor != nil && tx.ToCurrency != nil {
		amount, currency = *tx.ToAmountMinor, *tx.ToCurrency
	}
	sum := esc(money(locale, amount, currency))
	var lines []string
	switch mode {
	case cardRequest:
		lines = []string{T(locale, msgKidGiftTitle, author, sum)}
	case cardChanged:
		lines = []string{T(locale, msgKidGiftChanged, author, sum)}
	case cardRetry:
		lines = []string{T(locale, msgConfirmChanged), "", T(locale, msgKidGiftCard, author, sum)}
	default:
		lines = []string{T(locale, msgKidGiftCard, author, sum)}
	}
	lines = append(lines, "")
	if tx.ToAccountID != nil {
		if a := accountByID(accs, *tx.ToAccountID); a != nil {
			lines = append(lines, T(locale, msgKidGiftTo, esc(accountName(*a))))
		}
	}
	if tx.Purpose != nil {
		lines = append(lines, T(locale, msgKidGiftFor, purposeName(locale, *tx.Purpose)))
	}
	now := c.now().In(location(m.Timezone))
	lines = append(lines, T(locale, msgLineDay, dayLabel(locale, tx.OccurredAt, now)))
	if tx.Note != "" {
		lines = append(lines, T(locale, msgLineNote, esc(clip(tx.Note, 200))))
	}
	rep := reply{HTML: true}
	if mode == cardDone {
		lines = append(lines, "", outcome)
	} else {
		lines = append(lines, "", T(locale, msgKidGiftAsk))
		rep.Markup = keyboard([]models.InlineKeyboardButton{
			{Text: T(locale, msgBtnKidAccept), CallbackData: cbData(cbAccept, m.HouseholdID, tx.ID, tx.Version())},
			{Text: T(locale, msgBtnKidReject), CallbackData: cbData(cbReject, m.HouseholdID, tx.ID, tx.Version())},
		})
	}
	rep.Text = strings.Join(lines, "\n")
	return rep, nil
}

// walletEntry is one line of /hamyon, from the wallet's side: money from
// someone else names who gave it, never the account it came from.
func walletEntry(locale string, t ledger.Transaction, own map[int64]bool, cats []ledger.Category, names map[int64]string, now time.Time) string {
	day := dayLabel(locale, t.OccurredAt, now)
	sum := esc(money(locale, t.AmountMinor, t.Currency))
	label := func() string {
		parts := []string{}
		if t.CategoryID != nil {
			if cc := categoryByID(cats, *t.CategoryID); cc != nil {
				parts = append(parts, esc(cc.Name))
			}
		}
		if t.Note != "" {
			parts = append(parts, esc(clip(t.Note, reportNoteRune)))
		}
		if len(parts) == 0 {
			return "—"
		}
		return strings.Join(parts, " · ")
	}
	if t.Type == ledger.TypeTransfer {
		from := own[t.Account()]
		to := t.ToAccountID != nil && own[*t.ToAccountID]
		switch {
		case to && !from:
			if t.ToAmountMinor != nil && t.ToCurrency != nil {
				sum = esc(money(locale, *t.ToAmountMinor, *t.ToCurrency))
			}
			return T(locale, msgWalletGift, day, sum, esc(memberName(locale, names, t.CreatedBy)))
		case from && !to:
			return T(locale, msgWalletOut, day, sum, esc(T(locale, msgWalletMoveOut)))
		}
		return T(locale, msgWalletMove, day, sum)
	}
	if t.Type == ledger.TypeIncome {
		return T(locale, msgWalletIn, day, sum, label())
	}
	return T(locale, msgWalletOut, day, sum, label())
}
