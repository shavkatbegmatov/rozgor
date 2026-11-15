package notify_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// deliverAll runs a few delivery rounds (a fallback row is queued in one
// round and sent in the next).
func deliverAll(t *testing.T, s *notify.Scheduler) {
	t.Helper()
	for range 4 {
		if _, _, err := s.Deliver(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// to counts the deliveries of kind to a user, and to a chat.
func to(fk *fake, kind string, userID, chatID int64) int {
	fk.mu.Lock()
	defer fk.mu.Unlock()
	n := 0
	for _, g := range fk.got {
		if g.Kind == kind && ((userID != 0 && g.UserID == userID) || (chatID != 0 && g.ChatID == chatID)) {
			n++
		}
	}
	return n
}

// A group's budget alert that the group can no longer receive — unlinked,
// moved to a supergroup or re-linked before delivery, or the bot removed —
// goes to the owners instead, exactly once per budget, month and level.
func TestGroupAlertFallsBackToOwners(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk := zone(t, "Asia/Tashkent")
	now := time.Date(2027, 6, 10, 12, 0, 0, 0, tk)

	for _, c := range []struct {
		name   string
		before func(p *pfx, chat int64) // between enqueue and delivery
		fail   func(n notify.Notification) error
	}{
		{name: "unlinked", before: func(p *pfx, _ int64) {
			exec(t, st, "DELETE FROM household_chats WHERE household_id = $1", p.hh)
		}},
		{name: "moved to a supergroup", before: func(p *pfx, chat int64) {
			exec(t, st, "UPDATE household_chats SET chat_id = $1 WHERE household_id = $2", chat-1_000_000, p.hh)
		}},
		{name: "re-linked", before: func(p *pfx, chat int64) {
			exec(t, st, "DELETE FROM household_chats WHERE household_id = $1", p.hh)
			exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", p.hh, chat-2_000_000, p.owner)
		}},
		{name: "bot removed", fail: func(n notify.Notification) error {
			if n.ChatID != 0 {
				return fmt.Errorf("kicked: %w", notify.ErrRecipientGone)
			}
			return nil
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPfx(t, "Asia/Tashkent", now)
			chat := -1006660000 - p.hh
			exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", p.hh, chat, p.owner)
			b := p.budget(1000, 80)
			p.spend(1200, time.Date(2027, 6, 5, 10, 0, 0, 0, tk))
			p.enqueue()
			if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 1 || r[0].ChatID == nil {
				t.Fatalf("group alert: %+v", r)
			}
			if c.before != nil {
				c.before(p, chat)
			}
			fk := &fake{fail: c.fail}
			p.sched.Notifier = fk
			deliverAll(t, p.sched)
			p.enqueue() // the key is taken: nothing new, whatever the link is now
			deliverAll(t, p.sched)
			if n := to(fk, notify.KindBudgetAlert, p.ownerUser, 0); n != 1 {
				t.Fatalf("owner got the alert %d times: %+v", n, fk.got)
			}
			if n := to(fk, notify.KindBudgetAlert, p.wifeUsr, 0); n != 0 {
				t.Fatal("an adult got the owners' fallback")
			}
			for _, g := range fk.got {
				if g.HouseholdID == p.hh && g.ChatID != 0 && g.ChatID != chat {
					t.Fatalf("delivered to another chat: %+v", g)
				}
			}
			key := notify.BudgetAlertKey(b, "2027-06", notify.LevelLimit)
			if n := scalar(t, st, "SELECT count(*) FROM notifications WHERE household_id = $1 AND dedupe_key = $2 AND user_id IS NOT NULL", p.hh, key); n != 1 {
				t.Fatalf("%d owner rows", n)
			}
		})
	}

	// A failure about the alert itself (a refused message) is no reason to
	// tell the owners; nor is an alert that no longer holds.
	t.Run("not about the group", func(t *testing.T) {
		p := newPfx(t, "Asia/Tashkent", now)
		chat := -1006670000 - p.hh
		exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", p.hh, chat, p.owner)
		b := p.budget(1000, 80)
		p.spend(1200, time.Date(2027, 6, 5, 10, 0, 0, 0, tk))
		p.enqueue()
		fk := &fake{fail: func(notify.Notification) error { return fmt.Errorf("refused: %w", notify.ErrPermanent) }}
		p.sched.Notifier = fk
		deliverAll(t, p.sched)
		if n := to(fk, notify.KindBudgetAlert, p.ownerUser, 0); n != 0 {
			t.Fatalf("fallback on a refused message: %d", n)
		}
		// Unlinked, but the budget was archived meanwhile: nobody.
		exec(t, st, "UPDATE budgets SET archived_at = now() WHERE id = $1", b)
		b2 := p.budget(500, 80)
		p.enqueue()
		exec(t, st, "UPDATE budgets SET archived_at = now() WHERE id = $1", b2)
		exec(t, st, "DELETE FROM household_chats WHERE household_id = $1", p.hh)
		fk.fail = nil
		deliverAll(t, p.sched)
		if n := to(fk, notify.KindBudgetAlert, p.ownerUser, 0); n != 0 {
			t.Fatalf("an archived budget's alert went to the owner: %d", n)
		}
	})
}

// One weekly digest and one monthly report per household and period,
// whatever happens to the link in between: a migration or a re-link gives
// the new chat id no second copy, and unlinking after delivery sends the
// owners none. A report the group could not get goes to the owners.
func TestDigestAndReportOncePerPeriod(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk := zone(t, "Asia/Tashkent")
	// Sunday 13 June 2027, 20:30.
	p := newPfx(t, "Asia/Tashkent", time.Date(2027, 6, 13, 20, 30, 0, 0, tk))
	chat := -1006680000 - p.hh
	exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", p.hh, chat, p.owner)
	p.spend(100, time.Date(2027, 6, 9, 10, 0, 0, 0, tk))
	p.spend(100, time.Date(2027, 5, 9, 10, 0, 0, 0, tk))
	fk := &fake{}
	p.sched.Notifier = fk

	p.enqueue()
	deliverAll(t, p.sched)
	if n := to(fk, notify.KindWeeklyDigest, 0, chat); n != 1 {
		t.Fatalf("digest: %d", n)
	}
	// The group becomes a supergroup (a new chat id), then is re-linked.
	exec(t, st, "UPDATE household_chats SET chat_id = $1 WHERE household_id = $2", chat-1_000_000, p.hh)
	p.enqueue()
	exec(t, st, "DELETE FROM household_chats WHERE household_id = $1", p.hh)
	exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", p.hh, chat-2_000_000, p.owner)
	p.enqueue()
	deliverAll(t, p.sched)
	if r := rows(t, st, p.hh, notify.KindWeeklyDigest); len(r) != 1 || to(fk, notify.KindWeeklyDigest, p.ownerUser, chat) != 1 || to(fk, notify.KindWeeklyDigest, 0, chat-1_000_000) != 0 || to(fk, notify.KindWeeklyDigest, 0, chat-2_000_000) != 0 {
		t.Fatalf("digest again: %+v %+v", r, fk.got)
	}

	// 1 July, 09:30: the June report to the group (the re-linked one).
	newChat := chat - 2_000_000
	p.clk.t = time.Date(2027, 7, 1, 9, 30, 0, 0, tk)
	p.enqueue()
	deliverAll(t, p.sched)
	if n := to(fk, notify.KindMonthlyReport, 0, newChat); n != 1 {
		t.Fatalf("report: %+v", fk.got)
	}
	// Unlinked after delivery: the owners get no private copy.
	exec(t, st, "DELETE FROM household_chats WHERE household_id = $1", p.hh)
	p.enqueue()
	deliverAll(t, p.sched)
	if n := to(fk, notify.KindMonthlyReport, p.ownerUser, 0); n != 0 {
		t.Fatalf("a private copy after the group got it: %d", n)
	}
	if r := rows(t, st, p.hh, notify.KindMonthlyReport); len(r) != 1 {
		t.Fatalf("report rows: %+v", r)
	}

	// Another household: its report could not reach the group (the bot was
	// removed): the owner gets it, once.
	q := newPfx(t, "Asia/Tashkent", p.clk.t)
	q.clk, q.sched = p.clk, p.sched
	qchat := -1006690000 - q.hh
	exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", q.hh, qchat, q.owner)
	q.spend(100, time.Date(2027, 6, 20, 10, 0, 0, 0, tk))
	fk.fail = func(n notify.Notification) error {
		if n.ChatID == qchat {
			return fmt.Errorf("kicked: %w", notify.ErrRecipientGone)
		}
		return nil
	}
	q.enqueue()
	deliverAll(t, q.sched)
	q.enqueue()
	deliverAll(t, q.sched)
	if n := to(fk, notify.KindMonthlyReport, q.ownerUser, 0); n != 1 {
		t.Fatalf("owner fallback of the report: %d", n)
	}
}
