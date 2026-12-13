package household

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

const maxDisplayNameRunes = 60

func (s *Service) withUser(ctx context.Context, userID int64, fn func(tx *store.Tx) error) error {
	return access.Classify(ctx, s.Store.WithUser(ctx, userID, fn))
}

// activeMember returns a member of householdID that has not left, or ErrNotFound.
func activeMember(ctx context.Context, tx *store.Tx, householdID, memberID, me int64) (Member, error) {
	r, err := tx.GetHouseholdMember(ctx, db.GetHouseholdMemberParams{ID: memberID, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && r.LeftAt != nil) {
		return Member{}, access.ErrNotFound
	}
	if err != nil {
		return Member{}, err
	}
	return Member{
		ID: r.ID, UserID: r.UserID, DisplayName: r.DisplayName, Role: r.Role,
		IsVirtual: r.UserID == nil, IsMe: r.UserID != nil && *r.UserID == me,
		Username: r.Username, PhotoURL: r.PhotoUrl, JoinedAt: r.CreatedAt.UTC(),
	}, nil
}

// seedMember opens the member's personal cash account (seed_member_defaults)
// while the household is below its account limit. A full household still
// gets the member, just without the account: joining must not fail on it,
// and adding and removing members cannot grow the accounts past the limit.
// seed_member_defaults is not SECURITY DEFINER: it runs with the caller's
// rights (RLS on the user path, the owner on the system path). The wallet is
// named in locale; one the member already had keeps its name.
func seedMember(ctx context.Context, tx *store.Tx, householdID, memberID int64, locale string) error {
	room, err := access.Room(ctx, tx, householdID, access.LimitAccounts)
	if err != nil || !room {
		return err
	}
	var had bool
	if err := tx.Raw.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM accounts WHERE household_id = $1 AND owner_member_id = $2)",
		householdID, memberID).Scan(&had); err != nil {
		return err
	}
	if _, err = tx.Raw.Exec(ctx, "SELECT seed_member_defaults($1, $2)", householdID, memberID); err != nil || had {
		return err
	}
	return localizeWallet(ctx, tx, householdID, memberID, locale)
}

// AddVirtualMember adds a member without a Telegram account (role adult or
// child) and opens their personal cash account.
func (s *Service) AddVirtualMember(ctx context.Context, userID, householdID int64, displayName, role string) (Member, error) {
	var out Member
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageHousehold)
		if err != nil {
			return err
		}
		f := access.Fields{}
		name, reason := ledger.CleanText(displayName, maxDisplayNameRunes)
		if reason != "" {
			f.Set("displayName", reason)
		}
		if role == "" {
			role = access.RoleAdult
		}
		if role != access.RoleAdult && role != access.RoleChild {
			f.Set("role", httpx.ReasonInvalid)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitMembers); err != nil {
			return err
		}
		id, err := tx.CreateVirtualMember(ctx, db.CreateVirtualMemberParams{HouseholdID: householdID, Role: role, DisplayName: name})
		if err != nil {
			return err
		}
		// A virtual member has no language of their own: the one who adds them names the wallet.
		if err := seedMember(ctx, tx, householdID, id, userLocale(ctx, tx, userID)); err != nil {
			return err
		}
		if out, err = activeMember(ctx, tx, householdID, id, userID); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "member.create", id, nil, out)
	})
	return out, err
}

// MemberPatch changes a member's display name and/or role.
type MemberPatch struct {
	DisplayName *string
	Role        *string
}

// realRoles: a real member may also be a child (6-bosqich, bolalar rejimi).
var realRoles = map[string]bool{access.RoleOwner: true, access.RoleAdult: true, access.RoleViewer: true, access.RoleProxy: true, access.RoleChild: true}

