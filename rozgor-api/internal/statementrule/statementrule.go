// Package statementrule stores the note rules of the expert mode's bank
// statement tool (migrations/0019_statement_rules.sql): "an outgoing
// (incoming) row whose note is X becomes category Y", or "a transfer with
// account Z". The web client applies them to the statements it reads; the
// server only stores and validates them. A statement never reaches the
// server, nothing here matches notes, and a rule never writes a transaction
// nor touches postings: it is configuration, not money — which is why it is
// not part of internal/ledger.
//
// Roles (docs/openapi.yaml, the role table): reading and writing — owner and
// adult (access.StatementRules); proxy, viewer and child — 403. Every id is
// resolved inside the household, and row-level security is the second line.
//
// A rule's text is a fragment of a bank note: it is never logged and never
// put into an error.
package statementrule

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// perm is the contract's row for the rules: owner and adult, reading too.
const perm = access.StatementRules

// Kinds (StatementRuleKind): the direction of the statement row, and the
// kind of a category rule's category.
const (
	KindExpense = "expense"
	KindIncome  = "income"
)

// Matches (StatementRuleMatch).
const (
	MatchExact    = "exact"
	MatchContains = "contains"
)

// Bounds of a rule's text, in characters of its stored form.
const (
	MaxTextRunes = 200
	// MinContainsRunes: a shorter contains-text would match almost every note.
	MinContainsRunes = 3
)

