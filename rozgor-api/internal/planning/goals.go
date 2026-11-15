package planning

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Goal is the contract's Goal schema. Progress is the linked account's
// balance: money reaches a goal by an ordinary transfer to that account.
type Goal struct {
	ID          int64   `json:"id"`
	Title       string  `json:"title"`
	Icon        string  `json:"icon"`
	TargetMinor int64   `json:"targetMinor"`
	Currency    string  `json:"currency"`
	AccountID   int64   `json:"accountId"`
	MemberID    *int64  `json:"memberId"`
	TargetOn    *string `json:"targetOn"`
	// SavedMinor is the account's balance, 0 when it is negative.
	SavedMinor int64 `json:"savedMinor"`
	// Percent is floor(saved × 100 / target), at most 100.
	Percent int `json:"percent"`
	// MonthlyNeededMinor: with a target date and not yet achieved, what to
	// add per month: ceil(remaining ÷ whole months left), at least one month.
	MonthlyNeededMinor *int64    `json:"monthlyNeededMinor"`
	Achieved           bool      `json:"achieved"`
	Archived           bool      `json:"archived"`
	CreatedAt          time.Time `json:"createdAt"`
}

// NewGoalAccount opens the goal's savings account in the same database
// transaction (GoalCreate.newAccount).
type NewGoalAccount struct {
	Name          *string               `json:"name"`
	Type          *string               `json:"type"`     // nil: deposit
	Currency      *string               `json:"currency"` // nil: the household's base currency
	OwnerMemberID httpx.Optional[int64] `json:"ownerMemberId"`
}

// GoalCreate is the contract's GoalCreate: exactly one of AccountID and NewAccount.
type GoalCreate struct {
	Title       *string               `json:"title"`
	Icon        *string               `json:"icon"`
	TargetMinor *int64                `json:"targetMinor"`
	AccountID   *int64                `json:"accountId"`
	NewAccount  *NewGoalAccount       `json:"newAccount"`
	MemberID    httpx.Optional[int64] `json:"memberId"`
	TargetOn    *Date                 `json:"targetOn"`
}

// GoalUpdate is the contract's GoalUpdate; absent fields are unchanged.
type GoalUpdate struct {
	Title       *string               `json:"title"`
	Icon        *string               `json:"icon"`
	TargetMinor *int64                `json:"targetMinor"`
	AccountID   *int64                `json:"accountId"`
	MemberID    httpx.Optional[int64] `json:"memberId"`
	TargetOn    httpx.Optional[Date]  `json:"targetOn"`
	Archived    *bool                 `json:"archived"`
}

// Empty reports whether the update changes nothing.
func (u GoalUpdate) Empty() bool {
	return u.Title == nil && u.Icon == nil && u.TargetMinor == nil && u.AccountID == nil &&
		!u.MemberID.Set && !u.TargetOn.Set && u.Archived == nil
}

var iconRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// wholeMonths is the number of whole months from today to target (civil
// dates); negative or zero when target is not at least a month away.
func wholeMonths(today, target time.Time) int64 {
	n := int64(target.Year()-today.Year())*12 + int64(target.Month()-today.Month())
	if target.Day() < today.Day() {
		n--
	}
	return n
}

// goalFrom computes a goal's progress as of today (a civil date).
func goalFrom(r db.ListGoalsRow, today time.Time) Goal {
	g := Goal{
		ID: r.ID, Title: r.Title, Icon: r.Icon, TargetMinor: r.TargetMinor, Currency: r.Currency,
		AccountID: r.AccountID, MemberID: r.MemberID, SavedMinor: max(r.BalanceMinor, 0),
		Archived: r.ArchivedAt != nil, CreatedAt: r.CreatedAt.UTC(),
	}
	g.Achieved = g.SavedMinor >= g.TargetMinor
	g.Percent = min(percentOf(g.SavedMinor, g.TargetMinor), 100)
	if r.TargetOn != nil {
		d := r.TargetOn.UTC().Format(time.DateOnly)
		g.TargetOn = &d
		if !g.Achieved {
			months := max(wholeMonths(today, r.TargetOn.UTC()), 1)
			remaining := g.TargetMinor - g.SavedMinor
			need := remaining / months
			if remaining%months != 0 {
				need++
			}
			g.MonthlyNeededMinor = &need
		}
	}
	return g
}

