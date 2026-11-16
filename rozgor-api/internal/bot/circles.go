package bot

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
)

// Circles is the part of circle.Service the bot uses (5-bosqich). Every call
// but the invite ones runs as the user (store.WithUser inside the service);
// PreviewInvite and AcceptInvite are the service's checked system path.
type Circles interface {
	PreviewInvite(ctx context.Context, token string, userID int64) (circle.InvitePreview, error)
	AcceptInvite(ctx context.Context, token string, userID, householdID int64, label *string) (circle.Joined, error)
	List(ctx context.Context, userID int64) ([]circle.Circle, error)
	ListPots(ctx context.Context, userID, circleID int64, state string) ([]circle.Pot, error)
	Overview(ctx context.Context, userID int64) (circle.Overview, error)
	ConfirmEntry(ctx context.Context, userID, circleID, potID, id int64, d circle.Decision) (circle.Entry, error)
	ContributeDue(ctx context.Context, userID, circleID, potID, householdID int64, dueOn time.Time, source string) (circle.Entry, bool, error)
	OpenGaps(ctx context.Context, userID int64) ([]circle.GapDetail, error)
	PayRound(ctx context.Context, userID, circleID, gapID int64, in circle.GapPay) (circle.Entry, bool, error)
	ConfirmUtilityPayment(ctx context.Context, userID, circleID, paymentID int64, d circle.UtilityDecision) (circle.UtilityPayment, error)
}

// Callback data of the circle buttons. The numbers are base 36 (an int64 is
// at most 13 characters), so every value fits Telegram's 64 bytes:
//
//	"kj:<token>:<household>"                 join the invite's circle with this household
//	"kn"                                     decline the invite (nothing is written)
//	"ka:<circle>:<pot>:<entry>:<version>"    confirm a transfer (circle_transfer_request)
//	"kr:<circle>:<pot>:<entry>:<version>"    reject it
//	"kf:<circle>:<pot>:<household>:<date>"   "Berdim": record the fund contribution due on date (YYYYMMDD)
//	"kg:<circle>:<gap>:<round>:<household>:<to>"  "Toʻladim": record the gap round's payment to <to> (gap.go)
//
// <token> is the invite's 32-character base64url token (kj is then at most
// 3+32+1+13 = 49 bytes; ka/kr/kf at most 3+4·13+3 = 58). <version> is the
// entry's updated_at in Unix microseconds when the message was made.
//
// The data is untrusted: it is parsed strictly, the buttons work only in the
// private chat of the user they were sent to, and every id is resolved by the
// circle service as the pressing user (a crafted id is "not found").
const (
	cbCircleJoin    = "kj"
	cbCircleDecline = "kn"
	cbCircleAccept  = "ka"
	cbCircleReject  = "kr"
	cbCirclePaid    = "kf"

	maxBase36 = 13 // characters of the largest int64 in base 36
)

func b36(v int64) string { return strconv.FormatInt(v, 36) }

func circleData(op string, fields ...int64) string {
	var b strings.Builder
	b.WriteString(op)
	for _, f := range fields {
		b.WriteByte(':')
		b.WriteString(b36(f))
	}
	return b.String()
}

// circleAction is parsed circle callback data.
type circleAction struct {
	op     string
	token  string  // cbCircleJoin
	fields []int64 // positive
}

func isCircleOp(op string) bool {
	switch op {
	case cbCircleJoin, cbCircleDecline, cbCircleAccept, cbCircleReject, cbCirclePaid, cbGapPaid, cbUtilityAccept, cbUtilityReject:
		return true
	}
	return false
}

func parseB36(s string) (int64, bool) {
	if s == "" || len(s) > maxBase36 || strings.Trim(s, "0123456789abcdefghijklmnopqrstuvwxyz") != "" {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 36, 64)
	return v, err == nil && v > 0
}

// parseCircleAction: known is false for data that is not a circle button;
// valid is false for malformed data with a circle prefix.
func parseCircleAction(data string) (a circleAction, known, valid bool) {
	op, rest, found := strings.Cut(data, ":")
	if !isCircleOp(op) {
		return a, false, false
	}
	a.op = op
	if op == cbCircleDecline {
		return a, true, !found
	}
	if !found || len(data) > maxCallbackData {
		return a, true, false
	}
	parts := strings.Split(rest, ":")
	want := 4
	if op == cbGapPaid {
		want = 5
	}
	if op == cbCircleJoin {
		if len(parts) != 2 || !plausibleInviteToken(parts[0]) {
			return a, true, false
		}
		a.token, parts, want = parts[0], parts[1:], 1
	}
	if len(parts) != want {
		return a, true, false
	}
	for _, p := range parts {
		v, ok := parseB36(p)
		if !ok {
			return a, true, false
		}
		a.fields = append(a.fields, v)
	}
	return a, true, true
}

