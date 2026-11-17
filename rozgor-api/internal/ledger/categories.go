package ledger

import (
	"context"
	"math"
	"regexp"
	"slices"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Category rules.
const (
	DefaultIcon         = "tag"
	ReasonNotTopLevel   = "not_top_level"
	ReasonHasChildren   = "has_children"
	ReasonSelfReference = "self_reference"
)

var iconRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

// CategoryCreate is a request to add a category.
type CategoryCreate struct {
	Kind     string // expense | income
	Name     string
	Icon     string // "": DefaultIcon
	ParentID *int64 // a top-level category of the same kind
}

// CategoryPatch changes a category; the kind never changes.
type CategoryPatch struct {
	Name      *string
	Icon      *string
	ParentID  httpx.Optional[int64]
	SortOrder *int64
	Archived  *bool
}

// ListCategories returns categories ordered by kind, sortOrder, id (a child
// reads them too, to record its expenses).
func (s *Service) ListCategories(ctx context.Context, userID, householdID int64, includeArchived bool) ([]Category, error) {
	out := []Category{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet); err != nil {
			return err
		}
		rows, err := tx.ListCategories(ctx, db.ListCategoriesParams{HouseholdID: householdID, IncludeArchived: includeArchived})
		for _, c := range rows {
			out = append(out, categoryFrom(c))
		}
		return err
	})
	return out, err
}

// lockCategories row-locks the household's categories with the given ids in
// id order and returns them by id; an id that is not in the household is
// ErrNotFound. Every write that depends on another category's state (adding
// a child, re-parenting, archiving a parent) locks all categories it involves
// first, so two such writes cannot both pass their checks on stale data —
// e.g. "A under B" and "B under A" at the same time cannot form a cycle.
func lockCategories(ctx context.Context, tx *store.Tx, householdID int64, ids ...int64) (map[int64]db.Category, error) {
	rows, err := tx.LockCategories(ctx, db.LockCategoriesParams{HouseholdID: householdID, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[int64]db.Category, len(rows))
	for _, c := range rows {
		out[c.ID] = c
	}
	for _, id := range ids {
		if _, ok := out[id]; !ok {
			return nil, access.ErrNotFound
		}
	}
	return out, nil
}

// checkParent enforces the two-level rule for a (new) parent of a category of
// kind. parent must have been locked by lockCategories.
func checkParent(parent db.Category, kind string) error {
	switch {
	case parent.ParentID != nil:
		return access.Invalid("parentId", ReasonNotTopLevel)
	case parent.Kind != kind:
		return access.Invalid("parentId", ReasonKindMismatch)
	case parent.ArchivedAt != nil:
		return access.Archived("parentId")
	}
	return nil
}

// CreateCategory adds a category at the end of its level.
func (s *Service) CreateCategory(ctx context.Context, userID, householdID int64, in CategoryCreate) (Category, error) {
	var out Category
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		f := access.Fields{}
		if in.Kind != TypeExpense && in.Kind != TypeIncome {
			f.Set("kind", httpx.ReasonInvalid)
		}
		name, reason := CleanText(in.Name, maxNameRunes)
		if reason != "" {
			f.Set("name", reason)
		}
		icon := in.Icon
		if icon == "" {
			icon = DefaultIcon
		} else if !iconRe.MatchString(icon) {
			f.Set("icon", httpx.ReasonInvalid)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if in.ParentID != nil {
			locked, err := lockCategories(ctx, tx, householdID, *in.ParentID)
			if err != nil {
				return err
			}
			if err := checkParent(locked[*in.ParentID], in.Kind); err != nil {
				return err
			}
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitCategories); err != nil {
			return err
		}
		sort, err := tx.NextCategorySortOrder(ctx, db.NextCategorySortOrderParams{HouseholdID: householdID, Kind: in.Kind, ParentID: in.ParentID})
		if err != nil {
			return err
		}
		c, err := tx.CreateCategory(ctx, db.CreateCategoryParams{
			HouseholdID: householdID, Kind: in.Kind, ParentID: in.ParentID, Name: name, Icon: icon, SortOrder: sort,
		})
		if err != nil {
			return err
		}
		out = categoryFrom(c)
		return Audit(ctx, tx, householdID, m.ID, "category.create", c.ID, nil, out)
	})
	return out, err
}

