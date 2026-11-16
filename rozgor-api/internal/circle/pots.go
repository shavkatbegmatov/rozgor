package circle

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Pot is the contract's Pot.
type Pot struct {
	ID                   int64     `json:"id"`
	Kind                 string    `json:"kind"`
	Title                string    `json:"title"`
	Currency             string    `json:"currency"`
	Note                 string    `json:"note"`
	CustodianHouseholdID *int64    `json:"custodianHouseholdId"`
	MonthlyMinor         *int64    `json:"monthlyMinor"`
	StartsOn             Date      `json:"startsOn"`
	Closed               bool      `json:"closed"`
	TotalExpenseMinor    int64     `json:"totalExpenseMinor"`
	MyNetMinor           *int64    `json:"myNetMinor"`
	CreatedByHouseholdID int64     `json:"createdByHouseholdId"`
	CreatedAt            time.Time `json:"createdAt"`
}

// PotDetail is the contract's PotDetail.
type PotDetail struct {
	Pot
	Members     []Member     `json:"members"`
	Balances    []Balance    `json:"balances"`
	Settlements []Settlement `json:"settlements"`
}

// PotCreate is a request to open a pot.
type PotCreate struct {
	Kind                 string
	Title                string
	HouseholdID          int64  // on whose behalf
	Currency             string // "": the household's base currency
	Note                 string
	CustodianHouseholdID *int64 // fund only
	MonthlyMinor         *int64 // fund only
	StartsOn             *time.Time
	Members              []Member
}

// PotPatch changes a pot; nil / unset = unchanged. Members replaces the
// whole list.
type PotPatch struct {
	Title                *string
	Note                 *string
	CustodianHouseholdID httpx.Optional[int64]
	MonthlyMinor         httpx.Optional[int64]
	Closed               *bool
	Members              *[]Member
}

// Empty reports whether the patch changes nothing.
func (p PotPatch) Empty() bool {
	return p.Title == nil && p.Note == nil && !p.CustodianHouseholdID.Set && !p.MonthlyMinor.Set &&
		p.Closed == nil && p.Members == nil
}

// potState is a pot with its members and positions.
type potState struct {
	members  []Member // by household id
	balances []Balance
	total    int64
}

// balancesOf reads the members and sums of the pots and computes their
// positions.
func balancesOf(ctx context.Context, tx *store.Tx, potIDs []int64) (map[int64][]Balance, error) {
	st, err := statesOf(ctx, tx, potIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64][]Balance, len(st))
	for id, s := range st {
		out[id] = s.balances
	}
	return out, nil
}

func statesOf(ctx context.Context, tx *store.Tx, potIDs []int64) (map[int64]*potState, error) {
	out := make(map[int64]*potState, len(potIDs))
	for _, id := range potIDs {
		out[id] = &potState{}
	}
	if len(potIDs) == 0 {
		return out, nil
	}
	ms, err := tx.PotMembers(ctx, potIDs)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if s := out[m.PotID]; s != nil {
			s.members = append(s.members, Member{HouseholdID: m.HouseholdID, Weight: m.Weight})
		}
	}
	rows, err := tx.PotSums(ctx, potIDs)
	if err != nil {
		return nil, err
	}
	sums := map[int64]map[int64]Sums{}
	for _, r := range rows {
		if sums[r.PotID] == nil {
			sums[r.PotID] = map[int64]Sums{}
		}
		sums[r.PotID][r.HouseholdID] = Sums{Paid: r.PaidMinor, Sent: r.SentMinor, Received: r.ReceivedMinor}
	}
	for id, s := range out {
		s.balances = Balances(s.members, sums[id])
		for _, b := range s.balances {
			s.total += b.PaidMinor
		}
	}
	return out, nil
}

func potOut(p db.CirclePot, st *potState, sc *scope) Pot {
	out := Pot{
		ID: p.ID, Kind: p.Kind, Title: p.Title, Currency: p.Currency, Note: p.Note,
		CustodianHouseholdID: p.CustodianHouseholdID, MonthlyMinor: p.MonthlyMinor, StartsOn: Date{p.StartsOn},
		Closed: p.ClosedAt != nil, TotalExpenseMinor: st.total, CreatedByHouseholdID: p.CreatedByHousehold,
		CreatedAt: p.CreatedAt.UTC(),
	}
	var mine int64
	found := false
	for _, b := range st.balances {
		if sc.mine(b.HouseholdID) {
			mine += b.NetMinor
			found = true
		}
	}
	if found {
		out.MyNetMinor = &mine
	}
	return out
}

