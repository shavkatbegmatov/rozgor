package bot

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// ── Sirli xarajat from the bot: /sirli ──────────────────────────────────────
//
// "/sirli 250 ming velosiped Aliga" records a secret expense (ledger
// secret.go): its category and note stay hidden from everyone but its author
// until a reveal date. A secret is set only when the expense is created, so
// nothing is written before the date is chosen. The text is parsed and
// resolved like a quick entry (resolveEntry: the category from a taught
// phrase — read with PeekAlias, the use not counted —, the parser's guess or
// the catch-all; the account as usual) into a draft kept in memory (Drafts,
// draftSecret), which the user saves with a preset ("1 hafta", "2 hafta",
// "1 oy", "3 oy") or a typed date (askSecretDate). Saving is one
// CreateTransaction with SecretUntil and a clientId derived from the /sirli
// message, so a double tap, a redelivered callback or a redelivered command
// writes once; the draft then stays (until draftTTL) remembering what it
// saved, and its buttons show that instead of writing again.
//
// Nothing else of the quick entry applies: no phrase is taught or counted,
// no utility link, no budget lines, no gift hint, no correction buttons
// (they would act on the sealed form) — only "Oʻchirish"; changes are made in
// the app. The real category and note appear only in the author's private
// chat (the draft and the confirmation, from the draft itself); everything
// the ledger returns to the bot is sealed (the bot never sets
// ledger.ShowOwnSecrets), and so is every report, alert and notification.
// A child may not write one (the ledger refuses it too), a viewer writes
// nothing, and in a group the command is refused.

// Callback data of the secret draft's buttons (the strict "<op>:<decimal>…"
// format of parseAction; <draft> is the draft's token, 1..999 999 999):
//
//	"xp:<household>:<draft>:<preset>"  seal until a preset date (secretPresets) and save
//	"xd:<household>:<draft>"           ask for a typed date (askSecretDate)
//	"xv:<household>:<draft>"           back to the draft (closes the question)
//	"xc:<household>:<draft>"           cancel: nothing is written
//
// A draft is found only among the pressing user's own drafts of this kind,
// by token and household together, so a forged or foreign token is "gone".
const (
	cbSecretPreset = "xp"
	cbSecretAsk    = "xd"
	cbSecretView   = "xv"
	cbSecretCancel = "xc"
)

func init() {
	for op, n := range map[string]int{cbSecretPreset: 3, cbSecretAsk: 2, cbSecretView: 2, cbSecretCancel: 2} {
		fieldCount[op] = n
	}
}

func isSecretOp(op string) bool {
	switch op {
	case cbSecretPreset, cbSecretAsk, cbSecretView, cbSecretCancel:
		return true
	}
	return false
}

// secretPresets are the reveal dates offered, in button order: a week and two
// from today, a month and three (the same day, or the month's last).
var secretPresets = []struct {
	id           int64
	key          string
	days, months int
}{
	{1, msgBtnSecretWeek, 7, 0},
	{2, msgBtnSecret2Weeks, 14, 0},
	{3, msgBtnSecretMonth, 0, 1},
	{4, msgBtnSecret3Months, 0, 3},
}

// presetDate is the reveal date of a preset counted from today (a civil
// date in the household's time zone).
func presetDate(today time.Time, id int64) (time.Time, bool) {
	for _, p := range secretPresets {
		if p.id == id {
			if p.months > 0 {
				return addMonths(today, p.months), true
			}
			return today.AddDate(0, 0, p.days), true
		}
	}
	return time.Time{}, false
}

// addMonths moves a civil date n months on, keeping the day or taking the
// month's last (31 January + 1 month = 28 or 29 February).
func addMonths(d time.Time, n int) time.Time {
	y, m, day := d.Date()
	first := time.Date(y, m+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(day, last), 0, 0, 0, 0, time.UTC)
}

// secretRange is the first and the last reveal date the ledger accepts:
// tomorrow and ledger.MaxSecretDays ahead.
func secretRange(today time.Time) (time.Time, time.Time) {
	return today.AddDate(0, 0, 1), today.AddDate(0, 0, ledger.MaxSecretDays)
}

func inSecretRange(d, today time.Time) bool {
	first, last := secretRange(today)
	return !d.Before(first) && !d.After(last)
}

