package shopping_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

func TestCleanTitleAndKey(t *testing.T) {
	for in, want := range map[string]string{
		"  Non ":                "Non",
		"qora\t  non\nbozor":    "qora non bozor",
		" Sut ":                 "Sut",
		strings.Repeat("ш", 80): strings.Repeat("ш", 80),
		"Choy " + strings.Repeat(" ", 100) + "qora": "Choy qora",
	} {
		got, reason := shopping.CleanTitle(in)
		if got != want || reason != "" {
			t.Errorf("CleanTitle(%q) = %q, %q; want %q", in, got, reason, want)
		}
	}
	for in, reason := range map[string]string{
		"":                      httpx.ReasonRequired,
		" \t\n ":                httpx.ReasonRequired,
		strings.Repeat("я", 81): httpx.ReasonTooLong,
		"non\u0007":             httpx.ReasonInvalid,
		"sut\u0000":             httpx.ReasonInvalid,
		"\xff":                  httpx.ReasonInvalid,
	} {
		if got, r := shopping.CleanTitle(in); got != "" || r != reason {
			t.Errorf("CleanTitle(%q) = %q, %q; want %q", in, got, r, reason)
		}
	}
	// One key for every form of the tutuq belgisi and oʻ/gʻ, and for case.
	key := shopping.Key("Oʻrik")
	for _, s := range []string{"oʼrik", "O‘RIK", "o’rik", "o'rik", "O`rik"} {
		if k := shopping.Key(s); k != key {
			t.Errorf("Key(%q) = %q, want %q", s, k, key)
		}
	}
	for _, s := range []string{"ТУХУМ", "Gʻalla", "İstanbul", "ẞ"} {
		if utf8.RuneCountInString(shopping.Key(s)) != utf8.RuneCountInString(s) {
			t.Errorf("Key(%q) = %q is not as long as the title", s, shopping.Key(s))
		}
	}
	if shopping.Key("ТУХУМ") != "тухум" || shopping.Key("Non") == shopping.Key("Nonni") {
		t.Error("Key")
	}
}

func TestAddDedupes(t *testing.T) {
	f := newFx(t)
	got := f.add("adult", " Non ", "sut", "NON", "Oʻrik", "o'rik", "tuxum")
	if len(got) != 4 || got[0].Title != "Non" || got[1].Title != "sut" || got[2].Title != "Oʻrik" || got[3].Title != "tuxum" {
		t.Fatalf("add: %+v", got)
	}
	for _, it := range got {
		if it.AddedBy != f.member["adult"] || it.BoughtBy != nil || it.BoughtAt != nil || !it.CreatedAt.Equal(f.now) {
			t.Fatalf("new item: %+v", it)
		}
	}
	// Titles already on the list come back as they are, in the request's order.
	f.tick(time.Minute)
	again := f.add("owner", "TUXUM", "  oʼrik", "Qand")
	if len(again) != 3 || again[0].ID != got[3].ID || again[0].Title != "tuxum" || again[1].ID != got[2].ID ||
		again[2].Title != "Qand" || again[2].AddedBy != f.member["owner"] {
		t.Fatalf("add again: %+v", again)
	}
	if n := f.items(); n != 5 {
		t.Fatalf("%d items", n)
	}
	// A bought item is on the list too: no second one.
	f.buy("adult", got[0].ID)
	if again := f.add("owner", "non"); again[0].ID != got[0].ID || again[0].BoughtBy == nil {
		t.Fatalf("a bought title added again: %+v", again)
	}
	if want := []string{"sut", "Oʻrik", "tuxum", "Qand", "Non"}; !slices.Equal(f.titles(), want) {
		t.Fatalf("list order %q, want %q", f.titles(), want)
	}

	// One invalid title: nothing is added, every invalid one is named.
	_, err := f.svc.Add(f.ctx, f.user["owner"], f.hh, []string{"guruch", " ", strings.Repeat("x", 81), "a\u0007b"})
	var ve *access.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 3 || ve.Fields["titles.1"] != httpx.ReasonRequired ||
		ve.Fields["titles.2"] != httpx.ReasonTooLong || ve.Fields["titles.3"] != httpx.ReasonInvalid {
		t.Fatalf("invalid titles: %v", err)
	}
	_, err = f.svc.Add(f.ctx, f.user["owner"], f.hh, nil)
	field(t, "no titles", err, "titles", httpx.ReasonRequired)
	_, err = f.svc.Add(f.ctx, f.user["owner"], f.hh, make([]string, shopping.MaxTitles+1))
	field(t, "too many titles", err, "titles", shopping.ReasonTooMany)
	if n := f.items(); n != 5 {
		t.Fatalf("%d items after the refusals", n)
	}
}

