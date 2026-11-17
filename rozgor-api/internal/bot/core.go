// Package bot is the Telegram bot: /start, the Mini App button, the
// browser-login confirmation, invite acceptance, and recording expenses and
// income with reports (money.go), and from 3-bosqich utility and recurring
// payment reminders, readings and the /kommunal and /tolovlar overviews
// (utility_*.go, with the follow-up questions in dialog.go). Decisions live in
// plain functions over small service interfaces; telegram.go is a thin I/O
// layer around them.
package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// LoginService is the part of auth.LoginLinks the bot needs.
type LoginService interface {
	Pending(ctx context.Context, code string) (auth.PendingRequest, error)
	Approve(ctx context.Context, code, pick string, tg auth.TelegramUser) (db.User, error)
	Reject(ctx context.Context, code string) error
}

// Callback data of the login prompt (Telegram allows at most 64 bytes):
//
//	"lp:<code>:<nn>"  the user picked number nn
//	"lc:<code>"       the user pressed "Bekor qilish"
//
// <code> is the 24-character base64url login code, so the longest value is 30 bytes.
const (
	loginPayloadPrefix = "login_"
	cbPick             = "lp:"
	cbCancel           = "lc:"
	maxCallbackData    = 64
	choiceCount        = 3
)

// parseStart recognises "/start", "/start@bot" and "/start <payload>".
func parseStart(text string) (payload string, ok bool) {
	cmd, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	name, _, _ := strings.Cut(cmd, "@")
	if name != "/start" {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// reply is a message to send: text plus optional inline keyboard.
type reply struct {
	Text   string
	Markup *models.InlineKeyboardMarkup
	// HTML: Text uses Telegram's HTML parse mode (dynamic parts escaped with esc).
	HTML bool
	// ReplyTo is the user's message this one answers (0: none).
	ReplyTo int
	// Photo is a Telegram file_id to send as a photo, Text being its caption
	// (notifications only).
	Photo string
	// Doc is a file to send (sendDocument) with its own caption; Text is
	// then what is sent instead if the file cannot be (a command's reply),
	// or nothing (a notification).
	Doc *document
	// Scope (6-bosqich) sets the command hints of the user's private chat
	// after sending: the child's short list, or the whole list (the default
	// one, or the user's language's when it is not Uzbek).
	Scope cmdScope
	// ScopeNow sets them even when they look set already (/til; /start
	// always does).
	ScopeNow bool
}

// cmdScope is what a reply does to its chat's command hints.
type cmdScope uint8

const (
	scopeKeep  cmdScope = iota // leave them
	scopeChild                 // a child: only its own commands
	scopeAdult                 // anyone else: the whole list
)

// startReply greets the user, explains how to record and offers the Mini
// App (only over https, which Telegram requires for web_app buttons).
func startReply(locale, firstName, publicURL string) reply {
	if firstName == "" {
		firstName = "!"
	}
	text := T(locale, msgGreeting, firstName) + "\n\n" + T(locale, msgStartHowTo)
	if strings.HasPrefix(publicURL, "https://") {
		return reply{Text: text, Markup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{
			{Text: T(locale, msgOpenAppButton), WebApp: &models.WebAppInfo{URL: publicURL}},
		}}}}
	}
	return reply{Text: text + "\n\n" + T(locale, msgOpenInBrowser, publicURL)}
}

// numberChoices returns choiceCount distinct two-digit numbers (10–99): the
// real matchCode plus random decoys, in random order. intn(n) must return a
// value in [0, n).
func numberChoices(matchCode string, intn func(int) int) []string {
	out := []string{matchCode}
	for len(out) < choiceCount {
		c := strconv.Itoa(10 + intn(90))
		dup := false
		for _, o := range out {
			dup = dup || o == c
		}
		if !dup {
			out = append(out, c)
		}
	}
	for i := len(out) - 1; i > 0; i-- { // Fisher–Yates
		j := intn(i + 1)
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// loginPrompt asks the user to pick the number their browser shows, with the
// requesting device and IP and a phishing warning.
func loginPrompt(locale string, p auth.PendingRequest, code string, intn func(int) int) reply {
	device := summarizeUserAgent(p.UserAgent)
	if device == "" {
		device = T(locale, msgUnknownDevice)
	}
	ip := T(locale, msgUnknownIP)
	if p.IP.IsValid() {
		ip = p.IP.String()
	}
	var row []models.InlineKeyboardButton
	for _, n := range numberChoices(p.MatchCode, intn) {
		row = append(row, models.InlineKeyboardButton{Text: n, CallbackData: cbPick + code + ":" + n})
	}
	return reply{
		Text: T(locale, msgLoginPrompt, device, ip),
		Markup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			row,
			{{Text: T(locale, msgRejectButton), CallbackData: cbCancel + code}},
		}},
	}
}

