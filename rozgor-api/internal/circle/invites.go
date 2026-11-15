package circle

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// InvitePayloadPrefix starts the /start payload of a circle invite link.
const InvitePayloadPrefix = "circle_"

// Invite limits.
const (
	DefaultInviteHours = 72
	MaxInviteHours     = 168
	MaxInviteUses      = 20
)

// Invite outcomes other than success (bot step).
var (
	ErrInviteNotFound = errors.New("circle invite not found") // unknown token or archived circle
	ErrInviteExpired  = errors.New("circle invite expired")
	ErrInviteRevoked  = errors.New("circle invite revoked")
	ErrInviteUsedUp   = errors.New("circle invite used up")
	// ErrNoHousehold: the user owns no household that could join (none, or
	// all already in the circle).
	ErrNoHousehold = errors.New("no household to join with")
	// ErrAlreadyInCircle: the chosen household is already in the circle.
	ErrAlreadyInCircle = errors.New("household already in the circle")
)

// Invite is the contract's CircleInvite.
type Invite struct {
	ID        int64     `json:"id"`
	ExpiresAt time.Time `json:"expiresAt"`
	MaxUses   int       `json:"maxUses"`
	UsedCount int       `json:"usedCount"`
	CreatedAt time.Time `json:"createdAt"`
}

// InviteCreated is an invite with its link (shown once).
type InviteCreated struct {
	Invite
	Link string `json:"link"`
}

// InviteInput is a request to create an invite; zero values are defaults.
type InviteInput struct {
	ExpiresInHours int
	MaxUses        int
	BotUsername    string // "": ErrBotNotConfigured
}

func newToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	return base64.RawURLEncoding.EncodeToString(b)
}

func plausibleToken(t string) bool {
	if t == "" || len(t) > 64 {
		return false
	}
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func inviteOut(id int64, expires time.Time, maxUses, used int32, created time.Time) Invite {
	return Invite{ID: id, ExpiresAt: expires.UTC(), MaxUses: int(maxUses), UsedCount: int(used), CreatedAt: created.UTC()}
}

// ListInvites returns the circle's usable invites (admin only).
func (s *Service) ListInvites(ctx context.Context, userID, circleID int64) ([]Invite, error) {
	out := []Invite{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := sc.requireAdmin(); err != nil {
			return err
		}
		rows, err := tx.ListCircleInvites(ctx, circleID)
		for _, r := range rows {
			out = append(out, inviteOut(r.ID, r.ExpiresAt, r.MaxUses, r.UsedCount, r.CreatedAt))
		}
		return err
	})
	return out, err
}

// CreateInvite creates an invite link (admin only; at most
// access.LimitCircleInvites usable ones). The token is returned once, in the
// link; only its sha256 is stored.
func (s *Service) CreateInvite(ctx context.Context, userID, circleID int64, in InviteInput) (InviteCreated, error) {
	var out InviteCreated
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := sc.requireAdmin(); err != nil {
			return err
		}
		if in.BotUsername == "" {
			return ErrBotNotConfigured
		}
		f := access.Fields{}
		hours := in.ExpiresInHours
		if hours == 0 {
			hours = DefaultInviteHours
		}
		if hours < 1 || hours > MaxInviteHours {
			f.Set("expiresInHours", access.ReasonOutOfRange)
		}
		uses := in.MaxUses
		if uses == 0 {
			uses = 1
		}
		if uses < 1 || uses > MaxInviteUses {
			f.Set("maxUses", access.ReasonOutOfRange)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if sc.circle.ArchivedAt != nil {
			return access.Archived("circleId")
		}
		if err := access.Reserve(ctx, tx, circleID, access.LimitCircleInvites); err != nil {
			return err
		}
		token := newToken()
		r, err := tx.CreateCircleInvite(ctx, db.CreateCircleInviteParams{
			CircleID: circleID, TokenHash: auth.HashToken(token), CreatedBy: userID,
			ExpiresAt: s.now().Add(time.Duration(hours) * time.Hour), MaxUses: int32(uses),
		})
		if err != nil {
			return err
		}
		out = InviteCreated{
			Invite: inviteOut(r.ID, r.ExpiresAt, r.MaxUses, r.UsedCount, r.CreatedAt),
			Link:   "https://t.me/" + in.BotUsername + "?start=" + InvitePayloadPrefix + token,
		}
		return nil
	})
	return out, err
}

// RevokeInvite revokes an invite (admin only); revoking twice is a no-op.
func (s *Service) RevokeInvite(ctx context.Context, userID, circleID, inviteID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := sc.requireAdmin(); err != nil {
			return err
		}
		n, err := tx.RevokeCircleInvite(ctx, db.RevokeCircleInviteParams{ID: inviteID, CircleID: circleID})
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrNotFound
		}
		return nil
	})
}

