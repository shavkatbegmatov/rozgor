package ledger

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// ── Bank xabarining toifasi ─────────────────────────────────────────────────
//
// What a bank message's draft proposes for its merchant. It is only a
// proposal: the draft writes nothing, and the user sees the category (and
// where it came from) before «Saqlash». The first that answers wins:
//
//  1. phrase: the category taught for this very name (entry_aliases): somebody
//     chose it by hand for this shop and was told it is remembered;
//  2. rule: the household's «Izoh qoidalari» (statement_rules), made in the
//     bank statement tool. The same rule gives the same answer here: the key,
//     the match and the precedence are those of the web's
//     features/expert/tools/statement/rules.ts — exact before contains, a rule
//     of this account before one of any account, the longer key, the lower id —
//     and a rule whose target cannot be chosen now is passed over;
//  3. history: the category most of the household's entries with this very note
//     have (a saved draft's note is the merchant; so is an imported statement
//     row's). At least merchantHistoryMin of them in merchantHistoryDays and
//     more than half of all, so a payment service used for everything (Click,
//     Payme) proposes nothing. The catch-all categories say nothing either:
//     they count as entries, but are never proposed.
//
// A rule may say the row is a transfer with another account. A draft never
// becomes a transfer by itself: money would move between accounts on the word
// of a rule. It only names the account (RuleTransferAccountID), the client
// says so before saving, and history — which would propose an expense category
// for it — is not asked.
//
// A sealed secret expense cannot leak: its stored note is empty and its
// category is the system one, which is never proposed. A child gets none of
// the three; the rules are the owner's and adults' own (the others may not
// read them: the same check here as in statementrule, and row-level security).

// Where a bank draft's category came from (BankDraft.categorySource).
const (
	CategorySourcePhrase  = "phrase"
	CategorySourceRule    = "rule"
	CategorySourceHistory = "history"
)

const (
	merchantHistoryDays = 180
	merchantHistoryMin  = 2
	// containsKeyMin: a shorter contains-key would match almost every note
	// (CONTAINS_MIN in the web's rules.ts).
	containsKeyMin = 3
)

// neverSuggested are the system keys of the categories history never proposes.
var neverSuggested = []string{SystemKeySecret, "other_expense", "other_income"}

// ── The key of a note ───────────────────────────────────────────────────────

// jsSpace is what \s matches in the web's regular expressions.
const jsSpace = `\t\n\v\f\r \x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	keyApostrophes = regexp.MustCompile("[ʻʼ‘’`ʹ']")
	keySeparators  = regexp.MustCompile(`[` + jsSpace + `]+[-–—|/][` + jsSpace + `]+|[` + jsSpace + `]*[·•][` + jsSpace + `]*|[` + jsSpace + `]*\([` + jsSpace + `]*|[` + jsSpace + `]*\)[` + jsSpace + `]*`)
	keySpaces      = regexp.MustCompile(`[` + jsSpace + `]+`)
	keyEdges       = regexp.MustCompile(`^[` + jsSpace + `·]+|[` + jsSpace + `·:*]+$`)
	keyDigits      = regexp.MustCompile(`[\d*#№]+`)
)

// noteKey is the web's noteKey (features/expert/tools/statement/suggest.ts):
// lower case, one kind of apostrophe, separator and space, no digits or
// number signs. testdata/notekeys.json holds the pairs both sides are tested
// with.
func noteKey(s string) string {
	s = keyApostrophes.ReplaceAllString(strings.ToLower(s), "'")
	s = keySeparators.ReplaceAllString(s, " · ")
	s = keySpaces.ReplaceAllString(s, " ")
	s = strings.Trim(keyEdges.ReplaceAllString(s, ""), " ")
	s = keyDigits.ReplaceAllString(s, " ")
	return strings.Trim(keySpaces.ReplaceAllString(s, " "), " ")
}

// wholeKey is noteKey without punctuation at the ends: the parser takes it off
// a merchant (cleanMerchant), a statement keeps it, and it must not make an
// exact rule miss.
func wholeKey(key string) string { return strings.Trim(key, " .,;:-–—_\"«»·") }

// ── The rules ───────────────────────────────────────────────────────────────

type noteRule struct {
	id                int64
	kind              string // TypeExpense or TypeIncome
	exact             bool
	key               string
	size              int // characters of key
	accountID         *int64
	categoryID        *int64
	transferAccountID *int64
}

// noteRules are the household's rules whose target may be chosen now, read
// once for all the messages of a request, when the first merchant asks.
type noteRules struct {
	read bool
	list []noteRule
}

// The target is checked as the web checks it (usableFor): a category of the
// rule's kind, not archived, not the secret one; a partner account that is
// active and in the currency of the rule's own account.
const noteRulesSQL = `
SELECT r.id, r.kind, r.match = 'exact', r.text, r.account_id, r.category_id, r.transfer_account_id
FROM statement_rules r
LEFT JOIN categories c ON c.id = r.category_id AND c.household_id = r.household_id
LEFT JOIN accounts a ON a.id = r.account_id AND a.household_id = r.household_id
LEFT JOIN accounts p ON p.id = r.transfer_account_id AND p.household_id = r.household_id
WHERE r.household_id = $1
  AND ((c.kind = r.kind AND c.archived_at IS NULL AND c.system_key IS DISTINCT FROM $2)
    OR (p.archived_at IS NULL AND p.currency = a.currency AND p.id <> a.id))`

