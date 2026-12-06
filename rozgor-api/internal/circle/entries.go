package circle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Entry is the contract's PotEntry. Nothing of the author but the display
// name: no user or member id.
type Entry struct {
	ID              int64     `json:"id"`
	Kind            string    `json:"kind"`
	FromHouseholdID int64     `json:"fromHouseholdId"`
	ToHouseholdID   *int64    `json:"toHouseholdId"`
	AmountMinor     int64     `json:"amountMinor"`
	Currency        string    `json:"currency"`
	OccurredOn      Date      `json:"occurredOn"`
	Note            string    `json:"note"`
	ConfirmStatus   string    `json:"confirmStatus"`
	CreatedByName   string    `json:"createdByName"`
	CanEdit         bool      `json:"canEdit"`
	CanConfirm      bool      `json:"canConfirm"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// Version is the entry's version for ConfirmEntry (its updated_at in Unix
// microseconds, as notify.CircleEntryPayload.Version carries it).
func (e Entry) Version() int64 { return e.UpdatedAt.UnixMicro() }

// EntryPage is one page of a pot's entries.
type EntryPage struct {
	Items      []Entry `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// Record asks to write the entry into the caller's own household ledger
// too (the contract's PotRecord): an account and a category of that household.
type Record struct {
	AccountID  int64
	CategoryID int64
}

// EntryCreate is a request to record an entry.
type EntryCreate struct {
	Kind            string
	FromHouseholdID int64
	ToHouseholdID   *int64 // transfer only
	AmountMinor     int64
	OccurredOn      *time.Time
	Note            string
	ClientID        string // optional UUID, unique per author and pot
	Record          *Record
	Source          string // ledger.SourceApp (default) or ledger.SourceBot, for the recorded transaction
	// gapRound: a gap payment of this round (PayRound only); a gap takes no
	// other entry.
	gapRound int
	// gapRecord (PayRound only): also record the payment as a transfer into
	// the household's gap account (gap_ledger.go).
	gapRecord *GapRecord
}

// EntryPatch corrects an entry; nil = unchanged.
type EntryPatch struct {
	AmountMinor   *int64
	ToHouseholdID *int64
	OccurredOn    *time.Time
	Note          *string
}

// Empty reports whether the patch changes nothing.
func (p EntryPatch) Empty() bool {
	return p.AmountMinor == nil && p.ToHouseholdID == nil && p.OccurredOn == nil && p.Note == nil
}

// ErrChanged: the entry changed after the version the caller decided on
// (wraps access.ErrConflict).
var ErrChanged = fmt.Errorf("circle: entry changed since it was shown: %w", access.ErrConflict)

func entryOut(e db.CirclePotEntry, sc *scope, closed bool, names map[int64]string) Entry {
	return Entry{
		ID: e.ID, Kind: e.Kind, FromHouseholdID: e.FromHouseholdID, ToHouseholdID: e.ToHouseholdID,
		AmountMinor: e.AmountMinor, Currency: e.Currency, OccurredOn: Date{e.OccurredOn}, Note: e.Note,
		ConfirmStatus: e.ConfirmStatus, CreatedByName: names[e.ID],
		CanEdit: !closed && sc.mine(e.FromHouseholdID),
		CanConfirm: e.Kind == KindTransfer && e.ConfirmStatus == StatusPending && e.ToHouseholdID != nil &&
			sc.mine(*e.ToHouseholdID) && sc.circle.ArchivedAt == nil,
		CreatedAt: e.CreatedAt.UTC(), UpdatedAt: e.UpdatedAt.UTC(),
	}
}

// authorNames is the names step: the display names of the entries' authors,
// read as the connection owner (the authors may be members of other
// households, whom the application role cannot read). The query itself only
// answers for entries of circles the caller sees and returns nothing but a
// name per entry id.
func authorNames(ctx context.Context, tx *store.Tx, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	err := tx.AsSystem(ctx, func() error {
		rows, err := tx.EntryAuthorNames(ctx, ids)
		for _, r := range rows {
			out[r.ID] = r.Name
		}
		return err
	})
	return out, err
}

func oneOut(ctx context.Context, tx *store.Tx, sc *scope, pot db.CirclePot, e db.CirclePotEntry) (Entry, error) {
	names, err := authorNames(ctx, tx, []int64{e.ID})
	if err != nil {
		return Entry{}, err
	}
	return entryOut(e, sc, pot.ClosedAt != nil, names), nil
}

func getEntry(ctx context.Context, tx *store.Tx, circleID, potID, id int64) (db.CirclePotEntry, error) {
	e, err := tx.GetPotEntry(ctx, db.GetPotEntryParams{ID: id, PotID: potID, CircleID: circleID})
	if errors.Is(err, pgx.ErrNoRows) {
		return e, access.ErrNotFound
	}
	return e, err
}

// ListEntries returns a page of the pot's entries, newest first.
func (s *Service) ListEntries(ctx context.Context, userID, circleID, potID int64, limit int, cursor string) (EntryPage, error) {
	out := EntryPage{Items: []Entry{}}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		f := access.Fields{}
		if limit == 0 {
			limit = defaultPage
		}
		if limit < 1 || limit > maxPage {
			f.Set("limit", access.ReasonOutOfRange)
		}
		var cursorOn *time.Time
		var cursorID int64
		if cursor != "" {
			on, id, ok := DecodeCursor(cursor)
			if !ok {
				f.Set("cursor", httpx.ReasonInvalid)
			}
			cursorOn, cursorID = &on, id
		}
		if err := f.Err(); err != nil {
			return err
		}
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getPot(ctx, tx, circleID, potID)
		if err != nil {
			return err
		}
		rows, err := tx.ListPotEntries(ctx, db.ListPotEntriesParams{
			PotID: potID, CircleID: circleID, CursorOn: cursorOn, CursorID: cursorID, Lim: int32(limit + 1),
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			c := encodeCursor(last.OccurredOn, last.ID)
			out.NextCursor = &c
		}
		ids := make([]int64, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		names, err := authorNames(ctx, tx, ids)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Items = append(out.Items, entryOut(r, sc, pot.ClosedAt != nil, names))
		}
		return nil
	})
	return out, err
}

