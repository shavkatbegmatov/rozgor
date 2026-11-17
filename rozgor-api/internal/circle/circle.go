// Package circle implements the 5-bosqich family circles: several households
// (brothers' families, the parents' household) that share events and funds
// ("pots") and settle up between themselves.
//
// Privacy (migrations/0006_circles.sql, CLAUDE.md "Oila doirasi"): through a
// circle a user sees the circle, the label of every member household (the
// name it has in the circle), the pots and what was recorded in them, and the
// display name of an entry's author. Never another household's name, members,
// accounts, transactions or debts: no query of this package on the user path
// reads another household's own tables, and RLS (app_circle_ids) is the
// second line of defence.
//
// Roles (docs/openapi.yaml, "Oila doirasi"): a circle is seen by the owners
// and adults of its active member households, who act on behalf of those
// households only; for a proxy, viewer or child there is no circle (404). The
// circle admin is an owner of an admin household. A visible household or
// entry the caller may not act for is 403; anything outside the caller's
// circles is 404.
//
// A gap (rotating savings, migrations/0009_gap.sql, gap.go) is a pot of kind
// "gap" with its own settings and queue; its payments are ordinary transfer
// entries of the pot, confirmed through ConfirmEntry.
//
// Every user-facing method runs in one store.WithUser transaction. Creating a
// circle and joining one run on the system path (store.WithSystem) with
// explicit checks: the application role has no INSERT on circles and
// circle_households. Two narrow system steps run inside user transactions
// (store.Tx.AsSystem), after the user-path work was validated under RLS:
//
//   - names: the display names of entries' authors (EntryAuthorNames), only
//     for entries of circles the caller sees;
//   - notices: the notifications to other households' owners and adults
//     (notices.go), only about an entry the caller may act for.
//
// Xonadonlararo kommunal (utilities.go) adds three of the same kind: the
// shown fields of services shared with a circle the caller sees
// (sharedDetails), the authors' names of their payments, and the payment
// notices (utility_notices.go).
//
// Money is int64 minor units; a pot has one currency.
package circle

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Limits and bounds.
const (
	MaxNameRunes  = 80  // circle name, household label, pot title
	MaxNoteRunes  = 300 // pot and entry notes
	MaxPotMembers = 30
	MinPotMembers = 2
	MaxWeight     = 1000
	// MaxPotSum bounds the sum S of every amount recorded in one pot (any
	// kind or status). Every total, share and position of the pot is then at
	// most S in magnitude: paid + sent ≤ S, and received + share ≤ S (the
	// transfers received and the expenses shared are different entries). Any
	// subset of positions sums to within ±S as well (the positive ones sum to
	// at most Σ(paid + sent) ≤ S, the negative ones to at least −S). The
	// overview adds one such sum per open pot, at most access.LimitOpenPots
	// (100) per circle: |sum| ≤ 9·10^15 < 2^53, an exact integer in JavaScript.
	MaxPotSum int64 = 90_000_000_000_000
	// MaxPotEntries and MaxPendingFrom are the pot's entry limits, counted
	// under the pot lock: entries in a pot, pending transfers from one
	// household in a pot.
	MaxPotEntries  = 2000
	MaxPendingFrom = 20
	// MaxAmountMinor bounds one entry (and a fund's monthly contribution).
	MaxAmountMinor = ledger.MaxAmountMinor
	defaultPage    = 50
	maxPage        = 100
	minYear        = 1900
	maxYear        = 2200
	defaultZone    = "Asia/Tashkent"
)

// Pot kinds, entry kinds and confirmation states.
const (
	KindEvent    = "event"
	KindFund     = "fund"
	KindGap      = "gap" // 0009: a rotating savings pot (gap.go)
	KindExpense  = "expense"
	KindTransfer = "transfer"

	StatusNone      = "none"
	StatusPending   = "pending"
	StatusConfirmed = "confirmed"
	StatusRejected  = "rejected"
)