// The typed reveal dates: "15.12.2026", "15.12" and "2026-12-15".
var (
	dateDMY = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})$`)
	dateDM  = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})$`)
	dateISO = regexp.MustCompile(`^(\d{4})-(\d{1,2})-(\d{1,2})$`)
)

// dateLike reports whether text is written as a typed reveal date (a late
// answer to an expired date question is explained, never recorded).
func dateLike(text string) bool {
	s := strings.TrimSpace(text)
	return dateDMY.MatchString(s) || dateDM.MatchString(s) || dateISO.MatchString(s)
}

// parseSecretDate reads a typed reveal date: "15.12.2026", "2026-12-15", or
// "15.12" — this year's, or next year's when this year's is already past
// (or does not exist: 29.02). ok is false for anything else or a day that
// does not exist. The range is checked apart (inSecretRange).
func parseSecretDate(text string, today time.Time) (time.Time, bool) {
	s := strings.TrimSpace(text)
	num := func(v string) int { n, _ := strconv.Atoi(v); return n }
	if p := dateDMY.FindStringSubmatch(s); p != nil {
		return civilDate(num(p[3]), num(p[2]), num(p[1]))
	}
	if p := dateISO.FindStringSubmatch(s); p != nil {
		return civilDate(num(p[1]), num(p[2]), num(p[3]))
	}
	if p := dateDM.FindStringSubmatch(s); p != nil {
		if d, ok := civilDate(today.Year(), num(p[2]), num(p[1])); ok && !d.Before(today) {
			return d, true
		}
		return civilDate(today.Year()+1, num(p[2]), num(p[1]))
	}
	return time.Time{}, false
}

// civilDate is the date (midnight UTC) when it exists.
func civilDate(y, m, d int) (time.Time, bool) {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t, t.Year() == y && int(t.Month()) == m && t.Day() == d
}

// dateExamples are the three ways to type a sample date (a month from today).
func dateExamples(today time.Time) []any {
	d := addMonths(today, 1)
	return []any{d.Format("02.01.2006"), d.Format("02.01"), d.Format(time.DateOnly)}
}

// secretClientID is the idempotency key of the secret expense of one /sirli
// message (every draft of it saves the same expense).
func secretClientID(chatID int64, messageID int) string {
	return uuidOf("rozgor/bot/secret/v1:" + strconv.FormatInt(chatID, 10) + ":" + strconv.Itoa(messageID))
}

// ── The command ─────────────────────────────────────────────────────────────

// secretCommand is "/sirli <entry>": the draft with its date buttons. Nothing
// is written.
func (c *Money) secretCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	text := commandArg(in.Text)
	if text == "" {
		return reply{Text: T(locale, msgSecretUsage), HTML: true}, true, nil
	}
	d, perr := quickentry.Parse(text)
	switch {
	case errors.Is(perr, quickentry.ErrNoAmount):
		return reply{Text: T(locale, msgSecretUsage), HTML: true, ReplyTo: in.MessageID}, true, nil
	case perr != nil:
		rep := parseErrorReply(locale, perr)
		rep.ReplyTo = in.MessageID
		return rep, true, nil
	case d.Kind != quickentry.Expense:
		return reply{Text: T(locale, msgSecretNotExpense), ReplyTo: in.MessageID}, true, nil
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
	switch {
	case m.Role == access.RoleChild: // parents keep seeing what a child spends on
		return childRefusal(locale), true, nil
	case !canWrite(m):
		return roleRefusal(locale, m, msgForbiddenWrite), true, nil
	}
	ch, rep, ok, err := c.resolveEntry(ctx, u, m, d, c.Data.PeekAlias, locale)
	if !ok {
		rep.ReplyTo = in.MessageID
		return rep, true, err
	}
	now := c.now().In(location(m.Timezone))
	occurred := now.AddDate(0, 0, -d.DaysAgo)
	draft := smartDraft{
		kind: draftSecret, hh: m.HouseholdID, typ: ledger.TypeExpense, amount: d.Amount, currency: ch.acc.Currency,
		occurredAt: &occurred, accountID: ch.acc.ID, categoryID: ch.cat.ID, clientID: secretClientID(in.ChatID, in.MessageID),
		note: ch.note, catName: ch.cat.Name, accName: accountName(ch.acc), fallback: ch.fallback,
		small: isSmallSom(ledger.Transaction{Currency: ch.acc.Currency, AmountMinor: d.Amount}) && typedPlain(text, d.Amount),
	}
	draft, ok = c.Drafts.Open(in.From.ID, draft)
	if !ok {
		return reply{Text: T(locale, msgDraftFull)}, true, nil
	}
	v := secretDraftView(locale, m, draft, now)
	v.ReplyTo = in.MessageID
	return v, true, nil
}

