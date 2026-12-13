package bot

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
)

// fakeShopping is the shopping list of the fake world. It mirrors the
// service's rules the bot relies on: reading needs ReadLedger, every change
// WriteTransactions (a foreign household is ErrNotFound); one item per key;
// an item recorded or cleared is gone (ErrNotFound); a purchase records only
// items still on the list (else ItemsChangedError, unless its key recorded
// one already: the same expense comes back), clearing only bought ones; the
// expense goes through fakeLedger.
type fakeShopping struct {
	w     *world
	items map[int64][]*shopping.Item             // household → the items on the list
	last  map[[2]int64]shopping.LastRecord       // (household, member) → the last purchase's account and category
	notes map[int64]string                       // transaction → the note the purchase was given
	done  map[int64]map[int64]int64              // household → recorded item → its transaction
	calls []string                               // "List", "Add", … in order
	hook  func(op string, hh int64, ids []int64) // runs before a write (a test's race)
}

func newFakeShopping(w *world) *fakeShopping {
	return &fakeShopping{w: w, items: map[int64][]*shopping.Item{}, last: map[[2]int64]shopping.LastRecord{},
		notes: map[int64]string{}, done: map[int64]map[int64]int64{}}
}

func (s *fakeShopping) find(hh, id int64) *shopping.Item {
	for _, it := range s.items[hh] {
		if it.ID == id {
			return it
		}
	}
	return nil
}

