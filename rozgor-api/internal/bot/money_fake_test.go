package bot

import (
	"context"
	"slices"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// world is an in-memory household database behind fakeData and fakeLedger.
// It mirrors the access rules the bot relies on: a non-member's household is
// ErrNotFound, a role without the permission is ErrForbidden.
type world struct {
	users    map[int64]*BotUser     // telegram id → user
	members  map[int64][]Membership // user id → active memberships
	accounts map[int64][]ledger.Account
	cats     map[int64][]ledger.Category
	txs      map[int64]map[int64]*ledger.Transaction // household → id → tx
	clients  map[int64]map[string]int64              // household → client id → tx id
	aliases  map[int64]map[string]int64              // household → phrase → category
	hits     map[int64]map[string]int
	lastAcc  map[[2]int64]int64 // (household, member) → account of the last bot entry
	nextID   int64

	defaultsSet []*int64 // SetDefaultHousehold calls
	creates     int      // transactions actually created
	dataCalls   int
	ledgerCalls int
	now         time.Time
}

func newWorld() *world {
	return &world{
		users: map[int64]*BotUser{}, members: map[int64][]Membership{},
		accounts: map[int64][]ledger.Account{}, cats: map[int64][]ledger.Category{},
		txs: map[int64]map[int64]*ledger.Transaction{}, clients: map[int64]map[string]int64{},
		aliases: map[int64]map[string]int64{}, hits: map[int64]map[string]int{},
		lastAcc: map[[2]int64]int64{}, nextID: 1000,
		now: time.Date(2026, 11, 15, 7, 0, 0, 0, time.UTC), // 12:00 in Tashkent
	}
}

func (w *world) id() int64 { w.nextID++; return w.nextID }

// household adds a household with the seeded categories; it returns its id.
func (w *world) household(name string) int64 {
	hh := w.id()
	w.txs[hh] = map[int64]*ledger.Transaction{}
	w.clients[hh] = map[string]int64{}
	w.aliases[hh] = map[string]int64{}
	w.hits[hh] = map[string]int{}
	for i, c := range []struct{ kind, name, key string }{
		{"expense", "Oziq-ovqat", "food"}, {"expense", "Transport", "transport"},
		{"expense", "Sogʻliq va dori", "health"}, {"expense", "Bolalar", "kids"},
		{"expense", "Sovgʻalar", "gifts"},
		{"expense", "Boshqa xarajatlar", "other_expense"},
		{"income", "Maosh", "salary"}, {"income", "Sovgʻa va yordam", "support"},
		{"income", "Boshqa daromad", "other_income"},
	} {
		key := c.key
		w.cats[hh] = append(w.cats[hh], ledger.Category{ID: w.id(), Kind: c.kind, Name: c.name, SystemKey: &key, SortOrder: int32(10 * (i + 1))})
	}
	_ = name
	return hh
}

func (w *world) cat(hh int64, key string) int64 {
	for _, c := range w.cats[hh] {
		if c.SystemKey != nil && *c.SystemKey == key {
			return c.ID
		}
	}
	panic("no category " + key)
}

// user adds a Telegram user; it returns the user id.
func (w *world) user(tgID int64) int64 {
	id := w.id()
	w.users[tgID] = &BotUser{ID: id}
	return id
}

// join makes userID a member of hh with role; it returns the member id.
func (w *world) join(userID, hh int64, name, role string) int64 {
	m := Membership{HouseholdID: hh, HouseholdName: name, MemberID: w.id(), Role: role, Timezone: "Asia/Tashkent", BaseCurrency: "UZS"}
	w.members[userID] = append(w.members[userID], m)
	return m.MemberID
}

func (w *world) account(hh int64, owner *int64, name, typ, cur string) int64 {
	a := ledger.Account{ID: w.id(), Name: name, Type: typ, Currency: cur, OwnerMemberID: owner}
	w.accounts[hh] = append(w.accounts[hh], a)
	return a.ID
}

func (w *world) membership(userID, hh int64) (Membership, bool) {
	for _, m := range w.members[userID] {
		if m.HouseholdID == hh {
			return m, true
		}
	}
	return Membership{}, false
}

func (w *world) load(userID, hh int64, p access.Permission) (Membership, error) {
	w.ledgerCalls++
	m, ok := w.membership(userID, hh)
	if !ok {
		return m, access.ErrNotFound
	}
	if !(access.Membership{Role: m.Role}).Can(p) {
		return m, access.ErrForbidden
	}
	return m, nil
}

func (w *world) onlyTx(hh int64) *ledger.Transaction {
	for _, t := range w.txs[hh] {
		return t
	}
	return nil
}

// ── Data ────────────────────────────────────────────────────────────────────

type fakeData struct{ w *world }

func (d fakeData) User(_ context.Context, tg int64) (BotUser, error) {
	d.w.dataCalls++
	u, ok := d.w.users[tg]
	if !ok {
		return BotUser{}, ErrUnknownUser
	}
	return *u, nil
}

func (d fakeData) Households(_ context.Context, userID int64) ([]Membership, error) {
	d.w.dataCalls++
	return slices.Clone(d.w.members[userID]), nil
}

func (d fakeData) SetDefaultHousehold(_ context.Context, userID int64, hh *int64) error {
	d.w.dataCalls++
	d.w.defaultsSet = append(d.w.defaultsSet, hh)
	for _, u := range d.w.users {
		if u.ID == userID {
			u.DefaultHouseholdID = hh
		}
	}
	return nil
}

func (d fakeData) UseAlias(_ context.Context, userID, hh int64, phrase string) (int64, bool, error) {
	d.w.dataCalls++
	if _, ok := d.w.membership(userID, hh); !ok {
		return 0, false, nil
	}
	id, ok := d.w.aliases[hh][phrase]
	if ok {
		d.w.hits[hh][phrase]++
	}
	return id, ok, nil
}

func (d fakeData) TeachAlias(_ context.Context, userID, hh int64, phrase string, cat int64) error {
	d.w.dataCalls++
	if _, err := d.w.load(userID, hh, access.WriteTransactions); err != nil {
		return err
	}
	d.w.aliases[hh][phrase] = cat
	d.w.hits[hh][phrase]++
	return nil
}

func (d fakeData) LastBotAccount(_ context.Context, _, hh, member int64) (int64, bool, error) {
	d.w.dataCalls++
	id, ok := d.w.lastAcc[[2]int64{hh, member}]
	return id, ok, nil
}

// ── Ledger ──────────────────────────────────────────────────────────────────

type fakeLedger struct{ w *world }

func (l fakeLedger) CreateTransaction(_ context.Context, userID, hh int64, in ledger.NewTransaction) (ledger.Transaction, bool, error) {
	m, err := l.w.load(userID, hh, access.WriteTransactions)
	if err != nil {
		return ledger.Transaction{}, false, err
	}
	if id, ok := l.w.clients[hh][in.ClientID]; ok && in.ClientID != "" {
		// Like the ledger: a key reused for a different entry is a conflict,
		// and the stored transaction comes back with it.
		t := *l.w.txs[hh][id]
		if t.Type != in.Type || t.AmountMinor != in.AmountMinor || t.AccountID != in.AccountID ||
			t.CategoryID == nil || *t.CategoryID != in.CategoryID {
			return t, false, access.ErrConflict
		}
		return t, false, nil
	}
	var acc *ledger.Account
	for i := range l.w.accounts[hh] {
		if l.w.accounts[hh][i].ID == in.AccountID {
			acc = &l.w.accounts[hh][i]
		}
	}
	if acc == nil {
		return ledger.Transaction{}, false, access.ErrNotFound
	}
	cat := in.CategoryID
	t := &ledger.Transaction{
		ID: l.w.id(), Type: in.Type, OccurredAt: in.OccurredAt.UTC(), AmountMinor: in.AmountMinor,
		Currency: acc.Currency, AccountID: acc.ID, CategoryID: &cat, MemberID: m.MemberID,
		Note: in.Note, Source: in.Source, CreatedBy: m.MemberID,
	}
	l.w.txs[hh][t.ID] = t
	if in.ClientID != "" {
		l.w.clients[hh][in.ClientID] = t.ID
	}
	if in.Source == ledger.SourceBot {
		l.w.lastAcc[[2]int64{hh, m.MemberID}] = acc.ID
	}
	l.w.creates++
	return *t, true, nil
}

func (l fakeLedger) GetTransaction(_ context.Context, userID, hh, id int64) (ledger.Transaction, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return ledger.Transaction{}, err
	}
	t, ok := l.w.txs[hh][id]
	if !ok {
		return ledger.Transaction{}, access.ErrNotFound
	}
	return *t, nil
}

