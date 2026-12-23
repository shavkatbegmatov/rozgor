package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/updates"
	"github.com/gotd/td/tg"
	"golang.org/x/term"
)

type watchedBot struct {
	Username   string
	UserID     int64
	AccessHash int64
}

type bridgeStats struct {
	mu        sync.Mutex
	DraftSent int
	Parsed    int
	Duplicate int
	Skipped   int
	DryRun    int
	Errors    int
}

func (s *bridgeStats) record(o Outcome, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.Errors++
		return
	}
	switch o {
	case OutcomeDraftSent:
		s.DraftSent++
	case OutcomeParsed:
		s.Parsed++
	case OutcomeDuplicate:
		s.Duplicate++
	case OutcomeSkipped:
		s.Skipped++
	case OutcomeDryRun:
		s.DryRun++
	}
}

type Bridge struct {
	cfg    Config
	state  *State
	ingest *IngestClient
	log    *slog.Logger
	stats  bridgeStats

	retryMin, retryMax time.Duration // see runLane

	mu    sync.RWMutex
	lanes map[int64]*lane // telegram user_id -> the bot's delivery queue
}

func newBridge(cfg Config, state *State, ingest *IngestClient, log *slog.Logger) *Bridge {
	if cfg.DryRun {
		state.path = "" // the cursor moves in memory only
	}
	return &Bridge{
		cfg:      cfg,
		state:    state,
		ingest:   ingest,
		log:      log,
		retryMin: defaultRetryMin,
		retryMax: defaultRetryMax,
		lanes:    map[int64]*lane{},
	}
}

func (b *Bridge) lane(userID int64) (*lane, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	l, ok := b.lanes[userID]
	return l, ok
}

// watch opens a delivery queue for each bot: from now on its live messages are kept.
func (b *Bridge) watch(bots []watchedBot) []*lane {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]*lane, 0, len(bots))
	for _, w := range bots {
		l := newLane(w)
		b.lanes[w.UserID] = l
		out = append(out, l)
	}
	return out
}

// Run authenticates the user's Telegram session, resolves configured bank bots,
// catches up or backfills messages, and (unless -once) listens in real time.
func (b *Bridge) Run(ctx context.Context) error {
	gaps := b.stream()

	client := telegram.NewClient(b.cfg.APIID, b.cfg.APIHash, telegram.Options{
		SessionStorage: &session.FileStorage{Path: b.cfg.SessionFile},
		UpdateHandler:  gaps,
	})

	return client.Run(ctx, func(ctx context.Context) error {
		flow := auth.NewFlow(&termAuth{phone: b.cfg.Phone}, auth.SendCodeOptions{})
		if err := client.Auth().IfNecessary(ctx, flow); err != nil {
			return fmt.Errorf("telegram auth: %w", err)
		}
		self, err := client.Self(ctx)
		if err != nil {
			return fmt.Errorf("telegram self: %w", err)
		}
		b.log.Info("telegram session ready", "self_id", self.ID, "bots", b.cfg.SourceBots, "dry_run", b.cfg.DryRun)

		api := client.API()
		bots, err := b.resolveBots(ctx, api)
		if err != nil {
			return err
		}
		// The baselines come before the queues and the stream, so a message that
		// arrives in between is newer than the cursor and catchUp finds it.
		for _, bot := range bots {
			if err := b.baseline(ctx, api, bot); err != nil {
				return fmt.Errorf("starting point of @%s: %w", bot.Username, err)
			}
		}
		lanes := b.watch(bots)

		if b.cfg.Once {
			for _, l := range lanes {
				err := b.sync(ctx, api, l)
				if errors.Is(err, ErrUnauthorized) {
					return err
				}
				if err != nil {
					// The cursor stays before the failed message: the next run sends it.
					b.log.Warn("history sync warning", "bot", "@"+l.bot.Username, "error", err)
				}
			}
			b.log.Info("one-shot sync finished",
				"draft_sent", b.stats.DraftSent,
				"parsed", b.stats.Parsed,
				"duplicate", b.stats.Duplicate,
				"skipped", b.stats.Skipped,
				"dry_run", b.stats.DryRun,
				"errors", b.stats.Errors,
			)
			return nil
		}

		b.log.Info("listening for new bank bot notifications (Ctrl+C to stop)")
		return b.listen(ctx, gaps, api, self.ID, lanes)
	})
}

