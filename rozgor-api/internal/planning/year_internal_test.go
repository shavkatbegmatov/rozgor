package planning

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

func TestYearWindow(t *testing.T) {
	tk := location("Asia/Tashkent")
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		name                 string
		year                 int
		today                time.Time
		through, prevThrough time.Time
		complete             bool
	}{
		{"past year", 2025, time.Date(2026, 11, 15, 12, 0, 0, 0, tk), day(2025, 12, 31), day(2024, 12, 31), true},
		{"the first allowed", 2000, time.Date(2026, 11, 15, 12, 0, 0, 0, tk), day(2000, 12, 31), day(1999, 12, 31), true},
		{"current year", 2026, time.Date(2026, 11, 15, 23, 59, 0, 0, tk), day(2026, 11, 15), day(2025, 11, 15), false},
		{"1 January", 2027, time.Date(2027, 1, 1, 0, 0, 0, 0, tk), day(2027, 1, 1), day(2026, 1, 1), false},
		{"31 December", 2026, time.Date(2026, 12, 31, 0, 0, 0, 0, tk), day(2026, 12, 31), day(2025, 12, 31), true},
		{"29 February", 2028, time.Date(2028, 2, 29, 9, 0, 0, 0, tk), day(2028, 2, 29), day(2027, 2, 28), false},
		{"1 March after a leap day", 2028, time.Date(2028, 3, 1, 9, 0, 0, 0, tk), day(2028, 3, 1), day(2027, 3, 1), false},
	} {
		w, err := newYearWindow(c.year, c.today)
		if err != nil || !w.through.Equal(c.through) || !w.prevThrough.Equal(c.prevThrough) || w.complete() != c.complete {
			t.Errorf("%s: %+v %v", c.name, w, err)
		}
	}
	var ve *access.ValidationError
	for _, y := range []int{2027, 1999, math.MinInt, math.MaxInt} {
		if _, err := newYearWindow(y, time.Date(2026, 12, 31, 23, 59, 0, 0, tk)); !errors.As(err, &ve) || ve.Fields["year"] != access.ReasonOutOfRange {
			t.Errorf("%d: %v", y, err)
		}
	}

	// The bounds are local midnights; the previous period ends where its
	// compared day does.
	w, _ := newYearWindow(2028, time.Date(2028, 2, 29, 9, 0, 0, 0, tk))
	from, to, prevFrom, prevTo := w.bounds(tk)
	want := []time.Time{
		time.Date(2028, 1, 1, 0, 0, 0, 0, tk), time.Date(2028, 3, 1, 0, 0, 0, 0, tk),
		time.Date(2027, 1, 1, 0, 0, 0, 0, tk), time.Date(2027, 3, 1, 0, 0, 0, 0, tk),
	}
	for i, got := range []time.Time{from, to, prevFrom, prevTo} {
		if !got.Equal(want[i]) {
			t.Errorf("bound %d: %v, want %v", i, got, want[i])
		}
	}
}