func parseUUID(s string) (pgtype.UUID, bool) {
	var u pgtype.UUID
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return u, false
	}
	b, err := hex.DecodeString(s[0:8] + s[9:13] + s[14:18] + s[19:23] + s[24:])
	if err != nil || len(b) != 16 {
		return u, false
	}
	copy(u.Bytes[:], b)
	u.Valid = true
	return u, true
}

func sameEntry(in EntryCreate, e db.CirclePotEntry) bool {
	if in.Kind != e.Kind || in.FromHouseholdID != e.FromHouseholdID || in.AmountMinor != e.AmountMinor {
		return false
	}
	if (in.ToHouseholdID == nil) != (e.ToHouseholdID == nil) {
		return false
	}
	return in.ToHouseholdID == nil || *in.ToHouseholdID == *e.ToHouseholdID
}

func potMembers(ctx context.Context, tx *store.Tx, potID int64) (map[int64]bool, error) {
	rows, err := tx.PotMembers(ctx, []int64{potID})
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(rows))
	for _, r := range rows {
		out[r.HouseholdID] = true
	}
	return out, nil
}

// checkCounterpart validates the receiving household of a transfer: in the
// circle at some point and a pot member (else 404), active in the circle and
// a pot member (else 422 not_member), not the sender.
func checkCounterpart(f access.Fields, sc *scope, members map[int64]bool, from, to int64) error {
	switch {
	case !sc.active(to) && !members[to]:
		return access.ErrNotFound
	case to == from:
		f.Set("toHouseholdId", ReasonSame)
	case !sc.active(to) || !members[to]:
		f.Set("toHouseholdId", ReasonNotMember)
	}
	return nil
}

