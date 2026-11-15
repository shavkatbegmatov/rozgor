package bot

import (
	"context"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Utilities is the part of utility.Service the bot uses (3-bosqich). Every
// call runs as the Telegram user (store.WithUser inside the service): RLS and
// the roles apply, another household's id is access.ErrNotFound.
type Utilities interface {
	ListProperties(ctx context.Context, userID, householdID int64, includeArchived bool) ([]utility.Property, error)
	ListServices(ctx context.Context, userID, householdID int64, includeArchived bool) ([]utility.UtilityService, error)
	GetService(ctx context.Context, userID, householdID, id int64) (utility.UtilityService, error)
	ListReadings(ctx context.Context, userID, householdID, serviceID int64, limit int) ([]utility.MeterReading, error)
	CreateReading(ctx context.Context, userID, householdID, serviceID int64, in utility.ReadingInput) (utility.MeterReading, error)
	AttachReadingPhoto(ctx context.Context, userID, householdID, serviceID, readingID int64, fileID string) (utility.MeterReading, error)
	ListRules(ctx context.Context, userID, householdID int64, includeArchived bool) ([]utility.RecurringRule, error)
	GetRule(ctx context.Context, userID, householdID, id int64) (utility.RecurringRule, error)
	SkipRule(ctx context.Context, userID, householdID, id int64, expectedDue *time.Time) (utility.RecurringRule, error)
}

var _ Utilities = (*utility.Service)(nil)

// ── Formatting ──────────────────────────────────────────────────────────────

// qtyText renders a meter quantity the Uzbek way: "12 345,6".
func qtyText(q meter.Quantity) string {
	s := q.String()
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i := 0; i < len(whole); i++ {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(whole[i])
	}
	if frac != "" {
		b.WriteByte(',')
		b.WriteString(frac)
	}
	return b.String()
}

// unitLabel is the short name of a meter unit ("" for none).
func unitLabel(locale, unit string) string {
	switch unit {
	case "kwh":
		return T(locale, msgUnitKwh)
	case "m3":
		return T(locale, msgUnitM3)
	case "gcal":
		return T(locale, msgUnitGcal)
	}
	return ""
}

// qtyUnit is "12 345,6 kVt·soat".
func qtyUnit(locale string, q meter.Quantity, unit string) string {
	if u := unitLabel(locale, unit); u != "" {
		return qtyText(q) + " " + u
	}
	return qtyText(q)
}

// parseReading reads a meter value typed by a person: digits, spaces as
// thousands separators ("12 345"), and at most one decimal comma or point
// with up to three decimals ("12345,6"). Anything else is refused: a reading
// is never guessed.
func parseReading(text string) (meter.Quantity, bool) {
	s := strings.TrimSpace(text)
	if s == "" || len(s) > 40 {
		return 0, false
	}
	var digits strings.Builder
	groups := []string{""}
	seenSep := false
	frac := ""
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			if seenSep {
				frac += string(r)
			} else {
				groups[len(groups)-1] += string(r)
			}
		case r == ' ' || r == ' ' || r == ' ' || r == ' ':
			if seenSep || groups[len(groups)-1] == "" {
				return 0, false
			}
			groups = append(groups, "")
		case r == ',' || r == '.':
			if seenSep || groups[len(groups)-1] == "" {
				return 0, false
			}
			seenSep = true
		default:
			return 0, false
		}
	}
	// Space grouping must be real thousands grouping: 1–3 digits, then threes.
	for i, g := range groups {
		if g == "" || (i == 0 && len(g) > 3 && len(groups) > 1) || (i > 0 && len(g) != 3) {
			return 0, false
		}
		digits.WriteString(g)
	}
	if seenSep && (frac == "" || len(frac) > 3) {
		return 0, false
	}
	lit := digits.String()
	if frac != "" {
		lit += "." + frac
	}
	q, ok := meter.ParseQuantity(lit)
	if !ok || q < 0 || q > meter.MaxQuantity {
		return 0, false
	}
	return q, true
}

