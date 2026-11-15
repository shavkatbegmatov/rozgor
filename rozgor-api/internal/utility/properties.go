package utility

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

var propertyKinds = map[string]bool{"house": true, "apartment": true, "dacha": true, "other": true}

const defaultPropertyKind = "house"

// PropertyInput creates (Name required) or changes a property; nil = unchanged.
type PropertyInput struct {
	Name     *string `json:"name"`
	Kind     *string `json:"kind"`
	Note     *string `json:"note"`
	Archived *bool   `json:"archived"` // update only
}

// Empty reports whether the input changes nothing.
func (in PropertyInput) Empty() bool {
	return in.Name == nil && in.Kind == nil && in.Note == nil && in.Archived == nil
}

func getProperty(ctx context.Context, tx *store.Tx, householdID, id int64) (db.Property, error) {
	p, err := tx.GetProperty(ctx, db.GetPropertyParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, access.ErrNotFound
	}
	return p, err
}

// applyProperty validates in onto next.
func applyProperty(f access.Fields, in PropertyInput, next *db.UpdatePropertyParams) {
	if in.Name != nil {
		name, reason := ledger.CleanText(*in.Name, maxName)
		if reason != "" {
			f.Set("name", reason)
		}
		next.Name = name
	}
	if in.Kind != nil {
		if !propertyKinds[*in.Kind] {
			f.Set("kind", httpx.ReasonInvalid)
		}
		next.Kind = *in.Kind
	}
	if in.Note != nil {
		note, reason := ledger.CleanNote(*in.Note, maxNote)
		if reason != "" {
			f.Set("note", reason)
		}
		next.Note = note
	}
	if in.Archived != nil {
		next.Archived = *in.Archived
	}
}

// ListProperties returns the household's properties (archived ones too when asked).
func (s *Service) ListProperties(ctx context.Context, userID, householdID int64, includeArchived bool) ([]Property, error) {
	out := []Property{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permRead); err != nil {
			return err
		}
		rows, err := tx.ListProperties(ctx, db.ListPropertiesParams{HouseholdID: householdID, IncludeArchived: includeArchived})
		for _, r := range rows {
			out = append(out, propertyFrom(r))
		}
		return err
	})
	return out, err
}

// CreateProperty adds a property (owner, adult); at most
// access.LimitProperties per household.
func (s *Service) CreateProperty(ctx context.Context, userID, householdID int64, in PropertyInput) (Property, error) {
	var out Property
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		f := access.Fields{}
		if in.Name == nil {
			f.Set("name", httpx.ReasonRequired)
		}
		if in.Archived != nil {
			f.Set("archived", access.ReasonNotAllowed)
		}
		next := db.UpdatePropertyParams{Kind: defaultPropertyKind}
		applyProperty(f, in, &next)
		if err := f.Err(); err != nil {
			return err
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitProperties); err != nil {
			return err
		}
		row, err := tx.CreateProperty(ctx, db.CreatePropertyParams{HouseholdID: householdID, Name: next.Name, Kind: next.Kind, Note: next.Note})
		if err != nil {
			return err
		}
		out = propertyFrom(row)
		return ledger.Audit(ctx, tx, householdID, m.ID, "property.create", row.ID, nil, out)
	})
	return out, err
}

// UpdateProperty edits or archives a property (owner, adult). The services of
// an archived property leave the lists and send no reminders.
func (s *Service) UpdateProperty(ctx context.Context, userID, householdID, id int64, in PropertyInput) (Property, error) {
	var out Property
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		cur, err := getProperty(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		next := db.UpdatePropertyParams{Name: cur.Name, Kind: cur.Kind, Note: cur.Note, Archived: cur.ArchivedAt != nil, ID: id, HouseholdID: householdID}
		f := access.Fields{}
		applyProperty(f, in, &next)
		if err := f.Err(); err != nil {
			return err
		}
		row, err := tx.UpdateProperty(ctx, next)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		out = propertyFrom(row)
		return ledger.Audit(ctx, tx, householdID, m.ID, "property.update", id, propertyFrom(cur), out)
	})
	return out, err
}