// checkRecord validates a record's account before anything is written: an
// account of the acting household (else 404) in the pot's currency (else
// access.ErrCurrencyMismatch). The ledger re-checks it all.
func checkRecord(ctx context.Context, tx *store.Tx, householdID int64, r *Record, currency string) error {
	if r == nil {
		return nil
	}
	f := access.Fields{}
	if r.AccountID <= 0 {
		f.Set("record.accountId", httpx.ReasonRequired)
	}
	if r.CategoryID <= 0 {
		f.Set("record.categoryId", httpx.ReasonRequired)
	}
	if err := f.Err(); err != nil {
		return err
	}
	cur, err := tx.AccountCurrency(ctx, db.AccountCurrencyParams{ID: r.AccountID, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err != nil {
		return err
	}
	if cur != currency {
		return access.ErrCurrencyMismatch
	}
	return nil
}

// recordInLedger writes the entry's amount into m's household ledger
// (an expense or an income) in the same database transaction.
func (s *Service) recordInLedger(ctx context.Context, tx *store.Tx, m access.Membership, typ string, r *Record,
	amount int64, on time.Time, pot db.CirclePot, note, source string) error {
	at := occurredAt(on, s.now(), location(m.Timezone))
	_, err := s.ledger().CreateTransactionTx(ctx, tx, m, ledger.NewTransaction{
		Type: typ, AmountMinor: amount, AccountID: r.AccountID, CategoryID: r.CategoryID,
		OccurredAt: &at, Note: ledgerNote(pot, note), Source: source,
	})
	return ledger.PrefixFields(err, "record.")
}

// ledgerNote is the note of a transaction recorded from a pot's entry: the
// pot's title, then the entry's note.
func ledgerNote(pot db.CirclePot, note string) string {
	if note == "" {
		return pot.Title
	}
	return pot.Title + ": " + note
}

func checkBounds(ctx context.Context, tx *store.Tx, potID int64) error {
	ok, err := tx.PotWithinBounds(ctx, db.PotWithinBoundsParams{Max: MaxPotSum, PotID: potID})
	if err != nil {
		return err
	}
	if !ok {
		return access.Invalid("amountMinor", access.ReasonOutOfRange)
	}
	return nil
}

// CreateEntry records an expense or a transfer on behalf of
// in.FromHouseholdID (a household the caller is an owner or adult of; both
// households pot members). A transfer waits for the receiving household's
// confirmation. With Record the amount is also written into the caller's
// household ledger as an expense, in the same database transaction. A
// repeated ClientID returns the stored entry (created false) when it
// describes the same entry, else access.ErrConflict.
func (s *Service) CreateEntry(ctx context.Context, userID, circleID, potID int64, in EntryCreate) (out Entry, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		var err error
		out, created, err = s.createEntry(ctx, tx, userID, circleID, potID, in)
		return err
	})
	if err != nil {
		return Entry{}, false, err
	}
	return out, created, nil
}

