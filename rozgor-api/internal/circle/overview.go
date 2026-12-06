package circle

import (
	"cmp"
	"context"
	"slices"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// MaxAwaiting bounds Overview.Awaiting.
const MaxAwaiting = 50

// Awaiting is a pending transfer the caller can decide, with its context.
type Awaiting struct {
	CircleID   int64  `json:"circleId"`
	CircleName string `json:"circleName"`
	PotID      int64  `json:"potId"`
	PotTitle   string `json:"potTitle"`
	PotKind    string `json:"potKind"` // a gap's payment: confirmed with "gapRecord", never "record"
	FromLabel  string `json:"fromLabel"`
	Entry      Entry  `json:"entry"`
}

// Position is the caller's position in one circle and currency: the sum of
// the non-zero nets of the households they act for over the open pots.
type Position struct {
	CircleID   int64  `json:"circleId"`
	CircleName string `json:"circleName"`
	Currency   string `json:"currency"`
	NetMinor   int64  `json:"netMinor"`
}

// Overview is the contract's CirclesOverview.
type Overview struct {
	Awaiting  []Awaiting `json:"awaiting"`
	Positions []Position `json:"positions"`
}

// Overview answers the Home screen in a fixed number of queries (eight,
// whatever the number of circles and pots): the pending transfers the
// caller can decide (newest first, at most MaxAwaiting) and the caller's
// positions in open pots of circles that are not archived, per circle and
// currency, over the households the caller acts for (owner or adult, active
// in the circle). A user without circles gets two empty lists.
func (s *Service) Overview(ctx context.Context, userID int64) (Overview, error) {
	out := Overview{Awaiting: []Awaiting{}, Positions: []Position{}}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		rows, err := tx.OverviewAwaiting(ctx, MaxAwaiting)
		if err != nil {
			return err
		}
		ids := make([]int64, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		names, err := authorNames(ctx, tx, ids)
		if err != nil {
			return err
		}
		potIDs := make([]int64, len(rows))
		for i, r := range rows {
			potIDs[i] = r.PotID
		}
		kinds, err := potKinds(ctx, tx, potIDs)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Awaiting = append(out.Awaiting, Awaiting{
				CircleID: r.CircleID, CircleName: r.CircleName, PotID: r.PotID, PotTitle: r.PotTitle, PotKind: kinds[r.PotID],
				FromLabel: r.FromLabel,
				Entry: Entry{
					ID: r.ID, Kind: r.Kind, FromHouseholdID: r.FromHouseholdID, ToHouseholdID: r.ToHouseholdID,
					AmountMinor: r.AmountMinor, Currency: r.Currency, OccurredOn: Date{r.OccurredOn}, Note: r.Note,
					ConfirmStatus: r.ConfirmStatus, CreatedByName: names[r.ID],
					CanEdit: !r.PotClosed && r.FromMine, CanConfirm: true,
					CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
				},
			})
		}

		all, err := tx.OverviewPots(ctx)
		if err != nil || len(all) == 0 {
			return err
		}
		allIDs := make([]int64, len(all))
		for i, p := range all {
			allIDs[i] = p.ID
		}
		// A gap's positions (early recipients behind, late ones ahead) are
		// settled by its later rounds, not owed now: they are left out.
		gaps, err := gapIDs(ctx, tx, allIDs)
		if err != nil {
			return err
		}
		pots := all[:0]
		for _, p := range all {
			if !gaps[p.ID] {
				pots = append(pots, p)
			}
		}
		if len(pots) == 0 {
			return nil
		}
		potIDs = make([]int64, len(pots))
		circleSet := map[int64]bool{}
		var circleIDs []int64
		for i, p := range pots {
			potIDs[i] = p.ID
			if !circleSet[p.CircleID] {
				circleSet[p.CircleID] = true
				circleIDs = append(circleIDs, p.CircleID)
			}
		}
		hs, err := tx.ListCircleHouseholds(ctx, circleIDs)
		if err != nil {
			return err
		}
		mine := map[[2]int64]bool{} // (circle, household) the caller acts for
		for _, h := range hs {
			if h.IsMine {
				mine[[2]int64{h.CircleID, h.HouseholdID}] = true
			}
		}
		states, err := statesOf(ctx, tx, potIDs)
		if err != nil {
			return err
		}
		type key struct {
			circle   int64
			currency string
		}
		sums := map[key]int64{}
		circleName := map[int64]string{}
		for _, p := range pots {
			circleName[p.CircleID] = p.CircleName
			for _, b := range states[p.ID].balances {
				if mine[[2]int64{p.CircleID, b.HouseholdID}] {
					sums[key{p.CircleID, p.Currency}] += b.NetMinor
				}
			}
		}
		for k, v := range sums {
			if v != 0 {
				out.Positions = append(out.Positions, Position{CircleID: k.circle, CircleName: circleName[k.circle], Currency: k.currency, NetMinor: v})
			}
		}
		slices.SortFunc(out.Positions, func(a, b Position) int {
			if c := cmp.Compare(a.CircleID, b.CircleID); c != 0 {
				return c
			}
			return cmp.Compare(a.Currency, b.Currency)
		})
		return nil
	})
	return out, err
}
