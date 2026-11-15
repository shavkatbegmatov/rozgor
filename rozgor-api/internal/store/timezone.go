package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// pgInvalidParameter is SQLSTATE 22023, what "AT TIME ZONE" raises for a
// time zone the server does not know.
const pgInvalidParameter = "22023"

// TimezoneKnown reports whether PostgreSQL accepts tz in "AT TIME ZONE".
// Go and PostgreSQL ship their own copies of the IANA database, so a name Go
// accepts may be unknown to the server (a newer zone, an older server); every
// zone that SQL uses must pass both. The probe runs in a savepoint of tx, so a
// refusal does not abort the caller's transaction.
func TimezoneKnown(ctx context.Context, tx *Tx, tz string) (bool, error) {
	if tz == "" {
		return false, nil
	}
	sp, err := tx.Raw.Begin(ctx)
	if err != nil {
		return false, err
	}
	var ignored string
	err = sp.QueryRow(ctx, "SELECT (now() AT TIME ZONE $1::text)::text", tz).Scan(&ignored)
	if err != nil {
		_ = sp.Rollback(ctx)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgInvalidParameter {
			return false, nil
		}
		return false, err
	}
	return true, sp.Commit(ctx)
}

// UnknownTimezones returns the names among zones that PostgreSQL does not
// accept (each probed once, in its own savepoint of tx).
func UnknownTimezones(ctx context.Context, tx *Tx, zones []string) ([]string, error) {
	seen := map[string]bool{}
	var bad []string
	for _, z := range zones {
		if seen[z] {
			continue
		}
		seen[z] = true
		ok, err := TimezoneKnown(ctx, tx, z)
		if err != nil {
			return nil, err
		}
		if !ok {
			bad = append(bad, z)
		}
	}
	return bad, nil
}
