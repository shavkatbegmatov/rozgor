package bot

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// Config is what the bot needs from the process configuration.
type Config struct {
	Token         string
	Mode          string // config.TelegramWebhook | TelegramPolling | TelegramOff
	WebhookSecret string
	PublicBaseURL string
	// APIServerURL overrides https://api.telegram.org (tests only).
	APIServerURL string
}

// Services are the domain services the bot calls. Ledger and Data are both
// needed for recording and reports; without them the bot only greets.
type Services struct {
	Logins  LoginService
	Invites InviteService
	Ledger  Ledger
	Data    Data
	// Utilities (3-bosqich, optional): utility services and recurring rules.
	Utilities Utilities
	// Planning (4-bosqich, optional): budgets, goals, reports, exports and
	// linked groups; Chats are its system-path group operations (both are
	// needed for groups) and Rates the optional exchange rates.
	Planning Planning
	Chats    Chats
	Rates    Rates
	// Circles and Gifts (5-bosqich, optional): family circles and the gift ledger.
	Circles Circles
	Gifts   Gifts
	// Pocket (optional): the recurring pocket money rules.
	Pocket Pocket
	// Shopping (optional): the household's shopping list (/xarid).
	Shopping Shopping
}

// Bot is the Telegram I/O layer.
type Bot struct {
	api   *tgbot.Bot
	cfg   Config
	svc   Services
	money *Money // nil: no ledger features
	log   *slog.Logger

	mu       sync.RWMutex
	username string
	ready    atomic.Bool // identity resolved: notifications may be delivered

	// In-flight update handlers, drained on shutdown. closed is guarded by
	// handlersMu so no Add can race with Drain's Wait.
	handlersMu sync.Mutex
	closed     bool
	handlers   sync.WaitGroup

	// Private chats given the child's command hints (applyScope).
	scopeMu    sync.Mutex
	childChats map[int64]bool
}

// allowedUpdates: my_chat_member tells when the bot is added to or removed
// from a group (delivered whatever the privacy mode).
var allowedUpdates = []string{"message", "callback_query", "my_chat_member"}

// handlerTimeout bounds one update's processing.
const handlerTimeout = 15 * time.Second

// New returns nil (bot disabled) when the token is empty or the mode is off.
// It performs no network calls; Run does.
func New(cfg Config, svc Services, log *slog.Logger) (*Bot, error) {
	if cfg.Token == "" || cfg.Mode == config.TelegramOff {
		return nil, nil
	}
	b := &Bot{cfg: cfg, svc: svc, log: log}
	if svc.Ledger != nil && svc.Data != nil {
		b.money = &Money{
			Data: svc.Data, Ledger: svc.Ledger, AppURL: cfg.PublicBaseURL,
			Limit: NewLimiter(entryPerMinute, entryBurst, maxLimitedUsers),
		}
		if svc.Utilities != nil {
			b.money.Utilities = svc.Utilities
			b.money.Dialogs = NewDialogs(nil)
		}
		if svc.Planning != nil && svc.Chats != nil {
			b.money.Planning = svc.Planning
			b.money.Rates = svc.Rates
			b.money.ExportLimit = NewExportLimiter()
		}
		b.money.Circles = svc.Circles
		b.money.Gifts = svc.Gifts
		b.money.Pocket = svc.Pocket
		b.money.Shopping = svc.Shopping
		// 6-bosqich: smart entry, when the ledger reads drafts (ledger.Service does).
		if s, ok := svc.Ledger.(Smart); ok {
			b.money.Smart = s
			b.money.Drafts = NewDrafts(nil)
			if ds, ok := svc.Data.(DraftStore); ok { // DBData does
				b.money.Stored = ds
			}
			b.money.Collect = &Collector{Window: burstWindow, MaxWait: burstMaxWait, Run: b.run, Answer: b.answerBurst}
			if b.money.Dialogs == nil {
				b.money.Dialogs = NewDialogs(nil) // a receipt's sum is asked as a question
			}
		}
	}
	opts := []tgbot.Option{
		tgbot.WithSkipGetMe(),
		tgbot.WithDefaultHandler(b.handle),
		tgbot.WithErrorsHandler(func(err error) { log.Warn("telegram", "error", err) }),
		tgbot.WithAllowedUpdates(tgbot.AllowedUpdates(allowedUpdates)),
	}
	if cfg.APIServerURL != "" {
		opts = append(opts, tgbot.WithServerURL(cfg.APIServerURL))
	}
	api, err := tgbot.New(cfg.Token, opts...)
	if err != nil {
		return nil, err
	}
	b.api = api
	return b, nil
}

