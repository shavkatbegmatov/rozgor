package bot

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// ── Several entries in one message ──────────────────────────────────────────
//
// A private message of several lines with an amount each ("non 5000\nsut
// 12000\ntaksi 20000"; quickentry.Lines) is answered as one list
// (draftLines), like a list of forwarded bank messages (bank_lists.go): a
// line per entry with what it will be written with, «Hammasini yozish», a
// numbered button per entry that opens it as a draft of its own
// (draftTyped), and «Yopish». Nothing is written before a press.
//
// Each line is resolved as a quick entry is (record), only without writing:
// categories and accounts are listed once per message, a taught phrase is
// only looked up (PeekAlias — its use is not counted), the account last used
// through the bot is read once, and a utility bill's words link the line by
// the single entry's rule (entryLink). A line naming a currency without an
// account waits to be opened (❔). The lines that are not entries are shown
// in one block, to be sent again on their own, and are never written; the
// lines after quickentry.MaxLines are only counted.
//
// Each line is written at most once: its clientId is derived from the
// message and the line's number (lineClientID), so a redelivered message,
// a second press, or a line opened and saved on its own is found recorded,
// not written again. A list teaches no phrase; a line opened on its own
// teaches its note when the user picks the category (saveDraft).

// unreadRunes bounds the copy of an unreadable line a list keeps to show.
const unreadRunes = 24

// entryList answers a message of several entries with its list.
func (c *Money) entryList(ctx context.Context, in Incoming, lines []quickentry.Line, dropped int, locale string) (reply, error) {
	if !c.Limit.Allow(in.From.ID) {
		return reply{Text: T(locale, msgRateLimited)}, nil
	}
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, err
	}
	m, rep, ok, err := c.household(ctx, u, locale, in.MessageID)
	if !ok {
		return rep, err
	}
	// A child records into its own wallet (6-bosqich).
	if !(access.Membership{Role: m.Role}).Can(access.WriteWallet) {
		return roleRefusal(locale, m, msgForbiddenWrite), nil
	}
	accs, cats, err := c.lists(ctx, u, m)
	if err != nil {
		return ledgerErrorReply(locale, err)
	}
	// 6-bosqich: a child's lines go into its own wallet (ListAccounts shows
	// it nothing else), without taught phrases or utility links.
	child := m.Role == access.RoleChild
	if len(usableAccounts(accs, m.MemberID, "")) == 0 {
		// Not a line could be written: said as for a single entry.
		if child {
			return reply{Text: T(locale, msgChildNoAccount)}, nil
		}
		return reply{Text: T(locale, msgNoAccount, esc(m.HouseholdName)), HTML: true}, nil
	}
	now := c.now().In(location(m.Timezone))
	var lastErr, linkErr error
	last := c.lastBotAccount(ctx, u, m, &lastErr)
	svcs := c.serviceLinker(ctx, u.ID, m.HouseholdID)
	list := smartDraft{kind: draftLines, hh: m.HouseholdID, dropped: dropped}
	for _, l := range lines {
		if l.Err != nil {
			list.unread = append(list.unread, clip(cleanNote(l.Text), unreadRunes))
			continue
		}
		ch, found, pick, err := c.pickEntry(ctx, u, m, l.Draft, cats, accs, c.Data.PeekAlias, last)
		switch {
		case err != nil:
			return internalReply(locale), err
		case !found:
			return reply{Text: T(locale, msgNoCategory)}, nil
		case lastErr != nil:
			return internalReply(locale), lastErr
		}
		d := smartDraft{
			kind: draftTyped, hh: m.HouseholdID, typ: string(l.Draft.Kind), amount: l.Draft.Amount,
			currency: cmp.Or(l.Draft.Currency, m.BaseCurrency), note: ch.note,
			clientID: lineClientID(in.ChatID, in.MessageID, l.No),
		}
		if pick == pickOK {
			link, err := entryLink(svcs, l.Draft.Kind, child, &ch)
			linkErr = cmp.Or(linkErr, err)
			d.accountID, d.currency, d.link = ch.acc.ID, ch.acc.Currency, linkCopy(link)
		}
		if !ch.fallback {
			d.categoryID = ch.cat.ID // the catch-all is left unset: shown as not chosen
		}
		at := now.AddDate(0, 0, -l.Draft.DaysAgo)
		d.occurredAt = &at
		d.small = isSmallSom(ledger.Transaction{Currency: d.currency, AmountMinor: d.amount}) && typedPlain(l.Text, d.amount)
		list.batch = append(list.batch, batchItem{draft: d, msgID: in.MessageID})
	}
	list, ok = c.Drafts.Open(in.From.ID, list)
	if !ok {
		return reply{Text: T(locale, msgDraftFull)}, nil
	}
	rep = c.batchView(locale, m, list, accs, cats)
	rep.ReplyTo = in.MessageID
	return rep, linkErr
}

// linkCopy keeps of a service what a typed line's link needs (linkFor and
// the name shown), nothing else.
func linkCopy(svc *utility.UtilityService) *utility.UtilityService {
	if svc == nil {
		return nil
	}
	return &utility.UtilityService{ID: svc.ID, Kind: svc.Kind, Name: svc.Name, CategoryID: svc.CategoryID}
}

