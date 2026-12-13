// Package shopping is the household's shared shopping list
// (migrations/0021_shopping.sql): who put what on it, who bought what, and —
// once the shopping is done — one expense for the bought items, or the items
// cleared without one. The list itself is not money: it never touches
// postings. Money is written only by Record, as a plain expense through
// internal/ledger (every check of createTransaction), in the same database
// transaction that takes the items off the list.
//
// Roles (docs/openapi.yaml, the role table): reading — owner, adult, proxy,
// viewer (access.ReadLedger); every write — owner, adult, proxy
// (access.WriteTransactions); a child — 403. Row-level security is the second
// line.
//
// An item is on the list (to buy, or bought), or done: recorded or cleared.
// A done item is never shown, changed or deleted through the API (404); it
// stays 90 days for the «tez-tez olinadi» suggestions, then Purge deletes it.
package shopping

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Bounds of the contract.
const (
	// MaxTitleRunes: an item's title, in characters of its stored form.
	MaxTitleRunes = 80
	// MaxTitles: the titles of one add.
	MaxTitles = 50
	// MaxItemIDs: the items of one record or clear.
	MaxItemIDs = 100
	// MaxFrequent and MinFrequent: the suggestions, and how many times a
	// title must have been done to be one.
	MaxFrequent = 12
	MinFrequent = 2
	// Window: how long a done item counts for the suggestions and is kept.
	Window = 90 * 24 * time.Hour
)

// MaxItems is the limit of items on a household's list (done ones do not count).
var MaxItems = access.LimitShoppingItems.Max

// Field reasons of the contract in addition to the httpx ones.
const (
	ReasonTooMany   = "too_many"  // titles, itemIds: more than the bound
	ReasonDuplicate = "duplicate" // title: another item on the list has the same key
)

// constraintOpenKey is the unique index of the keys on the list.
const constraintOpenKey = "shopping_items_open_key_uq"

// Item is the contract's ShoppingItem.
type Item struct {
	ID        int64      `json:"id"`
	Title     string     `json:"title"`
	AddedBy   int64      `json:"addedBy"`
	CreatedAt time.Time  `json:"createdAt"`
	BoughtBy  *int64     `json:"boughtBy"`
	BoughtAt  *time.Time `json:"boughtAt"`
}

// Bought reports whether the item is marked bought.
func (it Item) Bought() bool { return it.BoughtAt != nil }

// LastRecord is ShoppingList.lastRecord: the account and category of the
// caller's latest expense recorded from the list.
type LastRecord struct {
	AccountID  int64 `json:"accountId"`
	CategoryID int64 `json:"categoryId"`
}

// List is the contract's ShoppingList.
type List struct {
	Items      []Item      `json:"items"`
	Frequent   []string    `json:"frequent"`
	LastRecord *LastRecord `json:"lastRecord"`
}

// Patch is ShoppingItemUpdate; null and absent are the same.
type Patch struct {
	Title  *string `json:"title"`
	Bought *bool   `json:"bought"`
}

// Empty reports a patch that changes nothing (422 body: required).
func (p Patch) Empty() bool { return p.Title == nil && p.Bought == nil }

// RecordInput is ShoppingRecordInput with the source of the write.
type RecordInput struct {
	ItemIDs     []int64
	AmountMinor int64
	AccountID   int64
	CategoryID  int64
	OccurredAt  *time.Time // nil: now
	Note        *string    // nil: the items' titles; "": no note
	ClientID    string     // required (UUID)
	Source      string     // ledger.SourceApp (default) or ledger.SourceBot
}

// Service reads and writes the shopping list.
type Service struct {
	Store  *store.Store
	Ledger *ledger.Service  // nil: a ledger service on Store with Now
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

// ── Titles ──────────────────────────────────────────────────────────────────

// CleanTitle is the stored form of a title: trimmed, each run of white space
// inside it (Unicode spaces, tabs and line breaks too) one space. reason, in
// the contract's order: nothing left — required; more than MaxTitleRunes —
// too_long; a control character left — invalid ("" when valid).
func CleanTitle(s string) (title, reason string) {
	clean := strings.Join(strings.Fields(s), " ")
	switch n := utf8.RuneCountInString(clean); {
	case n == 0:
		return "", httpx.ReasonRequired
	case n > MaxTitleRunes:
		return "", httpx.ReasonTooLong
	case httpx.HasControl(clean):
		return "", httpx.ReasonInvalid
	}
	return clean, ""
}

// Key is the comparison key of a stored title: lower case (Unicode, letter
// by letter, so it is as long as the title — the table checks it), and the
// forms of the tutuq belgisi and oʻ/gʻ (ʻ ʼ ‘ ’ ' `) one character.
func Key(title string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case 'ʻ', 'ʼ', '‘', '’', '`':
			return '\''
		}
		return unicode.ToLower(r)
	}, title)
}