// Username returns the bot's username once known ("" if disabled or not yet resolved).
func (b *Bot) Username() string {
	if b == nil {
		return ""
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.username
}

// Run resolves the bot identity (retrying until it succeeds), performs the
// best-effort setup and, in polling mode, polls until ctx is done. It never
// returns an error: Telegram being unreachable must not stop the API.
func (b *Bot) Run(ctx context.Context) {
	for {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		me, err := b.api.GetMe(cctx)
		cancel()
		if err == nil {
			b.mu.Lock()
			b.username = me.Username
			b.mu.Unlock()
			b.ready.Store(true)
			b.log.Info("telegram bot ready", "username", me.Username, "mode", b.cfg.Mode)
			break
		}
		b.log.Warn("telegram getMe failed, retrying", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}

	b.setup(ctx)

	if b.cfg.Mode == config.TelegramPolling {
		cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if _, err := b.api.DeleteWebhook(cctx, &tgbot.DeleteWebhookParams{}); err != nil {
			b.log.Warn("telegram deleteWebhook failed", "error", err)
		}
		cancel()
		b.api.Start(ctx) // blocks until ctx is done
	}
}

// setup registers the webhook, commands and menu button; failures are logged only.
func (b *Bot) setup(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if b.cfg.Mode == config.TelegramWebhook {
		_, err := b.api.SetWebhook(ctx, &tgbot.SetWebhookParams{
			URL:            b.cfg.PublicBaseURL + "/tg/webhook",
			SecretToken:    b.cfg.WebhookSecret,
			AllowedUpdates: allowedUpdates,
		})
		if err != nil {
			b.log.Error("telegram setWebhook failed", "error", err)
		}
	}
	// Command hints: one global list, in Uzbek. A user who chose another
	// language gets their private chat's own list in it (applyScope, on
	// /start and /til); Telegram's per-app-language lists are not used, so a
	// Russian Telegram app never turns an Uzbek user's menu Russian.
	if _, err := b.api.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{Commands: b.commandList(defaultLocale)}); err != nil {
		b.log.Warn("telegram setMyCommands failed", "error", err)
	}
	if b.money != nil && b.money.Planning != nil {
		group := []models.BotCommand{{Command: "hisobot", Description: T(defaultLocale, msgCommandReport)}}
		if b.money.Shopping != nil {
			group = append(group, models.BotCommand{Command: "xarid", Description: T(defaultLocale, msgCommandShopping)})
		}
		group = append(group,
			models.BotCommand{Command: "yil", Description: T(defaultLocale, msgCommandYear)},
			models.BotCommand{Command: "byudjet", Description: T(defaultLocale, msgCommandBudget)},
			models.BotCommand{Command: "ulash", Description: T(defaultLocale, msgCommandLink)},
			models.BotCommand{Command: "uzish", Description: T(defaultLocale, msgCommandUnlink)},
			models.BotCommand{Command: "yordam", Description: T(defaultLocale, msgCommandHelp)},
		)
		if _, err := b.api.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{
			Commands: group, Scope: &models.BotCommandScopeAllGroupChats{},
		}); err != nil {
			b.log.Warn("telegram setMyCommands (groups) failed", "error", err)
		}
	}
	var menu models.InputMenuButton = &models.MenuButtonCommands{Type: models.MenuButtonTypeCommands}
	if strings.HasPrefix(b.cfg.PublicBaseURL, "https://") {
		menu = &models.MenuButtonWebApp{
			Type:   models.MenuButtonTypeWebApp,
			Text:   T(defaultLocale, msgMenuButton),
			WebApp: models.WebAppInfo{URL: b.cfg.PublicBaseURL},
		}
	}
	if _, err := b.api.SetChatMenuButton(ctx, &tgbot.SetChatMenuButtonParams{MenuButton: menu}); err != nil {
		b.log.Warn("telegram setChatMenuButton failed", "error", err)
	}
}