// secretLines describe the draft: amount, category, account, day and note
// (the real ones: this is the author's private chat).
func secretLines(locale string, d smartDraft, now time.Time, warnSmall bool) []string {
	lines := []string{T(locale, msgLineAmount, esc(money(locale, d.amount, d.currency)))}
	if warnSmall && d.small {
		lines = append(lines, T(locale, msgSecretSmall,
			esc(money(locale, d.amount, d.currency)), esc(money(locale, d.amount*slipFactor, d.currency))))
	}
	if d.fallback {
		lines = append(lines, T(locale, msgSecretCatFallback, esc(d.catName)))
	} else {
		lines = append(lines, T(locale, msgLineCategory, esc(d.catName)))
	}
	lines = append(lines, T(locale, msgLineAccount, esc(d.accName)))
	if d.occurredAt != nil {
		lines = append(lines, T(locale, msgLineDay, dayLabel(locale, *d.occurredAt, now)))
	}
	if d.note != "" {
		lines = append(lines, T(locale, msgLineNote, esc(clip(d.note, 100))))
	}
	return lines
}

// secretDraftView is the draft with the date buttons.
func secretDraftView(locale string, m Membership, d smartDraft, now time.Time) reply {
	lines := append([]string{T(locale, msgSecretTitle, esc(m.HouseholdName)), ""}, secretLines(locale, d, now, true)...)
	lines = append(lines, "", T(locale, msgSecretDraftHint))
	var presets []models.InlineKeyboardButton
	for _, p := range secretPresets {
		presets = append(presets, button(T(locale, p.key), cbData(cbSecretPreset, d.hh, d.token, p.id)))
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(
		presets[:2], presets[2:],
		[]models.InlineKeyboardButton{button(T(locale, msgBtnSecretTypeDate), cbData(cbSecretAsk, d.hh, d.token))},
		[]models.InlineKeyboardButton{button(T(locale, msgBtnDraftCancel), cbData(cbSecretCancel, d.hh, d.token))},
	)}
}

// secretDateButtons are the date question's: back to the draft, or cancel it.
func secretDateButtons(locale string, d smartDraft) *models.InlineKeyboardMarkup {
	return keyboard([]models.InlineKeyboardButton{
		button(T(locale, msgBtnBack), cbData(cbSecretView, d.hh, d.token)),
		button(T(locale, msgBtnDraftCancel), cbData(cbSecretCancel, d.hh, d.token)),
	})
}

// secretDatePrompt asks for the reveal date in the next message.
func secretDatePrompt(locale string, d smartDraft, today time.Time) reply {
	first, last := secretRange(today)
	args := append(dateExamples(today), fullDate(locale, first), fullDate(locale, last))
	lines := []string{
		T(locale, msgSecretDatePrompt, args...),
		"",
		T(locale, msgSecretSummary, esc(money(locale, d.amount, d.currency)), esc(d.catName), esc(d.accName)),
		"",
		T(locale, msgSecretPromptWarn),
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: secretDateButtons(locale, d)}
}

// secretRangeText says which reveal dates are possible.
func secretRangeText(locale string, today time.Time) string {
	first, last := secretRange(today)
	return T(locale, msgSecretDateRange, fullDate(locale, first), fullDate(locale, last))
}

// secretStillOpen explains why a typed date was not taken; the question stays.
func secretStillOpen(locale string, d smartDraft, why string) reply {
	return reply{Text: why + "\n\n" + T(locale, msgStillOpen), HTML: true, Markup: secretDateButtons(locale, d)}
}

// secretSavedView confirms a saved secret expense with its reveal date; the
// only button deletes it (everything else is changed in the app).
func secretSavedView(locale string, m Membership, d smartDraft, now time.Time) reply {
	lines := append([]string{T(locale, msgSecretSaved, esc(m.HouseholdName)), ""}, secretLines(locale, d, now, false)...)
	lines = append(lines, "", T(locale, msgSecretReveal, fullDate(locale, d.until)))
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(
		[]models.InlineKeyboardButton{button(T(locale, msgBtnDelete), cbData(cbDelete, d.hh, d.savedTx))})}
}

