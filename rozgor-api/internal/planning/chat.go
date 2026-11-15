package planning

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// HouseholdChat is the contract's HouseholdChat schema. ChatID (the
// Telegram group id) is for the bot only and never leaves the server.
type HouseholdChat struct {
	Title         string    `json:"title"`
	WeeklyDigest  bool      `json:"weeklyDigest"`
	MonthlyReport bool      `json:"monthlyReport"`
	LinkedAt      time.Time `json:"linkedAt"`
	HouseholdID   int64     `json:"-"`
	ChatID        int64     `json:"-"`
}

// ChatPatch changes what the group receives; nil = unchanged.
type ChatPatch struct {
	WeeklyDigest  *bool `json:"weeklyDigest"`
	MonthlyReport *bool `json:"monthlyReport"`
}

// Empty reports whether the patch changes nothing.
func (p ChatPatch) Empty() bool { return p.WeeklyDigest == nil && p.MonthlyReport == nil }

// Linking errors (both are access.ErrConflict, 409).
var (
	// ErrHouseholdHasChat: the household is linked to another group already.
	ErrHouseholdHasChat = errors.Join(access.ErrConflict, errors.New("household already has a group"))
	// ErrChatLinkedElsewhere: the group is linked to another household.
	ErrChatLinkedElsewhere = errors.Join(access.ErrConflict, errors.New("group linked to another household"))
)

func chatFrom(c db.HouseholdChat) HouseholdChat {
	return HouseholdChat{
		Title: c.Title, WeeklyDigest: c.WeeklyDigest, MonthlyReport: c.MonthlyReport,
		LinkedAt: c.CreatedAt.UTC(), HouseholdID: c.HouseholdID, ChatID: c.ChatID,
	}
}

// cleanTitle makes a Telegram group title storable: control characters
// removed, trimmed, at most maxChatTitle characters.
func cleanTitle(s string) string {
	s = strings.TrimSpace(httpx.StripControl(s))
	if utf8.RuneCountInString(s) > maxChatTitle {
		s = string([]rune(s)[:maxChatTitle])
	}
	return s
}

func getChat(ctx context.Context, tx *store.Tx, householdID int64) (*HouseholdChat, error) {
	c, err := tx.GetHouseholdChat(ctx, householdID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := chatFrom(c)
	return &out, nil
}

// GetChat returns the household's linked group, nil when none (any role that
// reads the ledger).
func (s *Service) GetChat(ctx context.Context, userID, householdID int64) (*HouseholdChat, error) {
	var out *HouseholdChat
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permRead); err != nil {
			return err
		}
		var err error
		out, err = getChat(ctx, tx, householdID)
		return err
	})
	return out, err
}

// LinkChat links the Telegram group chatID (titled title) to the household
// (bot: an owner of that household writes /ulash in the group, or presses
// the household choice there). One group per household
// (ErrHouseholdHasChat) and one household per group
// (ErrChatLinkedElsewhere); linking the same pair again only refreshes the
// title.
//
// The application role cannot insert into household_chats, so this runs on
// the system path, with the checks RLS would otherwise make done here
// explicitly: userID must be an active owner of the (active) household; the
// group must not be linked to another household and the household to
// another group (the unique keys settle a race). chatID must come from
// Telegram's update (the chat the message or the pressed button is in),
// never from user-supplied data — no HTTP route reaches this — and must be
// a group's id (negative; a private chat's id is positive).
func (s *Service) LinkChat(ctx context.Context, userID, householdID, chatID int64, title string) (HouseholdChat, error) {
	var out HouseholdChat
	if chatID == 0 {
		return out, access.Invalid("chatId", httpx.ReasonRequired)
	}
	if chatID > 0 {
		return out, access.Invalid("chatId", httpx.ReasonInvalid)
	}
	title = cleanTitle(title)
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permOwner)
		if err != nil {
			return err
		}
		cur, err := getChat(ctx, tx, householdID)
		if err != nil {
			return err
		}
		if cur != nil {
			if cur.ChatID != chatID {
				return ErrHouseholdHasChat
			}
			row, err := tx.UpdateHouseholdChat(ctx, db.UpdateHouseholdChatParams{
				Title: title, WeeklyDigest: cur.WeeklyDigest, MonthlyReport: cur.MonthlyReport, HouseholdID: householdID,
			})
			out = chatFrom(row)
			return err
		}
		switch other, err := tx.ChatLinkedHousehold(ctx, chatID); {
		case err == nil && other != householdID:
			return ErrChatLinkedElsewhere
		case err != nil && !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		row, err := tx.InsertHouseholdChat(ctx, db.InsertHouseholdChatParams{HouseholdID: householdID, ChatID: chatID, Title: title, LinkedBy: m.ID})
		switch {
		case isUnique(err, "household_chats_chat_id_key"):
			return ErrChatLinkedElsewhere
		case isUnique(err, "household_chats_household_id_key"):
			return ErrHouseholdHasChat
		case err != nil:
			return err
		}
		out = chatFrom(row)
		return ledger.Audit(ctx, tx, householdID, m.ID, "chat.link", row.ID, nil, out)
	})
	return out, access.Classify(ctx, err)
}