// checkIDs validates the itemIds of a record or clear: 1–MaxItemIDs positive
// ids, each once.
func checkIDs(f access.Fields, ids []int64) {
	switch {
	case len(ids) == 0:
		f.Set("itemIds", httpx.ReasonRequired)
		return
	case len(ids) > MaxItemIDs:
		f.Set("itemIds", ReasonTooMany)
		return
	}
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			f.Set("itemIds", httpx.ReasonInvalid)
			return
		}
		seen[id] = true
	}
}

func itemFrom(r db.ShoppingItem) Item {
	return Item{ID: r.ID, Title: r.Title, AddedBy: r.AddedBy, CreatedAt: r.CreatedAt, BoughtBy: r.BoughtBy, BoughtAt: r.BoughtAt}
}

// listOrder is the list's order: the items to buy by createdAt, then the
// bought ones by boughtAt, then by id (ListShoppingItems).
func listOrder(a, b db.ShoppingItem) int {
	ka, kb := a.CreatedAt, b.CreatedAt
	if (a.BoughtAt != nil) != (b.BoughtAt != nil) {
		if a.BoughtAt == nil {
			return -1
		}
		return 1
	}
	if a.BoughtAt != nil {
		ka, kb = *a.BoughtAt, *b.BoughtAt
	}
	if c := ka.Compare(kb); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

// ── Reading ─────────────────────────────────────────────────────────────────

// List is the household's list for userID (getShoppingList): the items, the
// suggestions and the caller's last record.
func (s *Service) List(ctx context.Context, userID, householdID int64) (List, error) {
	out := List{Items: []Item{}, Frequent: []string{}}
	now := s.now()
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger)
		if err != nil {
			return err
		}
		rows, err := tx.ListShoppingItems(ctx, householdID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out.Items = append(out.Items, itemFrom(r))
		}
		if out.Frequent, err = tx.FrequentShoppingTitles(ctx, db.FrequentShoppingTitlesParams{
			HouseholdID: householdID, Since: now.Add(-Window), MaxTitles: MaxFrequent,
		}); err != nil {
			return err
		}
		last, err := tx.LastShoppingRecord(ctx, db.LastShoppingRecordParams{HouseholdID: householdID, MemberID: m.ID})
		switch {
		case err == nil:
			out.LastRecord = &LastRecord{AccountID: last.AccountID, CategoryID: last.CategoryID}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		return nil
	})
	if err != nil {
		return List{}, err
	}
	return out, nil
}

// ── Writing ─────────────────────────────────────────────────────────────────