// plausibleInviteToken: base64url characters only (the token never holds a
// colon, so it cannot shift the fields after it).
func plausibleInviteToken(t string) bool {
	if t == "" || len(t) > 43 {
		return false
	}
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ── Mini App links ──────────────────────────────────────────────────────────

// webButton opens the Mini App at path (Telegram allows web_app buttons only
// over https); ok is false otherwise.
func webButton(text, appURL, path string) (models.InlineKeyboardButton, bool) {
	if !strings.HasPrefix(appURL, "https://") {
		return models.InlineKeyboardButton{}, false
	}
	return models.InlineKeyboardButton{Text: text, WebApp: &models.WebAppInfo{URL: strings.TrimRight(appURL, "/") + path}}, true
}

func circlePath(circleID int64) string { return "/circles/" + strconv.FormatInt(circleID, 10) }

func potPath(circleID, potID int64) string {
	return circlePath(circleID) + "/pots/" + strconv.FormatInt(potID, 10)
}

// webRow is a one-button row opening path, or nil without https.
func webRow(text, appURL, path string) []models.InlineKeyboardButton {
	if b, ok := webButton(text, appURL, path); ok {
		return []models.InlineKeyboardButton{b}
	}
	return nil
}

func (c *Money) potRow(locale string, circleID, potID int64) []models.InlineKeyboardButton {
	return webRow(T(locale, msgBtnOpenPot), c.AppURL, potPath(circleID, potID))
}

// ── Press results ───────────────────────────────────────────────────────────

// circleResult says what to do after a circle button press: a short notice
// on the button, and either a replacement of the pressed message (Edit) or
// an outcome appended to its own text (Outcome, plain text: the message
// keeps its formatting) with Markup as its new buttons (nil: none).
type circleResult struct {
	Toast   string
	Edit    *reply
	Outcome string
	Markup  *models.InlineKeyboardMarkup
}

// CircleCallback handles a circle button pressed in chatID. ok is false when
// the data is not a circle button.
func (c *Money) CircleCallback(ctx context.Context, from auth.TelegramUser, chatID int64, data string) (res circleResult, ok bool, err error) {
	a, known, valid := parseCircleAction(data)
	if !known {
		return res, false, nil
	}
	ctx, locale := c.sender(ctx, from)
	switch {
	case chatID != from.ID:
		// Only the user the message was sent to (their private chat) decides.
		return circleResult{Toast: T(locale, msgCircleNotYours)}, true, nil
	case !valid:
		return circleResult{Toast: T(locale, msgStaleButton)}, true, nil
	case a.op == cbCircleDecline:
		text := T(locale, msgJoinDeclined)
		return circleResult{Toast: text, Edit: &reply{Text: text}}, true, nil
	case c.Circles == nil:
		return circleResult{Toast: T(locale, msgStaleButton)}, true, nil
	}
	u, rep, okUser, err := c.user(ctx, from.ID, locale)
	if !okUser {
		return circleResult{Toast: rep.Text}, true, err
	}
	switch a.op {
	case cbCircleJoin:
		res, err = c.circleJoin(ctx, u, a.token, a.fields[0], locale)
	case cbCircleAccept, cbCircleReject:
		res, err = c.circleDecide(ctx, u, a, locale)
	case cbCirclePaid:
		res, err = c.circlePaid(ctx, u, a, locale)
	case cbGapPaid:
		res, err = c.gapPaid(ctx, u, a, locale)
	case cbUtilityAccept, cbUtilityReject:
		res, err = c.utilityDecide(ctx, u, a, locale)
	}
	return res, true, err
}

// ── Joining ─────────────────────────────────────────────────────────────────

// circleInviteText maps an invite outcome to its text; known is false for
// unexpected errors (internal error text, and the error is reported).
func circleInviteText(locale string, err error) (string, bool) {
	var le *access.LimitError
	switch {
	case errors.Is(err, circle.ErrInviteNotFound):
		return T(locale, msgCircleInviteNotFound), true
	case errors.Is(err, circle.ErrInviteExpired):
		return T(locale, msgCircleInviteExpired), true
	case errors.Is(err, circle.ErrInviteRevoked):
		return T(locale, msgCircleInviteRevoked), true
	case errors.Is(err, circle.ErrInviteUsedUp):
		return T(locale, msgCircleInviteUsedUp), true
	case errors.Is(err, circle.ErrAlreadyInCircle):
		return T(locale, msgCircleAlreadyIn), true
	case errors.Is(err, access.ErrNotFound), errors.Is(err, access.ErrForbidden):
		return T(locale, msgCircleNotOwnerOf), true
	case errors.As(err, &le) && le.Kind == access.LimitCircles.Kind:
		return T(locale, msgCircleHouseholdLimit), true
	case errors.As(err, &le):
		return T(locale, msgCircleFull), true
	}
	return T(locale, msgInternalError), false
}

// StartCircle handles "/start circle_<token>": the circle's name, what the
// other households will and will not see, and a choice among the
// households the user owns; or why the invite cannot be used. The token is
// neither logged nor shown. A user the bot does not know yet is sent to the
// app to register and create a household first (a circle is joined by a
// household's owner), after the invite itself has been checked.
func (c *Money) StartCircle(ctx context.Context, from auth.TelegramUser, token string) (reply, error) {
	ctx, locale := c.sender(ctx, from)
	if !plausibleInviteToken(token) || len(circleData(cbCircleJoin)+":"+token+":")+maxBase36 > maxCallbackData {
		return reply{Text: T(locale, msgCircleInviteNotFound)}, nil
	}
	u, err := c.lookupUser(ctx, from.ID)
	switch {
	case errors.Is(err, ErrUnknownUser):
		// The invite's own state first: a dead link is said so at once.
		if _, perr := c.Circles.PreviewInvite(ctx, token, 0); perr != nil && !errors.Is(perr, circle.ErrNoHousehold) {
			text, known := circleInviteText(locale, perr)
			if !known {
				return reply{Text: text}, perr
			}
			return reply{Text: text}, nil
		}
		return reply{Text: T(locale, msgCircleRegisterFirst), Markup: appButton(locale, c.AppURL)}, nil
	case err != nil:
		return internalReply(locale), err
	case u.Blocked:
		return reply{Text: T(locale, msgUserBlocked)}, nil
	}
	p, err := c.Circles.PreviewInvite(ctx, token, u.ID)
	if errors.Is(err, circle.ErrNoHousehold) {
		// Owner of a household that is already in the circle, or of none.
		hs, herr := c.Data.Households(ctx, u.ID)
		if herr != nil {
			return internalReply(locale), herr
		}
		for _, h := range hs {
			if h.Role == access.RoleOwner {
				return reply{Text: T(locale, msgCircleAlreadyIn)}, nil
			}
		}
		return reply{Text: T(locale, msgCircleNotOwner)}, nil
	}
	if err != nil {
		text, known := circleInviteText(locale, err)
		if !known {
			return reply{Text: text}, err
		}
		return reply{Text: text}, nil
	}
	lines := []string{T(locale, msgCircleInvitePrompt, esc(p.CircleName)), ""}
	var rows [][]models.InlineKeyboardButton
	if len(p.Households) == 1 {
		lines = append(lines, T(locale, msgCircleJoinOne, esc(p.Households[0].Name)))
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: T(locale, msgJoinButton), CallbackData: circleData(cbCircleJoin) + ":" + token + ":" + b36(p.Households[0].HouseholdID)},
			{Text: T(locale, msgRejectButton), CallbackData: cbCircleDecline},
		})
	} else {
		lines = append(lines, T(locale, msgCircleJoinPick))
		for _, h := range p.Households {
			rows = append(rows, []models.InlineKeyboardButton{{
				Text: h.Name, CallbackData: circleData(cbCircleJoin) + ":" + token + ":" + b36(h.HouseholdID),
			}})
		}
		rows = append(rows, []models.InlineKeyboardButton{{Text: T(locale, msgRejectButton), CallbackData: cbCircleDecline}})
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}, nil
}