// closeSecretQuestion closes the user's date question about d, if open.
func (c *Money) closeSecretQuestion(tg int64, d smartDraft) {
	if q, st := c.Dialogs.Get(tg); st == dialogOpen && q.kind == askSecretDate && q.target == d.token {
		c.Dialogs.Clear(tg)
	}
}

// closeSecret forgets the draft and its date question.
func (c *Money) closeSecret(tg int64, d smartDraft) {
	c.Drafts.Close(tg, d.token)
	c.closeSecretQuestion(tg, d)
}

// ── Saving ──────────────────────────────────────────────────────────────────

// secretOutcome is how a save ended.
type secretOutcome uint8

const (
	secretFailed     secretOutcome = iota // nothing written; the draft is closed (or an internal error)
	secretSaved                           // written now or before (the same /sirli message)
	secretOutOfRange                      // the date is no longer in range: nothing written, the draft stays
)

// saveSecret writes the draft sealed until `until` (a civil date) as the
// user: the one write of a secret expense. On success the draft remembers
// the transaction, so a later press shows it instead of writing again.
func (c *Money) saveSecret(ctx context.Context, u BotUser, m Membership, tg int64, d smartDraft, until, now time.Time, locale string) (reply, string, secretOutcome, error) {
	at := now
	if d.occurredAt != nil {
		at = *d.occurredAt
	}
	tx, created, err := c.Ledger.CreateTransaction(ctx, u.ID, m.HouseholdID, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: d.amount, AccountID: d.accountID, CategoryID: d.categoryID,
		OccurredAt: &at, Note: d.note, ClientID: d.clientID, Source: ledger.SourceBot, SecretUntil: &until,
	})
	var ve *access.ValidationError
	switch {
	case err == nil:
	case errors.Is(err, access.ErrConflict) && tx.ID != 0:
		// This /sirli message was saved before with another date (another
		// draft of a redelivered command), or changed in the app since.
		c.closeSecret(tg, d)
		v, verr := c.view(ctx, u, m.HouseholdID, tx, locale)
		if verr != nil {
			return internalReply(locale), T(locale, msgInternalError), secretFailed, verr
		}
		v.Text = esc(T(locale, msgSecretAlready)) + "\n\n" + v.Text
		return v, T(locale, msgSecretAlreadyToast), secretSaved, nil
	case errors.As(err, &ve) && ve.Fields["secretUntil"] == access.ReasonOutOfRange:
		return reply{}, "", secretOutOfRange, nil
	case errors.Is(err, access.ErrForbidden):
		c.closeSecret(tg, d)
		text := T(locale, msgForbiddenShort)
		return reply{Text: text}, text, secretFailed, nil
	case errors.As(err, &ve), errors.Is(err, access.ErrArchived), errors.Is(err, access.ErrNotFound),
		errors.Is(err, access.ErrCurrencyMismatch):
		// The account or the category went away (archived, deleted, no longer shared).
		c.closeSecret(tg, d)
		text := T(locale, msgSecretDraftStale)
		return reply{Text: text}, text, secretFailed, nil
	default:
		return internalReply(locale), T(locale, msgInternalError), secretFailed, err
	}
	c.closeSecretQuestion(tg, d)
	d.savedTx, d.until = tx.ID, until
	c.Drafts.Put(tg, d)
	toast := T(locale, msgSecretSavedToast)
	if !created {
		toast = T(locale, msgSecretAlreadyToast)
	}
	return secretSavedView(locale, m, d, now), toast, secretSaved, nil
}

// ── Buttons and the typed date ──────────────────────────────────────────────