// Add puts titles on the list (addShoppingItems): one item per distinct key,
// in the order the titles first come; a key already on the list is not added
// again and its item is returned. One invalid title — nothing is added; so
// does a list the new items would take past MaxItems (409 limit_reached).
func (s *Service) Add(ctx context.Context, userID, householdID int64, titles []string) ([]Item, error) {
	type want struct{ title, key string }
	f := access.Fields{}
	switch {
	case len(titles) == 0:
		f.Set("titles", httpx.ReasonRequired)
	case len(titles) > MaxTitles:
		f.Set("titles", ReasonTooMany)
	}
	var (
		wants []want
		keys  []string
	)
	seen := map[string]bool{}
	for i, t := range titles {
		title, reason := CleanTitle(t)
		if reason != "" {
			f.Set("titles."+strconv.Itoa(i), reason)
			continue
		}
		k := Key(title)
		if !seen[k] {
			seen[k] = true
			wants, keys = append(wants, want{title, k}), append(keys, k)
		}
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	now := s.now()
	var out []Item
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		// The lock first: the keys read below stay true until the inserts.
		if err := access.Lock(ctx, tx, householdID, access.LimitShoppingItems); err != nil {
			return err
		}
		rows, err := tx.ShoppingItemsByKeys(ctx, db.ShoppingItemsByKeysParams{HouseholdID: householdID, Keys: keys})
		if err != nil {
			return err
		}
		have := make(map[string]db.ShoppingItem, len(rows))
		for _, r := range rows {
			have[r.TitleKey] = r
		}
		if n := int64(len(wants) - len(have)); n > 0 {
			if err := access.ReserveN(ctx, tx, householdID, access.LimitShoppingItems, n); err != nil {
				return err
			}
		}
		out = make([]Item, 0, len(wants))
		for _, w := range wants {
			r, ok := have[w.key]
			if !ok {
				if r, err = tx.InsertShoppingItem(ctx, db.InsertShoppingItemParams{
					HouseholdID: householdID, Title: w.title, TitleKey: w.key, AddedBy: m.ID, CreatedAt: now,
				}); err != nil {
					return err
				}
			}
			out = append(out, itemFrom(r))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Update marks an item bought (the first buyer stays) or not, or renames it
// (updateShoppingItem). A done or unknown item is access.ErrNotFound; a title
// whose key another item on the list has — 422 title: duplicate.
func (s *Service) Update(ctx context.Context, userID, householdID, itemID int64, p Patch) (Item, error) {
	if p.Empty() {
		return Item{}, access.Invalid("body", httpx.ReasonRequired)
	}
	var title, key *string
	if p.Title != nil {
		t, reason := CleanTitle(*p.Title)
		if reason != "" {
			return Item{}, access.Invalid("title", reason)
		}
		k := Key(t)
		title, key = &t, &k
	}
	now := s.now()
	var out Item
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		if title != nil { // keys are written under the list's lock (Add)
			if err := access.Lock(ctx, tx, householdID, access.LimitShoppingItems); err != nil {
				return err
			}
		}
		r, err := tx.UpdateShoppingItem(ctx, db.UpdateShoppingItemParams{
			Title: title, TitleKey: key, Bought: p.Bought, MemberID: m.ID, Now: now, ID: itemID, HouseholdID: householdID,
		})
		var pgErr *pgconn.PgError
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return access.ErrNotFound
		case errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraintOpenKey:
			return access.Invalid("title", ReasonDuplicate)
		case err != nil:
			return err
		}
		out = itemFrom(r)
		return nil
	})
	if err != nil {
		return Item{}, err
	}
	return out, nil
}

// Delete takes an item off the list for good (deleteShoppingItem): it was not
// bought, so it is no suggestion either. A done or unknown item is
// access.ErrNotFound.
func (s *Service) Delete(ctx context.Context, userID, householdID, itemID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions); err != nil {
			return err
		}
		n, err := tx.DeleteShoppingItem(ctx, db.DeleteShoppingItemParams{ID: itemID, HouseholdID: householdID})
		if err == nil && n == 0 {
			err = access.ErrNotFound
		}
		return err
	})
}

// lock locks the named items still on the list (in id order, before
// anything the ledger locks) and lists the ids that are not, in the request's
// order.
func lock(ctx context.Context, tx *store.Tx, householdID int64, ids []int64) ([]db.ShoppingItem, []int64, error) {
	rows, err := tx.LockShoppingItems(ctx, db.LockShoppingItemsParams{HouseholdID: householdID, Ids: ids})
	if err != nil {
		return nil, nil, err
	}
	var missing []int64
	for _, id := range ids {
		if !slices.ContainsFunc(rows, func(r db.ShoppingItem) bool { return r.ID == id }) {
			missing = append(missing, id)
		}
	}
	return rows, missing, nil
}

// defaultNote is the note of a record without one: the items' titles in the
// list's order, cut to the ledger's limit with "…".
func defaultNote(rows []db.ShoppingItem) string {
	rows = slices.Clone(rows)
	slices.SortFunc(rows, listOrder)
	titles := make([]string, len(rows))
	for i, r := range rows {
		titles[i] = r.Title
	}
	note := strings.Join(titles, ", ")
	if utf8.RuneCountInString(note) > ledger.MaxNoteRunes {
		note = string([]rune(note)[:ledger.MaxNoteRunes-1]) + "…"
	}
	return note
}

