package bot

import (
	"context"
	"io"
	"slices"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
)

// planWorld is the 4-bosqich part of the fake world: budgets, goals, the
// digest a household returns, its exports and the group links. Access
// mirrors the planning service: reads need ReadLedger, the copy and the
// group link need ManageHousehold, a foreign household is ErrNotFound.
type planWorld struct {
	budgets map[int64][]planning.Budget // household → budgets of the current month (archived included)
	goals   map[int64][]planning.Goal
	digests map[int64]planning.Digest
	unusual map[int64][]planning.UnusualCategory // household → the items of any month
	years   map[int64]planning.YearSummary       // household → the summary of any year
	worth   map[int64]planning.NetWorth          // household → its net worth through the clock's month
	json    map[int64]string                     // household → its JSON copy
	csv     map[int64]string
	chatOf  map[int64]int64 // chat → household
	hhChat  map[int64]int64 // household → chat
	titles  map[int64]string
	owners  map[int64]int64 // household → acting owner (Chats)
	rates   *rates.Snapshot

	digestCalls []struct {
		user, hh int64
		from, to time.Time
	}
	unusualMonths  []time.Time // the month of each Unusual call
	yearCalls      []int       // the year of each Year call
	worthMonths    []int       // the months of each NetWorth call
	exportUsers    []int64     // who each export ran as
	pendingBackups map[[2]int64]bool
	links          int
	forgotten      []int64
	moved          [][2]int64
}

func (w *world) plan() *planWorld {
	if w.pw == nil {
		w.pw = &planWorld{
			budgets: map[int64][]planning.Budget{}, goals: map[int64][]planning.Goal{}, digests: map[int64]planning.Digest{},
			unusual: map[int64][]planning.UnusualCategory{}, years: map[int64]planning.YearSummary{}, worth: map[int64]planning.NetWorth{},
			json: map[int64]string{}, csv: map[int64]string{}, chatOf: map[int64]int64{}, hhChat: map[int64]int64{},
			titles: map[int64]string{}, owners: map[int64]int64{},
		}
	}
	return w.pw
}

type fakePlanning struct{ w *world }

func (p fakePlanning) ListBudgets(_ context.Context, userID, hh int64, _ *time.Time) (string, []planning.Budget, error) {
	if _, err := p.w.load(userID, hh, access.ReadLedger); err != nil {
		return "", nil, err
	}
	var out []planning.Budget
	for _, b := range p.w.plan().budgets[hh] {
		if !b.Archived {
			out = append(out, b)
		}
	}
	return p.w.now.In(location("Asia/Tashkent")).Format("2006-01"), out, nil
}

func (p fakePlanning) BudgetStatus(_ context.Context, userID, hh, id int64) (planning.Budget, error) {
	if _, err := p.w.load(userID, hh, access.ReadLedger); err != nil {
		return planning.Budget{}, err
	}
	for _, b := range p.w.plan().budgets[hh] {
		if b.ID == id {
			return b, nil
		}
	}
	return planning.Budget{}, access.ErrNotFound
}

func (p fakePlanning) ListGoals(_ context.Context, userID, hh int64, _ bool) ([]planning.Goal, error) {
	if _, err := p.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	return slices.Clone(p.w.plan().goals[hh]), nil
}

func (p fakePlanning) Digest(_ context.Context, userID, hh int64, from, to time.Time) (planning.Digest, error) {
	m, err := p.w.load(userID, hh, access.ReadLedger)
	if err != nil {
		return planning.Digest{}, err
	}
	pw := p.w.plan()
	pw.digestCalls = append(pw.digestCalls, struct {
		user, hh int64
		from, to time.Time
	}{userID, hh, from, to})
	d := pw.digests[hh]
	d.HouseholdName, d.From, d.To = m.HouseholdName, from, to
	if d.Month == "" {
		d.Month = to.Add(-time.Nanosecond).In(location("Asia/Tashkent")).Format("2006-01")
	}
	return d, nil
}

