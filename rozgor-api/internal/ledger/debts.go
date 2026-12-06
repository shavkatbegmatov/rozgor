package ledger

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Debt and counterparty rules.
const (
	ReasonNotSettled     = "not_settled" // closing a debt whose balance is not zero
	maxCounterpartyName  = 80
	maxCounterpartyNote  = 300
	maxDebtTitle         = 120
	DebtStateOpen        = "open"
	DebtStateClosed      = "closed"
	DebtStateAll         = "all"
	counterpartyDefault  = "person"
	dateLayout           = time.DateOnly
	minYear, maxYear     = 1900, 2200
	defaultTimezone      = "Asia/Tashkent"
	auditDebtCreate      = "debt.create"
	auditDebtUpdate      = "debt.update"
	auditCounterpartyNew = "counterparty.create"
	auditCounterpartyUpd = "counterparty.update"
)

var (
	counterpartyKinds = map[string]bool{"person": true, "shop": true, "bank": true, "other": true}
	phoneRe           = regexp.MustCompile(`^\+?[0-9]{7,15}$`)
)

// Counterparty is the contract's Counterparty schema.
type Counterparty struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Phone    *string `json:"phone"`
	Note     string  `json:"note"`
	Archived bool    `json:"archived"`
}

// CounterpartyInput creates (Name required) or changes a counterparty;
// nil = unchanged. Phone null clears it.
type CounterpartyInput struct {
	Name     *string
	Kind     *string
	Phone    httpx.Optional[string]
	Note     *string
	Archived *bool // update only
}

// Debt is the contract's Debt schema.
type Debt struct {
	ID              int64     `json:"id"`
	Kind            string    `json:"kind"`
	Direction       *string   `json:"direction"`
	CounterpartyID  *int64    `json:"counterpartyId"`
	MemberID        *int64    `json:"memberId"`
	MemberAID       *int64    `json:"memberAId"`
	MemberBID       *int64    `json:"memberBId"`
	Currency        string    `json:"currency"`
	Title           string    `json:"title"`
	OpenedOn        string    `json:"openedOn"`
	DueOn           *string   `json:"dueOn"`
	PlanAmountMinor *int64    `json:"planAmountMinor"`
	PlanDay         *int32    `json:"planDay"`
	BalanceMinor    int64     `json:"balanceMinor"`
	Closed          bool      `json:"closed"`
	CreatedAt       time.Time `json:"createdAt"`
}

// DebtCreate opens an external debt.
type DebtCreate struct {
	Direction       string // DebtLent | DebtBorrowed
	CounterpartyID  int64  // exactly one of CounterpartyID and Counterparty
	Counterparty    *CounterpartyInput
	MemberID        *int64 // nil: the caller
	Currency        string // "": the initial account's, else the household's base currency
	Title           string
	OpenedOn        *time.Time // civil date; nil: today in the household's time zone
	DueOn           *time.Time
	PlanAmountMinor *int64 // with PlanDay, or neither
	PlanDay         *int64
	Initial         *DebtInitial
	ClientID        string // optional UUID; the author's repeated key returns the existing debt
}

// DebtInitial is the first movement recorded with a new debt: with an
// account, debt_out for a lent debt and debt_in for a borrowed one; without
// one (AccountID 0), debt_opening — an older debt, no money moves.
type DebtInitial struct {
	AmountMinor int64
	AccountID   int64 // 0: debt_opening
	OccurredAt  *time.Time
	Note        string
}

// DebtPatch changes an external debt; absent fields are unchanged.
// PlanAmountMinor and PlanDay change together (both values or both null).
type DebtPatch struct {
	Title           *string
	MemberID        *int64
	DueOn           httpx.Optional[time.Time]
	PlanAmountMinor httpx.Optional[int64]
	PlanDay         httpx.Optional[int64]
	Closed          *bool
}