// prevRecorded: an expense in every whole month of the previous period, in
// any currency; the month it stops in is not asked for.
func TestPrevRecorded(t *testing.T) {
	window := func(y int, m time.Month, d int) yearWindow {
		w, err := newYearWindow(y, time.Date(y, m, d, 12, 0, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	rows := func(months ...string) (out []db.YearMonthsRow) {
		for i, m := range months {
			out = append(out, db.YearMonthsRow{Month: m, Currency: []string{"UZS", "USD"}[i%2], ExpenseMinor: 5})
		}
		return
	}
	var all []string
	for m := range 12 {
		all = append(all, time.Date(2025, time.Month(m+1), 1, 0, 0, 0, 0, time.UTC).Format(monthLayout))
	}
	december := window(2026, 12, 31)
	incomes := rows(all...)
	for i := range incomes {
		incomes[i].ExpenseMinor, incomes[i].IncomeMinor = 0, 5
	}
	current := rows(all...)
	for i := range current {
		current[i].Current = true
	}
	for _, c := range []struct {
		name string
		w    yearWindow
		rows []db.YearMonthsRow
		want bool
	}{
		{"every month, two currencies in turn", december, rows(all...), true},
		{"nothing", december, nil, false},
		{"incomes only", december, incomes, false},
		{"this year's rows say nothing", december, current, false},
		{"started in February", december, rows(all[1:]...), false},
		{"only the last two months", december, rows(all[10:]...), false},
		{"a month missing", december, append(rows(all[:6]...), rows(all[7:]...)...), false},
		{"stops on 1 February", window(2026, 2, 1), rows("2025-01"), true},
		{"stops on the last day of February", window(2026, 2, 28), rows("2025-01"), false},
		{"the same, recorded", window(2026, 2, 28), rows("2025-01", "2025-02"), true},
		{"29 February is the whole month", window(2028, 2, 29), rows("2027-01"), false},
		{"no whole month yet", window(2026, 1, 15), rows("2025-01"), true},
		{"no whole month, nothing", window(2026, 1, 15), nil, false},
	} {
		if got := c.w.prevRecorded(c.rows); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestTruncPercent(t *testing.T) {
	for _, c := range []struct {
		part, whole int64
		want        int
	}{
		{32, 100, 32},
		{1, 3, 33},
		{2, 3, 66},
		{-1, 3, -33},  // toward zero, not −34
		{-2, 3, -66},  // toward zero, not −67
		{-1, 1000, 0}, // a small loss is 0 %, not −1 %
		{0, 100, 0},
		{5, 0, 0},
		{5, -1, 0},
		{math.MaxInt64, 1, percentCap},
		{-math.MaxInt64, 1, -percentCap},
		{math.MinInt64, 1, -percentCap},
		{math.MaxInt64, math.MaxInt64, 100},
		{math.MinInt64 + 1, math.MaxInt64, -100},
		{math.MaxInt64 / 3, math.MaxInt64, 33},
	} {
		if got := truncPercent(c.part, c.whole); got != c.want {
			t.Errorf("truncPercent(%d, %d) = %d, want %d", c.part, c.whole, got, c.want)
		}
	}
}

// buildYear: currencies of the period only, ordered by code; categories and
// members sorted and cut; zero members dropped; months always 12.
func TestBuildYear(t *testing.T) {
	w, err := newYearWindow(2025, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	in := yearRows{
		months: []db.YearMonthsRow{
			{Current: false, Month: "2024-05", Currency: "EUR", ExpenseMinor: 9}, // the year before only: not a currency
			{Current: false, Month: "2024-05", Currency: "UZS", ExpenseMinor: 70, IncomeMinor: 5},
			{Current: false, Month: "2024-06", Currency: "UZS", ExpenseMinor: 30},
			{Current: true, Month: "2025-01", Currency: "UZS", ExpenseMinor: 600, IncomeMinor: 100},
			{Current: true, Month: "2025-12", Currency: "UZS", ExpenseMinor: 400},
			{Current: true, Month: "2025-02", Currency: "RUB"}, // postings summing to zero: still a currency
		},
		members: []db.YearMembersRow{
			{MemberID: 3, Currency: "UZS", ExpenseMinor: 500, TxCount: 9, EntryDays: 4},
			{MemberID: 1, Currency: "UZS", ExpenseMinor: 500, IncomeMinor: 100, TxCount: 9, EntryDays: 4},
			{MemberID: 2, Currency: "UZS", TxCount: 9, EntryDays: 4},
			{MemberID: 2, Currency: "RUB", TxCount: 9, EntryDays: 4},
			{MemberID: 4, Currency: "EUR", ExpenseMinor: 1, TxCount: 9, EntryDays: 4},
		},
	}
	for i := range 12 {
		in.categories = append(in.categories, db.YearCategoriesRow{CategoryID: int64(100 - i), Currency: "UZS", AmountMinor: int64(10 + i%3), PrevMinor: -5, TxCount: 1})
	}
	in.categories = append(in.categories,
		db.YearCategoriesRow{CategoryID: 7, Currency: "UZS", AmountMinor: 0, PrevMinor: 50},  // nothing this year
		db.YearCategoriesRow{CategoryID: 8, Currency: "UZS", AmountMinor: -3, PrevMinor: 50}, // refunds only
		db.YearCategoriesRow{CategoryID: 9, Currency: "EUR", AmountMinor: 5},
	)
	got := buildYear(w, in)
	if got.Year != 2025 || got.ThroughDate != "2025-12-31" || got.PrevThroughDate != "2024-12-31" || !got.Complete ||
		got.Days != 365 || got.EntryDays != 4 || got.TransactionCount != 9 || len(got.Currencies) != 2 {
		t.Fatalf("got %+v", got)
	}
	rub, uzs := got.Currencies[0], got.Currencies[1]
	if rub.Currency != "RUB" || rub.SavedPercent != nil || len(rub.Months) != 12 || rub.Members == nil || len(rub.Members) != 0 ||
		rub.Categories == nil || rub.Biggest == nil {
		t.Fatalf("RUB: %+v", rub)
	}
	if uzs.ExpenseMinor != 1000 || uzs.IncomeMinor != 100 || uzs.SavedMinor != -900 || uzs.SavedPercent == nil || *uzs.SavedPercent != -900 ||
		uzs.PrevExpenseMinor != 100 || uzs.PrevIncomeMinor != 5 || uzs.Months[0].ExpenseMinor != 600 || uzs.Months[11].Month != "2025-12" ||
		uzs.Months[11].ExpenseMinor != 400 {
		t.Fatalf("UZS: %+v", uzs)
	}
	var cats []int64
	for _, c := range uzs.Categories {
		cats = append(cats, c.CategoryID)
		if c.Percent != 1 || c.PrevAmountMinor != 0 {
			t.Fatalf("category %+v", c)
		}
	}
	// Amounts 12, 11, 10 by id 100 − i: 12 for 98, 95, 92, 89; 11 for 99, 96, 93, 90; 10 for …
	if want := []int64{89, 92, 95, 98, 90, 93, 96, 99, 91, 94}; !reflect.DeepEqual(cats, want) {
		t.Fatalf("categories %v, want %v", cats, want)
	}
	if want := []YearMember{{MemberID: 1, ExpenseMinor: 500, IncomeMinor: 100}, {MemberID: 3, ExpenseMinor: 500}}; !reflect.DeepEqual(uzs.Members, want) {
		t.Fatalf("members %+v", uzs.Members)
	}
}
