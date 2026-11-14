package bot

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
)

// fakeInvites mirrors household.Service's invite outcomes in memory.
type fakeInvites struct {
	invites  map[string]household.InvitePreview
	err      map[string]error // token → outcome other than success
	members  map[int64]bool   // telegram ids already in the household
	accepted []int64
}

func newFakeInvites() *fakeInvites {
	return &fakeInvites{invites: map[string]household.InvitePreview{}, err: map[string]error{}, members: map[int64]bool{}}
}

func (f *fakeInvites) PreviewInvite(_ context.Context, token string, tgID int64) (household.InvitePreview, error) {
	if err := f.err[token]; err != nil {
		return household.InvitePreview{}, err
	}
	p, ok := f.invites[token]
	if !ok {
		return p, household.ErrInviteNotFound
	}
	if f.members[tgID] {
		return p, household.ErrAlreadyMember
	}
	return p, nil
}

func (f *fakeInvites) AcceptInvite(ctx context.Context, token string, tg auth.TelegramUser) (household.InvitePreview, error) {
	p, err := f.PreviewInvite(ctx, token, tg.ID)
	if err != nil {
		return p, err
	}
	f.members[tg.ID] = true
	f.accepted = append(f.accepted, tg.ID)
	p.MemberID = 99
	return p, nil
}

const inviteToken = "AbCdEfGhIjKlMnOpQrStUvWxYz012345" // same shape as a real 32-char token

func TestStartJoinPrompt(t *testing.T) {
	ctx := context.Background()
	f := newFakeInvites()
	f.invites[inviteToken] = household.InvitePreview{HouseholdID: 1, HouseholdName: "Bizning uy", Role: "proxy"}
	r, err := startJoin(ctx, f, "uz", inviteToken, 42)
	if err != nil || r.Markup == nil {
		t.Fatalf("%+v %v", r, err)
	}
	for _, want := range []string{"«Bizning uy»", "vakil", "Qoʻshilasizmi?"} {
		if !strings.Contains(r.Text, want) {
			t.Fatalf("prompt lacks %q: %q", want, r.Text)
		}
	}
	row := r.Markup.InlineKeyboard[0]
	if len(row) != 2 || row[0].Text != "Qoʻshilish" || row[0].CallbackData != "ja:"+inviteToken ||
		row[1].Text != "Bekor qilish" || row[1].CallbackData != "jc:"+inviteToken || len(row[0].CallbackData) > maxCallbackData {
		t.Fatalf("buttons: %+v", row)
	}

	f.invites["take"] = household.InvitePreview{HouseholdName: "Uy", Role: "adult", MemberName: "Buvi"}
	r, _ = startJoin(ctx, f, "uz", "take", 42)
	if !strings.Contains(r.Text, "«Buvi» aʼzosining oʻrnini") || !strings.Contains(r.Text, "toʻliq aʼzo") {
		t.Fatalf("takeover prompt: %q", r.Text)
	}
}

func TestStartJoinRefusals(t *testing.T) {
	ctx := context.Background()
	f := newFakeInvites()
	f.invites["mine"] = household.InvitePreview{HouseholdName: "Uy", Role: "adult"}
	f.members[7] = true
	f.err["old"] = household.ErrInviteExpired
	f.err["off"] = household.ErrInviteRevoked
	f.err["full"] = household.ErrInviteUsedUp
	f.err["blk"] = auth.ErrBlocked
	f.err["crowd"] = &access.LimitError{Kind: "members", Max: 50}
	for token, key := range map[string]string{
		"unknown": msgInviteNotFound, "old": msgInviteExpired, "off": msgInviteRevoked,
		"full": msgInviteUsedUp, "mine": msgAlreadyMember, "blk": msgUserBlocked, "crowd": msgHouseholdFull,
		strings.Repeat("x", 62): msgInviteNotFound, // would not fit in callback data
		"":                      msgInviteNotFound,
	} {
		r, err := startJoin(ctx, f, "uz", token, 7)
		if err != nil || r.Markup != nil || r.Text != T("uz", key) {
			t.Errorf("%q: %+v %v (want %s)", token, r, err, key)
		}
	}
	f.err["boom"] = errors.New("db down")
	if r, err := startJoin(ctx, f, "uz", "boom", 7); err == nil || r.Text != T("uz", msgInternalError) {
		t.Fatalf("internal: %+v %v", r, err)
	}
}

func TestDecideJoin(t *testing.T) {
	ctx := context.Background()
	f := newFakeInvites()
	f.invites[inviteToken] = household.InvitePreview{HouseholdName: "Bizning uy", Role: "adult"}
	from := auth.TelegramUser{ID: 5, FirstName: "A"}

	text, ok, err := decideJoin(ctx, f, "uz", "jc:"+inviteToken, from)
	if err != nil || !ok || text != T("uz", msgJoinDeclined) || len(f.accepted) != 0 {
		t.Fatalf("decline: %q %v %v", text, ok, err)
	}
	text, ok, err = decideJoin(ctx, f, "uz", "ja:"+inviteToken, from)
	if err != nil || !ok || !strings.Contains(text, "«Bizning uy» xonadoniga qoʻshildingiz") || len(f.accepted) != 1 {
		t.Fatalf("accept: %q %v %v", text, ok, err)
	}
	if text, _, _ = decideJoin(ctx, f, "uz", "ja:"+inviteToken, from); text != T("uz", msgAlreadyMember) || len(f.accepted) != 1 {
		t.Fatalf("second press: %q", text)
	}
	for _, data := range []string{"ja:", "jc:", "lp:x:12", "other"} {
		if _, ok, _ := decideJoin(ctx, f, "uz", data, from); ok {
			t.Fatalf("%q must be ignored", data)
		}
	}
	// Login callbacks are not mistaken for invite callbacks and vice versa.
	if _, ok, _ := decideLogin(ctx, newFake(), "uz", "ja:"+inviteToken, from); ok {
		t.Fatal("login handler took an invite callback")
	}
}
