package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// Gaps (rotating savings in a circle, migrations/0009_gap.sql): /gap shows
// the current round of every open gap of the user's circles and what their
// households still owe; the gap reminder and /gap carry a "Toʻladim" button
// that records the payment (circle.Service.PayRound) as the pressing user:
//
//	"kg:<circle>:<gap>:<round>:<household>:<to>"   at most 2+5+4·13+2 = 61 bytes
//
// <to> is the round's recipient the button was made for: when the queue moved
// since, nothing is recorded (circle.ConflictRecipientChanged) and the user
// is told; a round is at most 30 (two base-36 characters at most). Like every
// circle button it works only in the private chat it was sent to and every id
// is resolved by the circle service as the pressing user.
const cbGapPaid = "kg"

// Sizes of /gap.
const (
	maxGapsShown   = 5
	maxGapButtons  = 6
	maxLabelButton = 30 // characters of a label on a button
)

func gapPath(circleID, gapID int64) string {
	return circlePath(circleID) + "/gaps/" + strconv.FormatInt(gapID, 10)
}

func (c *Money) gapRow(locale string, circleID, gapID int64) []models.InlineKeyboardButton {
	return webRow(T(locale, msgBtnOpenGap), c.AppURL, gapPath(circleID, gapID))
}

// potRowOf is the button that opens a pot, or the gap screen for a gap.
func (c *Money) potRowOf(locale string, circleID, potID int64, kind string) []models.InlineKeyboardButton {
	if kind == circle.KindGap {
		return c.gapRow(locale, circleID, potID)
	}
	return c.potRow(locale, circleID, potID)
}

func gapPaidButton(locale string, circleID, gapID int64, round int, householdID, toHouseholdID int64, label string) []models.InlineKeyboardButton {
	f := []int64{circleID, gapID, int64(round), householdID, toHouseholdID}
	if !validFields(f) || len(circleData(cbGapPaid, f...)) > maxCallbackData {
		return nil
	}
	return []models.InlineKeyboardButton{{
		Text: T(locale, msgBtnGapPaid, clip(label, maxLabelButton), round), CallbackData: circleData(cbGapPaid, f...),
	}}
}

// ── /gap ────────────────────────────────────────────────────────────────────