// listGoals lists the goals m may see: a child only those on its own
// accounts (6-bosqich; RLS agrees).
func (s *Service) listGoals(ctx context.Context, tx *store.Tx, m access.Membership, includeArchived bool, id *int64) ([]Goal, error) {
	w, err := ledger.LoadWallet(ctx, tx, m)
	if err != nil {
		return nil, err
	}
	rows, err := tx.ListGoals(ctx, db.ListGoalsParams{HouseholdID: m.HouseholdID, IncludeArchived: includeArchived || id != nil, GoalID: id})
	today := civil(s.now().In(location(m.Timezone)))
	out := make([]Goal, 0, len(rows))
	for _, r := range rows {
		if !w.Has(r.AccountID) {
			continue
		}
		out = append(out, goalFrom(r, today))
	}
	return out, err
}

// childGoalMember: a child's goal is always its own (the goals_child_*
// policies require it); naming another member, or none, is 403.
func childGoalMember(m access.Membership, v httpx.Optional[int64]) error {
	if m.IsChild() && v.Set && (v.Null || v.Value != m.ID) {
		return access.ErrForbidden
	}
	return nil
}

// walletGoalAccount is goalAccount for a child: an account outside its
// wallet is 422 accountId: not_found.
func walletGoalAccount(ctx context.Context, tx *store.Tx, m access.Membership, w ledger.Wallet, id int64) (string, error) {
	if w.Restricted() && !w.Has(id) {
		return "", access.Invalid("accountId", access.ReasonNotFound)
	}
	cur, err := goalAccount(ctx, tx, m.HouseholdID, id)
	if w.Restricted() && errors.Is(err, access.ErrNotFound) {
		return "", access.Invalid("accountId", access.ReasonNotFound)
	}
	return cur, err
}

// reserveGoal is access.Reserve of a goal; a child sees only its own goals,
// so its count is the household's (access.ReserveWhole).
func reserveGoal(ctx context.Context, tx *store.Tx, m access.Membership) error {
	if m.IsChild() {
		return access.ReserveWhole(ctx, tx, m.HouseholdID, access.LimitGoals)
	}
	return access.Reserve(ctx, tx, m.HouseholdID, access.LimitGoals)
}

func (s *Service) oneGoal(ctx context.Context, tx *store.Tx, m access.Membership, id int64) (Goal, error) {
	list, err := s.listGoals(ctx, tx, m, true, &id)
	if err != nil {
		return Goal{}, err
	}
	if len(list) == 0 {
		return Goal{}, access.ErrNotFound
	}
	return list[0], nil
}

// ListGoals returns the household's goals with their progress (archived
// ones too when asked).
func (s *Service) ListGoals(ctx context.Context, userID, householdID int64, includeArchived bool) ([]Goal, error) {
	var out []Goal
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet)
		if err != nil {
			return err
		}
		out, err = s.listGoals(ctx, tx, m, includeArchived, nil)
		return err
	})
	return out, err
}

func checkGoalFields(f access.Fields, title, icon *string, target *int64, targetOn *time.Time) (cleanTitle string) {
	if title != nil {
		t, reason := ledger.CleanText(*title, maxGoalTitle)
		if reason != "" {
			f.Set("title", reason)
		}
		cleanTitle = t
	}
	if icon != nil && !iconRe.MatchString(*icon) {
		f.Set("icon", httpx.ReasonInvalid)
	}
	if target != nil {
		checkAmount(f, "targetMinor", *target)
	}
	if targetOn != nil && !validYear(*targetOn) {
		f.Set("targetOn", access.ReasonOutOfRange)
	}
	return cleanTitle
}