func TestAddLimit(t *testing.T) {
	f := newFx(t)
	titles := make([]string, 0, shopping.MaxTitles)
	for i := range int(shopping.MaxItems) - 1 {
		titles = append(titles, "narsa "+strconv.Itoa(i))
		if len(titles) == shopping.MaxTitles {
			f.add("owner", titles...)
			titles = titles[:0]
		}
	}
	f.add("owner", titles...) // 199 on the list
	// A done item does not count.
	f.done("eski", f.now.Add(-time.Hour))
	// Two new ones do not fit: nothing is added.
	_, err := f.svc.Add(f.ctx, f.user["owner"], f.hh, []string{"yangi 1", "narsa 0", "yangi 2"})
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != "shopping_items" || le.Max != 200 {
		t.Fatalf("over the limit: %v", err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM shopping_items WHERE household_id = $1 AND done_at IS NULL", f.hh); n != 199 {
		t.Fatalf("%d items on the list", n)
	}
	// One new one fits, and then titles already on the list still answer.
	f.add("owner", "yangi 1", "narsa 0")
	f.add("owner", "narsa 5", "YANGI 1")
	if _, err := f.svc.Add(f.ctx, f.user["owner"], f.hh, []string{"yangi 2"}); !errors.As(err, &le) {
		t.Fatalf("the 201st: %v", err)
	}
}

func TestUpdate(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut", "Gʻoʻsht")
	non, sut, gosht := items[0].ID, items[1].ID, items[2].ID

	f.tick(time.Minute)
	it := f.buy("adult", non)
	if it.BoughtBy == nil || *it.BoughtBy != f.member["adult"] || !it.BoughtAt.Equal(f.now) {
		t.Fatalf("bought: %+v", it)
	}
	// Bought again by someone else: the first buyer stays.
	f.tick(time.Minute)
	if it := f.buy("proxy", non); *it.BoughtBy != f.member["adult"] || !it.BoughtAt.Equal(f.now.Add(-time.Minute)) {
		t.Fatalf("bought twice: %+v", it)
	}
	it, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, non, shopping.Patch{Bought: ptr(false)})
	if err != nil || it.BoughtBy != nil || it.BoughtAt != nil {
		t.Fatalf("not bought: %+v %v", it, err)
	}
	if again, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, non, shopping.Patch{Bought: ptr(false)}); err != nil || again.BoughtAt != nil {
		t.Fatalf("not bought twice: %+v %v", again, err)
	}

	// Renaming: the title is cleaned; another item's key is a duplicate, its own is not.
	if it, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, sut, shopping.Patch{Title: ptr("  Sut   2 litr ")}); err != nil || it.Title != "Sut 2 litr" {
		t.Fatalf("rename: %+v %v", it, err)
	}
	if it, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, gosht, shopping.Patch{Title: ptr("GʼOʼSHT"), Bought: ptr(true)}); err != nil ||
		it.Title != "GʼOʼSHT" || it.BoughtBy == nil {
		t.Fatalf("rename to its own key and buy: %+v %v", it, err)
	}
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, gosht, shopping.Patch{Title: ptr("NON")})
	field(t, "rename to another item's title", err, "title", shopping.ReasonDuplicate)
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, gosht, shopping.Patch{Title: ptr("SUT  2 LITR")})
	field(t, "rename to another item's key", err, "title", shopping.ReasonDuplicate)
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, gosht, shopping.Patch{Title: ptr(" ")})
	field(t, "rename to nothing", err, "title", httpx.ReasonRequired)
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, gosht, shopping.Patch{Title: ptr(strings.Repeat("x", 81))})
	field(t, "rename too long", err, "title", httpx.ReasonTooLong)
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, gosht, shopping.Patch{})
	field(t, "empty patch", err, "body", httpx.ReasonRequired)
	// A done item's key is free again.
	f.done("Choy", f.now)
	if items := f.add("owner", "choy"); items[0].Title != "choy" {
		t.Fatalf("a done title added again: %+v", items)
	}

	// Done, deleted, unknown and foreign items are not found.
	doneID := f.done("Guruch", f.now)
	for name, id := range map[string]int64{"done": doneID, "unknown": 1 << 50, "foreign": f.otherItem} {
		_, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, id, shopping.Patch{Bought: ptr(true)})
		is(t, name+" update", err, access.ErrNotFound)
		_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, id, shopping.Patch{Title: ptr("non")})
		is(t, name+" rename", err, access.ErrNotFound)
		is(t, name+" delete", f.svc.Delete(f.ctx, f.user["owner"], f.hh, id), access.ErrNotFound)
	}
	if r := f.row(doneID); r.doneAt == nil {
		t.Fatal("a done item changed")
	}

	if err := f.svc.Delete(f.ctx, f.user["proxy"], f.hh, sut); err != nil {
		t.Fatal(err)
	}
	is(t, "deleted twice", f.svc.Delete(f.ctx, f.user["proxy"], f.hh, sut), access.ErrNotFound)
	if want := []string{"non", "choy", "GʼOʼSHT"}; !slices.Equal(f.titles(), want) {
		t.Fatalf("list %q, want %q", f.titles(), want)
	}
}