// gapCommand lists the open gaps of the user's circles: the current round
// (recipient, due date, progress), where each of the user's households
// stands in it, the past rounds they have not paid yet, and the payments
// waiting for their confirmation.
func (c *Money) gapCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return internalReply(locale), true, err
	}
	if len(hs) == 0 {
		return reply{Text: T(locale, msgNoHousehold), Markup: appButton(locale, c.AppURL)}, true, nil
	}
	if !slices.ContainsFunc(hs, func(m Membership) bool { return (access.Membership{Role: m.Role}).Can(access.ManageLedger) }) {
		return reply{Text: T(locale, msgCirclesAdultsOnly)}, true, nil
	}
	gaps, err := c.Circles.OpenGaps(ctx, u.ID)
	if err != nil {
		rep, err := ledgerErrorReply(locale, err)
		return rep, true, err
	}
	if len(gaps) == 0 {
		return reply{Text: T(locale, msgGapsNone), HTML: true,
			Markup: keyboard(webRow(T(locale, msgBtnOpenCircle), c.AppURL, "/circles"))}, true, nil
	}
	cs, err := c.Circles.List(ctx, u.ID)
	if err != nil {
		rep, err := ledgerErrorReply(locale, err)
		return rep, true, err
	}
	households := map[int64]map[int64]circle.Household{}
	for _, ci := range cs {
		m := map[int64]circle.Household{}
		for _, h := range ci.Households {
			m[h.HouseholdID] = h
		}
		households[ci.ID] = m
	}
	now := c.now()
	lines := []string{T(locale, msgGapsTitle)}
	var pay, open [][]models.InlineKeyboardButton
	for i, g := range gaps {
		if i == maxGapsShown {
			lines = append(lines, "", T(locale, msgGapsMore, len(gaps)-i))
			break
		}
		hh := households[g.CircleID]
		label := func(id int64) string { return hh[id].Label }
		var mine []int64
		for _, h := range hh {
			if h.IsMine && h.Active {
				mine = append(mine, h.HouseholdID)
			}
		}
		slices.Sort(mine)
		period := msgPeriodMonthly
		if g.Period == circle.PeriodWeekly {
			period = msgPeriodWeekly
		}
		lines = append(lines, "", T(locale, msgGapHead, esc(g.Title), esc(g.CircleName)),
			T(locale, msgGapTerms, esc(money(locale, g.ContributionMinor, g.Currency)), T(locale, period),
				esc(money(locale, g.PotMinor, g.Currency))))
		addPay := func(r circle.Round, h int64) {
			if len(pay) < maxGapButtons {
				if b := gapPaidButton(locale, g.CircleID, g.ID, r.Round, h, r.RecipientHouseholdID, label(h)); b != nil {
					pay = append(pay, b)
				}
			}
		}
		if g.Finished {
			lines = append(lines, T(locale, msgGapFinished))
		}
		if g.CurrentRound != nil && *g.CurrentRound >= 1 && *g.CurrentRound <= len(g.Rounds) {
			r := g.Rounds[*g.CurrentRound-1]
			lines = append(lines,
				T(locale, msgGapRoundLine, r.Round, len(g.Rounds), dateLabel(locale, r.DueOn.Time, now), esc(label(r.RecipientHouseholdID))),
				T(locale, msgGapProgress, r.ConfirmedCount, r.Payers, r.PendingCount))
			for _, h := range mine {
				if h == r.RecipientHouseholdID {
					lines = append(lines, T(locale, msgGapMineReceives, esc(label(h)), esc(money(locale, r.ExpectedMinor, g.Currency))))
					continue
				}
				p, ok := paymentOf(r, h)
				if !ok {
					continue
				}
				switch p.Status {
				case circle.StatusPending:
					lines = append(lines, T(locale, msgGapMinePending, esc(label(h))))
				case circle.StatusConfirmed:
					lines = append(lines, T(locale, msgGapMineConfirmed, esc(label(h))))
				case circle.StatusRejected:
					lines = append(lines, T(locale, msgGapMineRejected, esc(label(h))))
				default:
					lines = append(lines, T(locale, msgGapMineNone, esc(label(h)), esc(money(locale, g.ContributionMinor, g.Currency))))
				}
				if p.CanPay {
					addPay(r, h)
				}
			}
		} else if !g.Finished {
			lines = append(lines, T(locale, msgGapAllDue))
		}
		awaiting := 0
		for _, r := range g.Rounds {
			for _, p := range r.Payments {
				if p.CanConfirm {
					awaiting++
				}
			}
			if r.State != circle.RoundOverdue {
				continue
			}
			for _, h := range mine {
				if p, ok := paymentOf(r, h); ok && (p.Status == circle.PaymentNone || p.Status == circle.StatusRejected) {
					lines = append(lines, T(locale, msgGapOverdue, r.Round, dateLabel(locale, r.DueOn.Time, now),
						esc(label(r.RecipientHouseholdID)), esc(label(h))))
					if p.CanPay {
						addPay(r, h)
					}
				}
			}
		}
		if awaiting > 0 {
			lines = append(lines, T(locale, msgGapAwaiting, awaiting))
		}
		if len(open) < maxCircleButtons {
			if b, ok := webButton("«"+g.Title+"»", c.AppURL, gapPath(g.CircleID, g.ID)); ok {
				open = append(open, []models.InlineKeyboardButton{b})
			}
		}
	}
	return reply{Text: capText(strings.Join(lines, "\n")), HTML: true, Markup: keyboard(append(pay, open...)...)}, true, nil
}

func paymentOf(r circle.Round, householdID int64) (circle.Payment, bool) {
	for _, p := range r.Payments {
		if p.HouseholdID == householdID {
			return p, true
		}
	}
	return circle.Payment{}, false
}

// ── The "Toʻladim" button ───────────────────────────────────────────────────