// startLogin handles "/start login_<code>": the number prompt, or a
// "not pending" notice when the code is unknown, expired or already decided.
func startLogin(ctx context.Context, svc LoginService, locale, code string, intn func(int) int) (reply, error) {
	if len(cbPick+code+":00") > maxCallbackData {
		return reply{Text: T(locale, msgLoginNotPending)}, nil
	}
	p, err := svc.Pending(ctx, code)
	if errors.Is(err, auth.ErrLoginNotPending) {
		return reply{Text: T(locale, msgLoginNotPending)}, nil
	}
	if err != nil {
		return reply{Text: T(locale, msgInternalError)}, err
	}
	return loginPrompt(locale, p, code, intn), nil
}

// parseLoginCallback splits callback data into the login code and the pick.
// ok is false for data that is not a login callback.
func parseLoginCallback(data string) (code, pick string, cancel, ok bool) {
	switch {
	case strings.HasPrefix(data, cbCancel):
		code = strings.TrimPrefix(data, cbCancel)
		return code, "", true, code != ""
	case strings.HasPrefix(data, cbPick):
		code, pick, found := strings.Cut(strings.TrimPrefix(data, cbPick), ":")
		return code, pick, false, found && code != "" && pick != ""
	}
	return "", "", false, false
}

// decideLogin applies a button press and returns the text that replaces the
// prompt. The right number approves; a wrong number or cancel rejects. ok is
// false for callback data that is not ours.
func decideLogin(ctx context.Context, svc LoginService, locale, data string, from auth.TelegramUser) (text string, ok bool, err error) {
	code, pick, cancel, ok := parseLoginCallback(data)
	if !ok {
		return "", false, nil
	}
	if cancel {
		err = svc.Reject(ctx, code)
		text = T(locale, msgLoginRejected)
	} else {
		_, err = svc.Approve(ctx, code, pick, from)
		text = T(locale, msgLoginApproved)
	}
	switch {
	case errors.Is(err, auth.ErrMatchMismatch):
		return T(locale, msgLoginMismatch), true, nil
	case errors.Is(err, auth.ErrLoginNotPending):
		return T(locale, msgLoginNotPending), true, nil
	case errors.Is(err, auth.ErrBlocked):
		return T(locale, msgUserBlocked), true, nil
	case err != nil:
		return T(locale, msgInternalError), true, err
	}
	return text, true, nil
}

// summarizeUserAgent reduces a User-Agent to "Browser · OS".
func summarizeUserAgent(ua string) string {
	if ua == "" {
		return ""
	}
	browser := ""
	switch {
	case strings.Contains(ua, "Edg/"):
		browser = "Edge"
	case strings.Contains(ua, "OPR/") || strings.Contains(ua, "Opera"):
		browser = "Opera"
	case strings.Contains(ua, "YaBrowser/"):
		browser = "Yandex Browser"
	case strings.Contains(ua, "Firefox/"):
		browser = "Firefox"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/"):
		browser = "Safari"
	}
	osName := ""
	switch {
	case strings.Contains(ua, "Windows"):
		osName = "Windows"
	case strings.Contains(ua, "Android"):
		osName = "Android"
	case strings.Contains(ua, "iPhone"):
		osName = "iPhone"
	case strings.Contains(ua, "iPad"):
		osName = "iPad"
	case strings.Contains(ua, "Mac OS X") || strings.Contains(ua, "Macintosh"):
		osName = "macOS"
	case strings.Contains(ua, "CrOS"):
		osName = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		osName = "Linux"
	}
	switch {
	case browser != "" && osName != "":
		return browser + " · " + osName
	case browser != "":
		return browser
	case osName != "":
		return osName
	}
	// Unknown agent: show a bounded, single-line prefix of it.
	s := strings.Join(strings.Fields(ua), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60]) + "…"
	}
	return s
}

func telegramUser(u *models.User) auth.TelegramUser {
	return auth.TelegramUser{
		ID: u.ID, FirstName: u.FirstName, LastName: u.LastName,
		Username: u.Username, LanguageCode: u.LanguageCode,
	}
}