func counterpartyFrom(c db.Counterparty) Counterparty {
	return Counterparty{ID: c.ID, Name: c.Name, Kind: c.Kind, Phone: c.Phone, Note: c.Note, Archived: c.ArchivedAt != nil}
}

func formatDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format(dateLayout)
	return &s
}

func debtOut(d db.Debt, balance int64) Debt {
	return Debt{
		ID: d.ID, Kind: d.Kind, Direction: d.Direction, CounterpartyID: d.CounterpartyID, MemberID: d.MemberID,
		MemberAID: d.MemberAID, MemberBID: d.MemberBID, Currency: d.Currency, Title: d.Title,
		OpenedOn: d.OpenedOn.Format(dateLayout), DueOn: formatDate(d.DueOn), PlanAmountMinor: d.PlanAmountMinor,
		PlanDay: d.PlanDay, BalanceMinor: balance, Closed: d.ClosedAt != nil, CreatedAt: d.CreatedAt.UTC(),
	}
}

func debtFromRow(r db.GetDebtRow) db.Debt {
	return db.Debt{
		ID: r.ID, HouseholdID: r.HouseholdID, Kind: r.Kind, Direction: r.Direction, CounterpartyID: r.CounterpartyID,
		MemberID: r.MemberID, MemberAID: r.MemberAID, MemberBID: r.MemberBID, Currency: r.Currency, Title: r.Title,
		OpenedOn: r.OpenedOn, DueOn: r.DueOn, PlanAmountMinor: r.PlanAmountMinor, PlanDay: r.PlanDay,
		ClosedAt: r.ClosedAt, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func getDebt(ctx context.Context, tx *store.Tx, householdID, id int64) (Debt, error) {
	r, err := tx.GetDebt(ctx, db.GetDebtParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Debt{}, access.ErrNotFound
	}
	if err != nil {
		return Debt{}, err
	}
	return debtOut(debtFromRow(r), r.BalanceMinor), nil
}

// ── Debt links of transactions ──────────────────────────────────────────────

// lockDebts row-locks the household's debts with the given ids in ascending
// order (writers touching overlapping sets cannot deadlock) and returns them
// by id; an id outside the household is ErrNotFound. Debts are always locked
// before accounts.
func lockDebts(ctx context.Context, tx *store.Tx, householdID int64, ids ...int64) (map[int64]db.Debt, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	out := make(map[int64]db.Debt, len(ids))
	for _, id := range slices.Compact(ids) {
		d, err := tx.LockDebt(ctx, db.LockDebtParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, access.ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, nil
}

func lockedDebt(ctx context.Context, tx *store.Tx, householdID, id int64) (db.Debt, error) {
	m, err := lockDebts(ctx, tx, householdID, id)
	if err != nil {
		return db.Debt{}, err
	}
	return m[id], nil
}

// linkExternal links a debt movement header to d and sets its delta.
// checkOpen: d is newly referenced, so it must be open.
func linkExternal(h *header, d db.Debt, checkOpen bool) error {
	if d.Kind != DebtExternal || d.Direction == nil {
		return access.Invalid("debtId", access.ReasonNotAllowed) // internal debts move with transfers
	}
	if checkOpen && d.ClosedAt != nil {
		return access.Archived("debtId")
	}
	if d.Currency != h.Currency {
		return access.ErrCurrencyMismatch
	}
	h.DebtID, h.DebtDirection = &d.ID, *d.Direction
	ps, err := postingsFor(*h)
	if err != nil {
		return err
	}
	delta, err := externalDelta(*d.Direction, ps)
	if err != nil {
		return err
	}
	h.DebtDelta = &delta
	return nil
}

// linkInternal links a transfer or an expense to the internal debt of its
// two members and sets the signed delta. Money moves from the creditor to
// the debtor:
//
//	transfer  creditor = owner of the source account, debtor = owner of the destination
//	expense   creditor = owner of the account (who paid), debtor = memberId (for whom)
//
// "lend" and "repay" move the balance the same way (the debtor's debt to the
// creditor grows, or the creditor's debt to the debtor shrinks: one signed
// number). The pair row is found or created (member_a_id < member_b_id, per
// currency); positive balance means B owes A.
func (s *Service) linkInternal(ctx context.Context, tx *store.Tx, m access.Membership, h *header, acc, toAcc db.GetAccountRefRow, memberID int64) error {
	var creditor, debtor int64
	switch h.Type {
	case TypeTransfer:
		if *h.ToCurrency != h.Currency {
			return access.ErrCurrencyMismatch
		}
		if acc.OwnerMemberID == nil || toAcc.OwnerMemberID == nil {
			return access.Invalid("internalDebt", ReasonOwnerRequired)
		}
		creditor, debtor = *acc.OwnerMemberID, *toAcc.OwnerMemberID
	case TypeExpense:
		if acc.OwnerMemberID == nil {
			return access.Invalid("internalDebt", ReasonOwnerRequired)
		}
		creditor, debtor = *acc.OwnerMemberID, memberID
	default:
		return access.Invalid("internalDebt", access.ReasonNotAllowed)
	}
	if creditor == debtor {
		return access.Invalid("internalDebt", ReasonSameOwner)
	}
	a, b := min(creditor, debtor), max(creditor, debtor)
	d, err := internalPair(ctx, tx, m, a, b, h.Currency)
	if err != nil {
		return err
	}
	setInternal(h, d, creditor, debtor)
	return nil
}

// setInternal links h to the internal debt d of creditor and debtor (the
// pair of d) with the signed delta of its amount.
func setInternal(h *header, d db.Debt, creditor, debtor int64) {
	delta := h.AmountMinor
	if d.MemberAID == nil || creditor != *d.MemberAID {
		delta = -delta
	}
	h.DebtID, h.DebtDelta, h.Creditor, h.Debtor = &d.ID, &delta, creditor, debtor
}

// keepInternal re-links h to the internal debt it is already linked to (d,
// with the previous delta oldDelta), in the same direction, for its possibly
// new amount. The pair stays as recorded, whoever owns the accounts now.
func keepInternal(h *header, d db.Debt, oldDelta int64) error {
	if d.Kind != DebtInternal || d.MemberAID == nil || d.MemberBID == nil {
		return fmt.Errorf("ledger: transaction linked to debt %d which is not internal", d.ID)
	}
	if d.Currency != h.Currency {
		return access.ErrCurrencyMismatch
	}
	creditor, debtor := *d.MemberAID, *d.MemberBID
	if oldDelta < 0 {
		creditor, debtor = debtor, creditor
	}
	setInternal(h, d, creditor, debtor)
	return nil
}

// internalPair finds or creates (and row-locks) the internal debt of members
// a < b in currency. Concurrent first uses create one row: the unique index
// makes the later insert wait and then insert nothing.
func internalPair(ctx context.Context, tx *store.Tx, m access.Membership, a, b int64, currency string) (db.Debt, error) {
	p := db.FindInternalDebtParams{HouseholdID: m.HouseholdID, MemberAID: &a, MemberBID: &b, Currency: currency}
	d, err := tx.FindInternalDebt(ctx, p)
	if !errors.Is(err, pgx.ErrNoRows) {
		return d, err
	}
	// Not counted toward the debts limit (open external debts only): pairs
	// are bounded by the members limit.
	if err := tx.InsertInternalDebt(ctx, db.InsertInternalDebtParams{
		HouseholdID: m.HouseholdID, MemberAID: &a, MemberBID: &b, Currency: currency, CreatedBy: m.ID,
	}); err != nil {
		return d, err
	}
	return tx.FindInternalDebt(ctx, p)
}

// checkDebt runs after a write (with the debt locked): an external debt's
// balance may not go below zero (overpayment, or removing a loan that was
// already repaid), and no balance may leave ±MaxBalanceMinor.
func checkDebt(ctx context.Context, tx *store.Tx, d db.Debt, field string) error {
	bal, err := tx.DebtBalance(ctx, db.DebtBalanceParams{DebtID: &d.ID, HouseholdID: d.HouseholdID})
	if err != nil {
		return err
	}
	if (d.Kind == DebtExternal && bal < 0) || bal > MaxBalanceMinor || bal < -MaxBalanceMinor {
		return access.Invalid(field, access.ReasonOutOfRange)
	}
	return nil
}

// confirmTarget decides who has to confirm a transaction recorded by author:
// the receiver of a transfer, or the other side of an internal debt (h's
// Debtor and Creditor) — the
// first of the candidates that is a real (not virtual), active member other
// than the author. nil: nobody (own or shared accounts, virtual members).
func confirmTarget(ctx context.Context, tx *store.Tx, householdID, author int64, h header, toAcc db.GetAccountRefRow) (*int64, error) {
	internal := h.DebtID != nil && h.Debtor != 0
	var cands []*int64
	switch {
	case internal && (h.Type == TypeTransfer || h.Type == TypeExpense):
		// The pair of the debt: for a transfer the receiver first, for an
		// expense the member it was for, then the one who paid.
		cands = append(cands, &h.Debtor, &h.Creditor)
	case h.Type == TypeTransfer:
		cands = append(cands, toAcc.OwnerMemberID)
	}
	for _, c := range cands {
		if c == nil || *c == author {
			continue
		}
		// Before reading whether the member is still here: a member leaving
		// meanwhile either is seen as gone, or waits for this write and then
		// cancels what it asked of them (MemberLeft).
		if err := access.XactLockShared(ctx, tx, access.LockClassConfirmMember, *c); err != nil {
			return nil, err
		}
		mem, err := tx.GetHouseholdMember(ctx, db.GetHouseholdMemberParams{ID: *c, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if mem.UserID == nil || mem.LeftAt != nil {
			continue
		}
		role := access.Membership{Role: mem.Role}
		// A child (6-bosqich) is asked only about a transfer into its own
		// wallet: it cannot see anything else (e.g. a parent's expense for it).
		childAsked := role.IsChild() && h.Type == TypeTransfer && toAcc.OwnerMemberID != nil && *toAcc.OwnerMemberID == *c
		if role.Can(access.ReadLedger) || childAsked {
			v := *c
			return &v, nil
		}
	}
	return nil, nil
}

// ── Counterparties ──────────────────────────────────────────────────────────

// ListCounterparties returns the counterparties ordered by name.
func (s *Service) ListCounterparties(ctx context.Context, userID, householdID int64, includeArchived bool) ([]Counterparty, error) {
	out := []Counterparty{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		rows, err := tx.ListCounterparties(ctx, db.ListCounterpartiesParams{HouseholdID: householdID, IncludeArchived: includeArchived})
		for _, c := range rows {
			out = append(out, counterpartyFrom(c))
		}
		return err
	})
	return out, err
}

// applyCounterparty validates in onto next (field names prefixed with prefix).
func applyCounterparty(f access.Fields, prefix string, in CounterpartyInput, next *db.UpdateCounterpartyParams) {
	if in.Name != nil {
		name, reason := CleanText(*in.Name, maxCounterpartyName)
		if reason != "" {
			f.Set(prefix+"name", reason)
		}
		next.Name = name
	}
	if in.Kind != nil {
		if !counterpartyKinds[*in.Kind] {
			f.Set(prefix+"kind", httpx.ReasonInvalid)
		}
		next.Kind = *in.Kind
	}
	if in.Phone.Set {
		next.Phone = in.Phone.Ptr()
		if next.Phone != nil && !phoneRe.MatchString(*next.Phone) {
			f.Set(prefix+"phone", httpx.ReasonInvalid)
		}
	}
	if in.Note != nil {
		note, reason := cleanMultiline(*in.Note, maxCounterpartyNote)
		if reason != "" {
			f.Set(prefix+"note", reason)
		}
		next.Note = note
	}
}

// newCounterparty creates a counterparty in tx (limit and audit included).
func newCounterparty(ctx context.Context, tx *store.Tx, m access.Membership, in CounterpartyInput, prefix string) (db.Counterparty, error) {
	f := access.Fields{}
	if in.Name == nil {
		f.Set(prefix+"name", httpx.ReasonRequired)
	}
	if in.Archived != nil {
		f.Set(prefix+"archived", access.ReasonNotAllowed)
	}
	next := db.UpdateCounterpartyParams{Kind: counterpartyDefault}
	applyCounterparty(f, prefix, in, &next)
	if err := f.Err(); err != nil {
		return db.Counterparty{}, err
	}
	if err := access.Reserve(ctx, tx, m.HouseholdID, access.LimitCounterparties); err != nil {
		return db.Counterparty{}, err
	}
	c, err := tx.CreateCounterparty(ctx, db.CreateCounterpartyParams{
		HouseholdID: m.HouseholdID, Name: next.Name, Kind: next.Kind, Phone: next.Phone, Note: next.Note,
	})
	if err != nil {
		return c, err
	}
	return c, Audit(ctx, tx, m.HouseholdID, m.ID, auditCounterpartyNew, c.ID, nil, counterpartyFrom(c))
}

// CreateCounterparty adds a counterparty.
func (s *Service) CreateCounterparty(ctx context.Context, userID, householdID int64, in CounterpartyInput) (Counterparty, error) {
	var out Counterparty
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		c, err := newCounterparty(ctx, tx, m, in, "")
		out = counterpartyFrom(c)
		return err
	})
	return out, err
}

// UpdateCounterparty edits or archives a counterparty.
func (s *Service) UpdateCounterparty(ctx context.Context, userID, householdID, id int64, in CounterpartyInput) (Counterparty, error) {
	var out Counterparty
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		cur, err := tx.LockCounterparty(ctx, db.LockCounterpartyParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		next := db.UpdateCounterpartyParams{
			Name: cur.Name, Kind: cur.Kind, Phone: cur.Phone, Note: cur.Note, Archived: cur.ArchivedAt != nil,
			ID: id, HouseholdID: householdID,
		}
		f := access.Fields{}
		applyCounterparty(f, "", in, &next)
		if in.Archived != nil {
			next.Archived = *in.Archived
		}
		if err := f.Err(); err != nil {
			return err
		}
		c, err := tx.UpdateCounterparty(ctx, next)
		if err != nil {
			return err
		}
		out = counterpartyFrom(c)
		return Audit(ctx, tx, householdID, m.ID, auditCounterpartyUpd, id, counterpartyFrom(cur), out)
	})
	return out, err
}

// ── Debts ───────────────────────────────────────────────────────────────────

// ListDebts returns the debts with their balances; state is open (default),
// closed or all. Internal pairs are listed whatever their balance.
func (s *Service) ListDebts(ctx context.Context, userID, householdID int64, state string) ([]Debt, error) {
	if state == "" {
		state = DebtStateOpen
	}
	if state != DebtStateOpen && state != DebtStateClosed && state != DebtStateAll {
		return nil, access.Invalid("state", httpx.ReasonInvalid)
	}
	out := []Debt{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		rows, err := tx.ListDebts(ctx, db.ListDebtsParams{HouseholdID: householdID, State: state})
		for _, r := range rows {
			out = append(out, debtOut(db.Debt{
				ID: r.ID, HouseholdID: r.HouseholdID, Kind: r.Kind, Direction: r.Direction, CounterpartyID: r.CounterpartyID,
				MemberID: r.MemberID, MemberAID: r.MemberAID, MemberBID: r.MemberBID, Currency: r.Currency, Title: r.Title,
				OpenedOn: r.OpenedOn, DueOn: r.DueOn, PlanAmountMinor: r.PlanAmountMinor, PlanDay: r.PlanDay,
				ClosedAt: r.ClosedAt, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			}, r.BalanceMinor))
		}
		return err
	})
	return out, err
}

// GetDebt returns one debt with its balance (its movements:
// ListTransactions with Filter.DebtID).
func (s *Service) GetDebt(ctx context.Context, userID, householdID, id int64) (Debt, error) {
	var out Debt
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		var err error
		out, err = getDebt(ctx, tx, householdID, id)
		return err
	})
	return out, err
}

