package bot

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Report sizes.
const (
	upcomingDays    = 14 // /tolovlar looks this many days ahead
	reportButtons   = 8  // at most this many items get action buttons
	prepaidLowDays  = 5  // a prepaid balance lasting fewer days needs attention
	billSoonDays    = 1  // a bill due within this many days needs attention
	buttonTitleRune = 18
)

// serviceView is one service of /kommunal, rendered once.
type serviceView struct {
	attention bool
	lines     []string // the header and, optionally, a detail line
	svc       utility.UtilityService
	paid      bool
	bill      time.Time // this month's billing date (or today without one)
}

func (c *Money) serviceView(locale string, svc utility.UtilityService, today, now time.Time) serviceView {
	st := svc.Status
	// A bill paid by another household of a family circle (and confirmed) is paid too.
	v := serviceView{svc: svc, paid: st.PaidThisMonthMinor > 0 || st.SharedPaidThisMonthMinor > 0, bill: today}
	var state string
	icon := "▫️"
	switch {
	case v.paid:
		icon = "✅"
		state = T(locale, msgSvcPaid, esc(money(locale, st.PaidThisMonthMinor+st.SharedPaidThisMonthMinor, svc.Currency)))
		if st.LastPaidAt != nil && st.PaidThisMonthMinor > 0 {
			state += " (" + dayLabel(locale, *st.LastPaidAt, now) + ")"
		}
	case svc.BillingDay != nil:
		v.bill = billingDate(today, *svc.BillingDay)
		switch n := daysBetween(today, v.bill); {
		case n < 0:
			icon, v.attention = "⚠️", true
			state = T(locale, msgSvcOverdue, dateLabel(locale, v.bill, now))
		case n == 0:
			icon, v.attention = "⏰", true
			state = T(locale, msgSvcDueToday)
		case n <= billSoonDays:
			icon, v.attention = "⏰", true
			state = T(locale, msgSvcDueTomorrow)
		default:
			state = T(locale, msgSvcDueOn, dateLabel(locale, v.bill, now))
		}
	default:
		state = T(locale, msgSvcNotPaid)
	}
	v.lines = []string{T(locale, msgSvcHead, icon, esc(svc.Name), state)}
	var details []string
	if svc.HasMeter {
		if st.LastReading != nil {
			d, _ := parseDate(st.LastReading.ReadingOn)
			details = append(details, T(locale, msgSvcReading, esc(qtyUnit(locale, st.LastReading.Value, svc.Unit)), dateLabel(locale, d, now)))
		} else {
			details = append(details, T(locale, msgSvcNoReading))
		}
		if svc.ReadingDay != nil {
			rd := billingDate(today, *svc.ReadingDay)
			last := time.Time{}
			if st.LastReading != nil {
				last, _ = parseDate(st.LastReading.ReadingOn)
			}
			if !today.Before(rd) && last.Before(rd) {
				v.attention = true
				details = append(details, T(locale, msgSvcReadingDue, dateLabel(locale, rd, now)))
			}
		}
	}
	if st.ExpectedCostMinor != nil {
		details = append(details, T(locale, msgSvcExpected, esc(money(locale, *st.ExpectedCostMinor, svc.Currency))))
	}
	if svc.Prepaid && st.PrepaidBalanceMinor != nil {
		p := T(locale, msgSvcPrepaid, esc(money(locale, *st.PrepaidBalanceMinor, svc.Currency)))
		if st.PrepaidDaysLeft != nil {
			p += " " + T(locale, msgPrepaidDays, *st.PrepaidDaysLeft)
			if *st.PrepaidDaysLeft < prepaidLowDays {
				v.attention = true
			}
		}
		details = append(details, p)
	}
	if st.AnomalyPercent != nil {
		v.attention = true
		details = append(details, T(locale, msgSvcAnomaly, *st.AnomalyPercent))
	}
	if len(details) > 0 {
		v.lines = append(v.lines, T(locale, msgSvcDetail, strings.Join(details, " · ")))
	}
	return v
}