// UpdateMember changes a member (owner only). Another owner's row is
// ErrForbidden; demoting the last owner is ErrLastOwner (at commit).
func (s *Service) UpdateMember(ctx context.Context, userID, householdID, memberID int64, p MemberPatch) (Member, error) {
	var out Member
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageHousehold)
		if err != nil {
			return err
		}
		before, err := activeMember(ctx, tx, householdID, memberID, userID)
		if err != nil {
			return err
		}
		if before.Role == access.RoleOwner && memberID != m.ID {
			return access.ErrForbidden
		}
		f := access.Fields{}
		var name *string
		if p.DisplayName != nil {
			clean, reason := ledger.CleanText(*p.DisplayName, maxDisplayNameRunes)
			if reason != "" {
				f.Set("displayName", reason)
			}
			name = &clean
		}
		if p.Role != nil {
			ok := realRoles[*p.Role]
			if before.IsVirtual {
				ok = *p.Role == access.RoleAdult || *p.Role == access.RoleChild
			}
			if !ok {
				f.Set("role", httpx.ReasonInvalid)
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.UpdateMember(ctx, db.UpdateMemberParams{DisplayName: name, Role: p.Role, ID: memberID, HouseholdID: householdID}); err != nil {
			return err
		}
		if out, err = activeMember(ctx, tx, householdID, memberID, userID); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "member.update", memberID, before, out)
	})
	return out, err
}

// RemoveMember removes another member (owner only; not another owner) or,
// when memberID is the caller's own, leaves the household (any role). The
// last owner cannot leave (ErrLastOwner). Accounts and history stay; the
// confirmations still pending for the member are cancelled
// (ledger.MemberLeft), since nobody could decide them any more.
//
// MemberLeft takes the member's confirmation lock before the rows it
// cancels, while a ledger write asking that member holds its row first; the
// database resolves that rare deadlock by aborting one of the two. Aborted
// here, it is ErrConflict with access.ReasonRetry: nothing was changed.
func (s *Service) RemoveMember(ctx context.Context, userID, householdID, memberID int64) error {
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.Load(ctx, tx, userID, householdID)
		if err != nil {
			return err
		}
		if memberID == m.ID {
			me, err := activeMember(ctx, tx, householdID, memberID, userID)
			if err != nil {
				return err
			}
			// Audit first: after leaving, the caller may no longer write to the household.
			if err := ledger.Audit(ctx, tx, householdID, m.ID, "member.leave", memberID, me, nil); err != nil {
				return err
			}
			var left *int64
			if err := tx.Raw.QueryRow(ctx, "SELECT app_leave_household($1)", householdID).Scan(&left); err != nil {
				return err
			}
			if left == nil {
				return access.ErrNotFound
			}
			if err := ledger.MemberLeft(ctx, tx, householdID, memberID, m.ID); err != nil {
				return err
			}
			// The bot must not keep writing to a household the user left.
			return tx.ClearDefaultHousehold(ctx, db.ClearDefaultHouseholdParams{ID: userID, HouseholdID: &householdID})
		}
		if err := m.Require(access.ManageHousehold); err != nil {
			return err
		}
		target, err := activeMember(ctx, tx, householdID, memberID, userID)
		if err != nil {
			return err
		}
		if target.Role == access.RoleOwner {
			return access.ErrForbidden
		}
		if err := ledger.Audit(ctx, tx, householdID, m.ID, "member.remove", memberID, target, nil); err != nil {
			return err
		}
		n, err := tx.RemoveMember(ctx, db.RemoveMemberParams{ID: memberID, HouseholdID: householdID})
		if err != nil {
			return err
		}
		if n != 1 {
			return access.ErrNotFound
		}
		return ledger.MemberLeft(ctx, tx, householdID, memberID, m.ID)
	})
	return access.RetryIfAborted(ctx, err, "removing a member", "household_id", householdID, "member_id", memberID)
}

// UpdateInput changes household settings; nil = unchanged.
type UpdateInput struct {
	Name     *string
	Timezone *string
}

