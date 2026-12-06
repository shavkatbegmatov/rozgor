package circle

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// List returns the circles the caller sees (as an owner or adult of a member
// household), active ones first.
func (s *Service) List(ctx context.Context, userID int64) ([]Circle, error) {
	out := []Circle{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		cs, err := tx.ListMyCircles(ctx)
		if err != nil || len(cs) == 0 {
			return err
		}
		ids := make([]int64, len(cs))
		for i, c := range cs {
			ids[i] = c.ID
		}
		hs, err := tx.ListCircleHouseholds(ctx, ids)
		if err != nil {
			return err
		}
		by := map[int64][]db.ListCircleHouseholdsRow{}
		for _, h := range hs {
			by[h.CircleID] = append(by[h.CircleID], h)
		}
		departed, err := tx.ListDepartedCircleHouseholds(ctx, ids)
		if err != nil {
			return err
		}
		for _, c := range cs {
			sc := &scope{circle: db.GetCircleRow(c), households: by[c.ID]}
			out = append(out, sc.out(departed))
		}
		return nil
	})
	return out, err
}

// Get returns one circle the caller sees.
func (s *Service) Get(ctx context.Context, userID, circleID int64) (Circle, error) {
	var out Circle
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		out, err = circleOut(ctx, tx, sc)
		return err
	})
	return out, err
}

// CreateInput is a request to open a circle.
type CreateInput struct {
	Name        string
	HouseholdID int64
	Label       *string // nil: the household's name
}

// Create opens a circle with householdID as its admin household (system
// path: the application role cannot insert circles). The caller must be an
// active owner of that household: an adult is ErrForbidden, anyone else
// (not a member, proxy, viewer, child; an archived household) ErrNotFound.
// The household may be in at most access.LimitCircles circles.
func (s *Service) Create(ctx context.Context, userID int64, in CreateInput) (Circle, error) {
	var id int64
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		uid := userID
		h, err := tx.CallerHousehold(ctx, db.CallerHouseholdParams{HouseholdID: in.HouseholdID, UserID: &uid})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		switch h.Role {
		case access.RoleOwner:
		case access.RoleAdult:
			return access.ErrForbidden
		default:
			return access.ErrNotFound
		}
		f := access.Fields{}
		name := cleanName(f, "name", in.Name)
		label := firstRunes(h.Name, MaxNameRunes)
		if in.Label != nil {
			label = cleanName(f, "label", *in.Label)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := access.Reserve(ctx, tx, in.HouseholdID, access.LimitCircles); err != nil {
			return err
		}
		if id, err = tx.InsertCircle(ctx, db.InsertCircleParams{Name: name, CreatedBy: userID}); err != nil {
			return err
		}
		_, err = tx.JoinCircle(ctx, db.JoinCircleParams{CircleID: id, HouseholdID: in.HouseholdID, Label: label, IsAdmin: true})
		return err
	})
	if err != nil {
		return Circle{}, access.Classify(ctx, err)
	}
	return s.Get(ctx, userID, id)
}

// CirclePatch changes a circle (admin); nil = unchanged.
type CirclePatch struct {
	Name     *string
	Archived *bool
}

// Update renames, archives or restores a circle (admin only).
func (s *Service) Update(ctx context.Context, userID, circleID int64, p CirclePatch) (Circle, error) {
	var out Circle
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := sc.requireAdmin(); err != nil {
			return err
		}
		f := access.Fields{}
		name := sc.circle.Name
		if p.Name != nil {
			name = cleanName(f, "name", *p.Name)
		}
		archived := sc.circle.ArchivedAt != nil
		if p.Archived != nil {
			archived = *p.Archived
		}
		if err := f.Err(); err != nil {
			return err
		}
		n, err := tx.UpdateCircle(ctx, db.UpdateCircleParams{Name: name, Archived: archived, ID: circleID})
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrNotFound
		}
		sc, err = loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		out, err = circleOut(ctx, tx, sc)
		return err
	})
	return out, err
}

// HouseholdPatch changes a household's place in a circle; nil = unchanged.
type HouseholdPatch struct {
	Label   *string
	IsAdmin *bool
}

// UpdateHousehold renames a household in the circle (its owner or the
// admin) or grants / takes its admin flag (the admin). The last admin
// household cannot lose the flag (access.ErrLastOwner).
func (s *Service) UpdateHousehold(ctx context.Context, userID, circleID, householdID int64, p HouseholdPatch) (Circle, error) {
	var out Circle
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := lockCircle(ctx, tx, circleID); err != nil {
			return err
		}
		h, err := tx.GetCircleHousehold(ctx, db.GetCircleHouseholdParams{CircleID: circleID, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		admin := sc.circle.IAmAdmin
		if p.Label != nil && !admin && !h.IsOwned {
			return access.ErrForbidden
		}
		if p.IsAdmin != nil && !admin {
			return access.ErrForbidden
		}
		f := access.Fields{}
		label := h.Label
		if p.Label != nil {
			label = cleanName(f, "label", *p.Label)
		}
		if err := f.Err(); err != nil {
			return err
		}
		isAdmin := h.IsAdmin
		if p.IsAdmin != nil {
			isAdmin = *p.IsAdmin
		}
		if h.IsAdmin && !isAdmin {
			n, err := tx.CountCircleAdmins(ctx, circleID)
			if err != nil {
				return err
			}
			if n <= 1 {
				return access.ErrLastOwner
			}
		}
		if _, err := tx.UpdateCircleHousehold(ctx, db.UpdateCircleHouseholdParams{
			Label: label, IsAdmin: isAdmin, CircleID: circleID, HouseholdID: householdID,
		}); err != nil {
			return err
		}
		if sc, err = loadScope(ctx, tx, circleID); err != nil {
			return err
		}
		out, err = circleOut(ctx, tx, sc)
		return err
	})
	return out, err
}

