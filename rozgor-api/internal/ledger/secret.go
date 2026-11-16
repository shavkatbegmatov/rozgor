package ledger

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Sirli xarajat ───────────────────────────────────────────────────────────
//
// A secret expense is sealed, not masked at read time (see the header of
// migrations/0010_secret_expense.sql): until its reveal date the
// transaction's category (header and category posting) is the household's
// system category "Sirli xarajat" and its note is empty; the real category
// and note live in secret_expenses, which row-level security shows to the
// author only. Every read path — history, summary, analytics, budgets,
// exports, the bot, group reports, notifications, and any path added later
// — therefore sees the sealed form by default and needs nothing of its own.
//
// The real data is shown back to the author only where this package is asked
// to: the HTTP handlers of the transaction endpoints mark their context with
// ShowOwnSecrets, and present overlays the caller's own secret_expenses rows
// (RLS returns no others). Everything else — the bot, exports, aggregates —
// stays sealed for the author too, so a report a member shows or a bot
// reply in a group chat never carries it.
//
// RevealSecrets (the scheduler) unseals an expense once the household-local
// date reaches secret_until; the author may also remove the secret earlier
// (TransactionPatch.SecretUntil null).

// SystemKeySecret is the system key of the "Sirli xarajat" category.
const SystemKeySecret = "secret"

// MaxSecretDays bounds how far ahead a secret's reveal date may lie.
const MaxSecretDays = 366

// secretDetails is a secret_expenses row: what the expense really is.
type secretDetails struct {
	TransactionID int64
	Until         time.Time // civil date (midnight UTC)
	CategoryID    int64
	Note          string
}

type ownSecretsKey struct{}

// ShowOwnSecrets marks ctx so that the transactions returned by
// ListTransactions, GetTransaction, CreateTransaction and UpdateTransaction
// show the caller's own sealed expenses with their real category, note and
// reveal date. Only the app's own transaction views (the HTTP handlers) set
// it; without it every caller sees the sealed form.
func ShowOwnSecrets(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownSecretsKey{}, true)
}

func ownSecretsShown(ctx context.Context) bool {
	v, _ := ctx.Value(ownSecretsKey{}).(bool)
	return v
}

// secretCategoryID is the household's "Sirli xarajat" category, 0 when the
// household has none yet (then nothing in it is sealed).
func secretCategoryID(ctx context.Context, tx *store.Tx, householdID int64) (int64, error) {
	c, err := tx.GetSystemCategory(ctx, db.GetSystemCategoryParams{HouseholdID: householdID, SystemKey: refOf(SystemKeySecret)})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return c.ID, err
}

// ensureSecretCategory returns the household's "Sirli xarajat" category,
// creating it on first use (app_secret_category; ledger writers only).
func ensureSecretCategory(ctx context.Context, tx *store.Tx, householdID int64) (int64, error) {
	var id int64
	err := tx.Raw.QueryRow(ctx, "SELECT app_secret_category($1)", householdID).Scan(&id)
	return id, err
}

// isSealed reports whether row is a sealed secret expense (secretID: the
// household's secret category, 0 = none).
func isSealed(row db.Transaction, secretID int64) bool {
	return secretID != 0 && row.Type == TypeExpense && row.CategoryID != nil && *row.CategoryID == secretID
}

const loadSecretsSQL = `
SELECT transaction_id, secret_until, category_id, note FROM secret_expenses
WHERE household_id = $1 AND transaction_id = ANY($2::bigint[])`