// Update changes the household's name or time zone (owner only).
func (s *Service) Update(ctx context.Context, userID, householdID int64, in UpdateInput) (Detail, error) {
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageHousehold)
		if err != nil {
			return err
		}
		f := access.Fields{}
		var name *string
		if in.Name != nil {
			clean, reason := ledger.CleanText(*in.Name, 80)
			if reason != "" {
				f.Set("name", reason)
			}
			name = &clean
		}
		if in.Timezone != nil {
			ok, err := timezoneOK(ctx, tx, *in.Timezone)
			if err != nil {
				return err
			}
			if !ok {
				f.Set("timezone", httpx.ReasonInvalid)
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		before := map[string]string{"name": m.HouseholdName, "timezone": m.Timezone}
		if _, err := tx.UpdateHousehold(ctx, db.UpdateHouseholdParams{Name: name, Timezone: in.Timezone, ID: householdID}); err != nil {
			return err
		}
		after := map[string]string{"name": m.HouseholdName, "timezone": m.Timezone}
		if name != nil {
			after["name"] = *name
		}
		if in.Timezone != nil {
			after["timezone"] = *in.Timezone
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "household.update", householdID, before, after)
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, userID, householdID)
}

// ── Invites (owner) ─────────────────────────────────────────────────────────

// Invite limits.
const (
	DefaultInviteHours = 72
	MaxInviteHours     = 168
	MaxInviteUses      = 20
)

// ErrBotNotConfigured: invites need the Telegram bot (its username).
var ErrBotNotConfigured = errors.New("telegram bot not configured")

// Invite is the contract's Invite schema.
type Invite struct {
	ID        int64     `json:"id"`
	Role      string    `json:"role"`
	MemberID  *int64    `json:"memberId"`
	ExpiresAt time.Time `json:"expiresAt"`
	MaxUses   int       `json:"maxUses"`
	UsedCount int       `json:"usedCount"`
	CreatedAt time.Time `json:"createdAt"`
}

// InviteCreated is the contract's InviteCreated schema.
type InviteCreated struct {
	Invite
	Link string `json:"link"`
}

// InviteInput is a request to create an invite.
type InviteInput struct {
	Role           string
	MemberID       *int64 // a virtual member to take over; forces MaxUses = 1
	ExpiresInHours int    // 0: DefaultInviteHours
	MaxUses        int    // 0: 1
	BotUsername    string // "": ErrBotNotConfigured
}

// inviteRoles: from 6-bosqich a child too (also to take over a virtual child).
var inviteRoles = map[string]bool{access.RoleAdult: true, access.RoleViewer: true, access.RoleProxy: true, access.RoleChild: true}

// ListInvites returns the usable invites: not revoked, not expired, not used up.
func (s *Service) ListInvites(ctx context.Context, userID, householdID int64) ([]Invite, error) {
	out := []Invite{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageHousehold); err != nil {
			return err
		}
		rows, err := tx.ListActiveInvites(ctx, householdID)
		for _, r := range rows {
			out = append(out, Invite{
				ID: r.ID, Role: r.Role, MemberID: r.MemberID, ExpiresAt: r.ExpiresAt.UTC(),
				MaxUses: int(r.MaxUses), UsedCount: int(r.UsedCount), CreatedAt: r.CreatedAt.UTC(),
			})
		}
		return err
	})
	return out, err
}

func newInviteToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	return base64.RawURLEncoding.EncodeToString(b)
}

