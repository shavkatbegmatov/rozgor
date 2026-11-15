// Package recur is the calendar arithmetic of recurring rules: which civil
// dates match a schedule, the first one on or after a date, and the next
// one after a due date.
//
// Dates are civil dates represented as time.Time at midnight UTC (as pgx
// scans a DATE). Days of the month are 1..28, so every month has the day and
// a monthly or yearly schedule never drifts (no clamping to a shorter month).
package recur

import "time"

// Frequencies.
const (
	Weekly  = "weekly"
	Monthly = "monthly"
	Yearly  = "yearly"
)

// Schedule is a rule's recurrence. Weekly uses Weekday (1 = Monday … 7 =
// Sunday); monthly uses DayOfMonth (1..28); yearly uses Month (1..12) and
// DayOfMonth.
type Schedule struct {
	Frequency  string
	Weekday    int
	DayOfMonth int
	Month      int
}

// Valid reports whether the schedule has exactly the fields its frequency needs.
func (s Schedule) Valid() bool {
	switch s.Frequency {
	case Weekly:
		return s.Weekday >= 1 && s.Weekday <= 7 && s.DayOfMonth == 0 && s.Month == 0
	case Monthly:
		return s.DayOfMonth >= 1 && s.DayOfMonth <= 28 && s.Weekday == 0 && s.Month == 0
	case Yearly:
		return s.DayOfMonth >= 1 && s.DayOfMonth <= 28 && s.Month >= 1 && s.Month <= 12 && s.Weekday == 0
	}
	return false
}

// Civil drops the clock and zone of t, keeping its calendar date.
func Civil(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// isoWeekday is 1 (Monday) … 7 (Sunday).
func isoWeekday(d time.Time) int { return (int(d.Weekday())+6)%7 + 1 }

// Matches reports whether the civil date d is on the schedule.
func (s Schedule) Matches(d time.Time) bool {
	switch s.Frequency {
	case Weekly:
		return isoWeekday(d) == s.Weekday
	case Monthly:
		return d.Day() == s.DayOfMonth
	case Yearly:
		return d.Day() == s.DayOfMonth && int(d.Month()) == s.Month
	}
	return false
}

// FirstOnOrAfter is the first date on the schedule that is not before d.
func (s Schedule) FirstOnOrAfter(d time.Time) time.Time {
	d = Civil(d)
	switch s.Frequency {
	case Weekly:
		return d.AddDate(0, 0, (s.Weekday-isoWeekday(d)+7)%7)
	case Monthly:
		c := time.Date(d.Year(), d.Month(), s.DayOfMonth, 0, 0, 0, 0, time.UTC)
		if c.Before(d) {
			c = time.Date(d.Year(), d.Month()+1, s.DayOfMonth, 0, 0, 0, 0, time.UTC)
		}
		return c
	case Yearly:
		c := time.Date(d.Year(), time.Month(s.Month), s.DayOfMonth, 0, 0, 0, 0, time.UTC)
		if c.Before(d) {
			c = time.Date(d.Year()+1, time.Month(s.Month), s.DayOfMonth, 0, 0, 0, 0, time.UTC)
		}
		return c
	}
	return d
}

// Next is exactly one period after the due date: a week, the same day of the
// next month, the same date of the next year. A due date off the schedule
// (it cannot be stored so) is first moved onto it.
func (s Schedule) Next(due time.Time) time.Time {
	due = Civil(due)
	if !s.Matches(due) {
		return s.FirstOnOrAfter(due)
	}
	switch s.Frequency {
	case Weekly:
		return due.AddDate(0, 0, 7)
	case Monthly:
		return time.Date(due.Year(), due.Month()+1, s.DayOfMonth, 0, 0, 0, 0, time.UTC)
	case Yearly:
		return time.Date(due.Year()+1, due.Month(), s.DayOfMonth, 0, 0, 0, 0, time.UTC)
	}
	return due
}

// InPeriodOf is the schedule's date in the same period as d: the same ISO
// week (Monday to Sunday), the same month, the same year. When a rule's
// day changes, its current due date moves within its own period, so no
// payment is skipped and none is added.
func (s Schedule) InPeriodOf(d time.Time) time.Time {
	d = Civil(d)
	switch s.Frequency {
	case Weekly:
		return d.AddDate(0, 0, s.Weekday-isoWeekday(d))
	case Monthly:
		return time.Date(d.Year(), d.Month(), s.DayOfMonth, 0, 0, 0, 0, time.UTC)
	case Yearly:
		return time.Date(d.Year(), time.Month(s.Month), s.DayOfMonth, 0, 0, 0, 0, time.UTC)
	}
	return d
}