// Unusual returns the household's items for any month (past: whole months).
func (p fakePlanning) Unusual(_ context.Context, userID, hh int64, month time.Time) (planning.UnusualSpending, error) {
	if _, err := p.w.load(userID, hh, access.ReadLedger); err != nil {
		return planning.UnusualSpending{}, err
	}
	pw := p.w.plan()
	pw.unusualMonths = append(pw.unusualMonths, month)
	return planning.UnusualSpending{Month: month.Format("2006-01"), Items: slices.Clone(pw.unusual[hh])}, nil
}

// Year returns the household's summary for any year (none: an empty one);
// a year before 2000 or after the clock's (Asia/Tashkent) is out_of_range,
// as in the service.
func (p fakePlanning) Year(_ context.Context, userID, hh int64, year int) (planning.YearSummary, error) {
	if _, err := p.w.load(userID, hh, access.ReadLedger); err != nil {
		return planning.YearSummary{}, err
	}
	if year < 2000 || year > p.w.now.In(location("Asia/Tashkent")).Year() {
		return planning.YearSummary{}, access.Invalid("year", access.ReasonOutOfRange)
	}
	pw := p.w.plan()
	pw.yearCalls = append(pw.yearCalls, year)
	s, ok := pw.years[hh]
	if !ok {
		s = planning.YearSummary{ThroughDate: strconv.Itoa(year) + "-12-31", Complete: true, Currencies: []planning.YearCurrency{}}
	}
	s.Year = year
	return s, nil
}

// NetWorth returns the household's last months points (none set: no
// currencies, as the service answers an empty household); months outside
// 1 … 24 is out_of_range, as in the service.
func (p fakePlanning) NetWorth(_ context.Context, userID, hh int64, months int) (planning.NetWorth, error) {
	if _, err := p.w.load(userID, hh, access.ReadLedger); err != nil {
		return planning.NetWorth{}, err
	}
	if months < 1 || months > planning.NetWorthMaxMonths {
		return planning.NetWorth{}, access.Invalid("months", access.ReasonOutOfRange)
	}
	pw := p.w.plan()
	pw.worthMonths = append(pw.worthMonths, months)
	nw, ok := pw.worth[hh]
	if !ok {
		return planning.NetWorth{Currencies: []string{}, Months: []planning.NetWorthMonth{}}, nil
	}
	nw.Months = nw.Months[max(len(nw.Months)-months, 0):]
	return nw, nil
}

func (p fakePlanning) ExportHouseholdJSON(_ context.Context, userID, hh int64, w io.Writer) error {
	if _, err := p.w.load(userID, hh, access.ManageHousehold); err != nil {
		return err
	}
	p.w.plan().exportUsers = append(p.w.plan().exportUsers, userID)
	_, err := io.WriteString(w, p.w.plan().json[hh])
	return err
}

func (p fakePlanning) ExportTransactionsCSV(_ context.Context, userID, hh int64, from, to time.Time, w io.Writer) error {
	if err := planning.CheckRange(from, to); err != nil {
		return err
	}
	if _, err := p.w.load(userID, hh, access.ReadLedger); err != nil {
		return err
	}
	p.w.plan().exportUsers = append(p.w.plan().exportUsers, userID)
	_, err := io.WriteString(w, p.w.plan().csv[hh])
	return err
}

// ExportTransactionsXLSX writes "xlsx:" and the household's CSV (the bot
// only passes the bytes on).
func (p fakePlanning) ExportTransactionsXLSX(ctx context.Context, userID, hh int64, from, to time.Time, w io.Writer) error {
	if err := planning.CheckRange(from, to); err != nil {
		return err
	}
	if _, err := io.WriteString(w, "xlsx:"); err != nil {
		return err
	}
	return p.ExportTransactionsCSV(ctx, userID, hh, from, to, w)
}