// Leave takes householdID out of the circle: its own owner, or the admin
// for another household. The last admin household cannot leave
// (access.ErrLastOwner); see canLeave for the open pots. The household is
// then removed from the open pots it takes part in (none of them has an
// entry of it: a system step, since the pot members' delete policy belongs
// to the pot's creator and the admin), so later expenses are never shared
// to a household that is gone.
func (s *Service) Leave(ctx context.Context, userID, circleID, householdID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := lockCircle(ctx, tx, circleID); err != nil {
			return err
		}
		h, err := tx.GetCircleHousehold(ctx, db.GetCircleHouseholdParams{CircleID: circleID, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if !h.IsOwned && !sc.circle.IAmAdmin {
			return access.ErrForbidden
		}
		if h.IsAdmin {
			n, err := tx.CountCircleAdmins(ctx, circleID)
			if err != nil {
				return err
			}
			if n <= 1 {
				return access.ErrLastOwner
			}
		}
		pots, err := tx.OpenPotsOfHousehold(ctx, db.OpenPotsOfHouseholdParams{HouseholdID: householdID, CircleID: circleID})
		if err != nil {
			return err
		}
		// Lock every pot first (ascending ids), then read the positions:
		// an entry written meanwhile is either seen or waits for the leave.
		for _, id := range pots {
			if err := lockPot(ctx, tx, id); err != nil {
				return err
			}
		}
		if err := canLeave(ctx, tx, circleID, householdID, pots); err != nil {
			return err
		}
		n, err := tx.LeaveCircleHousehold(ctx, db.LeaveCircleHouseholdParams{CircleID: circleID, HouseholdID: householdID})
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrNotFound
		}
		if len(pots) == 0 {
			return nil
		}
		// System step, bounded to the household just validated as leaving
		// this circle under RLS.
		return tx.AsSystem(ctx, func() error {
			_, err := tx.DropIdlePotMemberships(ctx, db.DropIdlePotMembershipsParams{CircleID: circleID, HouseholdID: householdID})
			return err
		})
	})
}

// Reasons of a refused leave (details.reason of the 409), checked in this
// order: the first four over all the household's open pots, the last over
// every pot of the circle.
const (
	LeaveGap          = ConflictGap     // it is in the queue of an open gap
	LeaveOpenPosition = "open_position" // a non-zero position
	LeaveHasEntries   = "has_entries"   // entries: shares are computed over the whole expense
	LeaveCustodian    = "custodian"     // it keeps a fund's money
	// A transfer to it is still pending, in any pot (a closed one or a gap
	// too): once gone, the household no longer sees it, so nobody could
	// ever confirm or reject it.
	LeaveUnconfirmed = "unconfirmed_transfers"
)

// canLeave: a household cannot leave while, in any open pot of the circle,
// its position is not zero, it has entries, or it is the fund's custodian;
// nor while it is in the queue of an open gap (checked first); nor while a
// transfer to it waits for its decision in any pot of the circle (checked
// last: in an open pot that is already an entry).
// The pots are locked first (ascending ids), so an entry written meanwhile
// is either seen here or waits for the leave. A closed pot takes no entry
// and is reopened only under the circle lock, which the caller holds.
func canLeave(ctx context.Context, tx *store.Tx, circleID, householdID int64, pots []int64) error {
	for _, id := range pots {
		if err := lockPot(ctx, tx, id); err != nil {
			return err
		}
	}
	// First: a gap's queue holds every participant, so leaving would lose a
	// payer and a recipient (0009_gap.sql) — the gap is closed first, and
	// that is what the household is told rather than its gap position.
	inGap, err := gapMember(ctx, tx, circleID, householdID)
	if err != nil {
		return err
	}
	if inGap {
		return access.Conflict(LeaveGap)
	}
	if len(pots) > 0 {
		bal, err := balancesOf(ctx, tx, pots)
		if err != nil {
			return err
		}
		for _, id := range pots {
			for _, b := range bal[id] {
				if b.HouseholdID == householdID && b.NetMinor != 0 {
					return access.Conflict(LeaveOpenPosition)
				}
			}
		}
		for _, id := range pots {
			used, err := tx.PotHouseholdsWithEntries(ctx, id)
			if err != nil {
				return err
			}
			if slices.Contains(used, householdID) {
				return access.Conflict(LeaveHasEntries)
			}
		}
	}
	var custodian bool
	if err := tx.Raw.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM circle_pots
		WHERE circle_id = $1 AND closed_at IS NULL AND custodian_household_id = $2)`, circleID, householdID).Scan(&custodian); err != nil {
		return err
	}
	if custodian {
		return access.Conflict(LeaveCustodian)
	}
	// Uses circle_pot_entries_pending_idx; the caller is in the circle, so
	// RLS shows it every entry of the circle.
	var unconfirmed bool
	if err := tx.Raw.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM circle_pot_entries
		WHERE to_household_id = $2 AND confirm_status = 'pending' AND circle_id = $1)`, circleID, householdID).Scan(&unconfirmed); err != nil {
		return err
	}
	if unconfirmed {
		return access.Conflict(LeaveUnconfirmed)
	}
	return nil
}