// gapPaid records the round payment of the pressed button: once per gap,
// round and household (a second press, by anyone of the household, finds it),
// and only to the recipient the button named.
func (c *Money) gapPaid(ctx context.Context, u BotUser, a circleAction, locale string) (circleResult, error) {
	circleID, gapID, round, householdID, to := a.fields[0], a.fields[1], a.fields[2], a.fields[3], a.fields[4]
	open := keyboard(c.gapRow(locale, circleID, gapID))
	if round > circle.MaxGapParticipants {
		return circleResult{Toast: T(locale, msgStaleButton)}, nil
	}
	e, created, err := c.Circles.PayRound(ctx, u.ID, circleID, gapID, circle.GapPay{
		Round: int(round), FromHouseholdID: householdID, ToHouseholdID: to, Source: ledger.SourceBot,
	})
	var ve *access.ValidationError
	var ce *access.ConflictError
	switch {
	case errors.As(err, &ce) && ce.Reason == circle.ConflictRecipientChanged:
		text := T(locale, msgGapRecipientChanged)
		return circleResult{Toast: text, Outcome: text, Markup: open}, nil
	case err == nil && created:
		return circleResult{
			Toast:   T(locale, msgGapRecordedToast),
			Outcome: T(locale, msgGapRecorded, money(locale, e.AmountMinor, e.Currency)),
			Markup:  open,
		}, nil
	case err == nil:
		text := T(locale, msgGapAlready)
		return circleResult{Toast: text, Outcome: text, Markup: open}, nil
	case errors.Is(err, access.ErrArchived):
		text := T(locale, msgCircleClosed)
		return circleResult{Toast: text, Outcome: text, Markup: open}, nil
	case errors.As(err, &ve) && ve.Fields["fromHouseholdId"] != "":
		text := T(locale, msgGapNotYours)
		return circleResult{Toast: text, Outcome: text, Markup: open}, nil
	case errors.As(err, &ve):
		text := T(locale, msgCircleInvalidForButton)
		return circleResult{Toast: text, Outcome: text, Markup: open}, nil
	}
	return c.circleFailure(err, locale)
}

// ── Notifications ───────────────────────────────────────────────────────────

// gapNotice renders a gap notification from its payload alone (labels, the
// gap's title, the circle's name, amounts and dates); m is the recipient's
// own membership, whose household the payload must speak for.
func (c *Money) gapNotice(n notify.Notification, m Membership, locale string) (reply, error) {
	bad := func(err error) error {
		return fmt.Errorf("bot: %s payload: %v: %w", n.Kind, err, notify.ErrPermanent)
	}
	now := c.now().In(location(m.Timezone))
	switch n.Kind {
	case notify.KindCircleGapDue:
		var p notify.CircleGapDuePayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		if p.HouseholdID != m.HouseholdID {
			return reply{}, bad(errors.New("not the recipient's household"))
		}
		due, ok := parseDate(p.DueOn)
		if !ok {
			return reply{}, bad(fmt.Errorf("date %q", p.DueOn))
		}
		title := msgGapDueTitleBefore
		if p.Stage == notify.StageDue {
			title = msgGapDueTitleDay
		}
		lines := []string{
			T(locale, title), T(locale, msgGapHead, esc(p.Title), esc(p.CircleName)), "",
			T(locale, msgGapDueLead, esc(p.Label), esc(p.ToLabel), esc(money(locale, p.AmountMinor, p.Currency)), p.Round, p.Rounds),
			T(locale, msgGapDueWhen, dateLabel(locale, due, now)), "",
			T(locale, msgGapDueHint, esc(p.ToLabel)),
		}
		return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(
			gapPaidButton(locale, p.CircleID, p.PotID, p.Round, p.HouseholdID, p.ToHouseholdID, p.Label), c.gapRow(locale, p.CircleID, p.PotID))}, nil

	case notify.KindCircleGapPaid:
		var p notify.CircleGapPaidPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		if p.RecipientHouseholdID != m.HouseholdID {
			return reply{}, bad(errors.New("not the recipient's household"))
		}
		hint := msgGapPaidHint
		if p.Round == p.Rounds {
			hint = msgGapPaidLast
		}
		lines := []string{
			T(locale, msgGapPaidTitle), T(locale, msgGapHead, esc(p.Title), esc(p.CircleName)), "",
			T(locale, msgGapPaidLead, esc(p.RecipientLabel), p.Round, esc(money(locale, p.TotalMinor, p.Currency)), p.Payers),
			"", T(locale, hint),
		}
		return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: keyboard(c.gapRow(locale, p.CircleID, p.PotID))}, nil
	}
	return reply{}, bad(errors.New("not a gap kind"))
}

// isGapKind: the gap notifications (rendered by gapNotice).
func isGapKind(kind string) bool {
	return kind == notify.KindCircleGapDue || kind == notify.KindCircleGapPaid
}