// tierPart is one line of a cost breakdown: quantity × price = cost.
type tierPart struct {
	qty   meter.Quantity
	price int64
	cost  int64
}

// tierBreakdown splits consumption c of a period of days over the tariff's
// tiers, their limits scaled to the period (meter.TierScale). Each part is
// rounded on its own; the total is the tariff's exact cost, rounded once.
func tierBreakdown(t meter.Tariff, c meter.Quantity, days int64) []tierPart {
	if c <= 0 {
		return nil
	}
	var out []tierPart
	for _, p := range t.Parts(c, days) {
		cost, ok := p.CostMinor()
		if !ok {
			return nil
		}
		out = append(out, tierPart{qty: p.QtyRounded(), price: p.PriceMinor, cost: cost})
	}
	return out
}

// civilToday is the civil date of now in the household's time zone, and now there.
func (c *Money) civilToday(m Membership) (time.Time, time.Time) {
	now := c.now().In(location(m.Timezone))
	y, mo, d := now.Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, time.UTC), now
}

// dateNum is a civil date as yyyymmdd (callback data).
func dateNum(d time.Time) int64 {
	return int64(d.Year()*10000 + int(d.Month())*100 + d.Day())
}

// numDate parses yyyymmdd (a real date between 2000 and 2200).
func numDate(n int64) (time.Time, bool) {
	y, m, d := int(n/10000), int(n/100%100), int(n%100)
	if y < 2000 || y > 2200 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != m || t.Day() != d {
		return time.Time{}, false
	}
	return t, true
}

// billingDate is the billing date of the month of d for billing day day.
func billingDate(d time.Time, day int32) time.Time {
	return time.Date(d.Year(), d.Month(), int(day), 0, 0, 0, 0, time.UTC)
}

// paidFor returns the latest payment linked to service for the bill of
// bill's month (its utility period), whatever day it was paid on.
func (c *Money) paidFor(ctx context.Context, userID, hh, service int64, bill time.Time) (ledger.Transaction, bool, error) {
	period := ledger.PeriodOf(bill)
	return c.payment(ctx, userID, hh, ledger.Filter{UtilityServiceID: service, UtilityPeriod: &period, Limit: 1})
}

// lastPayment returns the latest payment linked to service.
func (c *Money) lastPayment(ctx context.Context, userID, hh, service int64) (ledger.Transaction, bool, error) {
	return c.payment(ctx, userID, hh, ledger.Filter{UtilityServiceID: service, Limit: 1})
}

func (c *Money) payment(ctx context.Context, userID, hh int64, f ledger.Filter) (ledger.Transaction, bool, error) {
	page, err := c.Ledger.ListTransactions(ctx, userID, hh, f)
	if err != nil || len(page.Items) == 0 {
		return ledger.Transaction{}, false, err
	}
	return page.Items[0], true, nil
}

// rulePayment finds the payment recorded for a rule's due date (among the
// rule's latest payments).
func (c *Money) rulePayment(ctx context.Context, userID, hh, rule int64, due time.Time) (ledger.Transaction, bool, error) {
	page, err := c.Ledger.ListTransactions(ctx, userID, hh, ledger.Filter{RecurringRuleID: rule, Limit: 20})
	if err != nil {
		return ledger.Transaction{}, false, err
	}
	for _, t := range page.Items {
		if t.RecurringDueOn != nil && t.RecurringDueOn.Equal(due) {
			return t, true, nil
		}
	}
	return ledger.Transaction{}, false, nil
}

// propertyNames maps property ids to names (archived included) and reports
// which are archived.
func (c *Money) propertyNames(ctx context.Context, userID, hh int64) (map[int64]utility.Property, error) {
	ps, err := c.Utilities.ListProperties(ctx, userID, hh, true)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]utility.Property, len(ps))
	for _, p := range ps {
		out[p.ID] = p
	}
	return out, nil
}