// loadSecrets returns the secret_expenses rows of ids that the caller may
// read — under RLS only the caller's own; on the system path all of them.
func loadSecrets(ctx context.Context, tx *store.Tx, householdID int64, ids []int64) (map[int64]secretDetails, error) {
	out := map[int64]secretDetails{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Raw.Query(ctx, loadSecretsSQL, householdID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d secretDetails
		if err := rows.Scan(&d.TransactionID, &d.Until, &d.CategoryID, &d.Note); err != nil {
			return nil, err
		}
		d.Until = civilDate(d.Until)
		out[d.TransactionID] = d
	}
	return out, rows.Err()
}

// secretOf returns the secret_expenses row of a sealed transaction when the
// caller may read it (under RLS: its own; ok false otherwise).
func secretOf(ctx context.Context, tx *store.Tx, row db.Transaction) (secretDetails, bool, error) {
	m, err := loadSecrets(ctx, tx, row.HouseholdID, []int64{row.ID})
	if err != nil {
		return secretDetails{}, false, err
	}
	d, ok := m[row.ID]
	return d, ok, nil
}

func writeSecret(ctx context.Context, tx *store.Tx, row db.Transaction, d secretDetails, insert bool) error {
	if insert {
		_, err := tx.Raw.Exec(ctx, `INSERT INTO secret_expenses (transaction_id, household_id, author_member_id, secret_until, category_id, note)
			VALUES ($1, $2, $3, $4, $5, $6)`, row.ID, row.HouseholdID, row.CreatedBy, d.Until, d.CategoryID, d.Note)
		return err
	}
	tag, err := tx.Raw.Exec(ctx, `UPDATE secret_expenses SET secret_until = $3, category_id = $4, note = $5
		WHERE transaction_id = $1 AND household_id = $2`, row.ID, row.HouseholdID, d.Until, d.CategoryID, d.Note)
	if err == nil && tag.RowsAffected() != 1 {
		return access.ErrNotFound
	}
	return err
}

func deleteSecret(ctx context.Context, tx *store.Tx, row db.Transaction) error {
	_, err := tx.Raw.Exec(ctx, "DELETE FROM secret_expenses WHERE transaction_id = $1 AND household_id = $2", row.ID, row.HouseholdID)
	return err
}

// checkSecretUntil validates a reveal date: after the household's today and
// at most MaxSecretDays ahead (out_of_range otherwise).
func checkSecretUntil(f access.Fields, until, today time.Time) {
	u := civilDate(until)
	if !u.After(today) || u.After(today.AddDate(0, 0, MaxSecretDays)) {
		f.Set("secretUntil", access.ReasonOutOfRange)
	}
}

// guardSecret refuses a change of a sealed expense by anyone but its author.
func guardSecret(ctx context.Context, tx *store.Tx, m access.Membership, row db.Transaction) error {
	secretID, err := secretCategoryID(ctx, tx, m.HouseholdID)
	if err != nil {
		return err
	}
	if isSealed(row, secretID) && row.CreatedBy != m.ID {
		return access.ErrForbidden
	}
	return nil
}

// present turns stored rows into what m sees: forMember, the Secret flag on
// sealed expenses and — only when ctx asks for it (ShowOwnSecrets) — the
// real category, note and reveal date of the caller's own ones.
func present(ctx context.Context, tx *store.Tx, m access.Membership, rows ...db.Transaction) ([]Transaction, error) {
	out := make([]Transaction, 0, len(rows))
	secretID, err := secretCategoryID(ctx, tx, m.HouseholdID)
	if err != nil {
		return nil, err
	}
	var own map[int64]secretDetails
	if secretID != 0 && ownSecretsShown(ctx) {
		var ids []int64
		for _, r := range rows {
			if isSealed(r, secretID) && r.CreatedBy == m.ID {
				ids = append(ids, r.ID)
			}
		}
		if own, err = loadSecrets(ctx, tx, m.HouseholdID, ids); err != nil {
			return nil, err
		}
	}
	for _, r := range rows {
		t := forMember(m, transactionFrom(r))
		if isSealed(r, secretID) {
			t.Secret = true
			if d, ok := own[r.ID]; ok {
				cat := d.CategoryID
				until := d.Until.Format(time.DateOnly)
				t.CategoryID, t.Note, t.SecretUntil = &cat, d.Note, &until
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// presentOne is present for a single row.
func presentOne(ctx context.Context, tx *store.Tx, m access.Membership, row db.Transaction) (Transaction, error) {
	ts, err := present(ctx, tx, m, row)
	if err != nil {
		return Transaction{}, err
	}
	return ts[0], nil
}

// ── Ochilish (rejalashtirgich) ──────────────────────────────────────────────

const dueSecretsSQL = `
SELECT s.transaction_id, s.household_id, s.secret_until, h.timezone
FROM secret_expenses s
JOIN households h ON h.id = s.household_id
WHERE s.secret_until <= $1::date
ORDER BY s.secret_until, s.transaction_id
LIMIT $2`

// revealBatch bounds one RevealSecrets run (the next tick takes the rest).
const revealBatch = 200

// RevealSecrets unseals every secret expense whose reveal date has come at
// now in its household's time zone, each in its own system-path database
// transaction: the real category and note go back into the transaction, its
// category posting is replaced, the secret_expenses row is deleted and the
// audit log records "transaction.reveal". Amounts and accounts do not change:
// no money moves. It returns how many were revealed.
func RevealSecrets(ctx context.Context, st *store.Store, now time.Time) (int, error) {
	type due struct {
		id, household int64
		until         time.Time
		tz            string
	}
	var list []due
	// Any household's local date is at most one day after the UTC date.
	horizon := civilDate(now.UTC()).AddDate(0, 0, 1)
	err := st.WithSystem(ctx, func(tx *store.Tx) error {
		rows, err := tx.Raw.Query(ctx, dueSecretsSQL, horizon, revealBatch)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var d due
			if err := rows.Scan(&d.id, &d.household, &d.until, &d.tz); err != nil {
				return err
			}
			list = append(list, d)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		if civilDate(d.until).After(civilDate(now.In(zone(d.tz)))) {
			continue // not yet in its household's zone
		}
		revealed := false
		err := access.Classify(ctx, st.WithSystem(ctx, func(tx *store.Tx) error {
			row, err := tx.LockTransaction(ctx, db.LockTransactionParams{ID: d.id, HouseholdID: d.household})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // deleted meanwhile
			}
			if err != nil {
				return err
			}
			sec, ok, err := secretOf(ctx, tx, row) // the system path reads every row
			if err != nil || !ok || civilDate(sec.Until).After(civilDate(now.In(zone(d.tz)))) {
				return err // removed or moved later meanwhile
			}
			if err := unseal(ctx, tx, 0, row, sec); err != nil {
				return err
			}
			revealed = true
			return nil
		}))
		if err != nil {
			return n, err
		}
		if revealed {
			n++
		}
	}
	return n, nil
}

// unseal puts a sealed expense's real category and note back (header and
// category posting), deletes its secret_expenses row and audits the change
// as actor (0: the system).
func unseal(ctx context.Context, tx *store.Tx, actor int64, row db.Transaction, d secretDetails) error {
	before, err := loadSnapshot(ctx, tx, row)
	if err != nil {
		return err
	}
	cat := d.CategoryID
	ps, err := postingsFor(header{Type: row.Type, AmountMinor: row.AmountMinor, Currency: row.Currency, AccountID: deref(row.AccountID), CategoryID: &cat})
	if err != nil {
		return err
	}
	out, err := tx.UpdateTransactionHeader(ctx, db.UpdateTransactionHeaderParams{
		OccurredAt: row.OccurredAt, AmountMinor: row.AmountMinor, Currency: row.Currency, AccountID: row.AccountID,
		ToAccountID: row.ToAccountID, ToAmountMinor: row.ToAmountMinor, ToCurrency: row.ToCurrency,
		CategoryID: &cat, MemberID: row.MemberID, Note: d.Note,
		DebtID: row.DebtID, DebtDeltaMinor: row.DebtDeltaMinor, Purpose: row.Purpose,
		ConfirmStatus: row.ConfirmStatus, ConfirmMemberID: row.ConfirmMemberID, ConfirmDecidedAt: row.ConfirmDecidedAt,
		UtilityServiceID: row.UtilityServiceID, UtilityPeriod: row.UtilityPeriod, ID: row.ID, HouseholdID: row.HouseholdID,
	})
	if err != nil {
		return err
	}
	if err := tx.DeletePostings(ctx, db.DeletePostingsParams{TransactionID: row.ID, HouseholdID: row.HouseholdID}); err != nil {
		return err
	}
	if err := writePostings(ctx, tx, row.HouseholdID, row.ID, ps); err != nil {
		return err
	}
	if err := deleteSecret(ctx, tx, row); err != nil {
		return err
	}
	return Audit(ctx, tx, row.HouseholdID, actor, "transaction.reveal", row.ID, before, snapshot{transactionFrom(out), ps})
}

// RunSecretReveal runs RevealSecrets now and then every interval until ctx
// is done.
func RunSecretReveal(ctx context.Context, st *store.Store, log *slog.Logger, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		n, err := RevealSecrets(ctx, st, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("secret expenses reveal failed", "error", err)
		case n > 0:
			log.Info("secret expenses revealed", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