// ordered is the list in the service's order: to buy (oldest first), then bought.
func (s *fakeShopping) ordered(hh int64) []shopping.Item {
	out := make([]shopping.Item, 0, len(s.items[hh]))
	for _, it := range s.items[hh] {
		out = append(out, *it)
	}
	slices.SortStableFunc(out, func(a, b shopping.Item) int {
		if a.Bought() != b.Bought() {
			if a.Bought() {
				return 1
			}
			return -1
		}
		at, bt := a.CreatedAt, b.CreatedAt
		if a.Bought() {
			at, bt = *a.BoughtAt, *b.BoughtAt
		}
		return cmp.Or(at.Compare(bt), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (s *fakeShopping) List(_ context.Context, userID, hh int64) (shopping.List, error) {
	s.calls = append(s.calls, "List")
	m, err := s.w.load(userID, hh, access.ReadLedger)
	if err != nil {
		return shopping.List{}, err
	}
	out := shopping.List{Items: s.ordered(hh), Frequent: []string{}}
	if lr, ok := s.last[[2]int64{hh, m.MemberID}]; ok {
		out.LastRecord = &lr
	}
	return out, nil
}

func (s *fakeShopping) Add(_ context.Context, userID, hh int64, titles []string) ([]shopping.Item, error) {
	s.calls = append(s.calls, "Add")
	m, err := s.w.load(userID, hh, access.WriteTransactions)
	if err != nil {
		return nil, err
	}
	f := access.Fields{}
	if len(titles) == 0 || len(titles) > shopping.MaxTitles {
		f.Set("titles", "too_many")
	}
	var clean []string
	for _, t := range titles {
		c, reason := shopping.CleanTitle(t)
		if reason != "" {
			f.Set("titles.0", reason)
		}
		clean = append(clean, c)
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	var out []shopping.Item
	var fresh []*shopping.Item
	seen := map[string]bool{}
	for _, t := range clean {
		k := shopping.Key(t)
		if seen[k] {
			continue
		}
		seen[k] = true
		var it *shopping.Item
		for _, o := range s.items[hh] {
			if shopping.Key(o.Title) == k {
				it = o
			}
		}
		if it == nil {
			it = &shopping.Item{ID: s.w.id(), Title: t, AddedBy: m.MemberID, CreatedAt: s.w.now}
			fresh = append(fresh, it)
		}
		out = append(out, *it)
	}
	if int64(len(s.items[hh])+len(fresh)) > shopping.MaxItems {
		return nil, &access.LimitError{Kind: "shopping_items", Max: shopping.MaxItems}
	}
	s.items[hh] = append(s.items[hh], fresh...)
	return out, nil
}

func (s *fakeShopping) Update(_ context.Context, userID, hh, id int64, p shopping.Patch) (shopping.Item, error) {
	s.calls = append(s.calls, "Update")
	m, err := s.w.load(userID, hh, access.WriteTransactions)
	if err != nil {
		return shopping.Item{}, err
	}
	it := s.find(hh, id)
	if it == nil {
		return shopping.Item{}, access.ErrNotFound
	}
	switch {
	case p.Bought == nil:
	case *p.Bought && it.BoughtAt == nil:
		at, by := s.w.now, m.MemberID
		it.BoughtAt, it.BoughtBy = &at, &by
	case !*p.Bought:
		it.BoughtAt, it.BoughtBy = nil, nil
	}
	return *it, nil
}

// buy marks an item bought by member at the world's time (a test's setup).
func (s *fakeShopping) buy(hh, id, member int64) {
	it := s.find(hh, id)
	at, by := s.w.now, member
	it.BoughtAt, it.BoughtBy = &at, &by
}

// id returns the id of the item titled title.
func (s *fakeShopping) id(hh int64, title string) int64 {
	for _, it := range s.items[hh] {
		if it.Title == title {
			return it.ID
		}
	}
	panic("no item " + title)
}

func (s *fakeShopping) titles(hh int64) []string {
	var out []string
	for _, it := range s.ordered(hh) {
		mark := "-"
		if it.Bought() {
			mark = "+"
		}
		out = append(out, mark+it.Title)
	}
	return out
}

func (s *fakeShopping) Record(ctx context.Context, userID, hh int64, in shopping.RecordInput) (ledger.Transaction, bool, error) {
	s.calls = append(s.calls, "Record")
	m, err := s.w.load(userID, hh, access.WriteTransactions)
	if err != nil {
		return ledger.Transaction{}, false, err
	}
	if s.hook != nil {
		s.hook("Record", hh, in.ItemIDs)
	}
	var missing []int64
	var titles []string
	for _, it := range s.ordered(hh) {
		if slices.Contains(in.ItemIDs, it.ID) {
			titles = append(titles, it.Title)
		}
	}
	for _, id := range in.ItemIDs {
		if s.find(hh, id) == nil {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		if txID, ok := s.w.clients[hh][in.ClientID]; ok && in.ClientID != "" {
			return *s.w.txs[hh][txID], false, nil
		}
		return ledger.Transaction{}, false, &access.ItemsChangedError{ItemIDs: missing}
	}
	at := s.w.now
	if in.OccurredAt != nil {
		at = *in.OccurredAt
	}
	note := strings.Join(titles, ", ")
	tx, created, err := fakeLedger{s.w}.CreateTransaction(ctx, userID, hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: in.AmountMinor, AccountID: in.AccountID, CategoryID: in.CategoryID,
		OccurredAt: &at, Note: note, ClientID: in.ClientID, Source: in.Source,
	})
	if err != nil || !created {
		return tx, created, err
	}
	s.notes[tx.ID] = note
	if s.done[hh] == nil {
		s.done[hh] = map[int64]int64{}
	}
	for _, id := range in.ItemIDs {
		s.done[hh][id] = tx.ID
	}
	s.items[hh] = slices.DeleteFunc(s.items[hh], func(it *shopping.Item) bool { return slices.Contains(in.ItemIDs, it.ID) })
	s.last[[2]int64{hh, m.MemberID}] = shopping.LastRecord{AccountID: in.AccountID, CategoryID: in.CategoryID}
	return tx, true, nil
}

func (s *fakeShopping) Clear(_ context.Context, userID, hh int64, ids []int64) error {
	s.calls = append(s.calls, "Clear")
	if _, err := s.w.load(userID, hh, access.WriteTransactions); err != nil {
		return err
	}
	if s.hook != nil {
		s.hook("Clear", hh, ids)
	}
	var offending []int64
	for _, id := range ids {
		if it := s.find(hh, id); it == nil || !it.Bought() {
			offending = append(offending, id)
		}
	}
	if len(offending) > 0 {
		return &access.ItemsChangedError{ItemIDs: offending}
	}
	s.items[hh] = slices.DeleteFunc(s.items[hh], func(it *shopping.Item) bool { return slices.Contains(ids, it.ID) })
	return nil
}

// shopEnv is env with the shopping list (and the drafts and questions its
// purchases need) on.
func shopEnv(t *testing.T) (*env, *fakeShopping) {
	e := newEnv(t)
	s := newFakeShopping(e.w)
	clock := func() time.Time { return e.w.now }
	e.m.Shopping, e.m.Drafts, e.m.Dialogs = s, NewDrafts(clock), NewDialogs(clock)
	return e, s
}