// circleJoin joins householdID (label: its name) and offers the circle in
// the app; a second press finds the household already in (or the invite
// used up) and says so.
func (c *Money) circleJoin(ctx context.Context, u BotUser, token string, householdID int64, locale string) (circleResult, error) {
	j, err := c.Circles.AcceptInvite(ctx, token, u.ID, householdID, nil)
	if err != nil {
		text, known := circleInviteText(locale, err)
		res := circleResult{Toast: text, Edit: &reply{Text: text}}
		if !known {
			return circleResult{Toast: text}, err
		}
		return res, nil
	}
	return circleResult{
		Toast: T(locale, msgCircleJoinedToast),
		Edit: &reply{
			Text: T(locale, msgCircleJoined, esc(j.CircleName), esc(j.Label)), HTML: true,
			Markup: keyboard(webRow(T(locale, msgBtnOpenCircle), c.AppURL, circlePath(j.CircleID))),
		},
	}, nil
}

// ── /doira ──────────────────────────────────────────────────────────────────

const (
	maxCircleButtons = 6
	maxAwaitingLines = 10
)

// circlesCommand lists the user's circles with their non-zero positions in
// open pots (per pot, one currency each; a total per currency when several
// pots share it) and the transfers awaiting their confirmation.
func (c *Money) circlesCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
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
	cs, err := c.Circles.List(ctx, u.ID)
	if err != nil {
		rep, err := ledgerErrorReply(locale, err)
		return rep, true, err
	}
	if len(cs) == 0 {
		return reply{
			Text: T(locale, msgCirclesNone), HTML: true,
			Markup: keyboard(webRow(T(locale, msgBtnNewCircle), c.AppURL, "/circles/new")),
		}, true, nil
	}
	ov, err := c.Circles.Overview(ctx, u.ID)
	if err != nil {
		rep, err := ledgerErrorReply(locale, err)
		return rep, true, err
	}
	lines := []string{T(locale, msgCirclesTitle)}
	var buttons [][]models.InlineKeyboardButton
	for _, ci := range cs {
		lines = append(lines, "")
		if ci.Archived {
			lines = append(lines, T(locale, msgCircleArchivedLine, esc(ci.Name)))
			continue
		}
		lines = append(lines, T(locale, msgCircleName, esc(ci.Name)))
		pots, err := c.Circles.ListPots(ctx, u.ID, ci.ID, "open")
		if errors.Is(err, access.ErrNotFound) {
			continue // left the circle meanwhile
		}
		if err != nil {
			rep, err := ledgerErrorReply(locale, err)
			return rep, true, err
		}
		sums := map[string]int64{}
		count := map[string]int{}
		var currencies []string
		for _, p := range pots {
			if p.MyNetMinor == nil || *p.MyNetMinor == 0 {
				continue
			}
			lines = append(lines, positionLine(locale, msgPotOwedToMe, msgPotIOwe, *p.MyNetMinor, p.Currency, esc(p.Title)))
			if count[p.Currency] == 0 {
				currencies = append(currencies, p.Currency)
			}
			sums[p.Currency] += *p.MyNetMinor
			count[p.Currency]++
		}
		if len(currencies) == 0 {
			lines = append(lines, T(locale, msgCircleSettled))
		}
		for _, cur := range currencies {
			if count[cur] > 1 {
				if sums[cur] == 0 {
					lines = append(lines, T(locale, msgCircleSettled))
					continue
				}
				lines = append(lines, positionLine(locale, msgCircleTotalOwedToMe, msgCircleTotalIOwe, sums[cur], cur))
			}
		}
		if len(buttons) < maxCircleButtons {
			if b, ok := webButton("«"+ci.Name+"»", c.AppURL, circlePath(ci.ID)); ok {
				buttons = append(buttons, []models.InlineKeyboardButton{b})
			}
		}
	}
	if len(ov.Awaiting) > 0 {
		lines = append(lines, "", T(locale, msgCirclesAwaiting))
		for i, a := range ov.Awaiting {
			if i == maxAwaitingLines {
				lines = append(lines, T(locale, msgAwaitingMore, len(ov.Awaiting)-i))
				break
			}
			lines = append(lines, T(locale, msgAwaitingLine, esc(a.FromLabel),
				esc(money(locale, a.Entry.AmountMinor, a.Entry.Currency)), esc(a.PotTitle), esc(a.CircleName)))
		}
	}
	return reply{Text: capText(strings.Join(lines, "\n")), HTML: true, Markup: keyboard(buttons...)}, true, nil
}

// positionLine phrases a net position: positive — the others owe the
// reader's household; negative — it owes. prefix (already escaped) goes
// before the amount when given.
func positionLine(locale, owedKey, oweKey string, net int64, currency string, prefix ...string) string {
	key, amount := owedKey, net
	if net < 0 {
		key, amount = oweKey, -net
	}
	args := make([]any, 0, 2)
	for _, p := range prefix {
		args = append(args, p)
	}
	args = append(args, esc(money(locale, amount, currency)))
	return T(locale, key, args...)
}