func (p fakePlanning) RequestBackup(_ context.Context, userID, hh int64) (bool, error) {
	if _, err := p.w.load(userID, hh, access.ManageHousehold); err != nil {
		return false, err
	}
	pw := p.w.plan()
	if pw.pendingBackups == nil {
		pw.pendingBackups = map[[2]int64]bool{}
	}
	k := [2]int64{userID, hh}
	if pw.pendingBackups[k] {
		return false, nil
	}
	pw.pendingBackups[k] = true
	return true, nil
}

func (p fakePlanning) LinkChat(_ context.Context, userID, hh, chat int64, title string) (planning.HouseholdChat, error) {
	if _, err := p.w.load(userID, hh, access.ManageHousehold); err != nil {
		return planning.HouseholdChat{}, err
	}
	pw := p.w.plan()
	if cur, ok := pw.hhChat[hh]; ok && cur != chat {
		return planning.HouseholdChat{}, planning.ErrHouseholdHasChat
	}
	if other, ok := pw.chatOf[chat]; ok && other != hh {
		return planning.HouseholdChat{}, planning.ErrChatLinkedElsewhere
	}
	pw.chatOf[chat], pw.hhChat[hh], pw.titles[chat] = hh, chat, title
	pw.links++
	return planning.HouseholdChat{Title: title, HouseholdID: hh, ChatID: chat}, nil
}

func (p fakePlanning) UnlinkChat(_ context.Context, userID, hh int64) error {
	if _, err := p.w.load(userID, hh, access.ManageHousehold); err != nil {
		return err
	}
	pw := p.w.plan()
	chat, ok := pw.hhChat[hh]
	if !ok {
		return access.ErrNotFound
	}
	delete(pw.hhChat, hh)
	delete(pw.chatOf, chat)
	return nil
}

func (p fakePlanning) ChatHousehold(_ context.Context, userID, chat int64) (int64, bool, error) {
	hh, ok := p.w.plan().chatOf[chat]
	if !ok {
		return 0, false, nil
	}
	if _, member := p.w.membership(userID, hh); !member {
		return 0, false, nil // like RLS: another household's link is invisible
	}
	return hh, true, nil
}

type fakeChats struct{ w *world }

func (c fakeChats) ForgetChat(_ context.Context, chat int64) (bool, error) {
	pw := c.w.plan()
	pw.forgotten = append(pw.forgotten, chat)
	hh, ok := pw.chatOf[chat]
	if ok {
		delete(pw.chatOf, chat)
		delete(pw.hhChat, hh)
	}
	return ok, nil
}

func (c fakeChats) MoveChat(_ context.Context, oldID, newID int64) (bool, error) {
	pw := c.w.plan()
	pw.moved = append(pw.moved, [2]int64{oldID, newID})
	hh, ok := pw.chatOf[oldID]
	if !ok {
		return false, nil
	}
	delete(pw.chatOf, oldID)
	if other, taken := pw.chatOf[newID]; taken && other != hh {
		// Like planning.MoveChat: the new id belongs to another household,
		// so the old link is dropped instead.
		delete(pw.hhChat, hh)
		return false, nil
	}
	pw.chatOf[newID], pw.hhChat[hh] = hh, newID
	return true, nil
}

func (c fakeChats) ActingOwner(_ context.Context, hh int64) (int64, bool, error) {
	u, ok := c.w.plan().owners[hh]
	return u, ok, nil
}

func (c fakeChats) UserLocale(_ context.Context, userID int64) (string, error) {
	for _, u := range c.w.users {
		if u.ID == userID {
			return i18n.Normalize(u.Locale), nil
		}
	}
	return i18n.Default, nil
}

func (c fakeChats) LinkedHousehold(_ context.Context, chat int64) (int64, bool, error) {
	hh, ok := c.w.plan().chatOf[chat]
	return hh, ok, nil
}

type fakeRates struct{ w *world }

func (r fakeRates) Lookup(_ context.Context, _ int64, _ *time.Time) (rates.Snapshot, bool, error) {
	if r.w.plan().rates == nil {
		return rates.Snapshot{}, false, nil
	}
	return *r.w.plan().rates, true, nil
}