// UpdateChat changes what the linked group receives (owner); ErrNotFound
// when no group is linked.
func (s *Service) UpdateChat(ctx context.Context, userID, householdID int64, p ChatPatch) (HouseholdChat, error) {
	var out HouseholdChat
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permOwner)
		if err != nil {
			return err
		}
		cur, err := getChat(ctx, tx, householdID)
		if err != nil {
			return err
		}
		if cur == nil {
			return access.ErrNotFound
		}
		next := db.UpdateHouseholdChatParams{Title: cur.Title, WeeklyDigest: cur.WeeklyDigest, MonthlyReport: cur.MonthlyReport, HouseholdID: householdID}
		if p.WeeklyDigest != nil {
			next.WeeklyDigest = *p.WeeklyDigest
		}
		if p.MonthlyReport != nil {
			next.MonthlyReport = *p.MonthlyReport
		}
		row, err := tx.UpdateHouseholdChat(ctx, next)
		if err != nil {
			return err
		}
		out = chatFrom(row)
		return ledger.Audit(ctx, tx, householdID, m.ID, "chat.update", row.ID, *cur, out)
	})
	return out, err
}

// UnlinkChat unlinks the household's group (owner); ErrNotFound when none.
// Notifications already queued for the group are dropped at delivery.
func (s *Service) UnlinkChat(ctx context.Context, userID, householdID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permOwner)
		if err != nil {
			return err
		}
		cur, err := tx.GetHouseholdChat(ctx, householdID)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.DeleteHouseholdChat(ctx, householdID); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "chat.unlink", cur.ID, chatFrom(cur), nil)
	})
}

// ChatHousehold returns the household the group chatID is linked to, if the
// caller is an active member of it (ok false otherwise: not linked, or
// linked to a household the caller cannot see).
func (s *Service) ChatHousehold(ctx context.Context, userID, chatID int64) (householdID int64, ok bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		id, err := tx.FindChatHousehold(ctx, chatID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := access.Load(ctx, tx, userID, id); errors.Is(err, access.ErrNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		householdID, ok = id, true
		return nil
	})
	return householdID, ok, err
}

// ── System path (the bot reacting to Telegram, the scheduler's delivery) ────

// ForgetChat unlinks the group chatID from whatever household it is linked
// to: for the bot when Telegram reports it was removed from the group or the
// group is gone (no member acts, so this is the system path). It reports
// whether a link existed.
func ForgetChat(ctx context.Context, st *store.Store, chatID int64) (bool, error) {
	var n int64
	err := st.WithSystem(ctx, func(tx *store.Tx) error {
		var err error
		n, err = tx.ForgetTelegramChat(ctx, chatID)
		return err
	})
	return n > 0, err
}

// MoveChat follows Telegram's migration of a group to a supergroup (a new
// chat id) on the system path. It reports whether a link existed.
//
// Should the new id already be linked (to another household), the old link
// is dropped instead: a group belongs to one household.
func MoveChat(ctx context.Context, st *store.Store, oldChatID, newChatID int64) (bool, error) {
	if oldChatID == newChatID || oldChatID == 0 || newChatID == 0 {
		return false, nil
	}
	var n int64
	err := st.WithSystem(ctx, func(tx *store.Tx) error {
		var err error
		n, err = tx.MoveTelegramChat(ctx, db.MoveTelegramChatParams{OldChatID: oldChatID, NewChatID: newChatID})
		return err
	})
	if isUnique(err, "household_chats_chat_id_key") {
		_, err = ForgetChat(ctx, st, oldChatID)
		return false, err
	}
	return n > 0, err
}

// LinkedHousehold returns the household the group chatID is linked to (ok
// false: none), on the system path: the bot checks it before it sends a
// household's data to a chat (after a migration, the new chat must still be
// that household's).
func LinkedHousehold(ctx context.Context, st *store.Store, chatID int64) (householdID int64, ok bool, err error) {
	err = st.WithSystem(ctx, func(tx *store.Tx) error {
		id, err := tx.ChatLinkedHousehold(ctx, chatID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		householdID, ok = id, true
		return nil
	})
	return householdID, ok, err
}

// ActingOwner returns an active real owner of the household (the
// longest-standing one): the identity the bot uses to read live data under
// RLS when it renders a notification for the group, which has no user.
func ActingOwner(ctx context.Context, st *store.Store, householdID int64) (userID int64, ok bool, err error) {
	err = st.WithSystem(ctx, func(tx *store.Tx) error {
		owners, err := tx.ListHouseholdOwnerUsers(ctx, householdID)
		if err != nil || len(owners) == 0 {
			return err
		}
		userID, ok = owners[0], true
		return nil
	})
	return userID, ok, err
}
