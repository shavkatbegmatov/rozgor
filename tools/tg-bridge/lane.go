package main

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/gotd/td/tg"
)

// Waits between the delivery rounds of a message that did not get through
// (each round is one IngestClient.Send with its own quick retries). A deploy
// of Roʻzgʻor takes 20–40 seconds, so the second round usually succeeds.
const (
	defaultRetryMin = 15 * time.Second
	defaultRetryMax = time.Minute
	// maxRefused rounds of ErrRefused for the same message (about half an hour)
	// and it is skipped: one message the server cannot handle must not hold back
	// all later ones. An unreachable server never counts.
	maxRefused = 30
)

// lane delivers one bot's messages to Roʻzgʻor strictly in ID order. The saved
// cursor is a single ID, so it may only move past a message once that message
// is done: a later one delivered first would hide the earlier one for good.
//
// Waiting messages are kept in memory only. After a crash they are still ahead
// of the cursor, and the next start reads them from Telegram again (catchUp).
type lane struct {
	bot watchedBot

	mu     sync.Mutex
	items  []queued // ascending by id
	behind bool     // Telegram may have messages that are not queued: catchUp first
	wake   chan struct{}

	// The message at the front that the server keeps refusing; drain only.
	refusedID, refusedN int
}

type queued struct {
	id   int
	text string // blank: nothing to send, the cursor just passes it
}

func newLane(bot watchedBot) *lane {
	return &lane{bot: bot, behind: true, wake: make(chan struct{}, 1)}
}

// add queues a message; one that is queued already is ignored.
func (l *lane) add(id int, text string) {
	l.mu.Lock()
	i, found := slices.BinarySearchFunc(l.items, id, func(q queued, id int) int { return cmp.Compare(q.id, id) })
	if !found {
		l.items = slices.Insert(l.items, i, queued{id: id, text: text})
	}
	l.mu.Unlock()
	l.signal()
}

func (l *lane) signal() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// fallBehind holds the queue until the next catchUp: a message that comes now
// would move the cursor past the ones the stream skipped.
func (l *lane) fallBehind() {
	l.mu.Lock()
	l.behind = true
	l.mu.Unlock()
	l.signal()
}

// takeBehind reports whether a catchUp is due and clears the mark, so one set
// again while the history is being read is not lost.
func (l *lane) takeBehind() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	was := l.behind
	l.behind = false
	return was
}

// next returns the oldest message to deliver now and how many are queued.
func (l *lane) next() (q queued, n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.behind || len(l.items) == 0 {
		return queued{}, 0
	}
	return l.items[0], len(l.items)
}

func (l *lane) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.items)
}

func (l *lane) drop(id int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.items = slices.DeleteFunc(l.items, func(q queued) bool { return q.id == id })
}

// giveUp counts the rounds in which the server refused message id.
func (l *lane) giveUp(id int, err error) bool {
	if !errors.Is(err, ErrRefused) {
		return false
	}
	if l.refusedID != id {
		l.refusedID, l.refusedN = id, 0
	}
	l.refusedN++
	return l.refusedN >= maxRefused
}

// runLane catches up with what Telegram already has, then delivers messages as
// they come. A failure keeps the queue and is retried, for as long as it takes.
// It returns only when ctx ends or the token is rejected.
func (b *Bridge) runLane(ctx context.Context, api *tg.Client, l *lane) error {
	wait := b.retryMin
	for {
		err := b.sync(ctx, api, l)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrUnauthorized) {
			return err
		}
		if err == nil {
			wait = b.retryMin
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-l.wake:
			}
			continue
		}
		b.log.Warn("not delivered yet, will retry", "bot", "@"+l.bot.Username, "queued", l.size(), "retry_in", wait, "error", err)
		if err := sleepCtx(ctx, wait); err != nil {
			return err
		}
		wait = min(wait*2, b.retryMax)
	}
}

// sync reads what the stream did not bring, when that is due, and delivers the
// queue. Nothing is sent before the history was read.
func (b *Bridge) sync(ctx context.Context, api *tg.Client, l *lane) error {
	if l.takeBehind() {
		if err := b.catchUp(ctx, api, l); err != nil {
			l.fallBehind()
			return err
		}
	}
	return b.drain(ctx, l)
}

// drain delivers the queued messages oldest first and stops at the first one
// that did not get through, leaving it (and the cursor) in place.
func (b *Bridge) drain(ctx context.Context, l *lane) error {
	for {
		q, n := l.next()
		if n == 0 {
			return nil
		}
		if err := b.handleMessage(ctx, l.bot.Username, q.id, q.text); err != nil {
			if !l.giveUp(q.id, err) {
				return err
			}
			b.log.Error("the server keeps refusing this message, skipped: forward it to the Roʻzgʻor bot by hand",
				"bot", "@"+l.bot.Username, "msg_id", q.id, "error", err)
			if err := b.state.Mark(l.bot.Username, q.id); err != nil {
				return err
			}
		}
		l.drop(q.id)
		if n > 1 && q.text != "" {
			if err := sleepCtx(ctx, b.cfg.Delay); err != nil {
				return err
			}
		}
	}
}
