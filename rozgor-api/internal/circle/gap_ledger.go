package circle

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// A gap in the household's own ledger (migrations/0017_gap_ledger.sql). A
// contribution is not an expense, nor the pot received an income, so a gap
// payment is never one; a household that wants it in its ledger records it as
// a transfer between its own accounts: paying (GapPay.Record), the
// contribution goes from the account it picks to the household's gap account
// «Gap: <title>»; confirming (Decision.GapRecord), the amount received goes
// from the gap account to the account it picks. The gap account's balance is
// the household's position in the gap: positive while it gave more than it
// received, zero once the gap is over and every payment was recorded. Its
// transactions are written by internal/ledger, in the same database
// transaction as the entry; nothing links them afterwards (as a pot's record:
// correcting, rejecting or deleting the entry leaves them to the household).

// ReasonGapAccount (record.accountId / gapRecord.accountId): the account
// picked is a gap account itself (of any gap).
const ReasonGapAccount = "gap_account"

// GapRecord asks to record a gap payment in the household's own ledger (the
// contract's GapRecord): an active account of that household in the gap's
// currency, other than a gap account.
type GapRecord struct {
	AccountID int64
}

// GapLedgerAccount is the contract's GapLedgerAccount: the gap account of one
// of the caller's households.
type GapLedgerAccount struct {
	HouseholdID  int64  `json:"householdId"`
	AccountID    int64  `json:"accountId"`
	Name         string `json:"name"`
	BalanceMinor int64  `json:"balanceMinor"`
	Archived     bool   `json:"archived"`
}

// checkGapRecord validates r for householdID before anything is written:
// field is "record" (paying) or "gapRecord" (confirming).
func checkGapRecord(ctx context.Context, tx *store.Tx, householdID int64, r *GapRecord, currency, field string) error {
	if r == nil {
		return nil
	}
	if r.AccountID <= 0 {
		return access.Invalid(field+".accountId", httpx.ReasonRequired)
	}
	var (
		cur      string
		archived bool
		isGap    bool
	)
	err := tx.Raw.QueryRow(ctx, `SELECT a.currency, a.archived_at IS NOT NULL,
		  EXISTS (SELECT 1 FROM circle_gap_accounts g WHERE g.account_id = a.id)
		FROM accounts a WHERE a.id = $1 AND a.household_id = $2`, r.AccountID, householdID).Scan(&cur, &archived, &isGap)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return access.ErrNotFound
	case err != nil:
		return err
	case isGap:
		return access.Invalid(field+".accountId", ReasonGapAccount)
	case archived:
		return access.Archived(field + ".accountId")
	case cur != currency:
		return access.ErrCurrencyMismatch
	}
	return nil
}

// gapAccountName is the name of a new gap account in the caller's language:
// «Gap: <title>», the title clipped to the account name's limit.
func gapAccountName(locale, title string) string {
	prefix := i18n.GapAccountPrefix(locale)
	if room := maxAccountName - utf8.RuneCountInString(prefix); utf8.RuneCountInString(title) > room {
		title = strings.TrimSpace(string([]rune(title)[:room]))
	}
	return prefix + title
}

// maxAccountName is the accounts.name limit (runes).
const maxAccountName = 60

// gapAccount returns the gap account of m's household for pot, opening it on
// first use; an archived one is not written to (422 archived field). The
// caller holds the pot's lock, so two first recordings of one household
// cannot both open one.
func (s *Service) gapAccount(ctx context.Context, tx *store.Tx, m access.Membership, pot db.CirclePot, field string) (int64, error) {
	var (
		id       int64
		archived bool
	)
	err := tx.Raw.QueryRow(ctx, `SELECT g.account_id, a.archived_at IS NOT NULL
		FROM circle_gap_accounts g JOIN accounts a ON a.id = g.account_id AND a.household_id = g.household_id
		WHERE g.household_id = $1 AND g.pot_id = $2`, m.HouseholdID, pot.ID).Scan(&id, &archived)
	switch {
	case err == nil && archived:
		return 0, access.Archived(field)
	case err == nil:
		return id, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return 0, err
	}
	acc, err := s.ledger().CreateAccountTx(ctx, tx, m, ledger.AccountCreate{
		Name: gapAccountName(ledger.CallerLocale(ctx, tx), pot.Title), Type: "other", Currency: pot.Currency,
	})
	if err != nil {
		return 0, err
	}
	if _, err := tx.Raw.Exec(ctx, `INSERT INTO circle_gap_accounts (household_id, pot_id, account_id, created_by)
		VALUES ($1, $2, $3, $4)`, m.HouseholdID, pot.ID, acc.ID, m.ID); err != nil {
		return 0, err
	}
	return acc.ID, nil
}

// recordGap writes a gap payment into m's household ledger as a transfer:
// out (paying) from r's account to the gap account, else (receiving) from the
// gap account to r's account.
func (s *Service) recordGap(ctx context.Context, tx *store.Tx, m access.Membership, pot db.CirclePot, r *GapRecord,
	out bool, amount int64, on time.Time, note, source, field string) error {
	gapAcc, err := s.gapAccount(ctx, tx, m, pot, field)
	if err != nil {
		return err
	}
	from, to := r.AccountID, gapAcc
	if !out {
		from, to = gapAcc, r.AccountID
	}
	at := occurredAt(on, s.now(), location(m.Timezone))
	_, err = s.ledger().CreateTransactionTx(ctx, tx, m, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: amount, AccountID: from, ToAccountID: to,
		OccurredAt: &at, Note: ledgerNote(pot, note), Source: source,
	})
	return ledger.PrefixFields(err, field+".")
}

// gapLedgerAccounts are the gap accounts of pot in the caller's households
// (RLS shows no other household's).
func gapLedgerAccounts(ctx context.Context, tx *store.Tx, potID int64) ([]GapLedgerAccount, error) {
	out := []GapLedgerAccount{}
	rows, err := tx.Raw.Query(ctx, `SELECT g.household_id, a.id, a.name, a.archived_at IS NOT NULL,
		  COALESCE((SELECT sum(p.amount_minor) FROM postings p
		            WHERE p.account_id = a.id AND p.household_id = a.household_id), 0)::bigint
		FROM circle_gap_accounts g JOIN accounts a ON a.id = g.account_id AND a.household_id = g.household_id
		WHERE g.pot_id = $1
		ORDER BY g.household_id`, potID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var a GapLedgerAccount
		if err := rows.Scan(&a.HouseholdID, &a.AccountID, &a.Name, &a.Archived, &a.BalanceMinor); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