// CreateInvite creates an invite link (owner only). The token is returned
// once, inside the link; only its sha256 is stored.
func (s *Service) CreateInvite(ctx context.Context, userID, householdID int64, in InviteInput) (InviteCreated, error) {
	var out InviteCreated
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageHousehold)
		if err != nil {
			return err
		}
		if in.BotUsername == "" {
			return ErrBotNotConfigured
		}
		f := access.Fields{}
		if !inviteRoles[in.Role] {
			f.Set("role", httpx.ReasonInvalid)
		}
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
		if in.MemberID != nil {
			target, err := activeMember(ctx, tx, householdID, *in.MemberID, userID)
			if err != nil {
				return err
			}
			if !target.IsVirtual {
				return access.Invalid("memberId", "not_virtual")
			}
			uses = 1
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitInvites); err != nil {
			return err
		}
		token := newInviteToken()
		r, err := tx.CreateInvite(ctx, db.CreateInviteParams{
			HouseholdID: householdID, TokenHash: auth.HashToken(token), Role: in.Role, MemberID: in.MemberID,
			CreatedBy: m.ID, ExpiresAt: time.Now().Add(time.Duration(hours) * time.Hour), MaxUses: int32(uses),
		})
		if err != nil {
			return err
		}
		out = InviteCreated{
			Invite: Invite{
				ID: r.ID, Role: r.Role, MemberID: r.MemberID, ExpiresAt: r.ExpiresAt.UTC(),
				MaxUses: int(r.MaxUses), UsedCount: int(r.UsedCount), CreatedAt: r.CreatedAt.UTC(),
			},
			Link: "https://t.me/" + in.BotUsername + "?start=" + JoinPayloadPrefix + token,
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "invite.create", r.ID, nil, out.Invite)
	})
	return out, err
}

// RevokeInvite revokes an invite (owner only); revoking twice is a no-op.
func (s *Service) RevokeInvite(ctx context.Context, userID, householdID, inviteID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageHousehold)
		if err != nil {
			return err
		}
		r, err := tx.RevokeInvite(ctx, db.RevokeInviteParams{ID: inviteID, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "invite.revoke", r.ID, nil, map[string]any{"revokedAt": r.RevokedAt})
	})
}

// Preferences is a change of the user's own settings (updateMe). A nil
// Locale or Timezone keeps the stored value; the default household and the
// evening reminder change only when their Set flag is true (nil then clears
// them).
type Preferences struct {
	Locale   *string
	Timezone *string
	// SetDefaultHousehold sets the household the bot writes to
	// (DefaultHouseholdID; the user must be an active member of it).
	SetDefaultHousehold bool
	DefaultHouseholdID  *int64
	// SetEveningReminder sets the hour of the evening reminder
	// (EveningReminderHour, 0–23 in the user's time zone; nil: off).
	SetEveningReminder  bool
	EveningReminderHour *int
}

// ValidReminderHour reports whether h is an hour of the day (0–23).
func ValidReminderHour(h int) bool { return h >= 0 && h <= 23 }

// SetPreferences applies p to the user's own row; an invalid field is a
// validation error (422). The app's settings (PATCH /me) and the bot's
// evening reminder (/eslatma and the reminder's own button) both write
// through it.
func (s *Service) SetPreferences(ctx context.Context, userID int64, p Preferences) (db.User, error) {
	var hour *int16
	if p.SetEveningReminder && p.EveningReminderHour != nil {
		if !ValidReminderHour(*p.EveningReminderHour) {
			return db.User{}, access.Invalid("eveningReminderHour", access.ReasonOutOfRange)
		}
		h := int16(*p.EveningReminderHour)
		hour = &h
	}
	var user db.User
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if p.Timezone != nil {
			// The user's zone becomes the default of their next household.
			ok, err := timezoneOK(ctx, tx, *p.Timezone)
			if err != nil {
				return err
			}
			if !ok {
				return access.Invalid("timezone", httpx.ReasonInvalid)
			}
		}
		if p.SetDefaultHousehold && p.DefaultHouseholdID != nil {
			uid := userID
			ok, err := tx.IsActiveMember(ctx, db.IsActiveMemberParams{HouseholdID: *p.DefaultHouseholdID, UserID: &uid})
			if err != nil {
				return err
			}
			if !ok {
				return access.Invalid("defaultHouseholdId", httpx.ReasonInvalid)
			}
		}
		var err error
		user, err = tx.UpdateMyPreferences(ctx, db.UpdateMyPreferencesParams{
			Locale: p.Locale, Timezone: p.Timezone,
			SetDefaultHousehold: p.SetDefaultHousehold, DefaultHouseholdID: p.DefaultHouseholdID,
			SetEveningReminder: p.SetEveningReminder, EveningReminderHour: hour,
			ID: userID,
		})
		return err
	})
	return user, err
}