// Validation reasons of this package.
const (
	ReasonNotMember  = "not_member"  // a household that is not (or no longer) a member of the pot / circle
	ReasonDuplicate  = "duplicate"   // a household listed twice in members
	ReasonHasEntries = "has_entries" // members: a household with entries cannot be removed
	ReasonNoWeight   = "no_weight"   // members: the weights sum to zero
	ReasonSame       = "same_household"
	ReasonInFuture   = "in_future"
	ReasonCurrency   = "currency_mismatch" // record.accountId: an account in another currency
)

// Limit names of this package (details.limit of a 409 limit_reached) that
// are counted under the pot lock rather than through access.Limit.
const (
	LimitPotEntries       = "pot_entries"
	LimitPendingTransfers = "pending_transfers"
)

// ErrBotNotConfigured: invites need the Telegram bot (its username).
var ErrBotNotConfigured = errors.New("telegram bot not configured")

// Service implements circles, pots and entries.
type Service struct {
	Store  *store.Store
	Ledger *ledger.Service  // records "also in my ledger" (nil: one on Store)
	Now    func() time.Time // nil: time.Now
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) ledger() *ledger.Service {
	if s.Ledger != nil {
		return s.Ledger
	}
	return &ledger.Service{Store: s.Store, Now: s.Now}
}

func (s *Service) withUser(ctx context.Context, userID int64, fn func(tx *store.Tx) error) error {
	return access.Classify(ctx, s.Store.WithUser(ctx, userID, fn))
}

// ── Contract types ──────────────────────────────────────────────────────────

// Circle is the contract's Circle.
type Circle struct {
	ID         int64       `json:"id"`
	Name       string      `json:"name"`
	Archived   bool        `json:"archived"`
	IAmAdmin   bool        `json:"iAmAdmin"`
	Households []Household `json:"households"`
	CreatedAt  time.Time   `json:"createdAt"`
}

// Household is the contract's CircleHousehold: a label, never the name.
type Household struct {
	HouseholdID int64  `json:"householdId"`
	Label       string `json:"label"`
	IsAdmin     bool   `json:"isAdmin"`
	IsMine      bool   `json:"isMine"`
	// Active: still in the circle. A departed household (false) is listed
	// only while a pot references it, with its label alone (not admin, not mine).
	Active bool `json:"active"`
}

// Date is a civil date (YYYY-MM-DD on the wire, midnight UTC in Go).
type Date struct{ time.Time }

// MarshalJSON implements json.Marshaler.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.Format(time.DateOnly)) }

// UnmarshalJSON implements json.Unmarshaler.
func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

func validDate(t time.Time) bool { return t.Year() >= minYear && t.Year() <= maxYear }