func (l fakeLedger) UpdateTransaction(_ context.Context, userID, hh, id int64, p ledger.TransactionPatch) (ledger.Transaction, error) {
	if _, err := l.w.load(userID, hh, access.WriteTransactions); err != nil {
		return ledger.Transaction{}, err
	}
	t, ok := l.w.txs[hh][id]
	if !ok {
		return ledger.Transaction{}, access.ErrNotFound
	}
	if p.CategoryID != nil {
		c := *p.CategoryID
		t.CategoryID = &c
	}
	if p.AccountID != nil {
		t.AccountID = *p.AccountID
	}
	if p.AmountMinor != nil {
		t.AmountMinor = *p.AmountMinor
	}
	return *t, nil
}

func (l fakeLedger) DeleteTransaction(_ context.Context, userID, hh, id int64) error {
	if _, err := l.w.load(userID, hh, access.WriteTransactions); err != nil {
		return err
	}
	if _, ok := l.w.txs[hh][id]; !ok {
		return access.ErrNotFound
	}
	delete(l.w.txs[hh], id)
	return nil
}

func (l fakeLedger) ListAccounts(_ context.Context, userID, hh int64, includeArchived bool) ([]ledger.Account, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	var out []ledger.Account
	for _, a := range l.w.accounts[hh] {
		if includeArchived || !a.Archived {
			out = append(out, a)
		}
	}
	return out, nil
}