// goalAccount checks an existing account for a goal: in the household (else
// ErrNotFound) and not archived. It returns the account's currency.
func goalAccount(ctx context.Context, tx *store.Tx, householdID, id int64) (string, error) {
	a, err := tx.GetAccountRef(ctx, db.GetAccountRefParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", access.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if a.ArchivedAt != nil {
		return "", access.Archived("accountId")
	}
	return a.Currency, nil
}

// prefixed renames a nested validation error's fields ("name" → "newAccount.name").
func prefixed(err error, prefix string) error {
	var ve *access.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	f := access.Fields{}
	for k, v := range ve.Fields {
		f.Set(prefix+k, v)
	}
	return f.Err()
}

// CreateGoal sets a savings goal (owner, adult) on an existing account or on
// a new one opened in the same database transaction (a failing goal leaves
// no account behind). One active goal per account (409 conflict); at most
// access.LimitGoals active goals.
func (s *Service) CreateGoal(ctx context.Context, userID, householdID int64, in GoalCreate) (Goal, error) {
	var out Goal
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageGoals)
		if err != nil {
			return err
		}
		// A child does not open accounts and sets goals only for itself.
		if m.IsChild() && in.NewAccount != nil {
			return access.ErrForbidden
		}
		if err := childGoalMember(m, in.MemberID); err != nil {
			return err
		}
		w, err := ledger.LoadWallet(ctx, tx, m)
		if err != nil {
			return err
		}
		f := access.Fields{}
		if in.Title == nil {
			f.Set("title", httpx.ReasonRequired)
		}
		if in.TargetMinor == nil {
			f.Set("targetMinor", httpx.ReasonRequired)
		}
		var targetOn *time.Time
		if in.TargetOn != nil {
			t := in.TargetOn.Time
			targetOn = &t
		}
		title := checkGoalFields(f, in.Title, in.Icon, in.TargetMinor, targetOn)
		switch {
		case in.AccountID == nil && in.NewAccount == nil:
			f.Set("accountId", httpx.ReasonRequired)
		case in.AccountID != nil && in.NewAccount != nil:
			f.Set("newAccount", access.ReasonNotAllowed)
		case in.NewAccount != nil && in.NewAccount.Name == nil:
			f.Set("newAccount.name", httpx.ReasonRequired)
		}
		if err := f.Err(); err != nil {
			return err
		}
		icon := defaultIcon
		if in.Icon != nil {
			icon = *in.Icon
		}

		var accountID int64
		var currency string
		if in.AccountID != nil {
			accountID = *in.AccountID
			if currency, err = walletGoalAccount(ctx, tx, m, w, accountID); err != nil {
				return err
			}
		} else {
			na := in.NewAccount
			ac := ledger.AccountCreate{Name: *na.Name, Type: defaultGoalAc, OwnerMemberID: na.OwnerMemberID.Ptr()}
			if na.Type != nil {
				ac.Type = *na.Type
			}
			if na.Currency != nil {
				if *na.Currency == "" {
					return access.Invalid("newAccount.currency", httpx.ReasonInvalid)
				}
				ac.Currency = *na.Currency
			}
			a, err := s.ledger().CreateAccountTx(ctx, tx, m, ac)
			if err != nil {
				return prefixed(err, "newAccount.")
			}
			accountID, currency = a.ID, a.Currency
		}
		// Checks that may fail after the account was opened: the whole
		// database transaction (the new account included) rolls back.
		memberID := in.MemberID.Ptr()
		if m.IsChild() {
			memberID = &m.ID
		}
		if memberID != nil {
			if err := ledger.CheckMember(ctx, tx, householdID, *memberID, "memberId"); err != nil {
				return err
			}
		}
		if err := reserveGoal(ctx, tx, m); err != nil {
			return err
		}
		taken, err := tx.ActiveGoalOnAccount(ctx, db.ActiveGoalOnAccountParams{HouseholdID: householdID, AccountID: accountID})
		if err != nil {
			return err
		}
		if taken {
			return access.ErrConflict
		}
		id, err := tx.CreateGoal(ctx, db.CreateGoalParams{
			HouseholdID: householdID, Title: title, Icon: icon, TargetMinor: *in.TargetMinor, Currency: currency,
			AccountID: accountID, MemberID: memberID, TargetOn: targetOn, CreatedBy: m.ID,
		})
		if isUnique(err, "goals_account_uq") {
			return access.ErrConflict
		}
		if err != nil {
			return err
		}
		if out, err = s.oneGoal(ctx, tx, m, id); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "goal.create", id, nil, out)
	})
	return out, err
}