func detailOut(p db.CirclePot, st *potState, sc *scope) PotDetail {
	members := st.members
	if members == nil {
		members = []Member{}
	}
	settlements := Settle(st.balances)
	if p.Kind == KindGap {
		// A gap settles through its later rounds, not by direct transfers.
		settlements = []Settlement{}
	}
	return PotDetail{Pot: potOut(p, st, sc), Members: members, Balances: st.balances, Settlements: settlements}
}

func getPot(ctx context.Context, tx *store.Tx, circleID, potID int64) (db.CirclePot, error) {
	p, err := tx.GetPot(ctx, db.GetPotParams{ID: potID, CircleID: circleID})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, access.ErrNotFound
	}
	return p, err
}

func detailTx(ctx context.Context, tx *store.Tx, sc *scope, p db.CirclePot) (PotDetail, error) {
	st, err := statesOf(ctx, tx, []int64{p.ID})
	if err != nil {
		return PotDetail{}, err
	}
	return detailOut(p, st[p.ID], sc), nil
}

// ListPots returns the circle's pots: state open (default), closed or all.
func (s *Service) ListPots(ctx context.Context, userID, circleID int64, state string) ([]Pot, error) {
	out := []Pot{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		switch state {
		case "":
			state = "open"
		case "open", "closed", "all":
		default:
			return access.Invalid("state", httpx.ReasonInvalid)
		}
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		all, err := tx.ListPots(ctx, db.ListPotsParams{CircleID: circleID, State: state})
		if err != nil {
			return err
		}
		pots := all[:0]
		for _, p := range all {
			if p.Kind != KindGap { // gaps are listed by ListGaps
				pots = append(pots, p)
			}
		}
		ids := make([]int64, len(pots))
		for i, p := range pots {
			ids[i] = p.ID
		}
		st, err := statesOf(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, p := range pots {
			out = append(out, potOut(p, st[p.ID], sc))
		}
		return nil
	})
	return out, err
}

// GetPot returns a pot with its members, positions and a settlement plan.
func (s *Service) GetPot(ctx context.Context, userID, circleID, potID int64) (PotDetail, error) {
	var out PotDetail
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		p, err := getPot(ctx, tx, circleID, potID)
		if err != nil {
			return err
		}
		out, err = detailTx(ctx, tx, sc, p)
		return err
	})
	return out, err
}

// checkMembers validates a members list: 2..30 distinct households, weights
// 0..1000 summing to more than zero. A household must be active in the
// circle unless it is in keep (already a member of the pot); one that is not
// is access.ErrNotFound.
func checkMembers(f access.Fields, sc *scope, ms []Member, keep map[int64]bool) error {
	if len(ms) < MinPotMembers || len(ms) > MaxPotMembers {
		f.Set("members", access.ReasonOutOfRange)
		return nil
	}
	seen := map[int64]bool{}
	var weights int64
	for i, m := range ms {
		if m.Weight < 0 || m.Weight > MaxWeight {
			f.Set("members["+strconv.Itoa(i)+"].weight", access.ReasonOutOfRange)
		}
		if seen[m.HouseholdID] {
			f.Set("members", ReasonDuplicate)
		}
		seen[m.HouseholdID] = true
		weights += int64(m.Weight)
	}
	if err := f.Err(); err != nil {
		return nil
	}
	if weights <= 0 {
		f.Set("members", ReasonNoWeight)
		return nil
	}
	for _, m := range ms {
		if !keep[m.HouseholdID] && !sc.active(m.HouseholdID) {
			return access.ErrNotFound
		}
	}
	return nil
}

func memberSet(ms []Member) map[int64]bool {
	out := make(map[int64]bool, len(ms))
	for _, m := range ms {
		out[m.HouseholdID] = true
	}
	return out
}

func validMonthly(f access.Fields, v int64) {
	if v < 1 || v > MaxAmountMinor {
		f.Set("monthlyMinor", access.ReasonOutOfRange)
	}
}

