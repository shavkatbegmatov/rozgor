package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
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

	mu      sync.RWMutex
	watched map[int64]watchedBot // telegram user_id -> watched bot
}

func newBridge(cfg Config, state *State, ingest *IngestClient, log *slog.Logger) *Bridge {
	return &Bridge{
		cfg:     cfg,
		state:   state,
		ingest:  ingest,
		log:     log,
		watched: map[int64]watchedBot{},
	}
}

func (b *Bridge) lookupWatched(userID int64) (watchedBot, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	w, ok := b.watched[userID]
	return w, ok
}

func (b *Bridge) setWatched(list []watchedBot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := make(map[int64]watchedBot, len(list))
	for _, w := range list {
		m[w.UserID] = w
	}
	b.watched = m
}

// Run authenticates the user's Telegram session, resolves configured bank bots,
// catches up or backfills messages, and (unless -once) listens in real time.
func (b *Bridge) Run(ctx context.Context) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	d := tg.NewUpdateDispatcher()
	gaps := updates.New(updates.Config{Handler: d})

	d.OnNewMessage(func(uctx context.Context, _ tg.Entities, u *tg.UpdateNewMessage) error {
		msg, ok := u.Message.(*tg.Message)
		if !ok || msg.Out || strings.TrimSpace(msg.Message) == "" {
			return nil
		}
		peer, ok := msg.PeerID.(*tg.PeerUser)
		if !ok {
			return nil
		}
		bot, ok := b.lookupWatched(peer.UserID)
		if !ok {
			return nil
		}
		if err := b.handleMessage(uctx, bot.Username, msg.ID, msg.Message); err != nil {
			if errors.Is(err, ErrUnauthorized) {
				b.log.Error("ingest token rejected by Roʻzgʻor (401) — stopping", "bot", bot.Username)
				cancel()
				return err
			}
			b.log.Warn("failed to forward message", "bot", bot.Username, "msg_id", msg.ID, "error", err)
		}
		return nil
	})

	client := telegram.NewClient(b.cfg.APIID, b.cfg.APIHash, telegram.Options{
		SessionStorage: &session.FileStorage{Path: b.cfg.SessionFile},
		UpdateHandler:  gaps,
	})

	return client.Run(runCtx, func(ctx context.Context) error {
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
		b.setWatched(bots)

		// Catch-up missed messages or backfill the requested number of days.
		for _, bot := range bots {
			if err := b.syncHistory(ctx, api, bot); err != nil {
				if errors.Is(err, ErrUnauthorized) {
					return err
				}
				b.log.Warn("history sync warning", "bot", bot.Username, "error", err)
			}
		}

		if b.cfg.Once {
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
		return gaps.Run(ctx, api, self.ID, updates.AuthOptions{
			OnStart: func(context.Context) {
				b.log.Info("MTProto update stream active")
			},
		})
	})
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

// syncHistory fetches either:
//   - messages from the last BackfillDays (when configured),
//   - messages missed since the last saved cursor (state.LastID), or
//   - records the latest message ID as a baseline on first run (when BackfillDays == 0).
func (b *Bridge) syncHistory(ctx context.Context, api *tg.Client, bot watchedBot) error {
	lastID := b.state.LastID(bot.Username)
	peer := &tg.InputPeerUser{UserID: bot.UserID, AccessHash: bot.AccessHash}

	// First run with no backfill requested: record current tip so restarts don't miss future messages.
	if lastID == 0 && b.cfg.BackfillDays == 0 {
		msgs, err := fetchHistoryPage(ctx, api, peer, 0, 0, 1)
		if err != nil {
			return err
		}
		if len(msgs) > 0 && !b.cfg.DryRun {
			if err := b.state.Mark(bot.Username, msgs[0].ID); err != nil {
				return err
			}
			b.log.Info("initialized baseline cursor", "bot", "@"+bot.Username, "last_msg_id", msgs[0].ID)
		}
		return nil
	}

	var cutoff int
	if b.cfg.BackfillDays > 0 {
		cutoff = int(time.Now().AddDate(0, 0, -b.cfg.BackfillDays).Unix())
	}

	var collected []*tg.Message
	offsetID := 0
	for len(collected) < b.cfg.BackfillLimit {
		need := min(100, b.cfg.BackfillLimit-len(collected))
		page, err := fetchHistoryPage(ctx, api, peer, offsetID, lastID, need)
		if err != nil {
			return err
		}
		if len(page) == 0 {
			break
		}
		stop := false
		for _, m := range page {
			if m.ID <= lastID {
				stop = true
				break
			}
			if cutoff > 0 && m.Date < cutoff {
				stop = true
				break
			}
			collected = append(collected, m)
			if len(collected) >= b.cfg.BackfillLimit {
				stop = true
				break
			}
		}
		offsetID = page[len(page)-1].ID
		if stop || len(page) < need {
			break
		}
	}

	if len(collected) == 0 {
		return nil
	}
	// Process oldest-first so the cursor advances cleanly in chronological order.
	slices.Reverse(collected)
	b.log.Info("syncing history messages", "bot", "@"+bot.Username, "count", len(collected))
	for i, m := range collected {
		if m.Out || strings.TrimSpace(m.Message) == "" {
			if !b.cfg.DryRun {
				_ = b.state.Mark(bot.Username, m.ID)
			}
			continue
		}
		if err := b.handleMessage(ctx, bot.Username, m.ID, m.Message); err != nil {
			if errors.Is(err, ErrUnauthorized) {
				return err
			}
			b.log.Warn("history message failed", "bot", "@"+bot.Username, "msg_id", m.ID, "error", err)
			// Do not advance cursor past a transient failure so the next run retries it.
			return err
		}
		if i+1 < len(collected) && b.cfg.Delay > 0 {
			if err := sleepCtx(ctx, b.cfg.Delay); err != nil {
				return err
			}
		}
	}
	return nil
}

func fetchHistoryPage(ctx context.Context, api *tg.Client, peer tg.InputPeerClass, offsetID, minID, limit int) ([]*tg.Message, error) {
	raw, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{
		Peer:     peer,
		OffsetID: offsetID,
		MinID:    minID,
		Limit:    limit,
	})
	if err != nil {
		return nil, err
	}
	var list []tg.MessageClass
	switch v := raw.(type) {
	case *tg.MessagesMessages:
		list = v.Messages
	case *tg.MessagesMessagesSlice:
		list = v.Messages
	case *tg.MessagesChannelMessages:
		list = v.Messages
	default:
		return nil, nil
	}
	out := make([]*tg.Message, 0, len(list))
	for _, mc := range list {
		if m, ok := mc.(*tg.Message); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// handleMessage forwards one incoming bank bot message to Roʻzgʻor.
// Raw message text is NEVER logged or persisted.
func (b *Bridge) handleMessage(ctx context.Context, botUsername string, msgID int, text string) error {
	if msgID <= b.state.LastID(botUsername) {
		return nil
	}
	if b.cfg.DryRun {
		b.stats.record(OutcomeDryRun, nil)
		b.log.Info("dry-run message", "bot", "@"+botUsername, "msg_id", msgID, "chars", len([]rune(text)))
		return nil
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
