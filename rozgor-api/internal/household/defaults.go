package household

import (
	"context"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// The database seeds a new household's default categories and a member's cash
// wallet in Uzbek (Latin). These rename what was just seeded into the
// language of the person whose action created it (0015_localized_defaults.sql,
// i18n.DefaultName). Only rows that still carry the Uzbek default name change,
// so nothing a household renamed itself is touched; Uzbek needs nothing.

// localizeCategories renames the household's default categories into locale.
func localizeCategories(ctx context.Context, tx *store.Tx, householdID int64, locale string) error {
	if i18n.Normalize(locale) == i18n.UZ {
		return nil
	}
	var keys, uz, names []string
	for _, k := range i18n.DefaultKeys() {
		if k == i18n.CashWallet {
			continue
		}
		u, _ := i18n.DefaultUZ(k)
		n, _ := i18n.DefaultName(locale, k)
		keys, uz, names = append(keys, k), append(uz, u), append(names, n)
	}
	_, err := tx.Raw.Exec(ctx, `
		UPDATE categories c SET name = v.name
		FROM unnest($2::text[], $3::text[], $4::text[]) AS v(key, uz, name)
		WHERE c.household_id = $1 AND c.system_key = v.key AND c.name = v.uz`,
		householdID, keys, uz, names)
	return err
}

// localizeWallet renames the member's cash wallet that seed_member_defaults
// just opened into locale.
func localizeWallet(ctx context.Context, tx *store.Tx, householdID, memberID int64, locale string) error {
	if i18n.Normalize(locale) == i18n.UZ {
		return nil
	}
	uz, _ := i18n.DefaultUZ(i18n.CashWallet)
	name, _ := i18n.DefaultName(locale, i18n.CashWallet)
	_, err := tx.Raw.Exec(ctx, `
		UPDATE accounts SET name = $3
		WHERE household_id = $1 AND owner_member_id = $2 AND type = 'cash' AND name = $4`,
		householdID, memberID, name, uz)
	return err
}

// userLocale is the user's language (users.locale), Uzbek when unknown.
func userLocale(ctx context.Context, tx *store.Tx, userID int64) string {
	var l string
	if err := tx.Raw.QueryRow(ctx, "SELECT locale FROM users WHERE id = $1", userID).Scan(&l); err != nil {
		return i18n.UZ
	}
	return i18n.Normalize(l)
}
