package planning_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

func TestChatLinking(t *testing.T) {
	f := newFx(t)
	other := newFx(t)
	ctx := context.Background()
	const chat, chat2 = int64(-100111), int64(-100222)

	if c, err := f.svc.GetChat(ctx, f.viewerUser, f.hh); err != nil || c != nil {
		t.Fatalf("no chat yet: %+v %v", c, err)
	}
	if _, err := f.svc.LinkChat(ctx, f.viewerUser, f.hh, chat, "Oila"); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer links: %v", err)
	}
	c, err := f.svc.LinkChat(ctx, f.ownerUser, f.hh, chat, "  Oila\x07 guruhi "+strings.Repeat("x", 200))
	if err != nil || !c.WeeklyDigest || !c.MonthlyReport || !strings.HasPrefix(c.Title, "Oila guruhi") || len([]rune(c.Title)) != 120 {
		t.Fatalf("link: %+v %v", c, err)
	}
	// Linking again refreshes the title; another group or another household conflicts.
	if c, err := f.svc.LinkChat(ctx, f.ownerUser, f.hh, chat, "Yangi nom"); err != nil || c.Title != "Yangi nom" {
		t.Fatalf("relink: %+v %v", c, err)
	}
	if _, err := f.svc.LinkChat(ctx, f.ownerUser, f.hh, chat2, "Boshqa"); !errors.Is(err, planning.ErrHouseholdHasChat) || !errors.Is(err, access.ErrConflict) {
		t.Fatalf("second group: %v", err)
	}
	if _, err := other.svc.LinkChat(ctx, other.ownerUser, other.hh, chat, "Oʻgʻirlik"); !errors.Is(err, planning.ErrChatLinkedElsewhere) {
		t.Fatalf("group of another household: %v", err)
	}
	if hh, ok, err := f.svc.ChatHousehold(ctx, f.viewerUser, chat); err != nil || !ok || hh != f.hh {
		t.Fatalf("chat household: %d %v %v", hh, ok, err)
	}
	if _, ok, err := other.svc.ChatHousehold(ctx, other.ownerUser, chat); err != nil || ok {
		t.Fatalf("an outsider sees the link: %v %v", ok, err)
	}

	off := false
	if _, err := f.svc.UpdateChat(ctx, f.viewerUser, f.hh, planning.ChatPatch{WeeklyDigest: &off}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer updates: %v", err)
	}
	if c, err := f.svc.UpdateChat(ctx, f.ownerUser, f.hh, planning.ChatPatch{WeeklyDigest: &off}); err != nil || c.WeeklyDigest || !c.MonthlyReport {
		t.Fatalf("update: %+v %v", c, err)
	}
	if err := other.svc.UnlinkChat(ctx, other.ownerUser, f.hh); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign unlink: %v", err)
	}
	if err := f.svc.UnlinkChat(ctx, f.ownerUser, f.hh); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.UnlinkChat(ctx, f.ownerUser, f.hh); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("unlink twice: %v", err)
	}
	if _, err := f.svc.UpdateChat(ctx, f.ownerUser, f.hh, planning.ChatPatch{WeeklyDigest: &off}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("update without a chat: %v", err)
	}
	// The group is free again; the system path follows Telegram.
	if _, err := other.svc.LinkChat(ctx, other.ownerUser, other.hh, chat, "Endi bizniki"); err != nil {
		t.Fatal(err)
	}
	if moved, err := planning.MoveChat(ctx, f.st, chat, chat2); err != nil || !moved {
		t.Fatalf("move: %v %v", moved, err)
	}
	if c, _ := other.svc.GetChat(ctx, other.ownerUser, other.hh); c == nil || c.ChatID != chat2 {
		t.Fatalf("moved chat: %+v", c)
	}
	if gone, err := planning.ForgetChat(ctx, f.st, chat2); err != nil || !gone {
		t.Fatalf("forget: %v %v", gone, err)
	}
	if u, ok, err := planning.ActingOwner(ctx, f.st, f.hh); err != nil || !ok || u != f.ownerUser {
		t.Fatalf("acting owner: %d %v %v", u, ok, err)
	}
}

// Linking runs on the system path (the application role may not insert a
// link at all): the checks RLS would make are made explicitly.
func TestChatLinkingSystemPath(t *testing.T) {
	f := newFx(t)
	other := newFx(t)
	ctx := context.Background()
	chat := -1_003_330_000 - f.hh // unique per run
	// The application role cannot write a link, not even for its own
	// household (an owner could otherwise point the reports at any chat id).
	err := f.st.WithUser(ctx, f.ownerUser, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", f.hh, chat, f.owner)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("rozgor_app inserted a link: %v", err)
	}
	// Not a member, not an owner: no link.
	if _, err := f.svc.LinkChat(ctx, other.ownerUser, f.hh, chat, "x"); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("outsider: %v", err)
	}
	if _, err := f.svc.LinkChat(ctx, f.viewerUser, f.hh, chat, "x"); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	// A private chat's id (positive) is not a group.
	var ve *access.ValidationError
	if _, err := f.svc.LinkChat(ctx, f.ownerUser, f.hh, 12345, "x"); !errors.As(err, &ve) {
		t.Fatalf("private chat id: %v", err)
	}
	if n := countLinks(t, f, chat); n != 0 {
		t.Fatalf("%d links", n)
	}
	if _, err := f.svc.LinkChat(ctx, f.ownerUser, f.hh, chat, "Oila"); err != nil {
		t.Fatal(err)
	}
	if hh, ok, err := planning.LinkedHousehold(ctx, f.st, chat); err != nil || !ok || hh != f.hh {
		t.Fatalf("linked household: %d %v %v", hh, ok, err)
	}
	if _, ok, err := planning.LinkedHousehold(ctx, f.st, chat-1); err != nil || ok {
		t.Fatalf("unlinked chat: %v %v", ok, err)
	}
	// The audit names the linker.
	if n := countRows(t, f, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'chat.link' AND actor_member_id = $2", f.hh, f.owner); n != 1 {
		t.Fatalf("audit rows: %d", n)
	}
}

func countLinks(t *testing.T, f *fx, chat int64) int64 {
	return countRows(t, f, "SELECT count(*) FROM household_chats WHERE chat_id = $1", chat)
}

func countRows(t *testing.T, f *fx, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := f.st.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDigest(t *testing.T) {
	f := newFx(t)
	budgetData(f)
	f.budget(nil, "", 20000)
	f.goal(f.cash2, 100000, nil)
	d, err := f.svc.Digest(context.Background(), f.viewerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if d.HouseholdName != "Uy" || d.Month != "2026-11" || len(d.Budgets) != 1 || d.Budgets[0].SpentMinor != 7800 || len(d.Goals) != 1 {
		t.Fatalf("digest: %+v", d)
	}
	if len(d.Totals) != 2 || d.Totals[0].Currency != "USD" || d.Totals[0].ExpenseMinor != 700 ||
		d.Totals[1].ExpenseMinor != 7800 || d.Totals[1].IncomeMinor != 50000 || d.Totals[1].Count != 6 {
		t.Fatalf("totals: %+v", d.Totals)
	}
	if len(d.TopCategories) != 4 || d.TopCategories[0].Currency != "USD" || d.TopCategories[1].Name != "Oziq-ovqat" ||
		d.TopCategories[1].ExpenseMinor != 5300 || d.TopCategories[2].Name != "Oziq-ovqat / Non" {
		t.Fatalf("top categories: %+v", d.TopCategories)
	}
	if len(d.Members) != 2 || d.Members[0].Name != "Ota" {
		t.Fatalf("members: %+v", d.Members)
	}
}