// stream puts the watched bots' new messages into their queues. They are only
// queued here: runLane delivers in order, and the update stream never waits for
// Roʻzgʻor.
func (b *Bridge) stream() *updates.Manager {
	d := tg.NewUpdateDispatcher()
	d.OnNewMessage(func(_ context.Context, _ tg.Entities, u *tg.UpdateNewMessage) error {
		msg, ok := u.Message.(*tg.Message)
		if !ok || msg.Out || strings.TrimSpace(msg.Message) == "" {
			return nil
		}
		peer, ok := msg.PeerID.(*tg.PeerUser)
		if !ok {
			return nil
		}
		if l, ok := b.lane(peer.UserID); ok {
			l.add(msg.ID, msg.Message)
		}
		return nil
	})
	return updates.New(updates.Config{Handler: d, OnTooLong: func() {
		// Telegram skipped updates (the computer slept for long): the messages
		// among them are only in the history.
		b.log.Warn("the update stream skipped a gap, reading the history")
		b.mu.RLock()
		defer b.mu.RUnlock()
		for _, l := range b.lanes {
			l.fallBehind()
		}
	}})
}

// listen follows the update stream and delivers until ctx ends or Roʻzgʻor
// rejects the token.
func (b *Bridge) listen(ctx context.Context, gaps *updates.Manager, api *tg.Client, selfID int64, lanes []*lane) error {
	ctx, stop := context.WithCancelCause(ctx)
	var wg sync.WaitGroup
	err := gaps.Run(ctx, api, selfID, updates.AuthOptions{
		// The stream's position is fixed by now: what is older is in the
		// history (catchUp), what is newer will come as an update.
		OnStart: func(ctx context.Context) {
			b.log.Info("MTProto update stream active")
			for _, l := range lanes {
				wg.Go(func() { stop(b.runLane(ctx, api, l)) })
			}
		},
	})
	stop(nil)
	wg.Wait()
	if errors.Is(context.Cause(ctx), ErrUnauthorized) {
		return ErrUnauthorized
	}
	return err
}

func (b *Bridge) resolveBots(ctx context.Context, api *tg.Client) ([]watchedBot, error) {
	var out []watchedBot
	for _, username := range b.cfg.SourceBots {
		res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
		if err != nil {
			return nil, fmt.Errorf("resolve @%s: %w", username, err)
		}
		var found *tg.User
		for _, raw := range res.Users {
			u, ok := raw.(*tg.User)
			if ok && strings.EqualFold(u.Username, username) {
				found = u
				break
			}
		}
		if found == nil {
			return nil, fmt.Errorf("bot @%s not found", username)
		}
		out = append(out, watchedBot{
			Username:   username,
			UserID:     found.ID,
			AccessHash: found.AccessHash,
		})
		b.log.Info("watching bank bot", "bot", "@"+username, "bot_id", found.ID)
	}
	return out, nil
}

// baseline records the newest message as the starting point on the first run
// without a backfill: only later messages are sent.
func (b *Bridge) baseline(ctx context.Context, api *tg.Client, bot watchedBot) error {
	if b.state.LastID(bot.Username) != 0 || b.cfg.BackfillDays > 0 {
		return nil
	}
	page, err := fetchHistoryPage(ctx, api, bot, 0, 0, 1)
	if err != nil || len(page) == 0 {
		return err
	}
	b.log.Info("initialized baseline cursor", "bot", "@"+bot.Username, "last_msg_id", page[0].GetID())
	return b.state.Mark(bot.Username, page[0].GetID())
}

