package ledger

import (
	"context"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// ── Tez yozish ──────────────────────────────────────────────────────────────
//
// The quick-entry buttons of the expense form: the "category + account" pairs
// the caller records most often, so a tap fills both and only the amount is
// typed. A pair is a habit, not a template: the amount differs every time
// (pre-filling the last one would be wrong more often than right) and the note
// is free text that would split one habit into many ("non", "Non 2 ta"), so
// neither is part of the key or the answer.
//
// The source is the caller's own recording only (transactions.created_by is
// their membership): the buttons are about how this member enters expenses,
// and another member's habits are not theirs to tap. Left out are expenses a
// plain tap could not reproduce or should not suggest:
//   - a sealed secret expense, the author's too: its stored category is the
//     "Sirli xarajat" system category (it is archived, but it is excluded by
//     its key as well, so the rule does not hang on that);
//   - a transfer's fee (an expense with related_id): it is written by the
//     transfer, never typed;
//   - an expense linked to a utility service, a recurring rule or a debt: each
//     is recorded through its own flow, which a bare expense would bypass;
//   - a payment of a utility shared in the family circle: it is a plain
//     expense («Ota-onaga yordam») tied to its circle record only through
//     circle_utility_payments, and a tap would record an expense the service
//     household never sees as paid. The link is checked with the narrow
//     app_is_circle_payment_tx (0012), not by reading the table: its rows are
//     visible to circle members only, and a household that left the circle
//     still has the expense;
//   - a source 'system' transaction: nobody typed it;
//   - a pair whose category or account is archived: createTransaction would
//     refuse it (422 archived). An account has no other inactive state — one
//     whose owner left the household is still writable, so it stays.
//
// Visibility is row-level security under store.WithUser; a child is also
// restricted to its own wallet explicitly, as in the history (an expense it
// recorded that a parent has since moved to another account, or an account
// given to someone else, is not its own any more).

// Limits of the quick-entry list (contract: listFrequentExpenses).
const (
	// FrequentWindowDays: only the last 90 days of occurred_at count, so the
	// buttons follow current habits (a new card, a closed shop) rather than
	// last year's. The window is [now − 90 days, now]: an expense dated in
	// the future (createTransaction allows up to MaxFuture ahead) has not
	// happened in "the last 90 days" yet and counts once its time comes.
	FrequentWindowDays = 90
	// FrequentMinCount: a pair seen once is a one-off, not a habit.
	FrequentMinCount = 2
	// FrequentMaxItems: the form has room for 4–6 buttons.
	FrequentMaxItems = 6
)

// FrequentExpense is the contract's FrequentExpense schema.
type FrequentExpense struct {
	CategoryID int64 `json:"categoryId"`
	AccountID  int64 `json:"accountId"`
	Count      int   `json:"count"` // in the window, ≥ FrequentMinCount
}

// frequentSQL ranks the caller's expense pairs: count, then the latest use,
// then the ids, so that equal pairs always come in the same order. The range
// on occurred_at is served by transactions_history_idx (household_id,
// occurred_at); created_by and the exclusions are checked per row of a
// household's 90 days, which is small (the circle check is a lookup on the
// unique circle_utility_payments.transaction_id). $5: the secret category's system key.
// $6: a child's member id (its wallet), NULL for every other role.
const frequentSQL = `
SELECT t.category_id, t.account_id, count(*)::int
FROM transactions t
JOIN accounts a ON a.id = t.account_id AND a.household_id = t.household_id
JOIN categories c ON c.id = t.category_id AND c.household_id = t.household_id
WHERE t.household_id = $1 AND t.created_by = $2 AND t.type = 'expense'
  AND t.occurred_at >= $3 AND t.occurred_at <= $4
  AND t.source <> 'system'
  AND t.related_id IS NULL AND t.utility_service_id IS NULL
  AND t.recurring_rule_id IS NULL AND t.debt_id IS NULL
  AND NOT app_is_circle_payment_tx(t.id)
  AND a.archived_at IS NULL
  AND c.archived_at IS NULL AND c.system_key IS DISTINCT FROM $5
  AND ($6::bigint IS NULL OR a.owner_member_id = $6)
GROUP BY t.category_id, t.account_id
HAVING count(*) >= $7
ORDER BY count(*) DESC, max(t.occurred_at) DESC, t.category_id, t.account_id
LIMIT $8`

// FrequentExpenses returns the caller's most frequent "category + account"
// pairs of the last FrequentWindowDays days (see the rules above); never nil.
// Allowed to those who record transactions (owner, adult, proxy) and a child
// (its own wallet); a viewer is ErrForbidden. It writes nothing.
func (s *Service) FrequentExpenses(ctx context.Context, userID, householdID int64) ([]FrequentExpense, error) {
	out := []FrequentExpense{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		var wallet *int64
		if m.IsChild() {
			wallet = &m.ID // only its own wallet (RLS agrees)
		}
		now := s.now()
		rows, err := tx.Raw.Query(ctx, frequentSQL, householdID, m.ID, now.AddDate(0, 0, -FrequentWindowDays), now,
			SystemKeySecret, wallet, FrequentMinCount, FrequentMaxItems)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f FrequentExpense
			if err := rows.Scan(&f.CategoryID, &f.AccountID, &f.Count); err != nil {
				return err
			}
			out = append(out, f)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