func cleanTitle(s string) (string, string) {
	if httpx.HasControl(s) {
		return "", httpx.ReasonInvalid
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxDebtTitle {
		return "", httpx.ReasonTooLong
	}
	return s, ""
}

func validDate(t time.Time) bool { return t.Year() >= minYear && t.Year() <= maxYear }

// civilDate drops the clock and zone of t (a date from JSON is midnight UTC).
func civilDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *Service) today(tz string) time.Time {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc, err = time.LoadLocation(defaultTimezone)
		if err != nil {
			loc = time.UTC
		}
	}
	return civilDate(s.now().In(loc))
}

func checkPlan(f access.Fields, amount *int64, day *int64) (*int64, *int32) {
	if (amount == nil) != (day == nil) {
		if amount == nil {
			f.Set("planAmountMinor", httpx.ReasonRequired)
		} else {
			f.Set("planDay", httpx.ReasonRequired)
		}
		return nil, nil
	}
	if amount == nil {
		return nil, nil
	}
	checkPositive(f, "planAmountMinor", *amount)
	if *day < 1 || *day > 28 {
		f.Set("planDay", access.ReasonOutOfRange)
		return nil, nil
	}
	d := int32(*day)
	return amount, &d
}

// CreateDebt opens an external debt, optionally with a new counterparty and
// its first movement, in one database transaction (CreateDebtKeyed without
// the created flag).
func (s *Service) CreateDebt(ctx context.Context, userID, householdID int64, in DebtCreate) (Debt, error) {
	out, _, err := s.CreateDebtKeyed(ctx, userID, householdID, in)
	return out, err
}