// utilitiesReport is /kommunal: per property, every active service with this
// month's payment, the last reading, the expected cost, the prepaid days and
// an anomaly mark; what needs attention comes first.
func (c *Money) utilitiesReport(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	props, err := c.Utilities.ListProperties(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	svcs, err := c.Utilities.ListServices(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	today, now := c.civilToday(m)
	title := T(locale, msgUtilitiesTitle, esc(m.HouseholdName), monthName(locale, today.Month()))
	type group struct {
		name      string
		attention bool
		items     []serviceView
	}
	byProp := map[int64]*group{}
	var groups []*group
	for _, p := range props {
		g := &group{name: p.Name}
		byProp[p.ID] = g
		groups = append(groups, g)
	}
	for _, s := range svcs {
		g := byProp[s.PropertyID]
		if g == nil || s.Archived {
			continue
		}
		v := c.serviceView(locale, s, today, now)
		g.items = append(g.items, v)
		g.attention = g.attention || v.attention
	}
	groups = slices.DeleteFunc(groups, func(g *group) bool { return len(g.items) == 0 })
	if len(groups) == 0 {
		return reply{Text: title + "\n\n" + T(locale, msgUtilitiesEmpty), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
	}
	attentionFirst := func(a, b bool) int {
		switch {
		case a == b:
			return 0
		case a:
			return -1
		}
		return 1
	}
	slices.SortStableFunc(groups, func(a, b *group) int { return attentionFirst(a.attention, b.attention) })
	maxItems := 0
	var ordered []serviceView
	for _, g := range groups {
		slices.SortStableFunc(g.items, func(a, b serviceView) int { return attentionFirst(a.attention, b.attention) })
		maxItems = max(maxItems, len(g.items))
		ordered = append(ordered, g.items...)
	}
	text := fitLines(maxItems, func(k int) []string {
		lines := []string{title}
		for _, g := range groups {
			lines = append(lines, "", T(locale, msgPropertyHead, esc(g.name)))
			for i, v := range g.items {
				if i == k {
					lines = append(lines, T(locale, msgMoreServices, len(g.items)-k))
					break
				}
				lines = append(lines, v.lines...)
			}
		}
		return lines
	})
	rep := reply{Text: text, HTML: true}
	if canWrite(m) {
		var rows [][]models.InlineKeyboardButton
		for _, v := range ordered {
			if len(rows) == reportButtons {
				break
			}
			var row []models.InlineKeyboardButton
			name := clip(v.svc.Name, buttonTitleRune)
			if v.svc.HasMeter {
				row = append(row, button(T(locale, msgBtnReadingOf, name), cbData(cbReading, m.HouseholdID, v.svc.ID)))
			}
			if !v.paid {
				row = append(row, button(T(locale, msgBtnPayOf, name), cbData(cbBillPay, m.HouseholdID, v.svc.ID, dateNum(v.bill))))
			}
			if len(row) > 0 {
				rows = append(rows, row)
			}
		}
		rep.Markup = keyboard(rows...)
	}
	return rep, nil
}

// dueItem is one payment of /tolovlar.
type dueItem struct {
	date    time.Time
	overdue bool
	line    string
	rule    *utility.RecurringRule
	svc     *utility.UtilityService
}

// paymentsReport is /tolovlar: the utility bills and recurring rules due in
// the next two weeks, overdue first, with "Toʻladim" / "Oʻtkazib yuborish".
func (c *Money) paymentsReport(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	svcs, err := c.Utilities.ListServices(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	rules, err := c.Utilities.ListRules(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	props, err := c.propertyNames(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	today, now := c.civilToday(m)
	end := today.AddDate(0, 0, upcomingDays)
	var items []dueItem
	for i := range svcs {
		s := &svcs[i]
		if s.Archived || s.BillingDay == nil {
			continue
		}
		d := billingDate(today, *s.BillingDay)
		if s.Status.PaidThisMonthMinor > 0 || s.Status.SharedPaidThisMonthMinor > 0 {
			d = d.AddDate(0, 1, 0) // this month's bill is paid: the next one
			if d.After(end) {
				continue
			}
			// Paid in advance (the reminder comes the day before)?
			if _, paid, err := c.paidFor(ctx, u.ID, m.HouseholdID, s.ID, d); err != nil {
				return reply{}, err
			} else if paid {
				continue
			}
		}
		if d.After(end) {
			continue
		}
		amount := T(locale, msgDueAmountUnknown)
		if s.Status.ExpectedCostMinor != nil {
			amount = T(locale, msgDueAmountExpected, esc(money(locale, *s.Status.ExpectedCostMinor, s.Currency)))
		}
		name := esc(s.Name)
		if p, ok := props[s.PropertyID]; ok {
			name = T(locale, msgDueServiceName, esc(s.Name), esc(p.Name))
		}
		items = append(items, dueItem{date: d, overdue: d.Before(today), svc: s, line: T(locale, msgDueLine, dueDay(locale, d, today, now), name, amount)})
	}
	for i := range rules {
		r := &rules[i]
		d, ok := parseDate(r.NextDueOn)
		if !ok || r.Archived || r.Paused || d.After(end) {
			continue
		}
		var amount string
		switch {
		case r.AmountMinor == nil && r.Kind == ledger.TypeIncome:
			amount = T(locale, msgDueIncomeVaries)
		case r.AmountMinor == nil:
			amount = T(locale, msgDueAmountVaries)
		case r.Kind == ledger.TypeIncome:
			amount = T(locale, msgDueIncome, esc(money(locale, *r.AmountMinor, r.Currency)))
		default:
			amount = esc(money(locale, *r.AmountMinor, r.Currency))
		}
		items = append(items, dueItem{date: d, overdue: d.Before(today), rule: r, line: T(locale, msgDueLine, dueDay(locale, d, today, now), "<b>"+esc(r.Title)+"</b>", amount)})
	}
	slices.SortStableFunc(items, func(a, b dueItem) int {
		if a.overdue != b.overdue {
			if a.overdue {
				return -1
			}
			return 1
		}
		return a.date.Compare(b.date)
	})
	title := T(locale, msgPaymentsTitle, esc(m.HouseholdName), dateLabel(locale, today, now), dateLabel(locale, end, now))
	if len(items) == 0 {
		return reply{Text: title + "\n\n" + T(locale, msgPaymentsEmpty), HTML: true}, nil
	}
	var overdue, upcoming []string
	for _, it := range items {
		if it.overdue {
			overdue = append(overdue, it.line)
		} else {
			upcoming = append(upcoming, it.line)
		}
	}
	text := fitLines(max(len(overdue), len(upcoming)), func(k int) []string {
		lines := []string{title}
		if len(overdue) > 0 {
			lines = append(lines, "", T(locale, msgPaymentsOverdue))
			lines = appendCapped(lines, locale, overdue, k)
		}
		if len(upcoming) > 0 {
			lines = append(lines, "", T(locale, msgPaymentsUpcoming))
			lines = appendCapped(lines, locale, upcoming, k)
		}
		return lines
	})
	rep := reply{Text: text, HTML: true}
	if canWrite(m) {
		var rows [][]models.InlineKeyboardButton
		for _, it := range items {
			if len(rows) == reportButtons {
				break
			}
			switch {
			case it.rule != nil:
				keys := ruleKeys(it.rule.Kind == ledger.TypeIncome)
				name := clip(it.rule.Title, buttonTitleRune)
				rows = append(rows, []models.InlineKeyboardButton{
					button(T(locale, msgBtnListPay, T(locale, keys.payBtn), name), cbData(cbListPay, m.HouseholdID, it.rule.ID, dateNum(it.date))),
					button(T(locale, msgBtnListSkip), cbData(cbListSkip, m.HouseholdID, it.rule.ID, dateNum(it.date))),
				})
			case it.svc != nil:
				rows = append(rows, []models.InlineKeyboardButton{
					button(T(locale, msgBtnPayOf, clip(it.svc.Name, buttonTitleRune)), cbData(cbBillPay, m.HouseholdID, it.svc.ID, dateNum(it.date))),
				})
			}
		}
		rep.Markup = keyboard(rows...)
	}
	return rep, nil
}

// dueDay is "bugun", "ertaga" or the date.
func dueDay(locale string, d, today, now time.Time) string {
	switch daysBetween(today, d) {
	case 0:
		return T(locale, msgToday)
	case 1:
		return T(locale, msgTomorrow)
	}
	return dateLabel(locale, d, now)
}