func TestRecord(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut", "tuxum", "choy")
	f.tick(time.Minute)
	f.buy("adult", items[2].ID) // tuxum, bought first
	f.tick(time.Minute)
	f.buy("owner", items[0].ID) // non
	f.tick(time.Minute)

	// Recorded by the proxy: tuxum and non keep their buyers, choy is bought now by the proxy.
	tx := f.record("proxy", f.recordIn(85_000_00, items[0].ID, items[2].ID, items[3].ID))
	if tx.Type != ledger.TypeExpense || tx.AmountMinor != 85_000_00 || tx.Currency != "UZS" || *tx.AccountID != f.cash ||
		*tx.CategoryID != f.food || tx.MemberID != f.member["proxy"] || tx.CreatedBy != f.member["proxy"] ||
		tx.Source != ledger.SourceApp || !tx.OccurredAt.Equal(f.now) || tx.Reconciled == nil {
		t.Fatalf("expense: %+v", tx)
	}
	// The default note: the titles in the list's order (to buy, then bought).
	if tx.Note != "choy, tuxum, non" {
		t.Fatalf("note %q", tx.Note)
	}
	for id, buyer := range map[int64]string{items[0].ID: "owner", items[2].ID: "adult", items[3].ID: "proxy"} {
		r := f.row(id)
		if r.doneAt == nil || !r.doneAt.Equal(f.now) || *r.doneBy != f.member["proxy"] || *r.transactionID != tx.ID ||
			*r.boughtBy != f.member[buyer] || r.boughtAt == nil {
			t.Fatalf("item %d: %+v", id, r)
		}
	}
	if r := f.row(items[3].ID); !r.boughtAt.Equal(f.now) {
		t.Fatalf("choy bought at %v", r.boughtAt)
	}
	if want := []string{"sut"}; !slices.Equal(f.titles(), want) {
		t.Fatalf("list after the record: %q", f.titles())
	}
	l := f.list("proxy")
	if l.LastRecord == nil || l.LastRecord.AccountID != f.cash || l.LastRecord.CategoryID != f.food {
		t.Fatalf("last record: %+v", l.LastRecord)
	}
	if f.list("owner").LastRecord != nil {
		t.Fatal("the owner has no record of their own")
	}

	// An explicit note, an empty one, the bot as the source, a time.
	sut := items[1].ID
	in := f.recordIn(1_000_00, sut)
	in.Note, in.Source, in.AccountID, in.CategoryID = ptr("  Korzinka "), ledger.SourceBot, f.card, f.cafe
	at := f.now.Add(-2 * time.Hour)
	in.OccurredAt = &at
	tx = f.record("adult", in)
	if tx.Note != "Korzinka" || tx.Source != ledger.SourceBot || !tx.OccurredAt.Equal(at) || *tx.AccountID != f.card {
		t.Fatalf("explicit fields: %+v", tx)
	}
	if l := f.list("adult"); l.LastRecord == nil || l.LastRecord.AccountID != f.card || l.LastRecord.CategoryID != f.cafe {
		t.Fatalf("the adult's last record: %+v", l.LastRecord)
	}
	more := f.add("owner", "olma")
	in = f.recordIn(500_00, more[0].ID)
	in.Note = ptr("")
	if tx := f.record("owner", in); tx.Note != "" {
		t.Fatalf("empty note: %q", tx.Note)
	}

	// A long default note is cut to the ledger's limit.
	long := make([]string, 8)
	for i := range long {
		long[i] = strconv.Itoa(i) + strings.Repeat("ш", 79)
	}
	items = f.add("owner", long...)
	tx = f.record("owner", f.recordIn(1_00, ids(items...)...))
	if n := utf8.RuneCountInString(tx.Note); n != ledger.MaxNoteRunes || !strings.HasSuffix(tx.Note, "…") ||
		!strings.HasPrefix(tx.Note, long[0]+", "+long[1]) {
		t.Fatalf("long note (%d): %q", n, tx.Note)
	}
}

