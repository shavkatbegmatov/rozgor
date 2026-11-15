// Package gift is the household's gift ledger (toʻyona daftari, 5-bosqich):
// who we gave how much at which occasion, and who gave us. It is an ordinary
// tenant table of one household (gift_records), unrelated to circles.
//
// Roles (docs/openapi.yaml, "Oila doirasi"): reading — owner, adult, proxy,
// viewer (access.ReadLedger); writing — owner, adult, proxy
// (access.WriteTransactions); child — nothing. Every id is resolved inside
// the household (another household's id is access.ErrNotFound) and RLS is the
// second line of defence.
//
// A gift may also be recorded in the ledger (Record): given → an expense,
// received → an income, through internal/ledger in the same database
// transaction; the gift keeps the transaction's id. Editing or deleting the
// gift never touches that transaction.
package gift

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Directions.
const (
	Given    = "given"
	Received = "received"
)

// Bounds.
const (
	MaxOccasionRunes = 120
	MaxNoteRunes     = 300
	MaxQueryRunes    = 100
	// MaxGiftMinor bounds one gift: 5000 gifts × 10^12 = 5·10^15 < 2^53, so
	// every total of the ledger is an exact integer in JavaScript.
	MaxGiftMinor int64 = 1_000_000_000_000
	defaultPage        = 50
	maxPage            = 100
	defaultZone        = "Asia/Tashkent"
)

// Gift is the contract's Gift.
type Gift struct {
	ID             int64       `json:"id"`
	Direction      string      `json:"direction"`
	CounterpartyID int64       `json:"counterpartyId"`
	Occasion       string      `json:"occasion"`
	OccurredOn     circle.Date `json:"occurredOn"`
	AmountMinor    int64       `json:"amountMinor"`
	Currency       string      `json:"currency"`
	Note           string      `json:"note"`
	TransactionID  *int64      `json:"transactionId"`
	CreatedAt      time.Time   `json:"createdAt"`
}

// Total is one currency's sums for a filter.
type Total struct {
	Currency      string `json:"currency"`
	GivenMinor    int64  `json:"givenMinor"`
	ReceivedMinor int64  `json:"receivedMinor"`
}

// Page is one page of the gift ledger with the filter's totals.
type Page struct {
	Items      []Gift  `json:"items"`
	NextCursor *string `json:"nextCursor"`
	Totals     []Total `json:"totals"`
}

// Filter of List.
type Filter struct {
	CounterpartyID *int64
	Direction      string // "" | given | received
	Q              string // searched in the counterparty's name, the occasion and the note (any case)
	Limit          int    // 0: 50
	Cursor         string
}

// Record writes the gift into the ledger too: an account and a category of
// the household (an expense category for a given gift, income for received).
type Record struct {
	AccountID  int64
	CategoryID int64
}

// Input creates (Direction and AmountMinor required, one of CounterpartyID
// and Counterparty) or changes a gift; nil = unchanged.
type Input struct {
	Direction      *string
	CounterpartyID *int64
	Counterparty   *ledger.CounterpartyInput
	Occasion       *string
	OccurredOn     *time.Time
	AmountMinor    *int64
	Currency       *string
	Note           *string
	Record         *Record // create only
	Source         string  // of the recorded transaction: ledger.SourceApp (default) or SourceBot
	ClientID       string  // create only: optional UUID; a replay by the same author returns the stored gift
}

// Empty reports whether the input changes nothing.
func (in Input) Empty() bool {
	return in.Direction == nil && in.CounterpartyID == nil && in.Counterparty == nil && in.Occasion == nil &&
		in.OccurredOn == nil && in.AmountMinor == nil && in.Currency == nil && in.Note == nil && in.Record == nil &&
		in.ClientID == ""
}