// CreateDebtKeyed is CreateDebt that reports whether the debt was created.
// ClientID is an idempotency key, unique per author: when the caller already
// opened a debt with it, nothing is written (no counterparty, no movement)
// and that debt is returned with created false. Creations of debts in a
// household are serialised (the limit's lock, taken before the key is
// looked up), so a concurrent double submit opens one debt.
func (s *Service) CreateDebtKeyed(ctx context.Context, userID, householdID int64, in DebtCreate) (out Debt, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		var clientID pgtype.UUID
		if in.ClientID != "" {
			var ok bool
			if clientID, ok = parseUUID(in.ClientID); !ok {
				return access.Invalid("clientId", httpx.ReasonInvalid)
			}
			if err := access.Lock(ctx, tx, householdID, access.LimitDebts); err != nil {
				return err
			}
			id, err := tx.GetDebtIDByClientID(ctx, db.GetDebtIDByClientIDParams{HouseholdID: householdID, CreatedBy: m.ID, ClientID: clientID})
			if err == nil {
				out, err = getDebt(ctx, tx, householdID, id)
				return err
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		created = true
		f := access.Fields{}
		if in.Direction != DebtLent && in.Direction != DebtBorrowed {
			f.Set("direction", httpx.ReasonInvalid)
		}
		switch {
		case in.CounterpartyID == 0 && in.Counterparty == nil:
			f.Set("counterpartyId", httpx.ReasonRequired)
		case in.CounterpartyID != 0 && in.Counterparty != nil:
			f.Set("counterparty", access.ReasonNotAllowed)
		case in.Counterparty == nil && in.CounterpartyID < 0:
			f.Set("counterpartyId", httpx.ReasonInvalid)
		}
		if in.Currency != "" && !validCurrency(in.Currency) {
			f.Set("currency", httpx.ReasonInvalid)
		}
		title, reason := cleanTitle(in.Title)
		if reason != "" {
			f.Set("title", reason)
		}
		openedOn := s.today(m.Timezone)
		if in.OpenedOn != nil {
			openedOn = civilDate(*in.OpenedOn)
			if !validDate(openedOn) {
				f.Set("openedOn", access.ReasonOutOfRange)
			}
		}
		var dueOn *time.Time
		if in.DueOn != nil {
			d := civilDate(*in.DueOn)
			switch {
			case !validDate(d):
				f.Set("dueOn", access.ReasonOutOfRange)
			case d.Before(openedOn):
				f.Set("dueOn", httpx.ReasonInvalid)
			}
			dueOn = &d
		}
		planAmount, planDay := checkPlan(f, in.PlanAmountMinor, in.PlanDay)
		var initialNote string
		if ini := in.Initial; ini != nil {
			checkPositive(f, "initial.amountMinor", ini.AmountMinor)
			if ini.AccountID < 0 {
				f.Set("initial.accountId", httpx.ReasonInvalid)
			}
			if ini.OccurredAt != nil && ini.OccurredAt.After(s.now().Add(MaxFuture)) {
				f.Set("initial.occurredAt", ReasonInFuture)
			}
			var reason string
			if initialNote, reason = cleanNote(ini.Note); reason != "" {
				f.Set("initial.note", reason)
			}
		}
		if err := f.Err(); err != nil {
			return err
		}

		memberID := m.ID
		if in.MemberID != nil {
			if err := checkMember(ctx, tx, householdID, *in.MemberID, "memberId"); err != nil {
				return err
			}
			memberID = *in.MemberID
		}
		currency := in.Currency
		if in.Initial != nil && in.Initial.AccountID != 0 {
			acc, err := accountRef(ctx, tx, householdID, in.Initial.AccountID)
			if err != nil {
				return err
			}
			if currency == "" {
				currency = acc.Currency
			} else if acc.Currency != currency {
				return access.ErrCurrencyMismatch
			}
		}
		if currency == "" {
			currency = m.BaseCurrency
		}
		var cpID int64
		if in.Counterparty != nil {
			c, err := newCounterparty(ctx, tx, m, *in.Counterparty, "counterparty.")
			if err != nil {
				return err
			}
			cpID = c.ID
		} else {
			c, err := tx.GetCounterparty(ctx, db.GetCounterpartyParams{ID: in.CounterpartyID, HouseholdID: householdID})
			if errors.Is(err, pgx.ErrNoRows) {
				return access.ErrNotFound
			}
			if err != nil {
				return err
			}
			if c.ArchivedAt != nil {
				return access.Archived("counterpartyId")
			}
			cpID = c.ID
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitDebts); err != nil {
			return err
		}
		id, err := tx.CreateExternalDebt(ctx, db.CreateExternalDebtParams{
			HouseholdID: householdID, Direction: &in.Direction, CounterpartyID: &cpID, MemberID: &memberID,
			Currency: currency, Title: title, OpenedOn: openedOn, DueOn: dueOn,
			PlanAmountMinor: planAmount, PlanDay: planDay, ClientID: clientID, CreatedBy: m.ID,
		})
		if err != nil {
			return err
		}
		if out, err = getDebt(ctx, tx, householdID, id); err != nil {
			return err
		}
		if err := Audit(ctx, tx, householdID, m.ID, auditDebtCreate, id, nil, out); err != nil {
			return err
		}
		if ini := in.Initial; ini != nil {
			typ := TypeDebtOut
			switch {
			case ini.AccountID == 0:
				typ = TypeDebtOpening
			case in.Direction == DebtBorrowed:
				typ = TypeDebtIn
			}
			if _, _, err := s.create(ctx, tx, m, NewTransaction{
				Type: typ, AmountMinor: ini.AmountMinor, AccountID: ini.AccountID, DebtID: id,
				OccurredAt: ini.OccurredAt, MemberID: &memberID, Note: initialNote, Source: SourceApp,
			}); err != nil {
				return prefixFields(err, "initial.")
			}
			out, err = getDebt(ctx, tx, householdID, id)
		}
		return err
	})
	if err != nil {
		return Debt{}, false, err
	}
	return out, created, nil
}