// commandList is the private chats' command hints in locale.
func (b *Bot) commandList(locale string) []models.BotCommand {
	cmd := func(name, key string) models.BotCommand {
		return models.BotCommand{Command: name, Description: T(locale, key)}
	}
	commands := []models.BotCommand{cmd("start", msgCommandStart)}
	if b.money == nil {
		return commands
	}
	commands = append(commands, cmd("hamyon", msgCommandWallet), cmd("balans", msgCommandBalance),
		cmd("bugun", msgCommandToday), cmd("oy", msgCommandMonth))
	if b.money.Planning != nil {
		commands = append(commands, cmd("yil", msgCommandYear))
	}
	if b.money.Shopping != nil {
		commands = append(commands, cmd("xarid", msgCommandShopping))
	}
	if b.money.Drafts != nil {
		commands = append(commands, cmd("sirli", msgCommandSecret))
	}
	commands = append(commands, cmd("qarz", msgCommandDebts))
	if b.money.Utilities != nil {
		commands = append(commands, cmd("kommunal", msgCommandUtilities), cmd("tolovlar", msgCommandPayments))
	}
	if b.money.Planning != nil {
		commands = append(commands, cmd("byudjet", msgCommandBudget), cmd("maqsad", msgCommandGoals), cmd("nusxa", msgCommandBackup))
	}
	if b.money.Circles != nil {
		commands = append(commands, cmd("doira", msgCommandCircles), cmd("gap", msgCommandGaps))
	}
	if b.money.Gifts != nil {
		commands = append(commands, cmd("toyona", msgCommandGifts))
	}
	if b.money.Pocket != nil {
		commands = append(commands, cmd("chontak", msgCommandPocket))
	}
	return append(commands, cmd("eslatma", msgCommandEvening), cmd("xonadon", msgCommandHousehold),
		cmd("til", msgCommandLanguage), cmd("yordam", msgCommandHelp))
}

// WebhookHandler serves POST /tg/webhook. The secret header is compared in
// constant time; a mismatch is 401 and the update is dropped.
func (b *Bot) WebhookHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b == nil || b.cfg.Mode != config.TelegramWebhook {
			httpx.WriteError(w, r, httpx.NotFound())
			return
		}
		got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(b.cfg.WebhookSecret)) != 1 {
			httpx.WriteError(w, r, httpx.Unauthorized())
			return
		}
		var upd models.Update
		if err := json.NewDecoder(r.Body).Decode(&upd); err != nil {
			httpx.WriteError(w, r, httpx.BadRequest())
			return
		}
		// Processed synchronously, so http.Server.Shutdown waits for it. While
		// draining, 503 makes Telegram redeliver the update to the next instance.
		if !b.begin() {
			httpx.WriteError(w, r, httpx.E(http.StatusServiceUnavailable, httpx.CodeInternal))
			return
		}
		defer b.handlers.Done()
		b.dispatch(r.Context(), &upd)
		w.WriteHeader(http.StatusOK)
	})
}