// civil is the calendar date of t in loc, at midnight UTC.
func civil(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func location(tz string) *time.Location {
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation(defaultZone); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// occurredAt is when a ledger transaction for a civil date happens: now for
// today (or later), noon of that day in loc otherwise.
func occurredAt(date, now time.Time, loc *time.Location) time.Time {
	if !date.Before(civil(now, loc)) {
		return now
	}
	y, m, d := date.Date()
	return time.Date(y, m, d, 12, 0, 0, 0, loc)
}

// ── Scope: the circle as the caller sees it ─────────────────────────────────

// scope is a visible circle with its active households.
type scope struct {
	circle     db.GetCircleRow
	households []db.ListCircleHouseholdsRow
	byID       map[int64]db.ListCircleHouseholdsRow
}

// loadScope reads a circle the caller sees, or access.ErrNotFound.
func loadScope(ctx context.Context, tx *store.Tx, circleID int64) (*scope, error) {
	c, err := tx.GetCircle(ctx, circleID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, access.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	hs, err := tx.ListCircleHouseholds(ctx, []int64{circleID})
	if err != nil {
		return nil, err
	}
	sc := &scope{circle: c, households: hs, byID: make(map[int64]db.ListCircleHouseholdsRow, len(hs))}
	for _, h := range hs {
		sc.byID[h.HouseholdID] = h
	}
	return sc, nil
}

func (sc *scope) active(householdID int64) bool {
	_, ok := sc.byID[householdID]
	return ok
}

func (sc *scope) mine(householdID int64) bool { return sc.byID[householdID].IsMine }

// actFor checks that the caller may act for householdID in the circle: an
// active member household the caller is an owner or adult of. A household
// outside the circle is access.ErrNotFound; a member the caller cannot act
// for is access.ErrForbidden.
func (sc *scope) actFor(householdID int64) error {
	h, ok := sc.byID[householdID]
	switch {
	case !ok:
		return access.ErrNotFound
	case !h.IsMine:
		return access.ErrForbidden
	}
	return nil
}

// requireAdmin: only the circle admin.
func (sc *scope) requireAdmin() error {
	if !sc.circle.IAmAdmin {
		return access.ErrForbidden
	}
	return nil
}

// out is the contract's Circle: the active households, then the departed
// ones (label only) that a pot still references.
func (sc *scope) out(departed []db.ListDepartedCircleHouseholdsRow) Circle {
	c := Circle{
		ID: sc.circle.ID, Name: sc.circle.Name, Archived: sc.circle.ArchivedAt != nil, IAmAdmin: sc.circle.IAmAdmin,
		CreatedAt: sc.circle.CreatedAt.UTC(), Households: make([]Household, 0, len(sc.households)+len(departed)),
	}
	for _, h := range sc.households {
		c.Households = append(c.Households, Household{HouseholdID: h.HouseholdID, Label: h.Label, IsAdmin: h.IsAdmin, IsMine: h.IsMine, Active: true})
	}
	for _, h := range departed {
		if h.CircleID == sc.circle.ID {
			c.Households = append(c.Households, Household{HouseholdID: h.HouseholdID, Label: h.Label})
		}
	}
	return c
}

// circleOut is out with the departed households read for this circle.
func circleOut(ctx context.Context, tx *store.Tx, sc *scope) (Circle, error) {
	departed, err := tx.ListDepartedCircleHouseholds(ctx, []int64{sc.circle.ID})
	if err != nil {
		return Circle{}, err
	}
	return sc.out(departed), nil
}

// acting is the caller's membership in a household they act for (owner or
// adult), for its time zone and base currency and for ledger writes.
func acting(ctx context.Context, tx *store.Tx, userID, householdID int64) (access.Membership, error) {
	m, err := access.Load(ctx, tx, userID, householdID)
	if err != nil {
		return m, err
	}
	if !m.Can(access.ManageLedger) { // owner, adult
		return m, access.ErrForbidden
	}
	return m, nil
}

// lockPot serialises the writes of one pot (and the checks on its positions).
func lockPot(ctx context.Context, tx *store.Tx, potID int64) error {
	return access.XactLock(ctx, tx, access.LockClassPot, potID)
}

func lockCircle(ctx context.Context, tx *store.Tx, circleID int64) error {
	return access.XactLock(ctx, tx, access.LockClassCircle, circleID)
}

// ── Cursors ─────────────────────────────────────────────────────────────────

func encodeCursor(on time.Time, id int64) string {
	return base64.RawURLEncoding.EncodeToString([]byte(on.Format(time.DateOnly) + ":" + strconv.FormatInt(id, 10)))
}

// DecodeCursor parses a cursor of a pot's entries or the gift ledger.
func DecodeCursor(s string) (time.Time, int64, bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, 0, false
	}
	d, idStr, ok := strings.Cut(string(b), ":")
	if !ok {
		return time.Time{}, 0, false
	}
	on, err := time.Parse(time.DateOnly, d)
	if err != nil {
		return time.Time{}, 0, false
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		return time.Time{}, 0, false
	}
	return on, id, true
}

// EncodeCursor is the cursor after the row (on, id).
func EncodeCursor(on time.Time, id int64) string { return encodeCursor(on, id) }

// cleanName validates a single-line name (circle, label, title).
func cleanName(f access.Fields, field, s string) string {
	v, reason := ledger.CleanText(s, MaxNameRunes)
	if reason != "" {
		f.Set(field, reason)
	}
	return v
}

func cleanNote(f access.Fields, field, s string) string {
	v, reason := ledger.CleanNote(s, MaxNoteRunes)
	if reason != "" {
		f.Set(field, reason)
	}
	return v
}

// firstRunes cuts s to at most n characters (a household name as default label).
func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimSpace(string(r))
}