// secretAction runs a secret draft's button for the pressing Telegram user.
func (c *Money) secretAction(ctx context.Context, u BotUser, a action, cb Callback, locale string) (callbackResult, error) {
	tg := cb.From.ID
	gone := callbackResult{Toast: T(locale, msgDraftGone), Edit: &reply{Text: T(locale, msgSecretGone)}}
	d, ok := c.Drafts.Get(tg, a.hh, a.id)
	if !ok || d.kind != draftSecret {
		return gone, nil
	}
	m, err := c.membership(ctx, u.ID, a.hh)
	if errors.Is(err, access.ErrNotFound) {
		c.closeSecret(tg, d)
		return gone, nil
	}
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	today, now := c.civilToday(m)
	if d.savedTx != 0 {
		return c.secretShowSaved(ctx, u, m, d, now, locale)
	}
	if a.op == cbSecretCancel {
		c.closeSecret(tg, d)
		return callbackResult{Toast: T(locale, msgDraftCancelToast), Edit: &reply{Text: T(locale, msgSecretCancelled)}}, nil
	}
	if !canWrite(m) { // the role changed since the draft was made
		c.closeSecret(tg, d)
		text := T(locale, msgForbiddenShort)
		return callbackResult{Toast: text, Edit: &reply{Text: text}}, nil
	}
	switch a.op {
	case cbSecretView:
		c.closeSecretQuestion(tg, d)
		v := secretDraftView(locale, m, d, now)
		return callbackResult{Edit: &v}, nil

	case cbSecretAsk:
		if !c.Dialogs.Open(tg, dialog{kind: askSecretDate, hh: d.hh, target: d.token}) {
			return callbackResult{Toast: T(locale, msgDialogsFull)}, nil
		}
		v := secretDatePrompt(locale, d, today)
		return callbackResult{Toast: T(locale, msgAskToast), Edit: &v}, nil

	case cbSecretPreset:
		until, ok := presetDate(today, a.arg)
		if !ok {
			return callbackResult{Toast: T(locale, msgStaleButton)}, nil
		}
		rep, toast, outcome, err := c.saveSecret(ctx, u, m, tg, d, until, now, locale)
		if outcome == secretOutOfRange { // midnight passed between the ledger's clock and ours
			return callbackResult{Toast: clip(secretRangeText(locale, today), 190)}, nil
		}
		return callbackResult{Toast: toast, Edit: &rep}, err
	}
	return callbackResult{Toast: T(locale, msgStaleButton)}, nil
}

// secretShowSaved answers a press on a draft that is already saved: the
// saved expense again, never a second write.
func (c *Money) secretShowSaved(ctx context.Context, u BotUser, m Membership, d smartDraft, now time.Time, locale string) (callbackResult, error) {
	tx, err := c.Ledger.GetTransaction(ctx, u.ID, d.hh, d.savedTx)
	if errors.Is(err, access.ErrNotFound) {
		text := T(locale, msgTxNotFound)
		return callbackResult{Toast: text, Edit: &reply{Text: text}}, nil
	}
	if err != nil {
		return callbackResult{}, err
	}
	toast := T(locale, msgSecretAlreadyToast)
	if !tx.Secret { // revealed or unsealed in the app since
		v, err := c.view(ctx, u, d.hh, tx, locale)
		return callbackResult{Toast: toast, Edit: &v}, err
	}
	v := secretSavedView(locale, m, d, now)
	return callbackResult{Toast: toast, Edit: &v}, nil
}

// answerSecretDate takes the user's text as the reveal date of their open
// secret draft and saves it. An unreadable or out-of-range date leaves the
// question open; once saved, the answering message is remembered (answered),
// so Telegram delivering it again records nothing.
func (c *Money) answerSecretDate(ctx context.Context, u BotUser, m Membership, in Incoming, q dialog, locale string) (reply, error) {
	tg := in.From.ID
	d, ok := c.Drafts.Get(tg, q.hh, q.target)
	if !ok || d.kind != draftSecret || d.savedTx != 0 {
		c.Dialogs.Clear(tg)
		return reply{Text: T(locale, msgSecretGone), ReplyTo: in.MessageID}, nil
	}
	today, now := c.civilToday(m)
	var rep reply
	var err error
	switch until, ok := parseSecretDate(in.Text, today); {
	case !ok:
		rep = secretStillOpen(locale, d, T(locale, msgSecretDateBad, dateExamples(today)...))
	case !inSecretRange(until, today):
		rep = secretStillOpen(locale, d, secretRangeText(locale, today))
	default:
		var outcome secretOutcome
		rep, _, outcome, err = c.saveSecret(ctx, u, m, tg, d, until, now, locale)
		switch outcome {
		case secretSaved:
			c.Dialogs.Open(tg, dialog{kind: answered, hh: m.HouseholdID, target: d.token, answer: in.MessageID})
		case secretOutOfRange:
			rep = secretStillOpen(locale, d, secretRangeText(locale, today))
		}
	}
	rep.ReplyTo = in.MessageID
	return rep, err
}