// Drain stops accepting updates and waits (at most until ctx is done) for
// handlers already running, so they can finish their database work before
// the pool is closed. It reports whether every handler finished.
func (b *Bot) Drain(ctx context.Context) bool {
	if b == nil {
		return true
	}
	b.handlersMu.Lock()
	b.closed = true
	b.handlersMu.Unlock()
	done := make(chan struct{})
	go func() {
		b.handlers.Wait()
		// Forwarded bank messages still waiting for the rest of their burst
		// are answered now, while the database is open.
		if b.money != nil {
			b.money.Collect.FlushAll()
		}
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// begin registers an in-flight handler; false once draining has started.
func (b *Bot) begin() bool {
	b.handlersMu.Lock()
	defer b.handlersMu.Unlock()
	if b.closed {
		return false
	}
	b.handlers.Add(1)
	return true
}

// handle dispatches every update (the library's default handler). It is
// detached from the caller's context: stopping the poller or finishing the
// webhook request must not abort a half-done decision; Drain waits for it.
func (b *Bot) handle(ctx context.Context, _ *tgbot.Bot, upd *models.Update) {
	if !b.begin() {
		b.log.Warn("telegram update dropped during shutdown", "update_id", upd.ID)
		return
	}
	defer b.handlers.Done()
	b.dispatch(ctx, upd)
}

func (b *Bot) dispatch(ctx context.Context, upd *models.Update) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handlerTimeout)
	defer cancel()
	switch {
	case upd.CallbackQuery != nil:
		b.onCallback(ctx, upd.CallbackQuery)
	case upd.Message != nil && upd.Message.From != nil && upd.Message.Chat.Type == models.ChatTypePrivate:
		b.onMessage(ctx, upd.Message)
	case upd.Message != nil && isGroup(upd.Message.Chat.Type):
		b.onGroupMessage(ctx, upd.Message)
	case upd.MyChatMember != nil && isGroup(upd.MyChatMember.Chat.Type):
		b.onMyChatMember(ctx, upd.MyChatMember)
	}
	// Channel messages are ignored: no replies there.
}

func incoming(m *models.Message) Incoming {
	in := Incoming{ChatID: m.Chat.ID, ChatType: string(m.Chat.Type), MessageID: m.ID, Text: m.Text}
	if m.From != nil {
		in.From = telegramUser(m.From)
	}
	if n := len(m.Photo); n > 0 {
		in.PhotoID = m.Photo[n-1].FileID // the sizes come smallest first
	}
	if r := m.ReplyToMessage; r != nil && r.From != nil && r.From.IsBot {
		in.ReplyText = r.Text
	}
	in.Forwarded = m.ForwardOrigin != nil
	in.ForwardedAt = forwardDate(m.ForwardOrigin)
	if in.Forwarded && m.Text == "" && m.Caption != "" {
		// A bank bot may send the notification as a picture's caption: the
		// forwarded caption is read as the message (a smart-entry candidate),
		// not the picture as a meter photo.
		in.Text, in.PhotoID = m.Caption, ""
	}
	return in
}

// forwardDate is when a forwarded message was first sent (zero: not
// forwarded, or no date).
func forwardDate(o *models.MessageOrigin) time.Time {
	if o == nil {
		return time.Time{}
	}
	var unix int
	switch {
	case o.MessageOriginUser != nil:
		unix = o.MessageOriginUser.Date
	case o.MessageOriginHiddenUser != nil:
		unix = o.MessageOriginHiddenUser.Date
	case o.MessageOriginChat != nil:
		unix = o.MessageOriginChat.Date
	case o.MessageOriginChannel != nil:
		unix = o.MessageOriginChannel.Date
	}
	if unix <= 0 {
		return time.Time{}
	}
	return time.Unix(int64(unix), 0).UTC()
}