// Rule is the contract's StatementRule schema.
type Rule struct {
	ID                int64     `json:"id"`
	Kind              string    `json:"kind"`
	Match             string    `json:"match"`
	Text              string    `json:"text"`
	AccountID         *int64    `json:"accountId"`
	CategoryID        *int64    `json:"categoryId"`
	TransferAccountID *int64    `json:"transferAccountId"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// Input is a rule to save (StatementRuleInput); null and absent are the same.
type Input struct {
	Kind              *string `json:"kind"`
	Match             *string `json:"match"`
	Text              *string `json:"text"`
	AccountID         *int64  `json:"accountId"`
	CategoryID        *int64  `json:"categoryId"`
	TransferAccountID *int64  `json:"transferAccountId"`
}

// Patch changes a rule (StatementRuleUpdate): an absent field is unchanged;
// the ids also take null. The kind never changes.
type Patch struct {
	Match             *string               `json:"match"`
	Text              *string               `json:"text"`
	AccountID         httpx.Optional[int64] `json:"accountId"`
	CategoryID        httpx.Optional[int64] `json:"categoryId"`
	TransferAccountID httpx.Optional[int64] `json:"transferAccountId"`
}

// Empty reports whether the patch names no field.
func (p Patch) Empty() bool {
	return p.Match == nil && p.Text == nil && !p.AccountID.Set && !p.CategoryID.Set && !p.TransferAccountID.Set
}

// Service implements the rules on top of the store.
type Service struct {
	Store *store.Store
}

func (s *Service) withUser(ctx context.Context, userID int64, fn func(tx *store.Tx) error) error {
	return access.Classify(ctx, s.Store.WithUser(ctx, userID, fn))
}

// ── Reading ─────────────────────────────────────────────────────────────────

const columns = `id, kind, match, text, account_id, category_id, transfer_account_id, created_at, updated_at`

func (r *Rule) dest() []any {
	return []any{&r.ID, &r.Kind, &r.Match, &r.Text, &r.AccountID, &r.CategoryID, &r.TransferAccountID, &r.CreatedAt, &r.UpdatedAt}
}

// scanOne reads the single rule of a RETURNING or a lookup (access.ErrNotFound
// when there is none).
func scanOne(row pgx.Row) (Rule, error) {
	var r Rule
	err := row.Scan(r.dest()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Rule{}, access.ErrNotFound
	}
	r.CreatedAt, r.UpdatedAt = r.CreatedAt.UTC(), r.UpdatedAt.UTC()
	return r, err
}

func get(ctx context.Context, tx *store.Tx, householdID, id int64) (Rule, error) {
	return scanOne(tx.Raw.QueryRow(ctx, `SELECT `+columns+` FROM statement_rules WHERE id = $1 AND household_id = $2`, id, householdID))
}

// List returns every rule of the household in id order, also those whose
// category or account was archived since (the client shows them as invalid).
func (s *Service) List(ctx context.Context, userID, householdID int64) ([]Rule, error) {
	out := []Rule{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, perm); err != nil {
			return err
		}
		rows, err := tx.Raw.Query(ctx, `SELECT `+columns+` FROM statement_rules WHERE household_id = $1 ORDER BY id`, householdID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r Rule
			if err := rows.Scan(r.dest()...); err != nil {
				return err
			}
			r.CreatedAt, r.UpdatedAt = r.CreatedAt.UTC(), r.UpdatedAt.UTC()
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// ── Validation ──────────────────────────────────────────────────────────────

// draft is a rule while a write is validated: its text is the stored form.
type draft struct {
	kind, match, text                 string
	accountID, categoryID, transferID *int64
}

// ruleAudit is the audit form of a rule: its scope and target. The text is
// left out (a fragment of a bank note, like a checkpoint's note); the entry's
// entity id names the rule.
type ruleAudit struct {
	Kind              string `json:"kind"`
	Match             string `json:"match"`
	AccountID         *int64 `json:"accountId"`
	CategoryID        *int64 `json:"categoryId"`
	TransferAccountID *int64 `json:"transferAccountId"`
}

func (r Rule) audit() ruleAudit {
	return ruleAudit{Kind: r.Kind, Match: r.Match, AccountID: r.AccountID, CategoryID: r.CategoryID, TransferAccountID: r.TransferAccountID}
}

func draftOf(r Rule) draft {
	return draft{kind: r.Kind, match: r.Match, text: r.Text, accountID: r.AccountID, categoryID: r.CategoryID, transferID: r.TransferAccountID}
}

func (d draft) equal(e draft) bool {
	same := func(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }
	return d.kind == e.kind && d.match == e.match && d.text == e.text &&
		same(d.accountID, e.accountID) && same(d.categoryID, e.categoryID) && same(d.transferID, e.transferID)
}

// textKey is the uniqueness key of a stored text: its lower-case form. Go
// computes it with the simple Unicode case mapping, one rune for one (the key
// is as long as the text — the table checks it), so it does not depend on the
// database's locale.
func textKey(text string) string { return strings.Map(unicode.ToLower, text) }

// enum returns v when it is one of allowed; a missing value is required, any
// other invalid (and "" is returned).
func enum(f access.Fields, field string, v *string, allowed ...string) string {
	switch {
	case v == nil:
		f.Set(field, httpx.ReasonRequired)
	case !contains(allowed, *v):
		f.Set(field, httpx.ReasonInvalid)
	default:
		return *v
	}
	return ""
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// cleanText is the stored form of a rule's text: trimmed, each run of white
// space inside it (Unicode spaces, tabs and line breaks too) one space. In the
// contract's order: nothing left — required; more than MaxTextRunes — too
// long; a control character left — invalid. A failed text is returned as "".
func cleanText(f access.Fields, s string) string {
	clean := strings.Join(strings.Fields(s), " ")
	switch n := utf8.RuneCountInString(clean); {
	case n == 0:
		f.Set("text", httpx.ReasonRequired)
	case n > MaxTextRunes:
		f.Set("text", httpx.ReasonTooLong)
	case httpx.HasControl(clean):
		f.Set("text", httpx.ReasonInvalid)
	default:
		return clean
	}
	return ""
}

// checkShort: a contains-text shorter than MinContainsRunes is too short
// (after the text's own reasons).
func checkShort(f access.Fields, d draft) {
	if d.match == MatchContains && d.text != "" && utf8.RuneCountInString(d.text) < MinContainsRunes {
		f.Set("text", httpx.ReasonTooShort)
	}
}

func account(ctx context.Context, tx *store.Tx, householdID, id int64) (*db.GetAccountRefRow, error) {
	a, err := tx.GetAccountRef(ctx, db.GetAccountRefParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// resolve checks the whole rule d against the household, in the order of
// the contract: every field reason (f holds those of the plain fields
// already) as one 422 validation_failed — another household's id is
// not_found, like an unknown one; then an archived category or account
// (422 archived: categoryId, accountId, transferAccountId, the first of
// them); then a transfer between currencies (422 currency_mismatch).
func resolve(ctx context.Context, tx *store.Tx, householdID int64, d draft, f access.Fields) error {
	switch {
	case d.categoryID == nil && d.transferID == nil:
		f.Set("categoryId", httpx.ReasonRequired)
	case d.categoryID != nil && d.transferID != nil:
		f.Set("transferAccountId", access.ReasonNotAllowed)
	}
	archived := ""
	if d.categoryID != nil {
		c, err := tx.GetCategory(ctx, db.GetCategoryParams{ID: *d.categoryID, HouseholdID: householdID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			f.Set("categoryId", access.ReasonNotFound)
		case err != nil:
			return err
		case d.kind != "" && c.Kind != d.kind, c.SystemKey != nil && *c.SystemKey == ledger.SystemKeySecret:
			f.Set("categoryId", httpx.ReasonInvalid)
		case c.ArchivedAt != nil:
			archived = "categoryId"
		}
	}
	// The other side of a transfer is the account whose statement it is.
	transfer := d.transferID != nil && d.categoryID == nil
	var from, to *db.GetAccountRefRow
	var err error
	if d.accountID != nil {
		if from, err = account(ctx, tx, householdID, *d.accountID); err != nil {
			return err
		}
		if from == nil {
			f.Set("accountId", access.ReasonNotFound)
		}
	} else if transfer {
		f.Set("accountId", httpx.ReasonRequired)
	}
	if transfer {
		if to, err = account(ctx, tx, householdID, *d.transferID); err != nil {
			return err
		}
		switch {
		case to == nil:
			f.Set("transferAccountId", access.ReasonNotFound)
		case d.accountID != nil && *d.accountID == to.ID:
			f.Set("transferAccountId", httpx.ReasonInvalid)
		}
	}
	if err := f.Err(); err != nil {
		return err
	}
	switch {
	case archived != "":
		return access.Archived(archived)
	case from != nil && from.ArchivedAt != nil:
		return access.Archived("accountId")
	case to != nil && to.ArchivedAt != nil:
		return access.Archived("transferAccountId")
	case from != nil && to != nil && from.Currency != to.Currency:
		return access.ErrCurrencyMismatch
	}
	return nil
}

// find returns the household's rule with d's key other than except (0: any):
// the same account scope (NULL is one value), kind, match and text ignoring
// letter case. access.ErrNotFound when there is none.
func find(ctx context.Context, tx *store.Tx, householdID int64, d draft, except int64) (Rule, error) {
	return scanOne(tx.Raw.QueryRow(ctx, `SELECT `+columns+` FROM statement_rules
		WHERE household_id = $1 AND account_id IS NOT DISTINCT FROM $2 AND kind = $3 AND match = $4 AND text_key = $5 AND id <> $6`,
		householdID, d.accountID, d.kind, d.match, textKey(d.text), except))
}

// ── Writing ─────────────────────────────────────────────────────────────────
//
// Every write takes the household's rules lock (access.LimitStatementRules)
// before it reads what it changes: saves, edits and deletions of one
// household's rules run one at a time, so the upsert key, the limit and an
// edit's collision check see each other's committed result. The unique index
// is the database's own guarantee of the key.

// Save stores a rule (owner, adult). When the household has a rule with the
// same key (account scope, kind, match, text ignoring letter case and
// redundant white space) its target is replaced and it is returned with
// created false — its text keeps the stored form; otherwise a new rule,
// created true. A repeated request therefore never makes a second rule. At
// most access.LimitStatementRules per household; replacing a target does not
// count.
func (s *Service) Save(ctx context.Context, userID, householdID int64, in Input) (out Rule, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, perm)
		if err != nil {
			return err
		}
		f := access.Fields{}
		d := draft{accountID: in.AccountID, categoryID: in.CategoryID, transferID: in.TransferAccountID}
		d.kind = enum(f, "kind", in.Kind, KindExpense, KindIncome)
		d.match = enum(f, "match", in.Match, MatchExact, MatchContains)
		if in.Text == nil {
			f.Set("text", httpx.ReasonRequired)
		} else {
			d.text = cleanText(f, *in.Text)
		}
		checkShort(f, d)
		if err := resolve(ctx, tx, householdID, d, f); err != nil {
			return err
		}
		if err := access.Lock(ctx, tx, householdID, access.LimitStatementRules); err != nil {
			return err
		}
		cur, err := find(ctx, tx, householdID, d, 0)
		if err == nil {
			// The updated_at trigger stamps the save even when the target is the same.
			out, err = scanOne(tx.Raw.QueryRow(ctx, `UPDATE statement_rules SET category_id = $3, transfer_account_id = $4
				WHERE id = $1 AND household_id = $2 RETURNING `+columns, cur.ID, householdID, d.categoryID, d.transferID))
			if err != nil || draftOf(out).equal(draftOf(cur)) {
				return err
			}
			return ledger.Audit(ctx, tx, householdID, m.ID, "statement_rule.update", cur.ID, cur.audit(), out.audit())
		}
		if !errors.Is(err, access.ErrNotFound) {
			return err
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitStatementRules); err != nil {
			return err
		}
		out, err = scanOne(tx.Raw.QueryRow(ctx, `INSERT INTO statement_rules
				(household_id, account_id, kind, match, text, text_key, category_id, transfer_account_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING `+columns,
			householdID, d.accountID, d.kind, d.match, d.text, textKey(d.text), d.categoryID, d.transferID, m.ID))
		if err != nil {
			return err
		}
		created = true
		return ledger.Audit(ctx, tx, householdID, m.ID, "statement_rule.create", out.ID, nil, out.audit())
	})
	if err != nil {
		return Rule{}, false, err
	}
	return out, created, nil
}

// Update changes a rule (owner, adult): the fields given replace the stored
// ones and the whole result is validated as Save validates it — the
// unchanged fields too, so a rule whose target was archived meanwhile cannot
// have only its text changed. A number in categoryId makes it a category
// rule (the transfer account is cleared), one in transferAccountId a transfer
// rule; both — transferAccountId not_allowed; no target left — categoryId
// required. accountId null widens the rule to every account. When the result
// has another rule's key: *access.RuleExistsError, nothing written. A patch
// that changes nothing writes nothing.
func (s *Service) Update(ctx context.Context, userID, householdID, id int64, p Patch) (Rule, error) {
	var out Rule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, perm)
		if err != nil {
			return err
		}
		if err := access.Lock(ctx, tx, householdID, access.LimitStatementRules); err != nil {
			return err
		}
		cur, err := get(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		f := access.Fields{}
		d := draftOf(cur)
		if p.Match != nil {
			d.match = enum(f, "match", p.Match, MatchExact, MatchContains)
		}
		if p.Text != nil {
			d.text = cleanText(f, *p.Text)
		}
		checkShort(f, d)
		if p.AccountID.Set {
			d.accountID = p.AccountID.Ptr()
		}
		if p.CategoryID.Set {
			d.categoryID = p.CategoryID.Ptr()
		}
		if p.TransferAccountID.Set {
			d.transferID = p.TransferAccountID.Ptr()
		}
		// A new target of one kind replaces the other kind's; both given is
		// left for resolve to refuse.
		switch toCategory, toTransfer := p.CategoryID.Ptr() != nil, p.TransferAccountID.Ptr() != nil; {
		case toCategory && !toTransfer:
			d.transferID = nil
		case toTransfer && !toCategory:
			d.categoryID = nil
		}
		if err := resolve(ctx, tx, householdID, d, f); err != nil {
			return err
		}
		other, err := find(ctx, tx, householdID, d, id)
		switch {
		case err == nil:
			return &access.RuleExistsError{RuleID: other.ID}
		case !errors.Is(err, access.ErrNotFound):
			return err
		}
		if d.equal(draftOf(cur)) {
			out = cur
			return nil
		}
		out, err = scanOne(tx.Raw.QueryRow(ctx, `UPDATE statement_rules
			SET match = $3, text = $4, text_key = $5, account_id = $6, category_id = $7, transfer_account_id = $8
			WHERE id = $1 AND household_id = $2 RETURNING `+columns,
			id, householdID, d.match, d.text, textKey(d.text), d.accountID, d.categoryID, d.transferID))
		if err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "statement_rule.update", id, cur.audit(), out.audit())
	})
	return out, err
}

// Delete removes a rule (owner, adult). Nothing else changes: the
// transactions it once suggested are not its.
func (s *Service) Delete(ctx context.Context, userID, householdID, id int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, perm)
		if err != nil {
			return err
		}
		if err := access.Lock(ctx, tx, householdID, access.LimitStatementRules); err != nil {
			return err
		}
		cur, err := get(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		if _, err := tx.Raw.Exec(ctx, `DELETE FROM statement_rules WHERE id = $1 AND household_id = $2`, id, householdID); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "statement_rule.delete", id, cur.audit(), nil)
	})
}
