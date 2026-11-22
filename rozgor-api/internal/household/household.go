// Package household implements households and the /me endpoints.
package household

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// MaxCreatedPerUser is the number of (non-archived) households one user may create.
const MaxCreatedPerUser = 10

var (
	// ErrNotFound covers both "does not exist" and "not a member".
	ErrNotFound = errors.New("household not found")
	// ErrLimit means the user already created MaxCreatedPerUser households.
	ErrLimit = errors.New("household limit reached")
)

// Household is the contract's Household schema.
type Household struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	BaseCurrency string    `json:"baseCurrency"`
	Timezone     string    `json:"timezone"`
	MyRole       string    `json:"myRole"`
	MyMemberID   int64     `json:"myMemberId"`
	MemberCount  int       `json:"memberCount"`
	CreatedAt    time.Time `json:"createdAt"`
}

// Member is the contract's Member schema.
type Member struct {
	ID          int64     `json:"id"`
	UserID      *int64    `json:"userId"`
	DisplayName string    `json:"displayName"`
	Role        string    `json:"role"`
	IsVirtual   bool      `json:"isVirtual"`
	IsMe        bool      `json:"isMe"`
	Username    *string   `json:"username"`
	PhotoURL    *string   `json:"photoUrl"`
	JoinedAt    time.Time `json:"joinedAt"`
}

// Detail is the contract's HouseholdDetail schema.
type Detail struct {
	Household
	Members []Member `json:"members"`
}

// CreateInput is a validated creation request.
type CreateInput struct {
	Name         string
	DisplayName  string
	BaseCurrency string
	Timezone     string
	// TimezoneGiven: Timezone was in the request (an unusable one is a 422);
	// otherwise it is the creator's default and falls back to DefaultTimezone.
	TimezoneGiven bool
}

// Service reads households under RLS and creates them on the system path.
type Service struct {
	Store *store.Store
	Now   func() time.Time // nil: time.Now (invite expiry)
}

// List returns the households userID is an active member of.
func (s *Service) List(ctx context.Context, userID int64) ([]Household, error) {
	var out []Household
	err := s.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		var err error
		out, err = listTx(ctx, tx, userID)
		return err
	})
	return out, err
}

func listTx(ctx context.Context, tx *store.Tx, userID int64) ([]Household, error) {
	rows, err := tx.ListMyHouseholds(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Household, 0, len(rows))
	for _, r := range rows {
		out = append(out, Household{
			ID: r.ID, Name: r.Name, BaseCurrency: r.BaseCurrency, Timezone: r.Timezone,
			MyRole: r.MyRole, MyMemberID: r.MyMemberID, MemberCount: int(r.MemberCount),
			CreatedAt: r.CreatedAt.UTC(),
		})
	}
	return out, nil
}

// Get returns one household with its members, or ErrNotFound when userID is
// not a member (RLS hides foreign rows, so this is indistinguishable from absence).
func (s *Service) Get(ctx context.Context, userID, householdID int64) (Detail, error) {
	var out Detail
	err := s.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		r, err := tx.GetMyHousehold(ctx, db.GetMyHouseholdParams{UserID: userID, ID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		out.Household = Household{
			ID: r.ID, Name: r.Name, BaseCurrency: r.BaseCurrency, Timezone: r.Timezone,
			MyRole: r.MyRole, MyMemberID: r.MyMemberID, MemberCount: int(r.MemberCount),
			CreatedAt: r.CreatedAt.UTC(),
		}
		members, err := tx.ListHouseholdMembers(ctx, householdID)
		if err != nil {
			return err
		}
		out.Members = make([]Member, 0, len(members))
		for _, m := range members {
			out.Members = append(out.Members, Member{
				ID: m.ID, UserID: m.UserID, DisplayName: m.DisplayName, Role: m.Role,
				IsVirtual: m.UserID == nil, IsMe: m.UserID != nil && *m.UserID == userID,
				Username: m.Username, PhotoURL: m.PhotoUrl, JoinedAt: m.CreatedAt.UTC(),
			})
		}
		return nil
	})
	return out, err
}

// Create opens a household with the creator as owner (system path: a user
// cannot insert their own owner membership under RLS), then reads it back
// under RLS.
func (s *Service) Create(ctx context.Context, user db.User, in CreateInput) (Detail, error) {
	var id int64
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		// Serialise concurrent creations by the same user so the limit holds.
		if _, err := tx.LockUser(ctx, user.ID); err != nil {
			return err
		}
		n, err := tx.CountActiveHouseholdsCreatedBy(ctx, user.ID)
		if err != nil {
			return err
		}
		if n >= MaxCreatedPerUser {
			return ErrLimit
		}
		ok, err := timezoneOK(ctx, tx, in.Timezone)
		if err != nil {
			return err
		}
		switch {
		case !ok && in.TimezoneGiven:
			return access.Invalid("timezone", httpx.ReasonInvalid)
		case !ok:
			in.Timezone = DefaultTimezone
		}
		id, err = tx.CreateHousehold(ctx, db.CreateHouseholdParams{
			Name: in.Name, BaseCurrency: in.BaseCurrency, Timezone: in.Timezone, CreatedBy: user.ID,
		})
		if err != nil {
			return err
		}
		uid := user.ID
		memberID, err := tx.CreateMembership(ctx, db.CreateMembershipParams{
			HouseholdID: id, UserID: &uid, Role: "owner", DisplayName: in.DisplayName,
		})
		if err != nil {
			return err
		}
		// Default categories and the owner's cash wallet, in the same
		// transaction and in the creator's language.
		if _, err = tx.Raw.Exec(ctx, "SELECT seed_household_defaults($1, $2)", id, memberID); err != nil {
			return err
		}
		if err := localizeCategories(ctx, tx, id, user.Locale); err != nil {
			return err
		}
		return localizeWallet(ctx, tx, id, memberID, user.Locale)
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, user.ID, id)
}