func (b *Bot) onMessage(ctx context.Context, m *models.Message) {
	ctx, locale := b.senderLocale(ctx, m.From)
	payload, isStart := parseStart(m.Text)
	if isStart && b.money != nil {
		b.money.Dialogs.Clear(m.From.ID) // a command closes an open question
	}
	var rep reply
	switch {
	case isStart && strings.HasPrefix(payload, loginPayloadPrefix):
		var err error
		rep, err = startLogin(ctx, b.svc.Logins, locale, strings.TrimPrefix(payload, loginPayloadPrefix), mrand.IntN)
		if err != nil {
			b.log.Error("bot login lookup failed", "error", err)
		}
	case isStart && strings.HasPrefix(payload, household.JoinPayloadPrefix) && b.svc.Invites != nil:
		var err error
		rep, err = startJoin(ctx, b.svc.Invites, locale, strings.TrimPrefix(payload, household.JoinPayloadPrefix), m.From.ID)
		if err != nil {
			b.log.Error("bot invite lookup failed", "error", err)
		}
	case isStart && strings.HasPrefix(payload, circle.InvitePayloadPrefix) && b.money != nil && b.money.Circles != nil:
		var err error
		rep, err = b.money.StartCircle(ctx, telegramUser(m.From), strings.TrimPrefix(payload, circle.InvitePayloadPrefix))
		if err != nil {
			b.log.Error("bot circle invite lookup failed", "error", err)
		}
	case isStart && b.money != nil:
		rep = b.money.Start(ctx, telegramUser(m.From), b.cfg.PublicBaseURL)
	case isStart || b.money == nil:
		rep = startReply(locale, m.From.FirstName, b.cfg.PublicBaseURL)
	default:
		in := incoming(m)
		var downloaded bool
		if isPDFDocument(m.Document) {
			if int64(m.Document.FileSize) > int64(smartentry.MaxPDFBytes) {
				in.PDFTooLarge = true
			} else {
				pdf, tooLarge, derr := b.downloadDocument(ctx, m.Document.FileID, smartentry.MaxPDFBytes)
				if derr != nil {
					b.log.Error("bot pdf download failed", "error", derr)
					rep = reply{Text: T(locale, msgPDFUnreadable), HTML: true, ReplyTo: m.ID}
					downloaded = true
				} else {
					in.PDF, in.PDFTooLarge = pdf, tooLarge
				}
			}
		}
		if !downloaded {
			var ok bool
			var err error
			rep, ok, err = b.money.Message(ctx, in)
			if err != nil {
				b.log.Error("bot ledger message failed", "error", err)
			}
			if !ok {
				return
			}
		}
	}
	// Documents are never sent inline (an update's time is short): /nusxa
	// queues its file in the outbox.
	b.send(ctx, m.Chat.ID, rep)
	b.applyScope(ctx, m.Chat.ID, rep.Scope, isStart || rep.ScopeNow, locale)
}

// Chat-scoped command hints (6-bosqich): a child's private chat lists only
// the child's commands; a user whose language is not Uzbek gets the whole
// list in their language; everyone else keeps the global (Uzbek) list.
// childChats remembers (bounded, in memory) the chats given the child's
// list, so it is taken back without a call per message; /start and /til set
// the chat's list anew (after a restart nothing is remembered).
const maxChildChats = 5000

// applyScope sets the chat's hints for s in locale; always: even when they
// look set already (/start, /til).
func (b *Bot) applyScope(ctx context.Context, chatID int64, s cmdScope, always bool, locale string) {
	if s == scopeKeep {
		return
	}
	b.scopeMu.Lock()
	if b.childChats == nil {
		b.childChats = map[int64]bool{}
	}
	had := b.childChats[chatID]
	switch {
	case s == scopeChild && !had && len(b.childChats) < maxChildChats:
		b.childChats[chatID] = true
	case s == scopeChild && !always:
		b.scopeMu.Unlock()
		return // already set (or too many remembered: set on /start and /til only)
	case s == scopeAdult:
		delete(b.childChats, chatID)
	}
	b.scopeMu.Unlock()
	scope := &models.BotCommandScopeChat{ChatID: chatID}
	if s == scopeChild {
		var cmds []models.BotCommand
		for _, name := range childCommands {
			cmds = append(cmds, models.BotCommand{Command: name, Description: T(locale, childCommandText[name])})
		}
		if _, err := b.api.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{Commands: cmds, Scope: scope}); err != nil {
			b.log.Warn("telegram setMyCommands (child) failed", "error", err)
		}
		return
	}
	if !had && !always {
		return
	}
	if locale != defaultLocale {
		if _, err := b.api.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{Commands: b.commandList(locale), Scope: scope}); err != nil {
			b.log.Warn("telegram setMyCommands (chat) failed", "error", err)
		}
		return
	}
	if _, err := b.api.DeleteMyCommands(ctx, &tgbot.DeleteMyCommandsParams{Scope: scope}); err != nil {
		b.log.Warn("telegram deleteMyCommands failed", "error", err)
	}
}