// prefixFields renames the fields of a validation or archived error
// (initial.amountMinor, initial.accountId).
func prefixFields(err error, prefix string) error {
	var ae *access.ArchivedError
	if errors.As(err, &ae) {
		return access.Archived(prefix + ae.Field)
	}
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

// UpdateDebt edits, closes or reopens an external debt. Closing requires a
// zero balance (closed: not_settled otherwise).
func (s *Service) UpdateDebt(ctx context.Context, userID, householdID, id int64, p DebtPatch) (Debt, error) {
	var out Debt
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		cur, err := lockedDebt(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		if cur.Kind != DebtExternal {
			return access.Invalid("kind", access.ReasonNotAllowed)
		}
		before, err := getDebt(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		next := db.UpdateDebtParams{
			MemberID: cur.MemberID, Title: cur.Title, DueOn: cur.DueOn, PlanAmountMinor: cur.PlanAmountMinor,
			PlanDay: cur.PlanDay, Closed: cur.ClosedAt != nil, ID: id, HouseholdID: householdID,
		}
		f := access.Fields{}
		if p.Title != nil {
			title, reason := cleanTitle(*p.Title)
			if reason != "" {
				f.Set("title", reason)
			}
			next.Title = title
		}
		if p.DueOn.Set {
			next.DueOn = nil
			if !p.DueOn.Null {
				d := civilDate(p.DueOn.Value)
				switch {
				case !validDate(d):
					f.Set("dueOn", access.ReasonOutOfRange)
				case d.Before(cur.OpenedOn):
					f.Set("dueOn", httpx.ReasonInvalid)
				}
				next.DueOn = &d
			}
		}
		if p.PlanAmountMinor.Set || p.PlanDay.Set {
			if !p.PlanAmountMinor.Set || !p.PlanDay.Set {
				if !p.PlanAmountMinor.Set {
					f.Set("planAmountMinor", httpx.ReasonRequired)
				} else {
					f.Set("planDay", httpx.ReasonRequired)
				}
			} else {
				next.PlanAmountMinor, next.PlanDay = checkPlan(f, p.PlanAmountMinor.Ptr(), p.PlanDay.Ptr())
			}
		}
		if p.Closed != nil {
			next.Closed = *p.Closed
		}
		if err := f.Err(); err != nil {
			return err
		}
		if p.MemberID != nil && (cur.MemberID == nil || *cur.MemberID != *p.MemberID) {
			if err := checkMember(ctx, tx, householdID, *p.MemberID, "memberId"); err != nil {
				return err
			}
			next.MemberID = p.MemberID
		}
		if next.Closed && cur.ClosedAt == nil && before.BalanceMinor != 0 {
			return access.Invalid("closed", ReasonNotSettled)
		}
		if !next.Closed && cur.ClosedAt != nil {
			// Reopening counts toward the limit again (open external debts).
			if err := access.Reserve(ctx, tx, householdID, access.LimitDebts); err != nil {
				return err
			}
		}
		if err := tx.UpdateDebt(ctx, next); err != nil {
			return err
		}
		if out, err = getDebt(ctx, tx, householdID, id); err != nil {
			return err
		}
		return Audit(ctx, tx, householdID, m.ID, auditDebtUpdate, id, before, out)
	})
	return out, err
}