// Record writes the named items as one expense of the caller and takes them
// off the list (recordShopping), in one database transaction: the items are
// locked first; an item no longer on the list (recorded, cleared or deleted
// meanwhile) — nothing is written, *access.ItemsChangedError. The expense goes
// through ledger.RecordTransactionTx (its checks, errors and field names);
// the items not bought yet are bought by the caller, and all of them are
// linked to it.
//
// A ClientID the caller already used answers that transaction (created
// false) and leaves the items alone — also when they are gone by now: the
// first request took them.
func (s *Service) Record(ctx context.Context, userID, householdID int64, in RecordInput) (out ledger.Transaction, created bool, err error) {
	f := access.Fields{}
	checkIDs(f, in.ItemIDs)
	if in.ClientID == "" {
		f.Set("clientId", httpx.ReasonRequired)
	}
	if err := f.Err(); err != nil {
		return ledger.Transaction{}, false, err
	}
	now := s.now()
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		rows, missing, err := lock(ctx, tx, householdID, in.ItemIDs)
		if err != nil {
			return err
		}
		nt := ledger.NewTransaction{
			Type: ledger.TypeExpense, AmountMinor: in.AmountMinor, AccountID: in.AccountID, CategoryID: in.CategoryID,
			OccurredAt: in.OccurredAt, ClientID: in.ClientID, Source: in.Source,
		}
		if in.Note != nil {
			nt.Note = *in.Note
		} else {
			nt.Note = defaultNote(rows)
		}
		if len(missing) > 0 {
			// A repeat of a request that went through took its items.
			prior, found, err := s.ledger().PriorTransactionTx(ctx, tx, m, nt)
			if found || err != nil {
				out = prior
				return err
			}
			return &access.ItemsChangedError{ItemIDs: missing}
		}
		if out, created, err = s.ledger().RecordTransactionTx(ctx, tx, m, nt); err != nil || !created {
			return err
		}
		_, err = tx.FinishShoppingItems(ctx, db.FinishShoppingItemsParams{
			MemberID: m.ID, Now: now, TransactionID: &out.ID, HouseholdID: householdID, Ids: in.ItemIDs,
		})
		return err
	})
	if err != nil {
		return ledger.Transaction{}, false, err
	}
	return out, created, nil
}

// Clear takes bought items off the list without an expense
// (clearShoppingItems): they stay for the suggestions. Every one must be on
// the list and bought; otherwise nothing changes and the error is
// *access.ItemsChangedError with the ones that are not.
func (s *Service) Clear(ctx context.Context, userID, householdID int64, ids []int64) error {
	f := access.Fields{}
	checkIDs(f, ids)
	if err := f.Err(); err != nil {
		return err
	}
	now := s.now()
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		rows, _, err := lock(ctx, tx, householdID, ids)
		if err != nil {
			return err
		}
		var offending []int64
		for _, id := range ids {
			i := slices.IndexFunc(rows, func(r db.ShoppingItem) bool { return r.ID == id })
			if i < 0 || rows[i].BoughtAt == nil {
				offending = append(offending, id)
			}
		}
		if len(offending) > 0 {
			return &access.ItemsChangedError{ItemIDs: offending}
		}
		_, err = tx.FinishShoppingItems(ctx, db.FinishShoppingItemsParams{
			MemberID: m.ID, Now: now, HouseholdID: householdID, Ids: ids,
		})
		return err
	})
}

// ── Rejalashtirgich ─────────────────────────────────────────────────────────

// purgeBatch bounds one Purge (the next run takes the rest).
var purgeBatch int32 = 1000

// Purge deletes the done items older than Window at now (they no longer
// count for the suggestions), at most purgeBatch of them, on the system path;
// it returns how many.
func Purge(ctx context.Context, st *store.Store, now time.Time) (int64, error) {
	var n int64
	err := st.WithSystem(ctx, func(tx *store.Tx) error {
		var err error
		n, err = tx.PurgeShoppingItems(ctx, db.PurgeShoppingItemsParams{Before: now.Add(-Window), MaxRows: purgeBatch})
		return err
	})
	return n, err
}