// UpdateGoal edits, moves (to another account of the same currency:
// otherwise 422 currency_mismatch), archives or restores a goal (owner,
// adult). The target account must not carry another active goal (409).
func (s *Service) UpdateGoal(ctx context.Context, userID, householdID, id int64, in GoalUpdate) (Goal, error) {
	var out Goal
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageGoals)
		if err != nil {
			return err
		}
		if err := childGoalMember(m, in.MemberID); err != nil {
			return err
		}
		w, err := ledger.LoadWallet(ctx, tx, m)
		if err != nil {
			return err
		}
		cur, err := tx.GetGoal(ctx, db.GetGoalParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !w.Has(cur.AccountID)) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		next := db.UpdateGoalParams{
			Title: cur.Title, Icon: cur.Icon, TargetMinor: cur.TargetMinor, AccountID: cur.AccountID,
			MemberID: cur.MemberID, TargetOn: cur.TargetOn, Archived: cur.ArchivedAt != nil, ID: id, HouseholdID: householdID,
		}
		f := access.Fields{}
		var targetOn *time.Time
		if in.TargetOn.Set && !in.TargetOn.Null {
			t := in.TargetOn.Value.Time
			targetOn = &t
		}
		title := checkGoalFields(f, in.Title, in.Icon, in.TargetMinor, targetOn)
		if err := f.Err(); err != nil {
			return err
		}
		if in.Title != nil {
			next.Title = title
		}
		if in.Icon != nil {
			next.Icon = *in.Icon
		}
		if in.TargetMinor != nil {
			next.TargetMinor = *in.TargetMinor
		}
		if in.TargetOn.Set {
			next.TargetOn = targetOn
		}
		if in.Archived != nil {
			next.Archived = *in.Archived
		}
		moved := false
		if in.AccountID != nil && *in.AccountID != cur.AccountID {
			currency, err := walletGoalAccount(ctx, tx, m, w, *in.AccountID)
			if err != nil {
				return err
			}
			if currency != cur.Currency {
				return access.ErrCurrencyMismatch
			}
			next.AccountID, moved = *in.AccountID, true
		}
		if in.MemberID.Set {
			next.MemberID = in.MemberID.Ptr()
			if next.MemberID != nil {
				if err := ledger.CheckMember(ctx, tx, householdID, *next.MemberID, "memberId"); err != nil {
					return err
				}
			}
		}
		if m.IsChild() {
			// The goals_child_update policy keeps a child's goal its own: a
			// goal a parent set on the child's account becomes the child's
			// when the child edits it.
			next.MemberID = &m.ID
		}
		restore := cur.ArchivedAt != nil && !next.Archived
		if !next.Archived && (moved || restore) {
			if restore {
				if _, err := goalAccount(ctx, tx, householdID, next.AccountID); err != nil {
					return err
				}
				if err := reserveGoal(ctx, tx, m); err != nil {
					return err
				}
			} else if err := access.Lock(ctx, tx, householdID, access.LimitGoals); err != nil {
				return err
			}
			taken, err := tx.ActiveGoalOnAccount(ctx, db.ActiveGoalOnAccountParams{HouseholdID: householdID, AccountID: next.AccountID, ExceptID: id})
			if err != nil {
				return err
			}
			if taken {
				return access.ErrConflict
			}
		}
		before, err := s.oneGoal(ctx, tx, m, id)
		if err != nil {
			return err
		}
		n, err := tx.UpdateGoal(ctx, next)
		if isUnique(err, "goals_account_uq") {
			return access.ErrConflict
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrNotFound
		}
		if out, err = s.oneGoal(ctx, tx, m, id); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "goal.update", id, before, out)
	})
	return out, err
}
