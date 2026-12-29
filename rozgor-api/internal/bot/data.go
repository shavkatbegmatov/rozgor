package bot

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// DBData implements Data on PostgreSQL. Only User runs on the system path
// (it identifies the sender, like authentication); everything else runs as
// the user under RLS.
type DBData struct {
	Store *store.Store
}

var _ Data = (*DBData)(nil)

func (d *DBData) User(ctx context.Context, telegramID int64) (BotUser, error) {
	var u BotUser
	err := d.Store.WithSystem(ctx, func(tx *store.Tx) error {
		// GetBotUser with the language and the evening reminder (no
		// generated query has them all).
		var (
			blockedAt *time.Time
			hour      *int16
		)
		err := tx.Raw.QueryRow(ctx, `SELECT id, default_household_id, blocked_at, locale, evening_reminder_hour FROM users WHERE telegram_id = $1`,
			telegramID).Scan(&u.ID, &u.DefaultHouseholdID, &blockedAt, &u.Locale, &hour)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownUser
		}
		u.Blocked = blockedAt != nil
		if hour != nil {
			h := int(*hour)
			u.EveningReminderHour = &h
		}
		return err
	})
	return u, err
}

// SetEveningReminder writes through household.Service.SetPreferences, the
// app's settings' own path (as the user: users_update_self).
func (d *DBData) SetEveningReminder(ctx context.Context, userID int64, hour *int) error {
	_, err := (&household.Service{Store: d.Store}).SetPreferences(ctx, userID,
		household.Preferences{SetEveningReminder: true, EveningReminderHour: hour})
	return err
}

// SetLocale saves the user's language as the user (the column the app's
// settings write too: users_update_self allows only one's own row).
func (d *DBData) SetLocale(ctx context.Context, userID int64, locale string) error {
	return d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		_, err := tx.UpdateMyPreferences(ctx, db.UpdateMyPreferencesParams{Locale: &locale, ID: userID})
		return err
	})
}

func (d *DBData) Households(ctx context.Context, userID int64) ([]Membership, error) {
	var out []Membership
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		rows, err := tx.ListMyHouseholds(ctx, userID)
		for _, r := range rows {
			out = append(out, Membership{
				HouseholdID: r.ID, HouseholdName: r.Name, MemberID: r.MyMemberID, Role: r.MyRole,
				Timezone: r.Timezone, BaseCurrency: r.BaseCurrency,
			})
		}
		return err
	})
	return out, err
}

// SetDefaultHousehold sets (or, with nil, clears) the user's bot household;
// a household the user is not an active member of is refused.
func (d *DBData) SetDefaultHousehold(ctx context.Context, userID int64, householdID *int64) error {
	return d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		if householdID != nil {
			uid := userID
			ok, err := tx.IsActiveMember(ctx, db.IsActiveMemberParams{HouseholdID: *householdID, UserID: &uid})
			if err != nil {
				return err
			}
			if !ok {
				return notFound("bot: not a member")
			}
		}
		return tx.SetDefaultHousehold(ctx, db.SetDefaultHouseholdParams{HouseholdID: householdID, ID: userID})
	})
}

func (d *DBData) UseAlias(ctx context.Context, userID, householdID int64, phrase string) (int64, bool, error) {
	var id int64
	found := false
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		v, err := tx.UseEntryAlias(ctx, db.UseEntryAliasParams{HouseholdID: householdID, Phrase: phrase})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		id, found = v, err == nil
		return err
	})
	return id, found, err
}

func (d *DBData) PeekAlias(ctx context.Context, userID, householdID int64, phrase string) (int64, bool, error) {
	var id int64
	found := false
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		v, err := tx.GetEntryAlias(ctx, db.GetEntryAliasParams{HouseholdID: householdID, Phrase: phrase}) // a read only
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		id, found = v, err == nil
		return err
	})
	return id, found, err
}

func (d *DBData) TeachAlias(ctx context.Context, userID, householdID int64, phrase string, categoryID int64) error {
	return d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		return ledger.TeachPhrase(ctx, tx, householdID, phrase, categoryID) // at most ledger.MaxPhrases, LRU
	})
}

// Members lists the active members' display names (as the user, under RLS:
// another household's members are simply absent).
func (d *DBData) Members(ctx context.Context, userID, householdID int64) (map[int64]string, error) {
	return d.members(ctx, userID, householdID, true)
}

func (d *DBData) AskedMembers(ctx context.Context, userID, householdID int64) (map[int64]string, error) {
	return d.members(ctx, userID, householdID, false)
}

func (d *DBData) members(ctx context.Context, userID, householdID int64, virtual bool) (map[int64]string, error) {
	out := map[int64]string{}
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		rows, err := tx.ListHouseholdMembers(ctx, householdID)
		for _, r := range rows {
			if virtual || r.UserID != nil {
				out[r.ID] = r.DisplayName
			}
		}
		return err
	})
	return out, err
}

func (d *DBData) LastBotAccount(ctx context.Context, userID, householdID, memberID int64) (int64, bool, error) {
	var id int64
	found := false
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		v, err := tx.LastBotAccount(ctx, db.LastBotAccountParams{HouseholdID: householdID, MemberID: memberID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if v != nil {
			id = *v
		}
		found = err == nil && v != nil
		return err
	})
	return id, found, err
}