// Service implements the gift ledger.
type Service struct {
	Store  *store.Store
	Ledger *ledger.Service  // nil: one on Store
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

func today(now time.Time, loc *time.Location) time.Time {
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func out(g db.GiftRecord) Gift {
	return Gift{
		ID: g.ID, Direction: g.Direction, CounterpartyID: g.CounterpartyID, Occasion: g.Occasion,
		OccurredOn: circle.Date{Time: g.OccurredOn}, AmountMinor: g.AmountMinor, Currency: g.Currency, Note: g.Note,
		TransactionID: g.TransactionID, CreatedAt: g.CreatedAt.UTC(),
	}
}

func counterparty(ctx context.Context, tx *store.Tx, householdID, id int64) (db.Counterparty, error) {
	c, err := tx.GetCounterparty(ctx, db.GetCounterpartyParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, access.ErrNotFound
	}
	return c, err
}

// List returns a page of the household's gifts, newest first, with the
// totals per currency of the whole filter.
func (s *Service) List(ctx context.Context, userID, householdID int64, fl Filter) (Page, error) {
	page := Page{Items: []Gift{}, Totals: []Total{}}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		f := access.Fields{}
		var dir *string
		switch fl.Direction {
		case "":
		case Given, Received:
			dir = &fl.Direction
		default:
			f.Set("direction", httpx.ReasonInvalid)
		}
		limit := fl.Limit
		if limit == 0 {
			limit = defaultPage
		}
		if limit < 1 || limit > maxPage {
			f.Set("limit", access.ReasonOutOfRange)
		}
		var q *string
		if fl.Q != "" {
			switch {
			case httpx.HasControl(fl.Q):
				f.Set("q", httpx.ReasonInvalid)
			case utf8.RuneCountInString(fl.Q) > MaxQueryRunes:
				f.Set("q", httpx.ReasonTooLong)
			case strings.TrimSpace(fl.Q) != "":
				p := "%" + escapeLike(strings.TrimSpace(fl.Q)) + "%"
				q = &p
			}
		}
		var cursorOn *time.Time
		var cursorID int64
		if fl.Cursor != "" {
			on, id, ok := circle.DecodeCursor(fl.Cursor)
			if !ok {
				f.Set("cursor", httpx.ReasonInvalid)
			}
			cursorOn, cursorID = &on, id
		}
		if err := f.Err(); err != nil {
			return err
		}
		if fl.CounterpartyID != nil {
			if _, err := counterparty(ctx, tx, householdID, *fl.CounterpartyID); err != nil {
				return err
			}
		}
		rows, err := tx.ListGifts(ctx, db.ListGiftsParams{
			HouseholdID: householdID, CounterpartyID: fl.CounterpartyID, Direction: dir, Q: q,
			CursorOn: cursorOn, CursorID: cursorID, Lim: int32(limit + 1),
		})
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			c := circle.EncodeCursor(last.OccurredOn, last.ID)
			page.NextCursor = &c
		}
		for _, r := range rows {
			page.Items = append(page.Items, out(r))
		}
		totals, err := tx.GiftTotals(ctx, db.GiftTotalsParams{HouseholdID: householdID, CounterpartyID: fl.CounterpartyID, Direction: dir, Q: q})
		for _, t := range totals {
			page.Totals = append(page.Totals, Total{Currency: t.Currency, GivenMinor: t.GivenMinor, ReceivedMinor: t.ReceivedMinor})
		}
		return err
	})
	return page, err
}

