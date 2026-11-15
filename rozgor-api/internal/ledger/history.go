package ledger

import (
	"context"
	"encoding/base64"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Page limits of the history.
const (
	DefaultPageSize = 50
	MaxPageSize     = 100
	maxQueryRunes   = 100
)

// Filter selects history rows; zero values mean "no filter".
type Filter struct {
	From       *time.Time // inclusive
	To         *time.Time // exclusive
	Type       string
	AccountID  int64 // source or destination
	CategoryID int64 // the category and its children
	MemberID   int64
	DebtID     int64 // the movements of a debt
	AwaitingMe bool  // only transactions pending the caller's confirmation
	// RejectedMine: only transactions the caller recorded whose confirmation was rejected.
	RejectedMine bool
	RelatedID    int64 // transactions linked to this one (a transfer's fee)
	// UtilityServiceID: payments of a utility service; RecurringRuleID: the
	// transactions recorded for a recurring rule.
	UtilityServiceID int64
	RecurringRuleID  int64
	// UtilityPeriod (internal; not an API parameter): payments for the bill
	// of that month (its first day), whatever day they were paid on.
	UtilityPeriod *time.Time
	Q             string // substring of the note, case-insensitive
	Limit         int    // 0: DefaultPageSize
	Cursor        string // NextCursor of the previous page
}

// Page is one page of history; NextCursor is nil on the last page.
type Page struct {
	Items      []Transaction `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}

// The cursor is the (occurred_at, id) of the last row of the page, opaque to
// clients: base64url("<unix microseconds>.<id>").
func encodeCursor(at time.Time, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + "." + strconv.FormatInt(id, 10)))
}

func decodeCursor(s string) (time.Time, int64, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, 0, false
	}
	us, ids, ok := strings.Cut(string(b), ".")
	if !ok {
		return time.Time{}, 0, false
	}
	micros, err1 := strconv.ParseInt(us, 10, 64)
	id, err2 := strconv.ParseInt(ids, 10, 64)
	if err1 != nil || err2 != nil || id <= 0 {
		return time.Time{}, 0, false
	}
	return time.UnixMicro(micros).UTC(), id, true
}

// escapeLike makes s a literal ILIKE pattern fragment (backslash is the escape).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ListTransactions returns history newest first, ordered by (occurredAt, id)
// descending, with keyset pagination.
func (s *Service) ListTransactions(ctx context.Context, userID, householdID int64, f Filter) (Page, error) {
	fields := access.Fields{}
	p := db.ListTransactionsParams{HouseholdID: householdID, FromAt: f.From, ToAt: f.To}
	limit := f.Limit
	if limit == 0 {
		limit = DefaultPageSize
	}
	if limit < 1 || limit > MaxPageSize {
		fields.Set("limit", access.ReasonOutOfRange)
	}
	p.Lim = int32(limit + 1)
	switch f.Type {
	case "":
	case TypeExpense, TypeIncome, TypeTransfer, TypeOpening, TypeAdjustment, TypeDebtOut, TypeDebtIn, TypeDebtCharge, TypeDebtOpening:
		p.Type = &f.Type
	default:
		fields.Set("type", httpx.ReasonInvalid)
	}
	opt := func(v int64) *int64 {
		if v == 0 {
			return nil
		}
		return &v
	}
	p.AccountID, p.CategoryID, p.MemberID, p.DebtID = opt(f.AccountID), opt(f.CategoryID), opt(f.MemberID), opt(f.DebtID)
	p.RelatedID = opt(f.RelatedID)
	p.UtilityServiceID, p.RecurringRuleID = opt(f.UtilityServiceID), opt(f.RecurringRuleID)
	if f.UtilityPeriod != nil {
		pp := PeriodOf(*f.UtilityPeriod)
		p.UtilityPeriod = &pp
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		if httpx.HasControl(q) {
			fields.Set("q", httpx.ReasonInvalid)
		} else if utf8.RuneCountInString(q) > maxQueryRunes {
			fields.Set("q", httpx.ReasonTooLong)
		}
		q = escapeLike(q)
		p.Q = &q
	}
	if f.Cursor != "" {
		at, id, ok := decodeCursor(f.Cursor)
		if !ok {
			fields.Set("cursor", httpx.ReasonInvalid)
		}
		p.CursorAt, p.CursorID = &at, &id
	}
	if err := fields.Err(); err != nil {
		return Page{}, err
	}

	out := Page{Items: []Transaction{}}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet)
		if err != nil {
			return err
		}
		if m.IsChild() {
			p.WalletMemberID = &m.ID // only its own wallet (RLS agrees)
			if f.DebtID != 0 {
				return nil // debts are closed to a child: their history is empty
			}
		}
		if f.AwaitingMe {
			p.AwaitingMemberID = &m.ID
		}
		if f.RejectedMine {
			p.RejectedAuthorID = &m.ID
		}
		rows, err := tx.ListTransactions(ctx, p)
		if err != nil {
			return err
		}
		more := len(rows) > limit
		if more {
			rows = rows[:limit]
		}
		for _, r := range rows {
			out.Items = append(out.Items, forMember(m, transactionFrom(r)))
		}
		if more {
			last := rows[len(rows)-1]
			c := encodeCursor(last.OccurredAt, last.ID)
			out.NextCursor = &c
		}
		return nil
	})
	return out, err
}

// Summary is the contract's Summary schema.
type Summary struct {
	Totals     []CurrencyTotal `json:"totals"`
	ByCategory []CategoryTotal `json:"byCategory"`
	ByMember   []MemberTotal   `json:"byMember"`
}

// CurrencyTotal is expense and income of one currency.
type CurrencyTotal struct {
	Currency     string `json:"currency"`
	ExpenseMinor int64  `json:"expenseMinor"`
	IncomeMinor  int64  `json:"incomeMinor"`
}

// CategoryTotal is the positive total of one category in one currency.
type CategoryTotal struct {
	CategoryID  int64  `json:"categoryId"`
	Kind        string `json:"kind"`
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amountMinor"`
	Count       int    `json:"count"`
}

// MemberTotal is expense and income of one member in one currency.
type MemberTotal struct {
	MemberID     int64  `json:"memberId"`
	Currency     string `json:"currency"`
	ExpenseMinor int64  `json:"expenseMinor"`
	IncomeMinor  int64  `json:"incomeMinor"`
}

// Summary totals expense and income in [from, to) from the category postings,
// by the category's kind: expense and income transactions, and debt_charge
// (purchase on credit, write-off) under its category. Transfers, opening,
// adjustment, debt_out, debt_in and debt_opening are neither and are not included.
func (s *Service) Summary(ctx context.Context, userID, householdID int64, from, to time.Time) (Summary, error) {
	if !from.Before(to) {
		return Summary{}, access.Invalid("to", httpx.ReasonInvalid)
	}
	out := Summary{Totals: []CurrencyTotal{}, ByCategory: []CategoryTotal{}, ByMember: []MemberTotal{}}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet)
		if err != nil {
			return err
		}
		var wallet *int64
		if m.IsChild() {
			wallet = &m.ID // a child's summary covers its own wallet only
		}
		cats, err := tx.SummaryByCategory(ctx, db.SummaryByCategoryParams{HouseholdID: householdID, FromAt: from, ToAt: to, WalletMemberID: wallet})
		if err != nil {
			return err
		}
		for _, c := range cats {
			out.ByCategory = append(out.ByCategory, CategoryTotal{
				CategoryID: c.CategoryID, Kind: c.Kind, Currency: c.Currency, AmountMinor: c.TotalMinor, Count: int(c.TxCount),
			})
		}
		members, err := tx.SummaryByMember(ctx, db.SummaryByMemberParams{HouseholdID: householdID, FromAt: from, ToAt: to, WalletMemberID: wallet})
		if err != nil {
			return err
		}
		idx := map[string]int{}
		for _, r := range members {
			out.ByMember = append(out.ByMember, MemberTotal{
				MemberID: r.MemberID, Currency: r.Currency, ExpenseMinor: r.ExpenseMinor, IncomeMinor: r.IncomeMinor,
			})
			i, ok := idx[r.Currency]
			if !ok {
				i = len(out.Totals)
				idx[r.Currency] = i
				out.Totals = append(out.Totals, CurrencyTotal{Currency: r.Currency})
			}
			out.Totals[i].ExpenseMinor += r.ExpenseMinor
			out.Totals[i].IncomeMinor += r.IncomeMinor
		}
		slices.SortFunc(out.Totals, func(a, b CurrencyTotal) int { return strings.Compare(a.Currency, b.Currency) })
		return nil
	})
	return out, err
}