// CreatePot opens a pot on behalf of in.HouseholdID (a household of the
// circle the caller is an owner or adult of). At most access.LimitOpenPots
// open pots per circle; an archived circle takes none (422 archived).
func (s *Service) CreatePot(ctx context.Context, userID, circleID int64, in PotCreate) (PotDetail, error) {
	var out PotDetail
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		// The circle lock (as Leave takes it), then the scope again: a
		// household that left meanwhile is not taken as a member.
		if err := lockCircle(ctx, tx, circleID); err != nil {
			return err
		}
		if sc, err = loadScope(ctx, tx, circleID); err != nil {
			return err
		}
		if err := sc.actFor(in.HouseholdID); err != nil {
			return err
		}
		m, err := acting(ctx, tx, userID, in.HouseholdID)
		if err != nil {
			return err
		}
		if sc.circle.ArchivedAt != nil {
			return access.Archived("circleId")
		}
		f := access.Fields{}
		switch in.Kind {
		case KindEvent, KindFund:
		case "":
			f.Set("kind", httpx.ReasonRequired)
		default:
			f.Set("kind", httpx.ReasonInvalid)
		}
		title := cleanName(f, "title", in.Title)
		note := cleanNote(f, "note", in.Note)
		currency := in.Currency
		if currency == "" {
			currency = m.BaseCurrency
		} else if !validCurrency(currency) {
			f.Set("currency", httpx.ReasonInvalid)
		}
		if in.Kind != KindFund {
			if in.CustodianHouseholdID != nil {
				f.Set("custodianHouseholdId", access.ReasonNotAllowed)
			}
			if in.MonthlyMinor != nil {
				f.Set("monthlyMinor", access.ReasonNotAllowed)
			}
		} else if in.MonthlyMinor != nil {
			validMonthly(f, *in.MonthlyMinor)
		}
		startsOn := civil(s.now(), location(m.Timezone))
		if in.StartsOn != nil {
			startsOn = *in.StartsOn
			if !validDate(startsOn) {
				f.Set("startsOn", access.ReasonOutOfRange)
			}
		}
		if err := checkMembers(f, sc, in.Members, nil); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		if c := in.CustodianHouseholdID; c != nil {
			if !sc.active(*c) {
				return access.ErrNotFound
			}
			if !memberSet(in.Members)[*c] {
				return access.Invalid("custodianHouseholdId", ReasonNotMember)
			}
		}
		if err := access.Reserve(ctx, tx, circleID, access.LimitOpenPots); err != nil {
			return err
		}
		id, err := tx.InsertPot(ctx, db.InsertPotParams{
			CircleID: circleID, Kind: in.Kind, Title: title, Currency: currency, Note: note,
			CustodianHouseholdID: in.CustodianHouseholdID, MonthlyMinor: in.MonthlyMinor, StartsOn: startsOn,
			CreatedByHousehold: in.HouseholdID, CreatedBy: userID,
		})
		if err != nil {
			return err
		}
		for _, mb := range in.Members {
			if err := tx.InsertPotMember(ctx, db.InsertPotMemberParams{
				PotID: id, CircleID: circleID, HouseholdID: mb.HouseholdID, Weight: mb.Weight,
			}); err != nil {
				return err
			}
		}
		p, err := getPot(ctx, tx, circleID, id)
		if err != nil {
			return err
		}
		out, err = detailTx(ctx, tx, sc, p)
		return err
	})
	return out, err
}

// ReopenMemberLeft (details.reason of a 409): a member household of the pot
// has left the circle, so the pot cannot be reopened.
const ReopenMemberLeft = "member_left"

