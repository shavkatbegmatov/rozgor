package planning_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

func month(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }

func TestMonthlyAnalytics(t *testing.T) {
	f := newFx(t)
	budgetData(f)
	ctx := context.Background()
	got, err := f.svc.Monthly(ctx, f.viewerUser, f.hh, month(2026, 9), month(2026, 12))
	if err != nil {
		t.Fatal(err)
	}
	want := []planning.MonthlyItem{
		{Month: "2026-10", Currency: "UZS", ExpenseMinor: 999},
		{Month: "2026-11", Currency: "USD", ExpenseMinor: 700},
		{Month: "2026-11", Currency: "UZS", ExpenseMinor: 7800, IncomeMinor: 50000},
		{Month: "2026-12", Currency: "UZS", ExpenseMinor: 400},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("monthly:\n got %+v\nwant %+v", got, want)
	}
	got, _ = f.svc.Monthly(ctx, f.ownerUser, f.hh, month(2026, 11), month(2026, 11))
	if len(got) != 2 {
		t.Fatalf("one month: %+v", got)
	}
	if _, err := f.svc.Monthly(ctx, f.ownerUser, f.hh, month(2025, 1), month(2026, 12)); err != nil {
		t.Fatalf("24 months: %v", err)
	}
	var ve *access.ValidationError
	for _, r := range [][2]time.Time{{month(2024, 12), month(2026, 12)}, {month(2026, 12), month(2026, 11)}} {
		if _, err := f.svc.Monthly(ctx, f.ownerUser, f.hh, r[0], r[1]); !errors.As(err, &ve) {
			t.Fatalf("%v: %v", r, err)
		}
	}
}

func TestBreakdownAnalytics(t *testing.T) {
	f := newFx(t)
	budgetData(f)
	ctx := context.Background()
	from, to := at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0)
	get := func(by string) map[string]planning.BreakdownItem {
		t.Helper()
		items, err := f.svc.Breakdown(ctx, f.viewerUser, f.hh, by, from, to)
		if err != nil {
			t.Fatal(by, err)
		}
		out := map[string]planning.BreakdownItem{}
		for _, it := range items {
			out[it.Key+"/"+it.Currency] = it
		}
		return out
	}
	id := func(v int64) string { return itoa(v) }
	cases := map[string]map[string]planning.BreakdownItem{
		planning.ByCategory: {
			id(f.food) + "/UZS":      {ExpenseMinor: 5300, Count: 3},
			id(f.bread) + "/UZS":     {ExpenseMinor: 2000, Count: 1},
			id(f.transport) + "/UZS": {ExpenseMinor: 500, Count: 1},
			id(f.food) + "/USD":      {ExpenseMinor: 700, Count: 1},
			id(f.salary) + "/UZS":    {IncomeMinor: 50000, Count: 1},
		},
		planning.ByMember: {
			id(f.owner) + "/UZS": {ExpenseMinor: 7800, IncomeMinor: 50000, Count: 6},
			id(f.owner) + "/USD": {ExpenseMinor: 700, Count: 1},
		},
		planning.ByAccountType: {
			"cash/UZS": {ExpenseMinor: 6300, IncomeMinor: 50000, Count: 5},
			"none/UZS": {ExpenseMinor: 1500, Count: 1},
			"card/USD": {ExpenseMinor: 700, Count: 1},
		},
		planning.ByDay: {
			"2026-11-01/UZS": {ExpenseMinor: 3000, Count: 1},
			"2026-11-05/UZS": {ExpenseMinor: 500, Count: 1},
			"2026-11-06/USD": {ExpenseMinor: 700, Count: 1},
			"2026-11-08/UZS": {IncomeMinor: 50000, Count: 1},
			"2026-11-10/UZS": {ExpenseMinor: 2000, Count: 1},
			"2026-11-12/UZS": {ExpenseMinor: 1500, Count: 1},
			"2026-11-30/UZS": {ExpenseMinor: 800, Count: 1},
		},
	}
	for by, want := range cases {
		got := get(by)
		if len(got) != len(want) {
			t.Fatalf("%s: %+v", by, got)
		}
		for k, w := range want {
			g := got[k]
			if g.ExpenseMinor != w.ExpenseMinor || g.IncomeMinor != w.IncomeMinor || g.Count != w.Count {
				t.Fatalf("%s %s: %+v, want %+v", by, k, g, w)
			}
		}
	}
	var ve *access.ValidationError
	for _, c := range []struct {
		by       string
		from, to time.Time
	}{
		{"weekday", from, to},
		{planning.ByDay, to, from},
		{planning.ByDay, from, from.Add(401 * 24 * time.Hour)},
	} {
		if _, err := f.svc.Breakdown(ctx, f.ownerUser, f.hh, c.by, c.from, c.to); !errors.As(err, &ve) {
			t.Fatalf("%+v: %v", c, err)
		}
	}
	if _, err := f.svc.Breakdown(ctx, f.ownerUser, f.hh, planning.ByDay, from, from.Add(400*24*time.Hour)); err != nil {
		t.Fatalf("400 days: %v", err)
	}
}