// createEntry is CreateEntry inside the caller's user transaction.
func (s *Service) createEntry(ctx context.Context, tx *store.Tx, userID, circleID, potID int64, in EntryCreate) (out Entry, created bool, err error) {
	err = func() error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getPot(ctx, tx, circleID, potID)
		if err != nil {
			return err
		}
		if (pot.Kind == KindGap) != (in.gapRound > 0) {
			return access.Conflict(ConflictGap) // a gap's payments come from PayRound
		}
		if err := sc.actFor(in.FromHouseholdID); err != nil {
			return err
		}
		var clientID pgtype.UUID
		if in.ClientID != "" {
			var ok bool
			if clientID, ok = parseUUID(in.ClientID); !ok {
				return access.Invalid("clientId", httpx.ReasonInvalid)
			}
		}
		if err := lockPot(ctx, tx, potID); err != nil {
			return err
		}
		// After the lock: a household that left, or a pot closed, meanwhile is
		// seen as it is now.
		if sc, err = loadScope(ctx, tx, circleID); err != nil {
			return err
		}
		if pot, err = getPot(ctx, tx, circleID, potID); err != nil {
			return err
		}
		if err := sc.actFor(in.FromHouseholdID); err != nil {
			return err
		}
		if clientID.Valid {
			e, err := tx.GetPotEntryByClientID(ctx, db.GetPotEntryByClientIDParams{PotID: potID, CreatedBy: userID, ClientID: clientID})
			if err == nil {
				if !sameEntry(in, e) {
					return access.ErrConflict
				}
				out, err = oneOut(ctx, tx, sc, pot, e)
				return err
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		m, err := acting(ctx, tx, userID, in.FromHouseholdID)
		if err != nil {
			return err
		}
		members, err := potMembers(ctx, tx, potID)
		if err != nil {
			return err
		}

		f := access.Fields{}
		status := StatusNone
		switch in.Kind {
		case KindExpense:
			if in.ToHouseholdID != nil {
				f.Set("toHouseholdId", access.ReasonNotAllowed)
			}
		case KindTransfer:
			status = StatusPending
			if in.ToHouseholdID == nil {
				f.Set("toHouseholdId", httpx.ReasonRequired)
			} else if err := checkCounterpart(f, sc, members, in.FromHouseholdID, *in.ToHouseholdID); err != nil {
				return err
			}
		case "":
			f.Set("kind", httpx.ReasonRequired)
		default:
			f.Set("kind", httpx.ReasonInvalid)
		}
		if !members[in.FromHouseholdID] {
			f.Set("fromHouseholdId", ReasonNotMember)
		}
		if in.AmountMinor < 1 || in.AmountMinor > MaxAmountMinor {
			f.Set("amountMinor", access.ReasonOutOfRange)
		}
		today := civil(s.now(), location(m.Timezone))
		on := today
		if in.OccurredOn != nil {
			on = *in.OccurredOn
			switch {
			case !validDate(on):
				f.Set("occurredOn", access.ReasonOutOfRange)
			case on.After(today):
				f.Set("occurredOn", ReasonInFuture)
			}
		}
		note := cleanNote(f, "note", in.Note)
		source := in.Source
		if source == "" {
			source = ledger.SourceApp
		}
		if source != ledger.SourceApp && source != ledger.SourceBot {
			f.Set("source", httpx.ReasonInvalid)
		}
		if err := f.Err(); err != nil {
			return err
		}
		switch {
		case sc.circle.ArchivedAt != nil:
			return access.Archived("circleId")
		case pot.ClosedAt != nil:
			return access.Archived("potId")
		}
		if n, err := tx.CountPotEntries(ctx, potID); err != nil {
			return err
		} else if n >= MaxPotEntries {
			return &access.LimitError{Kind: LimitPotEntries, Max: MaxPotEntries}
		}
		if in.Kind == KindTransfer {
			if err := checkPendingRoom(ctx, tx, potID, in.FromHouseholdID, 0); err != nil {
				return err
			}
		}
		if err := checkRecord(ctx, tx, in.FromHouseholdID, in.Record, pot.Currency); err != nil {
			return err
		}
		if err := checkGapRecord(ctx, tx, in.FromHouseholdID, in.gapRecord, pot.Currency, "record"); err != nil {
			return err
		}
		params := db.InsertPotEntryParams{
			PotID: potID, CircleID: circleID, Kind: in.Kind, FromHouseholdID: in.FromHouseholdID,
			ToHouseholdID: in.ToHouseholdID, AmountMinor: in.AmountMinor, Currency: pot.Currency, OccurredOn: on,
			Note: note, ConfirmStatus: status, ClientID: clientID, CreatedBy: userID,
		}
		var e db.CirclePotEntry
		if in.gapRound > 0 {
			e, err = insertGapEntry(ctx, tx, params, in.gapRound)
		} else {
			e, err = tx.InsertPotEntry(ctx, params)
		}
		if errors.Is(err, pgx.ErrNoRows) && clientID.Valid {
			// The same author committed this key concurrently.
			if e, err = tx.GetPotEntryByClientID(ctx, db.GetPotEntryByClientIDParams{PotID: potID, CreatedBy: userID, ClientID: clientID}); err != nil {
				return err
			}
			if !sameEntry(in, e) {
				return access.ErrConflict
			}
			out, err = oneOut(ctx, tx, sc, pot, e)
			return err
		}
		if err != nil {
			return err
		}
		if err := boundsOf(ctx, tx, pot); err != nil {
			return err
		}
		if in.Record != nil {
			if err := s.recordInLedger(ctx, tx, m, ledger.TypeExpense, in.Record, in.AmountMinor, on, pot, note, source); err != nil {
				return err
			}
		}
		if in.gapRecord != nil {
			if err := s.recordGap(ctx, tx, m, pot, in.gapRecord, true, in.AmountMinor, on, note, source, "record"); err != nil {
				return err
			}
		}
		if err := s.noticeEntry(ctx, tx, e.ID, notify.ReasonCreated); err != nil {
			return err
		}
		created = true
		out, err = oneOut(ctx, tx, sc, pot, e)
		return err
	}()
	return out, created, err
}

// ErrNoContribution: the fund asks no monthly contribution of the household
// (not a fund, no monthly amount or custodian, the custodian itself, weight
// 0 or not a member). Wraps access.ErrConflict.
var ErrNoContribution = fmt.Errorf("circle: the fund asks no contribution of this household: %w", access.ErrConflict)

// contributionKey is the client id of a household's monthly contribution to
// a fund for one due date: a UUID (version 8, RFC 9562) from SHA-256.
func contributionKey(potID, householdID int64, dueOn time.Time) string {
	sum := sha256.Sum256([]byte("rozgor/circle-fund/v1:" + strconv.FormatInt(potID, 10) + ":" +
		strconv.FormatInt(householdID, 10) + ":" + dueOn.Format(time.DateOnly)))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x80
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

// ContributeDue records householdID's monthly contribution to a fund for the
// due date dueOn (the "Berdim" button of a circle_fund_due reminder): a
// transfer of MonthlyMinor × the household's weight to the custodian, dated
// today, awaiting the custodian's confirmation like any transfer. It is
// recorded at most once per (pot, household, due date) whoever of the
// household's owners and adults presses: under the pot's lock an entry of the
// household with the same key (any author) is returned instead (created
// false). The caller must act for householdID (else 403/404 as CreateEntry);
// a fund that asks nothing of it is ErrNoContribution; a closed pot or an
// archived circle is 422 archived.
func (s *Service) ContributeDue(ctx context.Context, userID, circleID, potID, householdID int64, dueOn time.Time, source string) (out Entry, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getPot(ctx, tx, circleID, potID)
		if err != nil {
			return err
		}
		if err := sc.actFor(householdID); err != nil {
			return err
		}
		if !validDate(dueOn) {
			return access.Invalid("dueOn", access.ReasonOutOfRange)
		}
		if err := lockPot(ctx, tx, potID); err != nil {
			return err
		}
		if pot, err = getPot(ctx, tx, circleID, potID); err != nil {
			return err
		}
		key := contributionKey(potID, householdID, dueOn)
		uuid, _ := parseUUID(key)
		var existing int64
		switch err := tx.Raw.QueryRow(ctx, `SELECT id FROM circle_pot_entries
			WHERE pot_id = $1 AND circle_id = $2 AND from_household_id = $3 AND client_id = $4
			ORDER BY id LIMIT 1`, potID, circleID, householdID, uuid).Scan(&existing); {
		case err == nil:
			e, err := getEntry(ctx, tx, circleID, potID, existing)
			if err != nil {
				return err
			}
			out, err = oneOut(ctx, tx, sc, pot, e)
			return err
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if pot.Kind != KindFund || pot.MonthlyMinor == nil || pot.CustodianHouseholdID == nil ||
			*pot.CustodianHouseholdID == householdID {
			return ErrNoContribution
		}
		ms, err := tx.PotMembers(ctx, []int64{potID})
		if err != nil {
			return err
		}
		var weight int64
		for _, m := range ms {
			if m.HouseholdID == householdID {
				weight = int64(m.Weight)
			}
		}
		if weight <= 0 || *pot.MonthlyMinor > MaxAmountMinor/weight {
			return ErrNoContribution
		}
		to := *pot.CustodianHouseholdID
		out, created, err = s.createEntry(ctx, tx, userID, circleID, potID, EntryCreate{
			Kind: KindTransfer, FromHouseholdID: householdID, ToHouseholdID: &to,
			AmountMinor: *pot.MonthlyMinor * weight, ClientID: key, Source: source,
		})
		return err
	})
	if err != nil {
		return Entry{}, false, err
	}
	return out, created, nil
}

// Decision is a confirmation of a transfer.
type Decision struct {
	Accept bool
	// Version (optional): the entry's updatedAt as the caller saw it. When
	// the entry changed since, nothing is decided (ErrChanged, a 409).
	Version *time.Time
	// Record (accept only): also write the amount into the receiving
	// household's ledger as an income, in the same database transaction.
	Record *Record
	// GapRecord (a gap's payment, accept only): also record the amount
	// received as a transfer from the household's gap account to the account
	// picked (gap_ledger.go), in the same database transaction.
	GapRecord *GapRecord
	Source    string // of the recorded transaction: ledger.SourceApp (default) or SourceBot
}

// ConfirmEntry decides a pending transfer to a household the caller is an
// owner or adult of (else access.ErrForbidden), through
// app_decide_pot_transfer. Not pending: access.ErrConflict. A rejection
// notifies the recording household.
func (s *Service) ConfirmEntry(ctx context.Context, userID, circleID, potID, id int64, d Decision) (Entry, error) {
	var out Entry
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getPot(ctx, tx, circleID, potID)
		if err != nil {
			return err
		}
		e, err := getEntry(ctx, tx, circleID, potID, id)
		if err != nil {
			return err
		}
		if e.Kind != KindTransfer || e.ToHouseholdID == nil {
			return access.ErrConflict
		}
		if !sc.mine(*e.ToHouseholdID) {
			return access.ErrForbidden
		}
		// A closed pot still takes the decision; an archived circle does not.
		if sc.circle.ArchivedAt != nil {
			return access.Archived("circleId")
		}
		// A gap's pot received is not an income (no record); the decisions of
		// a gap are serialised, so of two confirmations of a round's last
		// payments the second sees the first and tells that the round is paid.
		if d.Record != nil && (!d.Accept || pot.Kind == KindGap) {
			return access.Invalid("record", access.ReasonNotAllowed)
		}
		if d.GapRecord != nil && (!d.Accept || pot.Kind != KindGap) {
			return access.Invalid("gapRecord", access.ReasonNotAllowed)
		}
		if pot.Kind == KindGap {
			if err := lockPot(ctx, tx, potID); err != nil {
				return err
			}
			if e, err = getEntry(ctx, tx, circleID, potID, id); err != nil {
				return err
			}
		}
		if e.ConfirmStatus != StatusPending {
			return access.ErrConflict
		}
		if d.Version != nil && !e.UpdatedAt.Equal(*d.Version) {
			return ErrChanged
		}
		var m access.Membership
		if d.Record != nil || d.GapRecord != nil {
			if m, err = acting(ctx, tx, userID, *e.ToHouseholdID); err != nil {
				return err
			}
			if err := checkRecord(ctx, tx, *e.ToHouseholdID, d.Record, pot.Currency); err != nil {
				return err
			}
			if err := checkGapRecord(ctx, tx, *e.ToHouseholdID, d.GapRecord, pot.Currency, "gapRecord"); err != nil {
				return err
			}
		}
		// The version goes into the UPDATE's own condition: an edit that
		// committed while this decision waited leaves the entry pending.
		var status *string
		if err := tx.Raw.QueryRow(ctx, "SELECT app_decide_pot_transfer($1, $2, $3)", id, d.Accept, d.Version).Scan(&status); err != nil {
			return err
		}
		if status == nil {
			now, err := getEntry(ctx, tx, circleID, potID, id)
			if err != nil {
				return err
			}
			if d.Version != nil && now.ConfirmStatus == StatusPending && !now.UpdatedAt.Equal(*d.Version) {
				return ErrChanged
			}
			return access.ErrConflict
		}
		if e, err = getEntry(ctx, tx, circleID, potID, id); err != nil {
			return err
		}
		if *status == StatusConfirmed && d.Record != nil {
			if err := s.recordInLedger(ctx, tx, m, ledger.TypeIncome, d.Record, e.AmountMinor, e.OccurredOn, pot, e.Note, d.Source); err != nil {
				return err
			}
		}
		if *status == StatusConfirmed && d.GapRecord != nil {
			if err := s.recordGap(ctx, tx, m, pot, d.GapRecord, false, e.AmountMinor, e.OccurredOn, e.Note, d.Source, "gapRecord"); err != nil {
				return err
			}
		}
		if *status == StatusRejected {
			if err := s.noticeRejected(ctx, tx, e.ID); err != nil {
				return err
			}
		}
		if *status == StatusConfirmed && pot.Kind == KindGap {
			if err := s.noticeGapPaid(ctx, tx, e.ID); err != nil {
				return err
			}
		}
		out, err = oneOut(ctx, tx, sc, pot, e)
		return err
	})
	return out, err
}