// fields validates the plain fields of in onto next (create: every
// required one must be there).
func (s *Service) fields(f access.Fields, in Input, m access.Membership, next *db.UpdateGiftParams, create bool) {
	if in.Direction != nil {
		switch *in.Direction {
		case Given, Received:
			next.Direction = *in.Direction
		default:
			f.Set("direction", httpx.ReasonInvalid)
		}
	} else if create {
		f.Set("direction", httpx.ReasonRequired)
	}
	if in.AmountMinor != nil {
		if *in.AmountMinor < 1 || *in.AmountMinor > MaxGiftMinor {
			f.Set("amountMinor", access.ReasonOutOfRange)
		}
		next.AmountMinor = *in.AmountMinor
	} else if create {
		f.Set("amountMinor", httpx.ReasonRequired)
	}
	if in.Occasion != nil {
		if *in.Occasion == "" {
			next.Occasion = ""
		} else if v, reason := ledger.CleanText(*in.Occasion, MaxOccasionRunes); reason != "" && reason != httpx.ReasonRequired {
			f.Set("occasion", reason)
		} else {
			next.Occasion = v
		}
	}
	if in.Note != nil {
		v, reason := ledger.CleanNote(*in.Note, MaxNoteRunes)
		if reason != "" {
			f.Set("note", reason)
		}
		next.Note = v
	}
	if in.OccurredOn != nil {
		d := *in.OccurredOn
		switch {
		case d.Year() < 1900 || d.Year() > 2200:
			f.Set("occurredOn", access.ReasonOutOfRange)
		case d.After(today(s.now(), location(m.Timezone))):
			f.Set("occurredOn", circle.ReasonInFuture)
		}
		next.OccurredOn = d
	}
	if in.Currency != nil {
		if !validCurrency(*in.Currency) {
			f.Set("currency", httpx.ReasonInvalid)
		}
		next.Currency = *in.Currency
	}
	switch {
	case in.CounterpartyID != nil && in.Counterparty != nil:
		f.Set("counterparty", access.ReasonNotAllowed)
	case create && in.CounterpartyID == nil && in.Counterparty == nil:
		f.Set("counterpartyId", httpx.ReasonRequired)
	}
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

// resolveCounterparty checks an existing counterparty (of the household,
// not archived) or creates the inline one.
func resolveCounterparty(ctx context.Context, tx *store.Tx, m access.Membership, in Input, next *db.UpdateGiftParams, current int64) error {
	switch {
	case in.CounterpartyID != nil:
		c, err := counterparty(ctx, tx, m.HouseholdID, *in.CounterpartyID)
		if err != nil {
			return err
		}
		if c.ArchivedAt != nil && c.ID != current {
			return access.Archived("counterpartyId")
		}
		next.CounterpartyID = c.ID
	case in.Counterparty != nil:
		c, err := ledger.NewCounterpartyTx(ctx, tx, m, *in.Counterparty, "counterparty.")
		if err != nil {
			return err
		}
		next.CounterpartyID = c.ID
	}
	return nil
}

// Create records a gift (owner, adult, proxy). At most access.LimitGifts per
// household. With Record the amount is also written into the ledger (given →
// expense, received → income) and the gift is linked to that transaction;
// the currency is then the account's (a different one given is
// access.ErrCurrencyMismatch).
func (s *Service) Create(ctx context.Context, userID, householdID int64, in Input) (res Gift, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		next := db.UpdateGiftParams{OccurredOn: today(s.now(), loc), Currency: m.BaseCurrency, HouseholdID: householdID}
		f := access.Fields{}
		s.fields(f, in, m, &next, true)
		var clientID pgtype.UUID
		if in.ClientID != "" {
			var ok bool
			if clientID, ok = parseUUID(in.ClientID); !ok {
				f.Set("clientId", httpx.ReasonInvalid)
			}
		}
		if r := in.Record; r != nil {
			if r.AccountID <= 0 {
				f.Set("record.accountId", httpx.ReasonRequired)
			}
			if r.CategoryID <= 0 {
				f.Set("record.categoryId", httpx.ReasonRequired)
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if r := in.Record; r != nil {
			cur, err := tx.AccountCurrency(ctx, db.AccountCurrencyParams{ID: r.AccountID, HouseholdID: householdID})
			if errors.Is(err, pgx.ErrNoRows) {
				return access.ErrNotFound
			}
			if err != nil {
				return err
			}
			switch {
			case in.Currency == nil:
				next.Currency = cur
			case *in.Currency != cur:
				return access.ErrCurrencyMismatch
			}
		}
		if clientID.Valid {
			// Replays of one key are serialised by the gifts lock: the second
			// sees the first one's row and writes nothing (no second ledger
			// transaction either).
			if err := access.Lock(ctx, tx, householdID, access.LimitGifts); err != nil {
				return err
			}
			g, err := tx.GetGiftByClientID(ctx, db.GetGiftByClientIDParams{HouseholdID: householdID, CreatedBy: m.ID, ClientID: clientID})
			if err == nil {
				same, err := sameGift(ctx, tx, householdID, in, next, g)
				if err != nil {
					return err
				}
				if !same {
					return access.ErrConflict
				}
				res = out(g)
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if err := resolveCounterparty(ctx, tx, m, in, &next, 0); err != nil {
			return err
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitGifts); err != nil {
			return err
		}
		var txID *int64
		if r := in.Record; r != nil {
			typ := ledger.TypeExpense
			if next.Direction == Received {
				typ = ledger.TypeIncome
			}
			text := next.Occasion
			if next.Note != "" {
				if text != "" {
					text += ": "
				}
				text += next.Note
			}
			at := s.now()
			if next.OccurredOn.Before(today(s.now(), loc)) {
				y, mo, d := next.OccurredOn.Date()
				at = time.Date(y, mo, d, 12, 0, 0, 0, loc)
			}
			t, err := s.ledger().CreateTransactionTx(ctx, tx, m, ledger.NewTransaction{
				Type: typ, AmountMinor: next.AmountMinor, AccountID: r.AccountID, CategoryID: r.CategoryID,
				OccurredAt: &at, Note: text, Source: in.Source,
			})
			if err != nil {
				return ledger.PrefixFields(err, "record.")
			}
			txID = &t.ID
		}
		g, err := tx.InsertGift(ctx, db.InsertGiftParams{
			HouseholdID: householdID, Direction: next.Direction, CounterpartyID: next.CounterpartyID,
			Occasion: next.Occasion, OccurredOn: next.OccurredOn, AmountMinor: next.AmountMinor,
			Currency: next.Currency, Note: next.Note, TransactionID: txID, ClientID: clientID, CreatedBy: m.ID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrConflict // cannot happen under the lock; rolls the ledger write back
		}
		if err != nil {
			return err
		}
		res = out(g)
		created = true
		return ledger.Audit(ctx, tx, householdID, m.ID, "gift.create", g.ID, nil, res)
	})
	if err != nil {
		return Gift{}, false, err
	}
	return res, created, nil
}

// Update corrects a gift (owner, adult, proxy). The linked transaction is
// not changed (it is corrected in the history separately); Record is not
// allowed here.
func (s *Service) Update(ctx context.Context, userID, householdID, id int64, in Input) (Gift, error) {
	var res Gift
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		g, err := tx.GetGift(ctx, db.GetGiftParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		before := out(g)
		next := db.UpdateGiftParams{
			Direction: g.Direction, CounterpartyID: g.CounterpartyID, Occasion: g.Occasion, OccurredOn: g.OccurredOn,
			AmountMinor: g.AmountMinor, Currency: g.Currency, Note: g.Note, ID: id, HouseholdID: householdID,
		}
		f := access.Fields{}
		s.fields(f, in, m, &next, false)
		if in.Record != nil {
			f.Set("record", access.ReasonNotAllowed)
		}
		if in.ClientID != "" {
			f.Set("clientId", access.ReasonNotAllowed)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := resolveCounterparty(ctx, tx, m, in, &next, g.CounterpartyID); err != nil {
			return err
		}
		g, err = tx.UpdateGift(ctx, next)
		if err != nil {
			return err
		}
		res = out(g)
		return ledger.Audit(ctx, tx, householdID, m.ID, "gift.update", id, before, res)
	})
	return res, err
}

// Delete removes a gift (owner, adult, proxy); its linked transaction stays.
func (s *Service) Delete(ctx context.Context, userID, householdID, id int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		g, err := tx.GetGift(ctx, db.GetGiftParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.DeleteGift(ctx, db.DeleteGiftParams{ID: id, HouseholdID: householdID}); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "gift.delete", id, out(g), nil)
	})
}

// escapeLike escapes the LIKE wildcards of s (backslash is the escape).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\`, `%`, `\%`, `_`, `\_`).Replace(s)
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

// sameGift reports whether a stored gift is what a replayed request
// describes: the same direction, amount, currency and counterparty (the
// same id, or an inline one of the same name).
func sameGift(ctx context.Context, tx *store.Tx, householdID int64, in Input, next db.UpdateGiftParams, g db.GiftRecord) (bool, error) {
	if next.Direction != g.Direction || next.AmountMinor != g.AmountMinor || next.Currency != g.Currency {
		return false, nil
	}
	switch {
	case in.CounterpartyID != nil:
		return *in.CounterpartyID == g.CounterpartyID, nil
	case in.Counterparty != nil && in.Counterparty.Name != nil:
		c, err := counterparty(ctx, tx, householdID, g.CounterpartyID)
		if err != nil {
			return false, err
		}
		return c.Name == strings.TrimSpace(*in.Counterparty.Name), nil
	}
	return false, nil
}

// Get returns one gift of the household (roles as List).
func (s *Service) Get(ctx context.Context, userID, householdID, id int64) (Gift, error) {
	var res Gift
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		g, err := tx.GetGift(ctx, db.GetGiftParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		res = out(g)
		return err
	})
	return res, err
}