// JoinOption is a household the user may join a circle with.
type JoinOption struct {
	HouseholdID int64
	Name        string // the household's own name (the user owns it); the default label
}

// InvitePreview is what the bot shows before the user picks a household.
// It says nothing about the circle's households.
type InvitePreview struct {
	CircleID   int64
	CircleName string
	Households []JoinOption // households the user owns that are not in the circle yet
}

// inviteState maps an invite row onto the outcome errors (used up apart:
// AcceptInvite answers "already in the circle" first).
func (s *Service) inviteState(revoked *time.Time, expires time.Time, circleArchived *time.Time) error {
	switch {
	case circleArchived != nil:
		return ErrInviteNotFound
	case revoked != nil:
		return ErrInviteRevoked
	case !expires.After(s.now()):
		return ErrInviteExpired
	}
	return nil
}

// PreviewInvite describes a usable invite for userID (system path, read
// only): the circle's name and the households userID owns that can join.
// It returns the errors AcceptInvite would, and ErrNoHousehold when no
// owned household can join.
func (s *Service) PreviewInvite(ctx context.Context, token string, userID int64) (InvitePreview, error) {
	var out InvitePreview
	if !plausibleToken(token) {
		return out, ErrInviteNotFound
	}
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		inv, err := tx.GetCircleInviteByToken(ctx, auth.HashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInviteNotFound
		}
		if err != nil {
			return err
		}
		if err := s.inviteState(inv.RevokedAt, inv.ExpiresAt, inv.CircleArchivedAt); err != nil {
			return err
		}
		if inv.UsedCount >= inv.MaxUses {
			return ErrInviteUsedUp
		}
		uid := userID
		hs, err := tx.OwnedHouseholdsForCircle(ctx, db.OwnedHouseholdsForCircleParams{CircleID: inv.CircleID, UserID: &uid})
		if err != nil {
			return err
		}
		out = InvitePreview{CircleID: inv.CircleID, CircleName: inv.CircleName, Households: []JoinOption{}}
		for _, h := range hs {
			if !h.InCircle {
				out.Households = append(out.Households, JoinOption{HouseholdID: h.ID, Name: h.Name})
			}
		}
		if len(out.Households) == 0 {
			return ErrNoHousehold
		}
		return nil
	})
	return out, err
}

// Joined is the result of AcceptInvite.
type Joined struct {
	CircleID    int64
	CircleName  string
	HouseholdID int64
	Label       string
}

// AcceptInvite joins householdID to the invite's circle (system path,
// explicit checks): userID must be an active owner of the household (not
// archived; else access.ErrNotFound), the household not already in the
// circle (ErrAlreadyInCircle), at most access.LimitCircles circles per
// household and access.LimitCircleHouseholds households per circle. label
// nil: the household's name. The invite row is locked first, so concurrent
// accepts of a single-use invite admit exactly one; the circle's household
// limit is counted under its lock, so accepts through different invites
// cannot overshoot it. A household that left earlier comes back (not admin).
func (s *Service) AcceptInvite(ctx context.Context, token string, userID, householdID int64, label *string) (Joined, error) {
	var out Joined
	if !plausibleToken(token) {
		return out, ErrInviteNotFound
	}
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		inv, err := tx.LockCircleInviteByToken(ctx, auth.HashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInviteNotFound
		}
		if err != nil {
			return err
		}
		if err := s.inviteState(inv.RevokedAt, inv.ExpiresAt, inv.CircleArchivedAt); err != nil {
			return err
		}
		uid := userID
		h, err := tx.CallerHousehold(ctx, db.CallerHouseholdParams{HouseholdID: householdID, UserID: &uid})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && h.Role != access.RoleOwner) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		f := access.Fields{}
		name := firstRunes(h.Name, MaxNameRunes)
		if label != nil {
			name = cleanName(f, "label", *label)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.GetCircleHousehold(ctx, db.GetCircleHouseholdParams{CircleID: inv.CircleID, HouseholdID: householdID}); err == nil {
			return ErrAlreadyInCircle
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// After "already in": a second tap by the same household says so
		// rather than "used up".
		if inv.UsedCount >= inv.MaxUses {
			return ErrInviteUsedUp
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitCircles); err != nil {
			return err
		}
		if err := access.Reserve(ctx, tx, inv.CircleID, access.LimitCircleHouseholds); err != nil {
			return err
		}
		n, err := tx.JoinCircle(ctx, db.JoinCircleParams{CircleID: inv.CircleID, HouseholdID: householdID, Label: name, IsAdmin: false})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrAlreadyInCircle
		}
		if err := tx.UseCircleInvite(ctx, inv.ID); err != nil {
			return err
		}
		out = Joined{CircleID: inv.CircleID, CircleName: inv.CircleName, HouseholdID: householdID, Label: name}
		return nil
	})
	return out, access.Classify(ctx, err)
}
