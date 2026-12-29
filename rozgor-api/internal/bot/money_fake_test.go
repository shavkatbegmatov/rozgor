package bot

import (
	"context"
	"slices"
	"strconv"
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
	lastAcc  map[[2]int64]int64              // (household, member) → account of the last bot entry
	debts    map[int64][]ledger.Debt         // household → debts (balances set by the test)
	cps      map[int64][]ledger.Counterparty // household → counterparties
	names    map[int64]map[int64]string      // household → member → display name
	nextID   int64

	defaultsSet []*int64 // SetDefaultHousehold calls
	creates     int      // transactions actually created
	dataCalls   int      // every Data call but User
	userCalls   int      // Data.User
	ledgerCalls int
	confirms    int // decisions recorded
	now         time.Time
	uw          *utilWorld // 3-bosqich (utility_fake_test.go)
	pw          *planWorld // 4-bosqich (planning_fake_test.go)
}

func newWorld() *world {
	return &world{
		users: map[int64]*BotUser{}, members: map[int64][]Membership{},
		accounts: map[int64][]ledger.Account{}, cats: map[int64][]ledger.Category{},
		txs: map[int64]map[int64]*ledger.Transaction{}, clients: map[int64]map[string]int64{},
		aliases: map[int64]map[string]int64{}, hits: map[int64]map[string]int{},
		lastAcc: map[[2]int64]int64{}, nextID: 1000,
		debts: map[int64][]ledger.Debt{}, cps: map[int64][]ledger.Counterparty{}, names: map[int64]map[int64]string{},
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
		{"income", "Keshbek", "cashback"}, {"income", "Boshqa daromad", "other_income"},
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
	w.users[tgID] = &BotUser{ID: id, Locale: "uz"} // users.locale defaults to uz
	return id
}

// join makes userID a member of hh with role; it returns the member id.
func (w *world) join(userID, hh int64, name, role string) int64 {
	m := Membership{HouseholdID: hh, HouseholdName: name, MemberID: w.id(), Role: role, Timezone: "Asia/Tashkent", BaseCurrency: "UZS"}
	w.members[userID] = append(w.members[userID], m)
	w.name(hh, m.MemberID, "Aʼzo "+strconv.FormatInt(m.MemberID, 10))
	return m.MemberID
}

// name sets a member's display name.
func (w *world) name(hh, member int64, display string) {
	if w.names[hh] == nil {
		w.names[hh] = map[int64]string{}
	}
	w.names[hh][member] = display
}

// counterparty adds a counterparty; it returns its id.
func (w *world) counterparty(hh int64, name string) int64 {
	c := ledger.Counterparty{ID: w.id(), Name: name, Kind: "person"}
	w.cps[hh] = append(w.cps[hh], c)
	return c.ID
}

// debt adds a debt as given (its id is assigned); it returns the id.
func (w *world) debt(hh int64, d ledger.Debt) int64 {
	d.ID = w.id()
	w.debts[hh] = append(w.debts[hh], d)
	return d.ID
}

// tx stores a transaction as given (id and version assigned); it returns it.
func (w *world) tx(hh int64, t ledger.Transaction) *ledger.Transaction {
	t.ID = w.id()
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = w.now.Add(-time.Hour)
	}
	if t.OccurredAt.IsZero() {
		t.OccurredAt = w.now.Add(-time.Hour)
	}
	if t.UtilityServiceID != nil && t.UtilityPeriod == nil {
		// Like the ledger: the month of the date in the household's zone.
		p := ledger.FormatPeriod(ledger.PeriodAt(t.OccurredAt, "Asia/Tashkent"))
		t.UtilityPeriod = &p
	}
	w.txs[hh][t.ID] = &t
	return &t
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

// User is counted apart: every update reads the sender once (their language).
func (d fakeData) User(_ context.Context, tg int64) (BotUser, error) {
	d.w.userCalls++
	u, ok := d.w.users[tg]
	if !ok {
		return BotUser{}, ErrUnknownUser
	}
	return *u, nil
}

func (d fakeData) SetLocale(_ context.Context, userID int64, locale string) error {
	d.w.dataCalls++
	for _, u := range d.w.users {
		if u.ID == userID {
			u.Locale = locale
			return nil
		}
	}
	return ErrUnknownUser
}

func (d fakeData) SetEveningReminder(_ context.Context, userID int64, hour *int) error {
	d.w.dataCalls++
	if hour != nil && (*hour < 0 || *hour > 23) {
		return access.Invalid("eveningReminderHour", access.ReasonOutOfRange)
	}
	for _, u := range d.w.users {
		if u.ID == userID {
			if hour == nil {
				u.EveningReminderHour = nil
			} else {
				h := *hour
				u.EveningReminderHour = &h
			}
			return nil
		}
	}
	return ErrUnknownUser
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

func (d fakeData) PeekAlias(_ context.Context, userID, hh int64, phrase string) (int64, bool, error) {
	d.w.dataCalls++
	if _, ok := d.w.membership(userID, hh); !ok {
		return 0, false, nil
	}
	id, ok := d.w.aliases[hh][phrase]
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

func (d fakeData) Members(_ context.Context, userID, hh int64) (map[int64]string, error) {
	d.w.dataCalls++
	out := map[int64]string{}
	if _, ok := d.w.membership(userID, hh); !ok {
		return out, nil
	}
	for k, v := range d.w.names[hh] {
		out[k] = v
	}
	return out, nil
}

func (d fakeData) AskedMembers(ctx context.Context, userID, hh int64) (map[int64]string, error) {
	return d.Members(ctx, userID, hh)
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
		if t.Type != in.Type || t.AmountMinor != in.AmountMinor || t.Account() != in.AccountID ||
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
	var due time.Time
	if in.RecurringRuleID != 0 {
		existing, d, err := l.createRecurring(hh, in)
		if err != nil {
			return ledger.Transaction{}, false, err
		}
		if existing != nil {
			return *existing, false, nil
		}
		due = d
	}
	cat := in.CategoryID
	member := m.MemberID
	if in.MemberID != nil {
		member = *in.MemberID
	}
	t := &ledger.Transaction{
		ID: l.w.id(), Type: in.Type, OccurredAt: in.OccurredAt.UTC(), AmountMinor: in.AmountMinor,
		Currency: acc.Currency, AccountID: &acc.ID, CategoryID: &cat, MemberID: member,
		Note: in.Note, Source: in.Source, CreatedBy: m.MemberID,
	}
	if in.UtilityServiceID != 0 {
		switch s := l.w.findService(hh, in.UtilityServiceID); {
		case s == nil:
			return ledger.Transaction{}, false, access.ErrNotFound
		case s.Archived || l.w.propArchived(hh, s.PropertyID):
			return ledger.Transaction{}, false, access.Archived("utilityServiceId") // as ledger's paymentService
		}
		id := in.UtilityServiceID
		t.UtilityServiceID = &id
		p := ledger.PeriodAt(t.OccurredAt, "Asia/Tashkent")
		if in.UtilityPeriod != nil {
			p = ledger.PeriodOf(*in.UtilityPeriod)
		}
		ps := ledger.FormatPeriod(p)
		t.UtilityPeriod = &ps
		if in.UtilityOnce {
			for _, o := range l.w.txs[hh] {
				if o.UtilityServiceID != nil && *o.UtilityServiceID == id && o.UtilityPeriod != nil && *o.UtilityPeriod == ps {
					return *o, false, ledger.ErrAlreadyPaid
				}
			}
		}
	}
	if in.RecurringRuleID != 0 {
		r := l.w.findRule(hh, in.RecurringRuleID)
		id := r.ID
		t.RecurringRuleID, t.RecurringDueOn = &id, &due
		if in.UtilityServiceID == 0 && r.UtilityServiceID != nil {
			sid := *r.UtilityServiceID
			ps := ledger.FormatPeriod(ledger.PeriodOf(due))
			t.UtilityServiceID, t.UtilityPeriod = &sid, &ps
		}
		r.NextDueOn = nextMonth(due.Format(time.DateOnly))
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
		a := *p.AccountID
		t.AccountID = &a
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
		if f.UtilityServiceID != 0 && (t.UtilityServiceID == nil || *t.UtilityServiceID != f.UtilityServiceID) {
			continue
		}
		if f.RecurringRuleID != 0 && (t.RecurringRuleID == nil || *t.RecurringRuleID != f.RecurringRuleID) {
			continue
		}
		if f.UtilityPeriod != nil && (t.UtilityPeriod == nil || *t.UtilityPeriod != ledger.FormatPeriod(*f.UtilityPeriod)) {
			continue
		}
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
	if f.Limit > 0 && len(out.Items) > f.Limit {
		out.Items = out.Items[:f.Limit]
	}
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
		// Like the ledger: only category legs count, under the category's kind.
		kind := t.Type
		if t.Type == ledger.TypeDebtCharge && t.CategoryID != nil {
			for _, c := range l.w.cats[hh] {
				if c.ID == *t.CategoryID {
					kind = c.Kind
				}
			}
		}
		if kind != ledger.TypeExpense && kind != ledger.TypeIncome {
			continue
		}
		ct := totals[t.Currency]
		if ct == nil {
			ct = &ledger.CurrencyTotal{Currency: t.Currency}
			totals[t.Currency] = ct
		}
		if kind == ledger.TypeIncome {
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

func (l fakeLedger) ListDebts(_ context.Context, userID, hh int64, state string) ([]ledger.Debt, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	out := []ledger.Debt{}
	for _, d := range l.w.debts[hh] {
		if state == ledger.DebtStateAll || (state == ledger.DebtStateClosed) == d.Closed {
			out = append(out, d)
		}
	}
	return out, nil
}

func (l fakeLedger) GetDebt(_ context.Context, userID, hh, id int64) (ledger.Debt, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return ledger.Debt{}, err
	}
	for _, d := range l.w.debts[hh] {
		if d.ID == id {
			return d, nil
		}
	}
	return ledger.Debt{}, access.ErrNotFound
}

func (l fakeLedger) ListCounterparties(_ context.Context, userID, hh int64, _ bool) ([]ledger.Counterparty, error) {
	if _, err := l.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	return slices.Clone(l.w.cps[hh]), nil
}

// ConfirmTransactionVersion mirrors the ledger's rules: only the named
// member, only while pending, only the version shown.
func (l fakeLedger) ConfirmTransactionVersion(_ context.Context, userID, hh, id int64, accept bool, version int64) (ledger.Transaction, error) {
	m, err := l.w.load(userID, hh, access.ReadLedger)
	if err != nil {
		return ledger.Transaction{}, err
	}
	t, ok := l.w.txs[hh][id]
	switch {
	case !ok:
		return ledger.Transaction{}, access.ErrNotFound
	case t.ConfirmMemberID == nil || *t.ConfirmMemberID != m.MemberID:
		return ledger.Transaction{}, access.ErrForbidden
	case t.ConfirmStatus != ledger.ConfirmPending:
		return ledger.Transaction{}, access.ErrConflict
	case version != 0 && t.Version() != version:
		return ledger.Transaction{}, ledger.ErrChanged
	}
	t.ConfirmStatus = ledger.ConfirmConfirmed
	if !accept {
		t.ConfirmStatus = ledger.ConfirmRejected
	}
	t.UpdatedAt = t.UpdatedAt.Add(time.Second)
	l.w.confirms++
	return *t, nil
}

// AdjustAccountWith mirrors the ledger's balance check (the bot sets an
// account to a bank's balance only through the real service; the fake world
// only refuses or moves the balance).
func (l fakeLedger) AdjustAccountWith(_ context.Context, userID, hh, id, actual int64, _ string, o ledger.AdjustOptions) (ledger.Account, *ledger.Transaction, error) {
	if _, err := l.w.load(userID, hh, access.ManageLedger); err != nil {
		return ledger.Account{}, nil, err
	}
	for i := range l.w.accounts[hh] {
		a := &l.w.accounts[hh][i]
		if a.ID != id {
			continue
		}
		if o.Expected != nil && *o.Expected != a.BalanceMinor {
			return ledger.Account{}, nil, access.Conflict(ledger.ReasonBalanceChanged)
		}
		a.BalanceMinor = actual
		return *a, nil, nil
	}
	return ledger.Account{}, nil, access.ErrNotFound
}