func (b *Bot) send(ctx context.Context, chatID int64, rep reply) {
	params := &tgbot.SendMessageParams{ChatID: chatID, Text: rep.Text}
	if rep.Markup != nil {
		params.ReplyMarkup = rep.Markup
	}
	if rep.HTML {
		params.ParseMode = models.ParseModeHTML
	}
	if rep.ReplyTo > 0 {
		params.ReplyParameters = &models.ReplyParameters{MessageID: rep.ReplyTo, AllowSendingWithoutReply: true}
	}
	if _, err := b.api.SendMessage(ctx, params); err != nil {
		b.log.Warn("telegram sendMessage failed", "error", err)
	}
}

func isPDFDocument(doc *models.Document) bool {
	if doc == nil {
		return false
	}
	return strings.EqualFold(doc.MimeType, "application/pdf") ||
		strings.HasSuffix(strings.ToLower(strings.TrimSpace(doc.FileName)), ".pdf")
}

// downloadDocument fetches a Telegram document up to maxBytes, returning
// tooLarge=true when the file exceeds the limit without buffering all of it.
func (b *Bot) downloadDocument(ctx context.Context, fileID string, maxBytes int) ([]byte, bool, error) {
	f, err := b.api.GetFile(ctx, &tgbot.GetFileParams{FileID: fileID})
	if err != nil {
		return nil, false, err
	}
	if int64(f.FileSize) > int64(maxBytes) {
		return nil, true, nil
	}
	base := b.cfg.APIServerURL
	if base == "" {
		base = defaultAPIServer
	}
	path := strings.TrimLeft(f.FilePath, "/")
	if path == "" {
		return nil, false, errors.New("telegram file path missing")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/file/bot"+b.cfg.Token+"/"+path, nil)
	if err != nil {
		return nil, false, redactBotToken(err, b.cfg.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false, redactBotToken(err, b.cfg.Token)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("telegram file download status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes)+1))
	if err != nil {
		return nil, false, err
	}
	if len(data) > maxBytes {
		return nil, true, nil
	}
	return data, false, nil
}

func redactBotToken(err error, token string) error {
	if err == nil || token == "" {
		return err
	}
	s := err.Error()
	if !strings.Contains(s, token) {
		return err
	}
	return errors.New(strings.ReplaceAll(s, token, "[bot-token]"))
}

func (b *Bot) onCallback(ctx context.Context, cq *models.CallbackQuery) {
	if msg := cq.Message.Message; msg != nil && msg.Chat.Type != models.ChatTypePrivate {
		b.onGroupCallback(ctx, cq, msg)
		return
	}
	ctx, locale := b.senderLocale(ctx, &cq.From)
	text, ok, err := decideLogin(ctx, b.svc.Logins, locale, cq.Data, telegramUser(&cq.From))
	if err != nil {
		b.log.Error("bot login decision failed", "error", err)
	}
	if !ok && b.svc.Invites != nil {
		var role string
		if text, role, ok, err = decideJoinAs(ctx, b.svc.Invites, locale, cq.Data, telegramUser(&cq.From)); err != nil {
			b.log.Error("bot invite acceptance failed", "error", err)
		}
		if role == access.RoleChild && b.money != nil {
			b.applyScope(ctx, cq.From.ID, scopeChild, false, locale)
		}
	}
	if !ok && b.money != nil {
		if b.onCircleCallback(ctx, cq) {
			return
		}
		if b.onLedgerCallback(ctx, cq) {
			return
		}
	}
	if _, aerr := b.api.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: cq.ID, Text: text,
	}); aerr != nil {
		b.log.Warn("telegram answerCallbackQuery failed", "error", aerr)
	}
	if !ok || cq.Message.Message == nil {
		return
	}
	// Replace the prompt (and its buttons) with the outcome.
	if _, eerr := b.api.EditMessageText(ctx, &tgbot.EditMessageTextParams{
		ChatID:    cq.Message.Message.Chat.ID,
		MessageID: cq.Message.Message.ID,
		Text:      text,
	}); eerr != nil {
		b.log.Warn("telegram editMessageText failed", "error", eerr)
	}
}

// onCircleCallback handles a circle button; false when the data is not one.
// The press counts only in the private chat of the user who presses (the
// chat a notification was sent to); an outcome is appended to the pressed
// message, which keeps its text and formatting, and replaces its buttons.
func (b *Bot) onCircleCallback(ctx context.Context, cq *models.CallbackQuery) bool {
	msg := cq.Message.Message // nil when the message is too old to be accessible
	var chatID int64
	switch {
	case msg != nil:
		chatID = msg.Chat.ID
	case cq.Message.InaccessibleMessage != nil:
		chatID = cq.Message.InaccessibleMessage.Chat.ID
	}
	res, ok, err := b.money.CircleCallback(ctx, telegramUser(&cq.From), chatID, cq.Data)
	if err != nil {
		b.log.Error("bot circle callback failed", "error", err)
	}
	if !ok {
		return false
	}
	if _, aerr := b.api.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: cq.ID, Text: clip(res.Toast, 200),
	}); aerr != nil {
		b.log.Warn("telegram answerCallbackQuery failed", "error", aerr)
	}
	if msg == nil || chatID != cq.From.ID {
		return true
	}
	var params *tgbot.EditMessageTextParams
	switch {
	case res.Edit != nil:
		params = &tgbot.EditMessageTextParams{ChatID: msg.Chat.ID, MessageID: msg.ID, Text: res.Edit.Text}
		if res.Edit.HTML {
			params.ParseMode = models.ParseModeHTML
		}
		if res.Edit.Markup != nil {
			params.ReplyMarkup = res.Edit.Markup
		}
	case res.Outcome != "" && msg.Text != "":
		params = &tgbot.EditMessageTextParams{
			ChatID: msg.Chat.ID, MessageID: msg.ID,
			Text: msg.Text + "\n\n" + res.Outcome, Entities: msg.Entities,
		}
		if res.Markup != nil {
			params.ReplyMarkup = res.Markup
		}
	default:
		return true
	}
	if _, eerr := b.api.EditMessageText(ctx, params); eerr != nil {
		b.log.Warn("telegram editMessageText failed", "error", eerr)
	}
	return true
}