// catchUp queues the messages Telegram has after the cursor (state.LastID), not
// older than BackfillDays when configured and at most BackfillLimit of them.
func (b *Bridge) catchUp(ctx context.Context, api *tg.Client, l *lane) error {
	lastID := b.state.LastID(l.bot.Username)
	var cutoff int
	if b.cfg.BackfillDays > 0 {
		cutoff = int(time.Now().AddDate(0, 0, -b.cfg.BackfillDays).Unix())
	}

	var found []queued
	offsetID := 0
pages:
	for {
		page, err := fetchHistoryPage(ctx, api, l.bot, offsetID, lastID, min(100, b.cfg.BackfillLimit-len(found)))
		if err != nil {
			return err
		}
		if len(page) == 0 {
			break
		}
		for _, mc := range page { // newest first
			if mc.GetID() <= lastID {
				break pages
			}
			m, ok := mc.(*tg.Message)
			if !ok {
				continue // a service message
			}
			if cutoff > 0 && m.Date < cutoff {
				break pages
			}
			q := queued{id: m.ID, text: m.Message}
			if m.Out || strings.TrimSpace(m.Message) == "" {
				q.text = ""
			}
			found = append(found, q)
			if len(found) >= b.cfg.BackfillLimit {
				b.log.Warn("TG_BACKFILL_LIMIT reached: older messages, if any, are not sent", "bot", "@"+l.bot.Username, "limit", b.cfg.BackfillLimit)
				break pages
			}
		}
		offsetID = page[len(page)-1].GetID()
	}

	if len(found) > 0 {
		b.log.Info("syncing history messages", "bot", "@"+l.bot.Username, "count", len(found))
	}
	for _, q := range found {
		l.add(q.id, q.text)
	}
	return nil
}

// fetchHistoryPage returns a page of the chat with the bot, newest first.
func fetchHistoryPage(ctx context.Context, api *tg.Client, bot watchedBot, offsetID, minID, limit int) ([]tg.MessageClass, error) {
	raw, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer:     &tg.InputPeerUser{UserID: bot.UserID, AccessHash: bot.AccessHash},
		OffsetID: offsetID,
		MinID:    minID,
		Limit:    limit,
	})
	if err != nil {
		return nil, err
	}
	switch v := raw.(type) {
	case *tg.MessagesMessages:
		return v.Messages, nil
	case *tg.MessagesMessagesSlice:
		return v.Messages, nil
	case *tg.MessagesChannelMessages:
		return v.Messages, nil
	default:
		return nil, nil
	}
}

// handleMessage forwards one incoming bank bot message to Roʻzgʻor.
// Raw message text is NEVER logged or persisted.
func (b *Bridge) handleMessage(ctx context.Context, botUsername string, msgID int, text string) error {
	if msgID <= b.state.LastID(botUsername) {
		return nil
	}
	if text == "" {
		return b.state.Mark(botUsername, msgID)
	}
	if b.cfg.DryRun {
		b.stats.record(OutcomeDryRun, nil)
		b.log.Info("dry-run message", "bot", "@"+botUsername, "msg_id", msgID, "chars", len([]rune(text)))
		return b.state.Mark(botUsername, msgID)
	}
	outcome, err := b.ingest.Send(ctx, text)
	b.stats.record(outcome, err)
	if err != nil {
		return err
	}
	b.log.Info("processed bank message", "bot", "@"+botUsername, "msg_id", msgID, "outcome", outcome)
	return b.state.Mark(botUsername, msgID)
}

// ── Interactive terminal authenticator (used only on first login) ───────────

type termAuth struct {
	phone string
}

func (a *termAuth) Phone(_ context.Context) (string, error) {
	if a.phone != "" {
		return a.phone, nil
	}
	fmt.Print("Telegram telefon raqamingiz (+998...): ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (a *termAuth) Password(_ context.Context) (string, error) {
	fmt.Print("Telegram 2FA paroli (ekranda koʻrinmaydi): ")
	fd := int(os.Stdin.Fd())
	if term.IsTerminal(fd) {
		b, err := term.ReadPassword(fd)
		fmt.Println()
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (a *termAuth) Code(_ context.Context, _ *tg.AuthSentCode) (string, error) {
	fmt.Print("Telegramdan kelgan tasdiqlash kodi: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (a *termAuth) AcceptTermsOfService(_ context.Context, tos tg.HelpTermsOfService) error {
	return &auth.SignUpRequired{TermsOfService: tos}
}

func (a *termAuth) SignUp(_ context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, errors.New("yangi Telegram akkaunt roʻyxatdan oʻtkazish qoʻllab-quvvatlanmaydi")
}
