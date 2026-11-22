package household

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// JoinPayloadPrefix starts the /start payload of an invite link.
const JoinPayloadPrefix = "join_"

// Invite acceptance outcomes other than success.
var (
	ErrInviteNotFound = errors.New("invite not found")
	ErrInviteExpired  = errors.New("invite expired")
	// ErrInviteRevoked also covers an invite whose virtual member was removed
	// or already taken over: it can no longer be used.
	ErrInviteRevoked = errors.New("invite revoked")
	ErrInviteUsedUp  = errors.New("invite used up")
	ErrAlreadyMember = errors.New("already an active member")
)

// InvitePreview is what the bot shows before the user confirms.
type InvitePreview struct {
	HouseholdID   int64
	HouseholdName string
	Role          string
	MemberName    string // the virtual member being taken over; "" if none
	MemberID      int64  // set by AcceptInvite: the caller's member id
}

// plausibleInviteToken rejects malformed tokens before touching the database.
func plausibleInviteToken(t string) bool {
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

func (s *Service) clock() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// PreviewInvite describes a usable invite for the Telegram user telegramID
// (system path, read only). It returns the same errors AcceptInvite would.
func (s *Service) PreviewInvite(ctx context.Context, token string, telegramID int64) (InvitePreview, error) {
	var out InvitePreview
	if !plausibleInviteToken(token) {
		return out, ErrInviteNotFound
	}
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		inv, err := tx.GetInviteByToken(ctx, auth.HashToken(token))
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && inv.HouseholdArchivedAt != nil) {
			return ErrInviteNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case inv.RevokedAt != nil:
			return ErrInviteRevoked
		case !inv.ExpiresAt.After(s.clock()):
			return ErrInviteExpired
		}
		if uid, err := tx.GetUserIDByTelegramID(ctx, telegramID); err == nil {
			if _, err := tx.ActiveMembershipOfUser(ctx, db.ActiveMembershipOfUserParams{HouseholdID: inv.HouseholdID, UserID: &uid}); err == nil {
				return ErrAlreadyMember
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if inv.UsedCount >= inv.MaxUses {
			return ErrInviteUsedUp
		}
		out = InvitePreview{HouseholdID: inv.HouseholdID, HouseholdName: inv.HouseholdName, Role: inv.Role}
		if inv.MemberID != nil && inv.MemberName != nil {
			out.MemberName = *inv.MemberName
		}
		return nil
	})
	return out, err
}

// AcceptInvite joins the Telegram user to the invite's household (system
// path, explicit checks). With a virtual member on the invite the user takes
// over that member row, keeping its accounts and history; otherwise a new
// membership is created (also for a user who left earlier). The invite row is
// locked first, so concurrent accepts of a single-use invite admit exactly one.
func (s *Service) AcceptInvite(ctx context.Context, token string, tg auth.TelegramUser) (InvitePreview, error) {
	var out InvitePreview
	if !plausibleInviteToken(token) {
		return out, ErrInviteNotFound
	}
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		inv, err := tx.LockInviteByToken(ctx, auth.HashToken(token))
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && inv.HouseholdArchivedAt != nil) {
			return ErrInviteNotFound
		}
		if err != nil {
			return err
		}
		switch {
		case inv.RevokedAt != nil:
			return ErrInviteRevoked
		case !inv.ExpiresAt.After(s.clock()):
			return ErrInviteExpired
		}
		user, err := auth.UpsertTelegramUser(ctx, tx, tg)
		if err != nil {
			return err
		}
		if user.BlockedAt != nil {
			return auth.ErrBlocked
		}
		uid := user.ID
		if _, err := tx.ActiveMembershipOfUser(ctx, db.ActiveMembershipOfUserParams{HouseholdID: inv.HouseholdID, UserID: &uid}); err == nil {
			return ErrAlreadyMember
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if inv.UsedCount >= inv.MaxUses {
			return ErrInviteUsedUp
		}

		var memberID int64
		action := "member.join"
		if inv.MemberID != nil {
			memberID, err = tx.ClaimVirtualMember(ctx, db.ClaimVirtualMemberParams{
				UserID: &uid, Role: inv.Role, ID: *inv.MemberID, HouseholdID: inv.HouseholdID,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrInviteRevoked // the virtual member is gone or already taken over
			}
			action = "member.claim"
		} else {
			// A new active member (taking over a virtual one does not add any).
			if err := access.Reserve(ctx, tx, inv.HouseholdID, access.LimitMembers); err != nil {
				return err
			}
			memberID, err = tx.CreateMembership(ctx, db.CreateMembershipParams{
				HouseholdID: inv.HouseholdID, UserID: &uid, Role: inv.Role, DisplayName: defaultDisplayName(user),
			})
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrAlreadyMember // joined concurrently through another invite
		}
		if err != nil {
			return err
		}
		if err := tx.UseInvite(ctx, inv.ID); err != nil {
			return err
		}
		if err := seedMember(ctx, tx, inv.HouseholdID, memberID, user.Locale); err != nil {
			return err
		}
		m, err := activeMember(ctx, tx, inv.HouseholdID, memberID, uid)
		if err != nil {
			return err
		}
		if err := ledger.Audit(ctx, tx, inv.HouseholdID, memberID, action, memberID, nil,
			map[string]any{"member": m, "inviteId": inv.ID}); err != nil {
			return err
		}
		out = InvitePreview{HouseholdID: inv.HouseholdID, HouseholdName: inv.HouseholdName, Role: inv.Role, MemberID: memberID}
		if inv.MemberID != nil {
			out.MemberName = m.DisplayName
		}
		return nil
	})
	return out, err
}
