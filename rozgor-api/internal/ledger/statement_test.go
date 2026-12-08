package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

func (f *fx) statementAs(user, account int64, from, to time.Time) (ledger.AccountStatement, error) {
	return f.svc.Statement(context.Background(), user, f.hh, account, from, to)
}

func (f *fx) statement(account int64, from, to time.Time) ledger.AccountStatement {
	f.t.Helper()
	s, err := f.statementAs(f.user, account, from, to)
	if err != nil {
		f.t.Fatalf("statement of %d: %v", account, err)
	}
	// Every statement: the running balance adds up, and closing is the
	// last line's balance (opening without lines).
	bal := s.OpeningBalanceMinor
	for i, l := range s.Lines {
		bal += l.AmountMinor
		if l.BalanceMinor != bal {
			f.t.Fatalf("line %d: balance %d, want %d (%+v)", i, l.BalanceMinor, bal, s)
		}
		if i > 0 {
			p := s.Lines[i-1]
			if l.OccurredAt.Before(p.OccurredAt) || (l.OccurredAt.Equal(p.OccurredAt) && l.TransactionID < p.TransactionID) {
				f.t.Fatalf("lines out of order at %d: %+v", i, s.Lines)
			}
		}
		if l.OccurredAt.Location() != time.UTC {
			f.t.Fatalf("line %d not in UTC: %v", i, l.OccurredAt)
		}
		if l.OccurredAt.Before(from) || !l.OccurredAt.Before(to) {
			f.t.Fatalf("line outside [%v, %v): %+v", from, to, l)
		}
	}
	if s.ClosingBalanceMinor != bal || s.AccountID != account || !s.From.Equal(from) || !s.To.Equal(to) {
		f.t.Fatalf("statement: closing %d, want %d: %+v", s.ClosingBalanceMinor, bal, s)
	}
	return s
}

type line struct {
	id     int64
	amount int64
}

func expectLines(t *testing.T, what string, s ledger.AccountStatement, want ...line) {
	t.Helper()
	if len(s.Lines) != len(want) {
		t.Fatalf("%s: %d lines, want %d: %+v", what, len(s.Lines), len(want), s.Lines)
	}
	for i, w := range want {
		if l := s.Lines[i]; l.TransactionID != w.id || l.AmountMinor != w.amount {
			t.Fatalf("%s: line %d is %+v, want %+v (all: %+v)", what, i, l, w, s.Lines)
		}
	}
}

