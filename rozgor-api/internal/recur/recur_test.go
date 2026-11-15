package recur

import (
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func ds(t time.Time) string { return t.Format(time.DateOnly) }

func TestValid(t *testing.T) {
	for _, c := range []struct {
		s  Schedule
		ok bool
	}{
		{Schedule{Frequency: Weekly, Weekday: 1}, true},
		{Schedule{Frequency: Weekly, Weekday: 7}, true},
		{Schedule{Frequency: Weekly, Weekday: 8}, false},
		{Schedule{Frequency: Weekly, Weekday: 1, DayOfMonth: 3}, false},
		{Schedule{Frequency: Monthly, DayOfMonth: 28}, true},
		{Schedule{Frequency: Monthly, DayOfMonth: 29}, false},
		{Schedule{Frequency: Monthly, DayOfMonth: 5, Month: 2}, false},
		{Schedule{Frequency: Yearly, DayOfMonth: 28, Month: 2}, true},
		{Schedule{Frequency: Yearly, DayOfMonth: 28}, false},
		{Schedule{Frequency: "daily", DayOfMonth: 1}, false},
	} {
		if c.s.Valid() != c.ok {
			t.Errorf("%+v: valid %v", c.s, !c.ok)
		}
	}
}

func TestWeekly(t *testing.T) {
	mon := Schedule{Frequency: Weekly, Weekday: 1}
	// 2026-11-15 is a Sunday.
	if got := mon.FirstOnOrAfter(d("2026-11-15")); ds(got) != "2026-11-16" {
		t.Fatalf("first Monday: %s", ds(got))
	}
	if got := mon.FirstOnOrAfter(d("2026-11-16")); ds(got) != "2026-11-16" {
		t.Fatalf("on the day: %s", ds(got))
	}
	sun := Schedule{Frequency: Weekly, Weekday: 7}
	if got := sun.FirstOnOrAfter(d("2026-11-15")); ds(got) != "2026-11-15" {
		t.Fatalf("Sunday: %s", ds(got))
	}
	// Exactly seven days, across a month and a year end.
	due := d("2026-12-28")
	for _, want := range []string{"2027-01-04", "2027-01-11", "2027-01-18"} {
		due = mon.Next(due)
		if ds(due) != want {
			t.Fatalf("next Monday: %s, want %s", ds(due), want)
		}
	}
	// The same ISO week (Monday to Sunday).
	fri := Schedule{Frequency: Weekly, Weekday: 5}
	if got := fri.InPeriodOf(d("2026-11-18")); ds(got) != "2026-11-20" {
		t.Fatalf("Friday of a Wednesday's week: %s", ds(got))
	}
	if got := fri.InPeriodOf(d("2026-11-22")); ds(got) != "2026-11-20" {
		t.Fatalf("Friday of a Sunday's week: %s", ds(got))
	}
}

func TestMonthlyDay28AcrossFebruary(t *testing.T) {
	s := Schedule{Frequency: Monthly, DayOfMonth: 28}
	if got := s.FirstOnOrAfter(d("2027-01-29")); ds(got) != "2027-02-28" {
		t.Fatalf("first after Jan 28: %s", ds(got))
	}
	if got := s.FirstOnOrAfter(d("2027-01-28")); ds(got) != "2027-01-28" {
		t.Fatalf("on the day: %s", ds(got))
	}
	due := d("2027-01-28")
	for _, want := range []string{"2027-02-28", "2027-03-28", "2027-04-28"} {
		due = s.Next(due)
		if ds(due) != want {
			t.Fatalf("next: %s, want %s", ds(due), want)
		}
	}
	// A leap year's February too, and twelve steps land on the same day a year later.
	due = d("2027-12-28")
	for range 12 {
		due = s.Next(due)
		if due.Day() != 28 {
			t.Fatalf("drift: %s", ds(due))
		}
	}
	if ds(due) != "2028-12-28" {
		t.Fatalf("a year of steps: %s", ds(due))
	}
	five := Schedule{Frequency: Monthly, DayOfMonth: 5}
	if got := five.FirstOnOrAfter(d("2026-12-06")); ds(got) != "2027-01-05" {
		t.Fatalf("next year: %s", ds(got))
	}
	if got := five.Next(d("2026-12-05")); ds(got) != "2027-01-05" {
		t.Fatalf("December → January: %s", ds(got))
	}
	ten := Schedule{Frequency: Monthly, DayOfMonth: 10}
	if got := ten.InPeriodOf(d("2026-12-28")); ds(got) != "2026-12-10" {
		t.Fatalf("same month: %s", ds(got))
	}
}

func TestYearly(t *testing.T) {
	s := Schedule{Frequency: Yearly, Month: 2, DayOfMonth: 28}
	if got := s.FirstOnOrAfter(d("2026-11-15")); ds(got) != "2027-02-28" {
		t.Fatalf("first: %s", ds(got))
	}
	if got := s.FirstOnOrAfter(d("2027-02-28")); ds(got) != "2027-02-28" {
		t.Fatalf("on the day: %s", ds(got))
	}
	if got := s.Next(d("2027-02-28")); ds(got) != "2028-02-28" {
		t.Fatalf("leap year: %s", ds(got))
	}
	sep := Schedule{Frequency: Yearly, Month: 9, DayOfMonth: 1}
	if got := sep.FirstOnOrAfter(d("2026-09-02")); ds(got) != "2027-09-01" {
		t.Fatalf("passed this year: %s", ds(got))
	}
	if got := sep.InPeriodOf(d("2026-03-10")); ds(got) != "2026-09-01" {
		t.Fatalf("same year: %s", ds(got))
	}
}

func TestNextOffScheduleSnaps(t *testing.T) {
	s := Schedule{Frequency: Monthly, DayOfMonth: 10}
	if got := s.Next(d("2026-11-03")); ds(got) != "2026-11-10" {
		t.Fatalf("off-schedule date: %s", ds(got))
	}
	if !s.Matches(d("2026-11-10")) || s.Matches(d("2026-11-11")) {
		t.Fatal("matches")
	}
	if got := Civil(time.Date(2026, 11, 15, 23, 59, 0, 0, time.FixedZone("UZT", 5*3600))); ds(got) != "2026-11-15" || got.Location() != time.UTC {
		t.Fatalf("civil: %v", got)
	}
}