func (r *noteRules) load(ctx context.Context, tx *store.Tx, householdID int64) error {
	if r.read {
		return nil
	}
	rows, err := tx.Raw.Query(ctx, noteRulesSQL, householdID, SystemKeySecret)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (noteRule, error) {
		var n noteRule
		var text string
		err := row.Scan(&n.id, &n.kind, &n.exact, &text, &n.accountID, &n.categoryID, &n.transferAccountID)
		n.key = noteKey(text)
		n.size = utf8.RuneCountInString(n.key)
		return n, err
	})
	if err != nil {
		return err
	}
	r.list, r.read = list, true
	return nil
}

// pick is the rule that wins a message of this kind and merchant on account
// (nil: unknown — only the rules of any account speak then); nil: none.
func (r *noteRules) pick(kind, merchant string, account *int64) *noteRule {
	key := noteKey(merchant)
	whole := wholeKey(key)
	if whole == "" {
		return nil
	}
	var best *noteRule
	for i := range r.list {
		n := &r.list[i]
		if n.kind != kind || (n.accountID != nil && (account == nil || *n.accountID != *account)) {
			continue
		}
		if n.exact {
			if wholeKey(n.key) != whole {
				continue
			}
		} else if n.size < containsKeyMin || !strings.Contains(key, n.key) {
			continue
		}
		if best == nil || compareRules(n, best) < 0 {
			best = n
		}
	}
	return best
}

// compareRules is negative when a wins over b; both fit the same message.
func compareRules(a, b *noteRule) int {
	first := func(yes bool) int {
		if yes {
			return 0
		}
		return 1
	}
	return cmp.Or(
		cmp.Compare(first(a.exact), first(b.exact)),
		cmp.Compare(first(a.accountID != nil), first(b.accountID != nil)),
		cmp.Compare(b.size, a.size),
		cmp.Compare(a.id, b.id),
	)
}

// ── The history ─────────────────────────────────────────────────────────────

// The range on occurred_at is served by transactions_history_idx; related_id:
// a transfer's fee or an expense's cashback has its own category.
const merchantHistorySQL = `
WITH uses AS (
  SELECT category_id, count(*) AS n
  FROM transactions
  WHERE household_id = $1 AND type = $2 AND note = $3
    AND occurred_at >= $4 AND occurred_at <= $5 AND related_id IS NULL
  GROUP BY category_id
)
SELECT u.category_id
FROM uses u
JOIN categories c ON c.id = u.category_id AND c.household_id = $1
WHERE u.n >= $6 AND 2 * u.n > (SELECT sum(n) FROM uses)
  AND c.archived_at IS NULL AND coalesce(c.system_key, '') <> ALL ($7::text[])`

// merchantHistory is the category of most entries with this note, 0 when
// there is none to propose.
func (s *Service) merchantHistory(ctx context.Context, tx *store.Tx, householdID int64, kind, merchant string) (int64, error) {
	now := s.now()
	var id int64
	err := tx.Raw.QueryRow(ctx, merchantHistorySQL, householdID, kind, merchant,
		now.AddDate(0, 0, -merchantHistoryDays), now, merchantHistoryMin, neverSuggested).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// ── The proposal ────────────────────────────────────────────────────────────

// suggestCategory fills d's category, its source and the transfer a rule
// names (the rules above); d has its type, account and merchant already.
func (s *Service) suggestCategory(ctx context.Context, tx *store.Tx, m access.Membership, d *BankDraft, rules *noteRules) error {
	if d.Merchant == nil || m.IsChild() {
		return nil
	}
	set := func(id int64, source string) {
		if id != 0 {
			d.CategoryID, d.CategorySource = &id, &source
		}
	}
	if phrase, reason := AliasPhrase(*d.Merchant); reason == "" {
		id, err := LearnedCategory(ctx, tx, m.HouseholdID, phrase, d.Type)
		if err != nil {
			return err
		}
		set(id, CategorySourcePhrase)
	}
	if m.Can(access.StatementRules) {
		if err := rules.load(ctx, tx, m.HouseholdID); err != nil {
			return err
		}
		if r := rules.pick(d.Type, *d.Merchant, d.AccountID); r != nil {
			if r.transferAccountID != nil {
				d.RuleTransferAccountID = r.transferAccountID
				return nil
			}
			if d.CategoryID == nil {
				set(*r.categoryID, CategorySourceRule)
			}
		}
	}
	if d.CategoryID != nil {
		return nil
	}
	id, err := s.merchantHistory(ctx, tx, m.HouseholdID, d.Type, *d.Merchant)
	if err != nil {
		return err
	}
	set(id, CategorySourceHistory)
	return nil
}
