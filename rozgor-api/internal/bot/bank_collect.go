package bot

import (
	"context"
	"sync"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// ── Forwarded bank messages that arrive together ────────────────────────────
//
// Forwarding a bank bot's history (ten or twenty notifications, and its
// balance list) at once delivers them as separate messages within a second
// or two. Each is read as it arrives (its draft: the parsed fields only,
// never the text) and put into the user's burst for the household; when no
// other comes for burstWindow (burstMaxWait after the first at the latest)
// the burst is answered as one (Money.Burst). Bursts live in memory only: a
// crash forgets them (the messages are forwarded again); a shutdown answers
// them first (Bot.Drain → FlushAll).

// Burst limits: the quiet time that ends a burst, the longest wait from its
// first message, and the messages one list keeps (more are only counted).
const (
	burstWindow   = 2 * time.Second
	burstMaxWait  = 10 * time.Second
	maxBurstItems = 25
)

type burstKey struct{ tg, hh int64 }

// burst is what one user forwarded to one household together.
type burst struct {
	chatID   int64
	locale   string
	items    []batchItem
	dropped  int // bank messages beyond maxBurstItems
	balances []smartentry.CardBalance
	balAt    time.Time // when the bank sent the balance list (zero: unknown)
	balMsg   int
	first    time.Time
	timer    *time.Timer
}

// Collector gathers forwarded bank messages into bursts.
type Collector struct {
	Window  time.Duration // quiet time after the last message
	MaxWait time.Duration // the longest wait after the first
	// Run runs an answer the way an update handler runs (Drain waits for
	// it); false once draining has begun: the burst then waits for FlushAll.
	Run func(func()) bool
	// Answer answers a burst taken out of the collector.
	Answer func(tg, hh int64, b *burst)

	mu sync.Mutex
	m  map[burstKey]*burst
}

// Add lets f put a message into the user's burst for household hh (one is
// started when there is none) and moves its answer to Window from now.
// false: too many users are waiting — the message is answered at once.
func (s *Collector) Add(tg, hh, chatID int64, locale string, f func(*burst)) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := burstKey{tg: tg, hh: hh}
	now := time.Now()
	b := s.m[key]
	if b == nil {
		if len(s.m) >= maxDraftUsers {
			return false
		}
		if s.m == nil {
			s.m = map[burstKey]*burst{}
		}
		b = &burst{chatID: chatID, first: now}
		s.m[key] = b
		b.timer = time.AfterFunc(s.Window, func() { s.fire(key, b) })
	} else {
		b.timer.Reset(max(min(s.Window, b.first.Add(s.MaxWait).Sub(now)), 0))
	}
	b.chatID, b.locale = chatID, locale
	f(b)
	return true
}

// fire answers b when its time has come, unless it was answered already.
func (s *Collector) fire(key burstKey, b *burst) {
	s.Run(func() {
		if s.take(key, b) {
			s.Answer(key.tg, key.hh, b)
		}
	})
}

// take removes b from the collector; false when it is not there any more.
func (s *Collector) take(key burstKey, b *burst) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m[key] != b {
		return false
	}
	delete(s.m, key)
	b.timer.Stop()
	return true
}

// FlushAll answers every waiting burst now (on shutdown, after the running
// handlers; tests).
func (s *Collector) FlushAll() {
	if s == nil {
		return
	}
	s.mu.Lock()
	all := s.m
	s.m = nil
	s.mu.Unlock()
	for key, b := range all {
		b.timer.Stop()
		s.Answer(key.tg, key.hh, b)
	}
}

// Waiting reports how many bursts wait for their answer.
func (s *Collector) Waiting() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.m)
}

// run runs f as an update handler: Drain waits for it. false once draining
// has begun.
func (b *Bot) run(f func()) bool {
	if !b.begin() {
		return false
	}
	defer b.handlers.Done()
	f()
	return true
}

// answerBurst sends the answer to a burst of forwarded bank messages.
func (b *Bot) answerBurst(tg, hh int64, p *burst) {
	ctx, cancel := context.WithTimeout(context.Background(), handlerTimeout)
	defer cancel()
	reps, err := b.money.Burst(ctx, tg, hh, p)
	if err != nil {
		b.log.Error("bot bank messages failed", "error", err)
	}
	for _, r := range reps {
		b.send(ctx, p.chatID, r)
	}
}