func TestRecordInput(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut")
	id := items[0].ID
	for name, c := range map[string]struct {
		in            shopping.RecordInput
		field, reason string
	}{
		"no items":        {shopping.RecordInput{AmountMinor: 1, AccountID: f.cash, CategoryID: f.food, ClientID: uuid()}, "itemIds", httpx.ReasonRequired},
		"too many items":  {shopping.RecordInput{ItemIDs: make([]int64, shopping.MaxItemIDs+1), ClientID: uuid()}, "itemIds", shopping.ReasonTooMany},
		"repeated item":   {shopping.RecordInput{ItemIDs: []int64{id, id}, ClientID: uuid()}, "itemIds", httpx.ReasonInvalid},
		"bad item id":     {shopping.RecordInput{ItemIDs: []int64{0}, ClientID: uuid()}, "itemIds", httpx.ReasonInvalid},
		"no client id":    {shopping.RecordInput{ItemIDs: []int64{id}, AmountMinor: 1, AccountID: f.cash, CategoryID: f.food}, "clientId", httpx.ReasonRequired},
		"bad client id":   {shopping.RecordInput{ItemIDs: []int64{id}, AmountMinor: 1, AccountID: f.cash, CategoryID: f.food, ClientID: "x"}, "clientId", httpx.ReasonInvalid},
		"no amount":       {shopping.RecordInput{ItemIDs: []int64{id}, AccountID: f.cash, CategoryID: f.food, ClientID: uuid()}, "amountMinor", ""},
		"no category":     {shopping.RecordInput{ItemIDs: []int64{id}, AmountMinor: 1, AccountID: f.cash, ClientID: uuid()}, "categoryId", httpx.ReasonRequired},
		"income category": {shopping.RecordInput{ItemIDs: []int64{id}, AmountMinor: 1, AccountID: f.cash, CategoryID: f.salary, ClientID: uuid()}, "categoryId", ledger.ReasonKindMismatch},
		"long note":       {shopping.RecordInput{ItemIDs: []int64{id}, AmountMinor: 1, AccountID: f.cash, CategoryID: f.food, ClientID: uuid(), Note: ptr(strings.Repeat("x", 501))}, "note", httpx.ReasonTooLong},
		"future": {shopping.RecordInput{ItemIDs: []int64{id}, AmountMinor: 1, AccountID: f.cash, CategoryID: f.food, ClientID: uuid(),
			OccurredAt: ptr(f.now.Add(30 * 24 * time.Hour))}, "occurredAt", ledger.ReasonInFuture},
	} {
		_, _, err := f.svc.Record(f.ctx, f.user["owner"], f.hh, c.in)
		var ve *access.ValidationError
		if !errors.As(err, &ve) || ve.Fields[c.field] == "" || (c.reason != "" && ve.Fields[c.field] != c.reason) {
			t.Errorf("%s: %v, want %s: %s", name, err, c.field, c.reason)
		}
	}
	// The ledger's references, as createTransaction answers them.
	in := f.recordIn(1, id)
	in.AccountID = f.otherCash
	_, _, err := f.svc.Record(f.ctx, f.user["owner"], f.hh, in)
	is(t, "another household's account", err, access.ErrNotFound)
	archivedAcc := f.account("Eski", "cash")
	if _, err := f.led.UpdateAccount(f.ctx, f.user["owner"], f.hh, archivedAcc, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	in = f.recordIn(1, id)
	in.AccountID = archivedAcc
	_, _, err = f.svc.Record(f.ctx, f.user["owner"], f.hh, in)
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != "accountId" {
		t.Fatalf("archived account: %v", err)
	}
	if f.expenses() != 0 || f.row(id).doneAt != nil || f.row(id).boughtAt != nil {
		t.Fatal("a refused record wrote something")
	}
}

func TestRecordItemsChanged(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut", "tuxum", "choy", "olma")
	non, sut, tuxum, choy, olma := items[0].ID, items[1].ID, items[2].ID, items[3].ID, items[4].ID
	// Meanwhile the adult records tuxum, clears choy (bought) and deletes olma.
	f.record("adult", f.recordIn(1_00, tuxum))
	f.buy("adult", choy)
	if err := f.svc.Clear(f.ctx, f.user["adult"], f.hh, []int64{choy}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(f.ctx, f.user["adult"], f.hh, olma); err != nil {
		t.Fatal(err)
	}
	before := f.expenses()
	_, _, err := f.svc.Record(f.ctx, f.user["owner"], f.hh, f.recordIn(5_00, olma, non, choy, sut, tuxum, f.otherItem))
	changed(t, "record", err, olma, choy, tuxum, f.otherItem)
	if f.expenses() != before || f.row(non).doneAt != nil || f.row(sut).doneAt != nil {
		t.Fatal("a refused record wrote something")
	}
}

func TestRecordReplay(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut")
	non, sut := items[0].ID, items[1].ID
	in := f.recordIn(12_000_00, non)
	first := f.record("owner", in)

	// The same request again (its items are gone by now): the same expense, 200.
	tx, created, err := f.svc.Record(f.ctx, f.user["owner"], f.hh, in)
	if err != nil || created || tx.ID != first.ID || tx.Reconciled == nil {
		t.Fatalf("replay: %+v %v %v", tx, created, err)
	}
	// The key with items still on the list: the expense, and the items stay.
	again := in
	again.ItemIDs = []int64{sut}
	tx, created, err = f.svc.Record(f.ctx, f.user["owner"], f.hh, again)
	if err != nil || created || tx.ID != first.ID {
		t.Fatalf("replay with other items: %+v %v %v", tx, created, err)
	}
	if r := f.row(sut); r.doneAt != nil || r.boughtAt != nil {
		t.Fatalf("a replay touched an item: %+v", r)
	}
	// The key with other money: a conflict, nothing written.
	other := again
	other.AmountMinor++
	_, _, err = f.svc.Record(f.ctx, f.user["owner"], f.hh, other)
	is(t, "the key with another amount", err, access.ErrConflict)
	other = in
	other.CategoryID = f.cafe
	_, _, err = f.svc.Record(f.ctx, f.user["owner"], f.hh, other)
	is(t, "the key with another category, items gone", err, access.ErrConflict)
	// Another member's key is their own.
	_, _, err = f.svc.Record(f.ctx, f.user["adult"], f.hh, in)
	changed(t, "the owner's key by the adult", err, non)
	if n := f.expenses(); n != 1 {
		t.Fatalf("%d expenses", n)
	}
}

func TestRecordedTransactionDeleted(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut")
	first := f.record("owner", f.recordIn(1_00, items[0].ID))
	f.tick(time.Minute)
	in := f.recordIn(2_00, items[1].ID)
	in.AccountID, in.CategoryID = f.card, f.cafe
	second := f.record("owner", in)
	if l := f.list("owner").LastRecord; l == nil || l.AccountID != f.card {
		t.Fatalf("last record: %+v", l)
	}
	// The later expense is deleted: its item stays done, unlinked; the
	// earlier record is the last one now.
	if err := f.led.DeleteTransaction(f.ctx, f.user["owner"], f.hh, second.ID); err != nil {
		t.Fatal(err)
	}
	if r := f.row(items[1].ID); r.doneAt == nil || r.transactionID != nil {
		t.Fatalf("item of a deleted expense: %+v", r)
	}
	if l := f.list("owner").LastRecord; l == nil || l.AccountID != f.cash || l.CategoryID != f.food {
		t.Fatalf("last record after the delete: %+v", l)
	}
	if err := f.led.DeleteTransaction(f.ctx, f.user["owner"], f.hh, first.ID); err != nil {
		t.Fatal(err)
	}
	if l := f.list("owner"); l.LastRecord != nil || len(l.Items) != 0 {
		t.Fatalf("no expense left: %+v", l)
	}
	// Deleting the expense does not put the item back: a repeat of its
	// request finds neither the expense nor the item.
	_, _, err := f.svc.Record(f.ctx, f.user["owner"], f.hh, in)
	changed(t, "the key of a deleted expense", err, items[1].ID)
}

func TestClear(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut", "tuxum")
	non, sut, tuxum := items[0].ID, items[1].ID, items[2].ID
	f.buy("adult", non)
	f.buy("owner", tuxum)
	// sut is not bought, and an item of another household is not on the list.
	err := f.svc.Clear(f.ctx, f.user["proxy"], f.hh, []int64{non, sut, f.otherItem, tuxum})
	changed(t, "clear", err, sut, f.otherItem)
	if f.row(non).doneAt != nil || f.row(tuxum).doneAt != nil {
		t.Fatal("a refused clear changed something")
	}
	f.tick(time.Minute)
	if err := f.svc.Clear(f.ctx, f.user["proxy"], f.hh, []int64{tuxum, non}); err != nil {
		t.Fatal(err)
	}
	for id, buyer := range map[int64]string{non: "adult", tuxum: "owner"} {
		r := f.row(id)
		if r.doneAt == nil || !r.doneAt.Equal(f.now) || *r.doneBy != f.member["proxy"] || r.transactionID != nil || *r.boughtBy != f.member[buyer] {
			t.Fatalf("cleared item %d: %+v", id, r)
		}
	}
	if f.expenses() != 0 || !slices.Equal(f.titles(), []string{"sut"}) {
		t.Fatalf("after the clear: %q", f.titles())
	}
	changed(t, "cleared twice", f.svc.Clear(f.ctx, f.user["proxy"], f.hh, []int64{non}), non)
	field(t, "nothing to clear", f.svc.Clear(f.ctx, f.user["proxy"], f.hh, nil), "itemIds", httpx.ReasonRequired)
	field(t, "repeated", f.svc.Clear(f.ctx, f.user["proxy"], f.hh, []int64{sut, sut}), "itemIds", httpx.ReasonInvalid)
	// Cleared items count for the suggestions.
	f.add("owner", "non")
	f.buy("owner", f.list("owner").Items[1].ID)
	f.tick(time.Minute)
	if err := f.svc.Clear(f.ctx, f.user["owner"], f.hh, []int64{f.list("owner").Items[1].ID}); err != nil {
		t.Fatal(err)
	}
	if l := f.list("owner"); !slices.Equal(l.Frequent, []string{"non"}) {
		t.Fatalf("frequent after two clears: %q", l.Frequent)
	}
}

func TestFrequent(t *testing.T) {
	f := newFx(t)
	day := 24 * time.Hour
	at := func(days int) time.Time { return f.now.Add(-time.Duration(days) * day) }
	// Twice in the window: a suggestion; once, or a second time only outside
	// the window: not.
	f.done("Non", at(30))
	f.done("non", at(2)) // the latest title wins
	f.done("Sut", at(10))
	f.done("Choy", at(5))
	f.done("choy", at(91))
	f.done("Tuxum", at(80)) // the latest of the three
	f.done("TUXUM", at(89))
	f.done("tuxum", at(88))
	// On the list now: no suggestion.
	f.done("Olma", at(3))
	f.done("olma", at(4))
	f.add("owner", "OLMA")
	// Order: count, then the latest done, then the key.
	f.done("guruch", at(7))
	f.done("Guruch", at(6))
	f.done("b-un", at(7))
	f.done("b-un", at(6))
	f.done("a-un", at(7))
	f.done("a-un", at(6))
	if want := []string{"Tuxum", "non", "a-un", "b-un", "Guruch"}; !slices.Equal(f.list("viewer").Frequent, want) {
		t.Fatalf("frequent %q, want %q", f.list("viewer").Frequent, want)
	}
	// At most 12.
	for i := range 20 {
		for range 2 {
			f.done("narsa "+strconv.Itoa(i), at(1))
		}
	}
	if l := f.list("owner"); len(l.Frequent) != shopping.MaxFrequent || l.Frequent[0] != "Tuxum" {
		t.Fatalf("frequent: %q", l.Frequent)
	}
	// Another household's done items are not suggested here.
	other := scalar(t, f.st, "SELECT count(*) FROM shopping_items WHERE household_id = $1", f.otherHH)
	if other != 1 {
		t.Fatalf("other household: %d", other)
	}
}

func TestPurge(t *testing.T) {
	f := newFx(t)
	day := 24 * time.Hour
	old := f.done("eski", f.now.Add(-shopping.Window-time.Minute))
	edge := f.done("chegara", f.now.Add(-shopping.Window+time.Minute))
	open := f.add("owner", "ochiq")[0].ID
	exec(t, f.st, "UPDATE shopping_items SET created_at = $2 WHERE id = $1", open, f.now.Add(-400*day))
	n, err := shopping.Purge(f.ctx, f.st, f.now)
	if err != nil || n < 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	left := func(id int64) bool {
		return scalar(t, f.st, "SELECT count(*) FROM shopping_items WHERE id = $1", id) == 1
	}
	if left(old) || !left(edge) || !left(open) {
		t.Fatalf("after the purge: old %v, edge %v, open %v", left(old), left(edge), left(open))
	}
	// Two minutes later the edge one goes too.
	if _, err := shopping.Purge(f.ctx, f.st, f.now.Add(2*time.Minute)); err != nil || left(edge) {
		t.Fatalf("second purge: %v, edge left %v", err, left(edge))
	}
	// A recorded item is purged with its expense kept.
	f.add("owner", "non")
	tx := f.record("owner", f.recordIn(1_00, f.list("owner").Items[1].ID))
	if _, err := shopping.Purge(f.ctx, f.st, f.now.Add(shopping.Window+time.Minute)); err != nil {
		t.Fatal(err)
	}
	if f.expenses() != 1 || scalar(t, f.st, "SELECT count(*) FROM shopping_items WHERE transaction_id = $1", tx.ID) != 0 {
		t.Fatal("purge of a recorded item")
	}
}

func TestRoles(t *testing.T) {
	f := newFx(t)
	items := f.add("owner", "non", "sut")
	non := items[0].ID
	f.buy("owner", non)
	// Readers: everyone but the child.
	for _, role := range []string{"owner", "adult", "proxy", "viewer"} {
		if l := f.list(role); len(l.Items) != 2 {
			t.Fatalf("%s reads %d items", role, len(l.Items))
		}
	}
	_, err := f.svc.List(f.ctx, f.user["child"], f.hh)
	is(t, "child reads", err, access.ErrForbidden)
	_, err = f.svc.List(f.ctx, f.otherUser, f.hh)
	is(t, "outsider reads", err, access.ErrNotFound)
	// Writers: owner, adult, proxy.
	writes := map[string]func(user int64) error{
		"add": func(u int64) error { _, err := f.svc.Add(f.ctx, u, f.hh, []string{"x"}); return err },
		"buy": func(u int64) error {
			_, err := f.svc.Update(f.ctx, u, f.hh, non, shopping.Patch{Bought: ptr(true)})
			return err
		},
		"delete": func(u int64) error { return f.svc.Delete(f.ctx, u, f.hh, items[1].ID) },
		"record": func(u int64) error { _, _, err := f.svc.Record(f.ctx, u, f.hh, f.recordIn(1, non)); return err },
		"clear":  func(u int64) error { return f.svc.Clear(f.ctx, u, f.hh, []int64{non}) },
	}
	for name, write := range writes {
		for _, role := range []string{"viewer", "child"} {
			is(t, role+" "+name, write(f.user[role]), access.ErrForbidden)
		}
		is(t, "outsider "+name, write(f.otherUser), access.ErrNotFound)
	}
	if _, err := f.svc.Add(f.ctx, f.user["proxy"], f.hh, []string{"proxy narsasi"}); err != nil {
		t.Fatalf("proxy add: %v", err)
	}
	if _, _, err := f.svc.Record(f.ctx, f.user["proxy"], f.hh, f.recordIn(1, non)); err != nil {
		t.Fatalf("proxy record: %v", err)
	}

	// Row-level security is the second line: the viewer and the child write
	// nothing directly, and the child reads nothing.
	rows := func(user int64, sql string, args ...any) int64 {
		var n int64
		err := f.st.WithUser(f.ctx, user, func(tx *store.Tx) error {
			tag, err := tx.Raw.Exec(f.ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		if err != nil && !strings.Contains(err.Error(), "row-level security") && !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("%s: %v", sql, err)
		}
		return n
	}
	sut := items[1].ID
	for _, role := range []string{"viewer", "child"} {
		if n := rows(f.user[role], "UPDATE shopping_items SET title = 'x', title_key = 'x' WHERE id = $1", sut) +
			rows(f.user[role], "DELETE FROM shopping_items WHERE household_id = $1", f.hh) +
			rows(f.user[role], "INSERT INTO shopping_items (household_id, title, title_key, added_by) VALUES ($1, 'y', 'y', $2)", f.hh, f.member[role]); n != 0 {
			t.Fatalf("%s wrote %d rows directly", role, n)
		}
	}
	var seen int64
	if err := f.st.WithUser(f.ctx, f.user["child"], func(tx *store.Tx) error {
		return tx.Raw.QueryRow(f.ctx, "SELECT count(*) FROM shopping_items").Scan(&seen)
	}); err != nil || seen != 0 {
		t.Fatalf("the child reads %d items (%v)", seen, err)
	}
}

// Two members record the same items at once: one expense, the other is told
// the list changed.
func TestRecordConcurrently(t *testing.T) {
	f := newFx(t)
	for round := range 5 {
		items := f.add("owner", "non "+strconv.Itoa(round), "sut "+strconv.Itoa(round))
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, role := range []string{"owner", "adult"} {
			wg.Go(func() {
				_, _, errs[i] = f.svc.Record(context.Background(), f.user[role], f.hh, f.recordIn(1_00, ids(items...)...))
			})
		}
		wg.Wait()
		var ok, lost int
		for _, err := range errs {
			var ic *access.ItemsChangedError
			switch {
			case err == nil:
				ok++
			case errors.As(err, &ic):
				lost++
			default:
				t.Fatalf("round %d: %v", round, err)
			}
		}
		if ok != 1 || lost != 1 {
			t.Fatalf("round %d: %d recorded, %d told: %v", round, ok, lost, errs)
		}
	}
	if n := f.expenses(); n != 5 {
		t.Fatalf("%d expenses", n)
	}
}