// onLedgerCallback handles a ledger button; false when the data is not one.
func (b *Bot) onLedgerCallback(ctx context.Context, cq *models.CallbackQuery) bool {
	msg := cq.Message.Message // nil when the message is too old to be accessible
	cb := Callback{From: telegramUser(&cq.From), Data: cq.Data}
	if msg != nil && msg.ReplyToMessage != nil && msg.Chat.Type == models.ChatTypePrivate {
		r := incoming(msg.ReplyToMessage)
		r.ChatID, r.ChatType = msg.Chat.ID, string(msg.Chat.Type)
		cb.ReplyTo = &r
	}
	res, ok, err := b.money.Callback(ctx, cb)
	if err != nil {
		b.log.Error("bot ledger callback failed", "error", err)
	}
	if !ok {
		return false
	}
	if _, aerr := b.api.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: cq.ID, Text: clip(res.Toast, 200),
	}); aerr != nil {
		b.log.Warn("telegram answerCallbackQuery failed", "error", aerr)
	}
	// A new language (/til): the private chat's hints follow it.
	b.applyScope(ctx, cq.From.ID, res.Scope, true, res.ScopeLocale)
	if msg == nil {
		return true
	}
	if res.Edit != nil {
		params := &tgbot.EditMessageTextParams{ChatID: msg.Chat.ID, MessageID: msg.ID, Text: res.Edit.Text}
		if res.Edit.HTML {
			params.ParseMode = models.ParseModeHTML
		}
		if res.Edit.Markup != nil {
			params.ReplyMarkup = res.Edit.Markup
		}
		if _, eerr := b.api.EditMessageText(ctx, params); eerr != nil {
			b.log.Warn("telegram editMessageText failed", "error", eerr)
		}
	}
	if res.Send != nil {
		b.send(ctx, msg.Chat.ID, *res.Send)
	}
	return true
}