// UpdatePot edits, closes or reopens a pot (an owner or adult of the
// household that opened it, or the circle admin). Members replaces the
// list: a household with entries cannot be removed (422 members
// has_entries); a new one must be active in the circle. The custodian must
// be a member. A closed pot is read-only (422 archived, potId) except for
// reopening, which needs every member household still in the circle (409
// member_left) and counts against access.LimitOpenPots.
func (s *Service) UpdatePot(ctx context.Context, userID, circleID, potID int64, p PotPatch) (PotDetail, error) {
	var out PotDetail
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getPot(ctx, tx, circleID, potID)
		if err != nil {
			return err
		}
		if pot.Kind == KindGap {
			return access.Conflict(ConflictGap) // UpdateGap
		}
		if !sc.circle.IAmAdmin && !sc.mine(pot.CreatedByHousehold) {
			return access.ErrForbidden
		}
		// Circle lock, then pot lock (the order Leave takes them), then the
		// scope and the pot as they are now.
		if err := lockCircle(ctx, tx, circleID); err != nil {
			return err
		}
		if err := lockPot(ctx, tx, potID); err != nil {
			return err
		}
		if sc, err = loadScope(ctx, tx, circleID); err != nil {
			return err
		}
		if pot, err = getPot(ctx, tx, circleID, potID); err != nil {
			return err
		}
		if !sc.circle.IAmAdmin && !sc.mine(pot.CreatedByHousehold) {
			return access.ErrForbidden
		}
		st, err := statesOf(ctx, tx, []int64{potID})
		if err != nil {
			return err
		}
		current := st[potID].members
		if pot.ClosedAt != nil {
			// A closed pot is read-only: only reopening (or closing again, a no-op).
			if p.Title != nil || p.Note != nil || p.CustodianHouseholdID.Set || p.MonthlyMinor.Set || p.Members != nil || p.Closed == nil {
				return access.Archived("potId")
			}
			if !*p.Closed {
				for _, m := range current {
					if !sc.active(m.HouseholdID) {
						return access.Conflict(ReopenMemberLeft)
					}
				}
			}
		}

		f := access.Fields{}
		next := db.UpdatePotParams{
			Title: pot.Title, Note: pot.Note, CustodianHouseholdID: pot.CustodianHouseholdID,
			MonthlyMinor: pot.MonthlyMinor, Closed: pot.ClosedAt != nil, ID: potID, CircleID: circleID,
		}
		if p.Title != nil {
			next.Title = cleanName(f, "title", *p.Title)
		}
		if p.Note != nil {
			next.Note = cleanNote(f, "note", *p.Note)
		}
		if p.CustodianHouseholdID.Set {
			switch {
			case pot.Kind != KindFund && !p.CustodianHouseholdID.Null:
				f.Set("custodianHouseholdId", access.ReasonNotAllowed)
			default:
				next.CustodianHouseholdID = p.CustodianHouseholdID.Ptr()
			}
		}
		if p.MonthlyMinor.Set {
			switch {
			case pot.Kind != KindFund && !p.MonthlyMinor.Null:
				f.Set("monthlyMinor", access.ReasonNotAllowed)
			case !p.MonthlyMinor.Null:
				validMonthly(f, p.MonthlyMinor.Value)
				next.MonthlyMinor = p.MonthlyMinor.Ptr()
			default:
				next.MonthlyMinor = nil
			}
		}
		if p.Closed != nil {
			next.Closed = *p.Closed
		}
		members := current
		if p.Members != nil {
			members = *p.Members
			if err := checkMembers(f, sc, members, memberSet(current)); err != nil {
				return err
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if c := next.CustodianHouseholdID; c != nil && p.CustodianHouseholdID.Set &&
			(pot.CustodianHouseholdID == nil || *pot.CustodianHouseholdID != *c) && !sc.active(*c) {
			return access.ErrNotFound
		}
		if c := next.CustodianHouseholdID; c != nil && !memberSet(members)[*c] {
			return access.Invalid("custodianHouseholdId", ReasonNotMember)
		}
		if p.Members != nil {
			used, err := tx.PotHouseholdsWithEntries(ctx, potID)
			if err != nil {
				return err
			}
			keep := memberSet(members)
			for _, h := range used {
				if !keep[h] {
					return access.Invalid("members", ReasonHasEntries)
				}
			}
		}
		if pot.ClosedAt != nil && !next.Closed {
			if err := access.Reserve(ctx, tx, circleID, access.LimitOpenPots); err != nil {
				return err
			}
		}
		if _, err := tx.UpdatePot(ctx, next); err != nil {
			return err
		}
		if p.Members != nil {
			if err := replaceMembers(ctx, tx, circleID, potID, current, members); err != nil {
				return err
			}
		}
		if pot, err = getPot(ctx, tx, circleID, potID); err != nil {
			return err
		}
		out, err = detailTx(ctx, tx, sc, pot)
		return err
	})
	return out, err
}

func replaceMembers(ctx context.Context, tx *store.Tx, circleID, potID int64, current, next []Member) error {
	old := make(map[int64]int32, len(current))
	for _, m := range current {
		old[m.HouseholdID] = m.Weight
	}
	nextSet := memberSet(next)
	for _, m := range current {
		if !nextSet[m.HouseholdID] {
			if err := tx.DeletePotMember(ctx, db.DeletePotMemberParams{PotID: potID, HouseholdID: m.HouseholdID}); err != nil {
				return err
			}
		}
	}
	sorted := slices.Clone(next)
	slices.SortFunc(sorted, func(a, b Member) int { return cmp.Compare(a.HouseholdID, b.HouseholdID) })
	for _, m := range sorted {
		w, ok := old[m.HouseholdID]
		switch {
		case !ok:
			if err := tx.InsertPotMember(ctx, db.InsertPotMemberParams{PotID: potID, CircleID: circleID, HouseholdID: m.HouseholdID, Weight: m.Weight}); err != nil {
				return err
			}
		case w != m.Weight:
			if err := tx.UpdatePotMemberWeight(ctx, db.UpdatePotMemberWeightParams{Weight: m.Weight, PotID: potID, HouseholdID: m.HouseholdID}); err != nil {
				return err
			}
		}
	}
	return nil
}

func validCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for i := range 3 {
		if c[i] < 'A' || c[i] > 'Z' {
			return false
		}
	}
	return true
}