// noteText is the note a draft is written with: a typed line's own note, a
// bank message's merchant, a receipt's shop.
func (d smartDraft) noteText() string {
	if d.kind == draftTyped {
		return d.note
	}
	return cmp.Or(d.merchant, d.shop)
}

// alreadyKey says that the draft's message (typed line) was recorded before.
func (d smartDraft) alreadyKey() string {
	if d.kind == draftTyped {
		return msgTypedAlready
	}
	return msgBankAlready
}

// linkFor is the utility service a typed line is written linked to in
// category cat: its service, while cat allows it (the single entry's rule).
func (d smartDraft) linkFor(cat *ledger.Category) *utility.UtilityService {
	if d.link == nil || cat == nil || d.typ != ledger.TypeExpense || !linkAllowed(*cat, *d.link) {
		return nil
	}
	return d.link
}

// createDraft records a draft through the ledger. A typed line's utility
// link the ledger refuses because the service was archived after the line
// was read is dropped: a link never keeps an entry from being written.
func (c *Money) createDraft(ctx context.Context, userID, hh int64, in ledger.NewTransaction) (ledger.Transaction, bool, error) {
	tx, created, err := c.Ledger.CreateTransaction(ctx, userID, hh, in)
	var ae *access.ArchivedError
	if in.UtilityServiceID != 0 && errors.As(err, &ae) && ae.Field == "utilityServiceId" {
		in.UtilityServiceID = 0
		return c.Ledger.CreateTransaction(ctx, userID, hh, in)
	}
	return tx, created, err
}

// listWidths bound the parts of a typed list's line (runes): the note, the
// names (category, account, service) and the copy of an unreadable line.
type listWidths struct{ note, name, unread int }

// listWidthSteps go from the roomiest down: a list of many entries with long
// notes and names is shortened until it fits in one message (capText after
// the last step, so it is always sent).
var listWidthSteps = []listWidths{{32, 24, unreadRunes}, {24, 16, 16}, {16, 12, 12}, {12, 8, 8}, {8, 6, 6}}

// linesText is a draftLines list's text: one line per entry and the lines
// that are not entries in one block. The account is named once under the
// title when every ready entry has the same one, else on each line.
func (c *Money) linesText(locale string, m Membership, d smartDraft, states []itemState, n listCounts, accs []ledger.Account, cats []ledger.Category) string {
	now := c.now().In(location(m.Timezone))
	today, _ := dayBounds(now)
	var shared *ledger.Account
	perLine, small := false, false
	for i, it := range d.batch {
		if states[i] != stateReady {
			continue
		}
		small = small || it.draft.small
		switch a := accountByID(accs, it.draft.accountID); {
		case shared == nil:
			shared = a
		case a != nil && a.ID != shared.ID:
			perLine = true
		}
	}
	render := func(w listWidths) string {
		lines := []string{T(locale, msgLinesTitle, len(d.batch), esc(m.HouseholdName))}
		if shared != nil && !perLine {
			lines = append(lines, T(locale, msgDraftAccount, esc(accountName(*shared))))
		}
		lines = append(lines, "")
		for i, it := range d.batch {
			dr := it.draft
			line := strconv.Itoa(i+1) + ". "
			if dr.occurredAt != nil {
				if t := dr.occurredAt.In(now.Location()); !startOfDay(t).Equal(today) {
					line += dayLabel(locale, t, now) + " · "
				}
			}
			line += signOf(dr.typ) + " " + esc(money(locale, dr.amount, dr.currency))
			if dr.note != "" {
				line += " · " + esc(clip(dr.note, w.note))
			}
			lines = append(lines, itemLine(locale, states[i], line, func() string {
				var s strings.Builder
				cat := itemCategory(dr, cats)
				if cat != nil {
					s.WriteString(" → " + esc(clip(cat.Name, w.name)))
				}
				if a := accountByID(accs, dr.accountID); perLine && a != nil {
					s.WriteString(" · 👛 " + esc(clip(accountName(*a), w.name)))
				}
				if l := dr.linkFor(cat); l != nil {
					s.WriteString(" · 🔗 " + esc(clip(l.Name, w.name)))
				}
				if dr.small {
					s.WriteString(" ⚠️")
				}
				return s.String()
			}))
		}
		lines = append(lines, "")
		var unread string
		if len(d.unread) > 0 {
			quoted := make([]string, len(d.unread))
			for i, s := range d.unread {
				quoted[i] = "«" + esc(clip(s, w.unread)) + "»"
			}
			unread = T(locale, msgLinesUnread, strings.Join(quoted, ", "))
		}
		return strings.Join(append(lines, listFooter(locale, d, n, unread, small)...), "\n")
	}
	var text string
	for _, w := range listWidthSteps {
		if text = render(w); utf16Len(text) <= maxMessageUnits {
			return text
		}
	}
	return capText(text)
}

// startOfDay is the start of t's day in t's location.
func startOfDay(t time.Time) time.Time {
	day, _ := dayBounds(t)
	return day
}