// UpdateCategory edits, re-parents or archives a category. Archiving a
// parent archives its children too; un-archiving a child whose parent stays
// archived is ErrArchived.
func (s *Service) UpdateCategory(ctx context.Context, userID, householdID, id int64, p CategoryPatch) (Category, error) {
	var out Category
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		f := access.Fields{}
		var name string
		if p.Name != nil {
			var reason string
			if name, reason = CleanText(*p.Name, maxNameRunes); reason != "" {
				f.Set("name", reason)
			}
		}
		if p.Icon != nil && !iconRe.MatchString(*p.Icon) {
			f.Set("icon", httpx.ReasonInvalid)
		}
		if p.SortOrder != nil && (*p.SortOrder < math.MinInt32 || *p.SortOrder > math.MaxInt32) {
			f.Set("sortOrder", access.ReasonOutOfRange)
		}
		if p.ParentID.Set && !p.ParentID.Null && p.ParentID.Value == id {
			f.Set("parentId", ReasonSelfReference)
		}
		if err := f.Err(); err != nil {
			return err
		}

		// Lock the category, its new parent and (to un-archive) its current
		// parent, all in id order. The unlocked read only decides which rows.
		peek, err := categoryRef(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		if peek.SystemKey != nil && *peek.SystemKey == SystemKeySecret {
			return access.ErrForbidden // "Sirli xarajat" is the system's (secret.go)
		}
		ids := []int64{id}
		if p.ParentID.Set && !p.ParentID.Null {
			ids = append(ids, p.ParentID.Value)
		}
		if peek.ParentID != nil {
			ids = append(ids, *peek.ParentID)
		}
		slices.Sort(ids)
		locked, err := lockCategories(ctx, tx, householdID, slices.Compact(ids)...)
		if err != nil {
			return err
		}
		cur := locked[id]
		before := categoryFrom(cur)
		next := db.UpdateCategoryParams{
			ParentID: cur.ParentID, Name: cur.Name, Icon: cur.Icon, SortOrder: cur.SortOrder,
			Archived: cur.ArchivedAt != nil, ID: id, HouseholdID: householdID,
		}
		if p.Name != nil {
			next.Name = name
		}
		if p.Icon != nil {
			next.Icon = *p.Icon
		}
		if p.SortOrder != nil {
			next.SortOrder = int32(*p.SortOrder)
		}
		if p.Archived != nil {
			next.Archived = *p.Archived
		}
		if p.ParentID.Set {
			next.ParentID = p.ParentID.Ptr()
			changed := next.ParentID != nil && (cur.ParentID == nil || *cur.ParentID != *next.ParentID)
			if changed {
				if err := checkParent(locked[*next.ParentID], cur.Kind); err != nil {
					return err
				}
				// Archived children count too: un-archiving one must not create a third level.
				hasChildren, err := tx.CategoryHasChildren(ctx, db.CategoryHasChildrenParams{ID: &id, HouseholdID: householdID})
				if err != nil {
					return err
				}
				if hasChildren {
					return access.Invalid("parentId", ReasonHasChildren)
				}
			}
		}
		// Un-archiving under an archived parent is refused (a new parent was
		// checked by checkParent above).
		if cur.ArchivedAt != nil && !next.Archived && next.ParentID != nil {
			parent, ok := locked[*next.ParentID]
			if !ok {
				return access.ErrConflict // re-parented by someone else between the read and the lock
			}
			if parent.ArchivedAt != nil {
				return access.Archived("parentId")
			}
		}
		c, err := tx.UpdateCategory(ctx, next)
		if err != nil {
			return err
		}
		out = categoryFrom(c)
		if err := Audit(ctx, tx, householdID, m.ID, "category.update", id, before, out); err != nil {
			return err
		}
		if !next.Archived || cur.ArchivedAt != nil {
			return nil
		}
		children, err := tx.ArchiveChildCategories(ctx, db.ArchiveChildCategoriesParams{HouseholdID: householdID, ParentID: &id})
		if err != nil {
			return err
		}
		for _, ch := range children {
			after := categoryFrom(ch)
			was := after
			was.Archived = false
			if err := Audit(ctx, tx, householdID, m.ID, "category.update", ch.ID, was, after); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