func TestStatement(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	day := func(d int) time.Time { return now.AddDate(0, 0, d) }
	at := func(d int) *time.Time { v := day(d); return &v }

	acc := f.account("Karta", "card", "UZS", 500_000) // its opening is now
	f.fund(f.cash, 1_000_000)
	income := f.create(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 200_000, AccountID: acc.ID, CategoryID: f.cats["salary"], OccurredAt: at(-10)})
	spent := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 50_000, AccountID: acc.ID, CategoryID: f.cats["food"], OccurredAt: at(-8)})
	out := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 30_000, AccountID: acc.ID, ToAccountID: f.cash, FeeMinor: 1_000, OccurredAt: at(-6)})
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", out.ID)
	in := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 70_000, AccountID: f.cash, ToAccountID: acc.ID, OccurredAt: at(-5)})
	until := localDay(10)
	secret := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 9_000, AccountID: acc.ID, CategoryID: f.cats["gifts"], OccurredAt: at(-4), SecretUntil: &until})
	// Recorded last, dated between the first two.
	backdated := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5_000, AccountID: acc.ID, CategoryID: f.cats["food"], OccurredAt: at(-9)})
	_, adj, err := f.svc.AdjustAccount(ctx, f.user, f.hh, acc.ID, f.balances()[acc.ID]+1_234, "")
	if err != nil {
		t.Fatal(err)
	}
	opening := scalar(t, f.st, "SELECT id FROM transactions WHERE account_id = $1 AND type = 'opening'", acc.ID)

	// Order by occurredAt (the backdated one in its place), then id (the
	// fee after its transfer, at the same time); both sides of transfers;
	// the sealed expense like any other line.
	s := f.statement(acc.ID, day(-11), day(-3))
	expectLines(t, "window", s,
		line{income.ID, 200_000}, line{backdated.ID, -5_000}, line{spent.ID, -50_000},
		line{out.ID, -30_000}, line{fee, -1_000}, line{in.ID, 70_000}, line{secret.ID, -9_000})
	if s.OpeningBalanceMinor != 0 || s.ClosingBalanceMinor != 175_000 || s.Currency != "UZS" {
		t.Fatalf("window: opening %d closing %d", s.OpeningBalanceMinor, s.ClosingBalanceMinor)
	}
	expectLines(t, "the other side", f.statement(f.cash, day(-11), day(-3)), line{out.ID, 30_000}, line{in.ID, -70_000})

	// A range that covers now and everything after: closing is the balance.
	full := f.statement(acc.ID, day(-30), now.Add(time.Hour))
	if got := f.balances()[acc.ID]; full.ClosingBalanceMinor != got || full.OpeningBalanceMinor != 0 {
		t.Fatalf("full: closing %d, balance %d", full.ClosingBalanceMinor, got)
	}
	if n := len(full.Lines); n != 9 || full.Lines[n-2].TransactionID != opening || full.Lines[n-1].TransactionID != adj.ID {
		t.Fatalf("full: %+v", full.Lines)
	}
	// Opening is what came before from.
	tail := f.statement(acc.ID, day(-7), now.Add(time.Hour))
	if tail.OpeningBalanceMinor != 145_000 || tail.ClosingBalanceMinor != full.ClosingBalanceMinor || tail.Lines[0].TransactionID != out.ID {
		t.Fatalf("tail: %+v", tail)
	}
	// Empty ranges: before everything, and after everything.
	if e := f.statement(acc.ID, day(-100), day(-90)); len(e.Lines) != 0 || e.OpeningBalanceMinor != 0 || e.ClosingBalanceMinor != 0 {
		t.Fatalf("empty past: %+v", e)
	}
	if e := f.statement(acc.ID, now.Add(time.Hour), now.Add(2*time.Hour)); len(e.Lines) != 0 || e.OpeningBalanceMinor != full.ClosingBalanceMinor {
		t.Fatalf("empty future: %+v", e)
	}

	// An archived account is readable.
	if _, err := f.svc.UpdateAccount(ctx, f.user, f.hh, acc.ID, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if a := f.statement(acc.ID, day(-30), now.Add(time.Hour)); a.ClosingBalanceMinor != full.ClosingBalanceMinor {
		t.Fatalf("archived: %+v", a)
	}

	// The range: from < to, at most MaxRangeDays, years 1900–2200.
	for name, c := range map[string]struct {
		from, to      time.Time
		field, reason string
	}{
		"empty":       {day(-1), day(-1), "to", "invalid"},
		"backwards":   {day(-1), day(-2), "to", "invalid"},
		"too long":    {day(-401), day(-1).Add(time.Second), "to", access.ReasonOutOfRange},
		"before 1900": {time.Date(1899, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(1899, 12, 2, 0, 0, 0, 0, time.UTC), "from", access.ReasonOutOfRange},
	} {
		_, err := f.statementAs(f.user, acc.ID, c.from, c.to)
		expectInvalid(t, name, err, c.field, c.reason)
	}
	f.statement(acc.ID, day(-401), day(-1)) // exactly 400 days
}

// Roles: read like the accounts (also viewer and proxy); a child is refused
// even for its own wallet; another household's account is not found.
func TestStatementRoles(t *testing.T) {
	f := newFixture(t, "UZS")
	from, to := time.Now().Add(-24*time.Hour), time.Now().Add(time.Hour)
	f.fund(f.cash, 1_000)
	for _, role := range []string{"adult", "proxy", "viewer"} {
		u := newUser(t, f.st)
		f.addMember(u, role)
		if s, err := f.statementAs(u, f.cash, from, to); err != nil || s.ClosingBalanceMinor != 1_000 {
			t.Fatalf("%s: %v %+v", role, err, s)
		}
	}
	kidUser := newUser(t, f.st)
	kid := f.addMember(kidUser, "child")
	wallet := f.ownedAccount("Hamyon", "UZS", &kid)
	if _, err := f.statementAs(kidUser, wallet.ID, from, to); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("child: %v", err)
	}
	other := newFixture(t, "UZS")
	if _, err := f.statementAs(f.user, other.cash, from, to); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("another household's account: %v", err)
	}
	if _, err := other.statementAs(f.user, other.cash, from, to); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("not a member: %v", err)
	}
	if _, err := f.statementAs(f.user, other.cash+1_000_000, from, to); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
	// The account is checked before the range: an unknown one is 404 whatever
	// the range.
	if _, err := f.statementAs(f.user, other.cash, to, from); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign account, bad range: %v", err)
	}
}

// More than MaxStatementLines lines is refused (the client narrows the
// range); exactly that many is answered.
func TestStatementLineCap(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	base := time.Now().UTC().AddDate(0, 0, -2).Truncate(time.Second)
	// Bulk rows straight in SQL (as the database's owner, not the app): one
	// expense of 1 a second, with its two postings. In two parts with
	// ANALYZE after each: planned for nearly empty tables, the commit checks
	// and the statement would read them in full row after row.
	insert := func(from, n int) {
		t.Helper()
		if _, err := f.st.Pool.Exec(ctx, `
			WITH t AS (
			  INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, category_id, member_id, created_by)
			  SELECT $1, 'expense', $2::timestamptz + g * interval '1 second', 1, 'UZS', $3, $4, $5, $5
			  FROM generate_series($6::int, $7::int) g
			  RETURNING id
			)
			INSERT INTO postings (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency)
			SELECT $1, id, 'account', $3, NULL, -1, 'UZS' FROM t
			UNION ALL
			SELECT $1, id, 'category', NULL, $4, 1, 'UZS' FROM t`,
			f.hh, base, f.cash, f.cats["food"], f.member, from, from+n-1); err != nil {
			t.Fatal(err)
		}
		if _, err := f.st.Pool.Exec(ctx, "ANALYZE transactions; ANALYZE postings"); err != nil {
			t.Fatal(err)
		}
	}
	insert(1, 500)
	insert(501, ledger.MaxStatementLines+1-500)
	s := f.statement(f.cash, base, base.Add(time.Duration(ledger.MaxStatementLines)*time.Second+time.Millisecond))
	if len(s.Lines) != ledger.MaxStatementLines || s.ClosingBalanceMinor != -ledger.MaxStatementLines {
		t.Fatalf("at the cap: %d lines, closing %d", len(s.Lines), s.ClosingBalanceMinor)
	}
	_, err := f.statementAs(f.user, f.cash, base, base.Add(3*time.Hour))
	expectInvalid(t, "over the cap", err, "to", access.ReasonOutOfRange)
}