func (l fakeLedger) ListCategories(_ context.Context, userID, hh int64, includeArchived bool) ([]ledger.Category, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	var out []ledger.Category
	for _, c := range l.w.cats[hh] {
		if includeArchived || !c.Archived {
			out = append(out, c)
		}
	}
	return out, nil
}

func (l fakeLedger) ListTransactions(_ context.Context, userID, hh int64, f ledger.Filter) (ledger.Page, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return ledger.Page{}, err
	}
	out := ledger.Page{Items: []ledger.Transaction{}}
	for _, t := range l.w.txs[hh] {
		if (f.From == nil || !t.OccurredAt.Before(*f.From)) && (f.To == nil || t.OccurredAt.Before(*f.To)) {
			out.Items = append(out.Items, *t)
		}
	}
	slices.SortFunc(out.Items, func(a, b ledger.Transaction) int {
		if c := b.OccurredAt.Compare(a.OccurredAt); c != 0 {
			return c
		}
		return int(b.ID - a.ID)
	})
	return out, nil
}

func (l fakeLedger) Summary(_ context.Context, userID, hh int64, from, to time.Time) (ledger.Summary, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return ledger.Summary{}, err
	}
	totals := map[string]*ledger.CurrencyTotal{}
	var out ledger.Summary
	for _, t := range l.w.txs[hh] {
		if t.OccurredAt.Before(from) || !t.OccurredAt.Before(to) {
			continue
		}
		ct := totals[t.Currency]
		if ct == nil {
			ct = &ledger.CurrencyTotal{Currency: t.Currency}
			totals[t.Currency] = ct
		}
		if t.Type == ledger.TypeIncome {
			ct.IncomeMinor += t.AmountMinor
		} else {
			ct.ExpenseMinor += t.AmountMinor
		}
	}
	for _, ct := range totals {
		out.Totals = append(out.Totals, *ct)
	}
	return out, nil
}
