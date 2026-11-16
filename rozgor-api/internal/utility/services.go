package utility

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Service kinds (the contract's UtilityKind) and units.
var (
	serviceKinds = map[string]bool{
		"electricity": true, "gas": true, "cold_water": true, "hot_water": true, "heating": true, "waste": true,
		"internet": true, "phone": true, "tv": true, "maintenance": true, "tax": true, "other": true,
	}
	units = map[string]bool{"kwh": true, "m3": true, "gcal": true, UnitNone: true}
	// The system category a service's payments default to.
	telecomKinds = map[string]bool{"internet": true, "phone": true, "tv": true}
)

// UnitNone: a service without a meter.
const UnitNone = "none"

// defaultCategoryKey is the system_key of the expense category a new service
// of kind gets when the client sends none: «Aloqa va internet» for
// telecommunications, «Kommunal toʻlovlar» otherwise.
func defaultCategoryKey(kind string) string {
	if telecomKinds[kind] {
		return "telecom"
	}
	return "utilities"
}

// ServiceInput creates (PropertyID and Kind required) or changes a service;
// absent = unchanged. CategoryID, BillingDay and ReadingDay accept null.
// The currency is the household's base currency and never changes.
type ServiceInput struct {
	PropertyID    *int64                       `json:"propertyId"`
	Kind          *string                      `json:"kind"`
	Name          *string                      `json:"name"`
	Provider      *string                      `json:"provider"`
	AccountNumber *string                      `json:"accountNumber"`
	Unit          *string                      `json:"unit"`
	Prepaid       *bool                        `json:"prepaid"`
	Tariff        httpx.Optional[meter.Tariff] `json:"tariff"`
	CategoryID    httpx.Optional[int64]        `json:"categoryId"`
	BillingDay    httpx.Optional[int32]        `json:"billingDay"`
	ReadingDay    httpx.Optional[int32]        `json:"readingDay"`
	Archived      *bool                        `json:"archived"` // update only
}

// Empty reports whether the input changes nothing.
func (in ServiceInput) Empty() bool {
	return in.PropertyID == nil && in.Kind == nil && in.Name == nil && in.Provider == nil &&
		in.AccountNumber == nil && in.Unit == nil && in.Prepaid == nil && !in.Tariff.Set &&
		!in.CategoryID.Set && !in.BillingDay.Set && !in.ReadingDay.Set && in.Archived == nil
}

func getService(ctx context.Context, tx *store.Tx, householdID, id int64) (serviceRow, error) {
	r, err := tx.GetUtilityService(ctx, db.GetUtilityServiceParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

func dayOf(f access.Fields, field string, v httpx.Optional[int32]) *int32 {
	if v.Null {
		return nil
	}
	if v.Value < 1 || v.Value > 28 {
		f.Set(field, access.ReasonOutOfRange)
		return nil
	}
	d := v.Value
	return &d
}

// expenseCategory resolves a newly referenced category: in the household
// (404), an expense category (kind_mismatch), not archived.
func expenseCategory(ctx context.Context, tx *store.Tx, householdID, id int64, kind string) (db.Category, error) {
	c, err := tx.GetCategory(ctx, db.GetCategoryParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, access.ErrNotFound
	}
	if err != nil {
		return c, err
	}
	if c.Kind != kind {
		return c, access.Invalid("categoryId", ReasonKindMismatch)
	}
	if c.ArchivedAt != nil {
		return c, access.Archived("categoryId")
	}
	return c, nil
}

// applyService validates the scalar fields of in onto next (references are
// resolved by the caller).
func applyService(f access.Fields, in ServiceInput, next *db.UpdateUtilityServiceParams) {
	if in.Kind != nil {
		if !serviceKinds[*in.Kind] {
			f.Set("kind", httpx.ReasonInvalid)
		}
		next.Kind = *in.Kind
	}
	if in.Name != nil {
		name, reason := ledger.CleanText(*in.Name, maxName)
		if reason != "" {
			f.Set("name", reason)
		}
		next.Name = name
	}
	if in.Provider != nil {
		v, reason := cleanLine(*in.Provider, maxProvider)
		if reason != "" {
			f.Set("provider", reason)
		}
		next.Provider = v
	}
	if in.AccountNumber != nil {
		v, reason := cleanLine(*in.AccountNumber, maxAccountNumber)
		if reason != "" {
			f.Set("accountNumber", reason)
		}
		next.AccountNumber = v
	}
	if in.Unit != nil {
		if !units[*in.Unit] {
			f.Set("unit", httpx.ReasonInvalid)
		}
		next.Unit = *in.Unit
		next.HasMeter = *in.Unit != UnitNone
	}
	if in.Prepaid != nil {
		next.Prepaid = *in.Prepaid
	}
	if in.Tariff.Set {
		if in.Tariff.Null {
			f.Set("tariff", httpx.ReasonInvalid)
		} else if reason := in.Tariff.Value.Validate(); reason != "" {
			f.Set("tariff", reason)
		} else {
			next.Tariff = in.Tariff.Value.JSON()
		}
	}
	if in.BillingDay.Set {
		next.BillingDay = dayOf(f, "billingDay", in.BillingDay)
	}
	if in.ReadingDay.Set {
		next.ReadingDay = dayOf(f, "readingDay", in.ReadingDay)
	}
	// A reading day needs a meter; switching the meter off drops it.
	if !next.HasMeter && next.ReadingDay != nil {
		if in.ReadingDay.Set {
			f.Set("readingDay", access.ReasonNotAllowed)
		}
		next.ReadingDay = nil
	}
	if in.Archived != nil {
		next.Archived = *in.Archived
	}
}

// CreateService adds a utility service to a property (owner, adult). Name
// defaults to the kind's standard name, the category to «Kommunal toʻlovlar»
// or «Aloqa va internet» (CategoryID null: none). At most
// access.LimitUtilityServices per household.
func (s *Service) CreateService(ctx context.Context, userID, householdID int64, in ServiceInput) (UtilityService, error) {
	var out UtilityService
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		f := access.Fields{}
		if in.PropertyID == nil {
			f.Set("propertyId", httpx.ReasonRequired)
		}
		if in.Kind == nil {
			f.Set("kind", httpx.ReasonRequired)
		}
		if in.Archived != nil {
			f.Set("archived", access.ReasonNotAllowed)
		}
		next := db.UpdateUtilityServiceParams{Unit: UnitNone, Tariff: meter.Tariff{}.JSON()}
		applyService(f, in, &next)
		if in.Name == nil && in.Kind != nil {
			next.Name = DefaultServiceName(*in.Kind)
		}
		if err := f.Err(); err != nil {
			return err
		}
		prop, err := getProperty(ctx, tx, householdID, *in.PropertyID)
		if err != nil {
			return err
		}
		var category *int64
		switch {
		case in.CategoryID.Null:
		case in.CategoryID.Set:
			c, err := expenseCategory(ctx, tx, householdID, in.CategoryID.Value, ledger.TypeExpense)
			if err != nil {
				return err
			}
			category = &c.ID
		default:
			key := defaultCategoryKey(next.Kind)
			c, err := tx.GetSystemCategory(ctx, db.GetSystemCategoryParams{HouseholdID: householdID, SystemKey: &key})
			if err == nil && c.ArchivedAt == nil && c.Kind == ledger.TypeExpense {
				category = &c.ID
			} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if prop.ArchivedAt != nil {
			return access.Archived("propertyId")
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitUtilityServices); err != nil {
			return err
		}
		id, err := tx.CreateUtilityService(ctx, db.CreateUtilityServiceParams{
			HouseholdID: householdID, PropertyID: prop.ID, Kind: next.Kind, Name: next.Name, Provider: next.Provider,
			AccountNumber: next.AccountNumber, Unit: next.Unit, HasMeter: next.HasMeter, Prepaid: next.Prepaid,
			Tariff: next.Tariff, Currency: m.BaseCurrency, CategoryID: category, BillingDay: next.BillingDay,
			ReadingDay: next.ReadingDay,
		})
		if err != nil {
			return err
		}
		if out, err = s.loadService(ctx, tx, m, id); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "utility_service.create", id, nil, out)
	})
	return out, err
}

// UpdateService edits or archives a service (owner, adult). The unit of a
// service with readings cannot change (unit: has_readings); the currency
// never changes. A newly referenced property or category must be active.
func (s *Service) UpdateService(ctx context.Context, userID, householdID, id int64, in ServiceInput) (UtilityService, error) {
	var out UtilityService
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		cur, err := getService(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		next := db.UpdateUtilityServiceParams{
			PropertyID: cur.PropertyID, Kind: cur.Kind, Name: cur.Name, Provider: cur.Provider,
			AccountNumber: cur.AccountNumber, Unit: cur.Unit, HasMeter: cur.HasMeter, Prepaid: cur.Prepaid,
			Tariff: cur.Tariff, CategoryID: cur.CategoryID, BillingDay: cur.BillingDay, ReadingDay: cur.ReadingDay,
			Archived: cur.ArchivedAt != nil, ID: id, HouseholdID: householdID,
		}
		f := access.Fields{}
		applyService(f, in, &next)
		if err := f.Err(); err != nil {
			return err
		}
		archived := ""
		if in.PropertyID != nil && *in.PropertyID != cur.PropertyID {
			p, err := getProperty(ctx, tx, householdID, *in.PropertyID)
			if err != nil {
				return err
			}
			if p.ArchivedAt != nil {
				archived = "propertyId"
			}
			next.PropertyID = p.ID
		}
		if v := in.CategoryID; v.Set {
			switch {
			case v.Null:
				next.CategoryID = nil
			case cur.CategoryID == nil || *cur.CategoryID != v.Value:
				c, err := expenseCategory(ctx, tx, householdID, v.Value, ledger.TypeExpense)
				if err != nil {
					return err
				}
				next.CategoryID = &c.ID
			}
		}
		if archived != "" {
			return access.Archived(archived)
		}
		if next.Unit != cur.Unit {
			has, err := tx.ServiceHasReadings(ctx, db.ServiceHasReadingsParams{ServiceID: id, HouseholdID: householdID})
			if err != nil {
				return err
			}
			if has {
				return access.Invalid("unit", ReasonHasReadings)
			}
		}
		before, err := s.loadService(ctx, tx, m, id)
		if err != nil {
			return err
		}
		if n, err := tx.UpdateUtilityService(ctx, next); err != nil {
			return err
		} else if n != 1 {
			return access.ErrNotFound
		}
		if out, err = s.loadService(ctx, tx, m, id); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "utility_service.update", id, before, out)
	})
	return out, err
}

// ListServices returns the household's services with their status. The
// services of archived properties count as archived. A fixed number of
// queries runs whatever the number of services.
func (s *Service) ListServices(ctx context.Context, userID, householdID int64, includeArchived bool) ([]UtilityService, error) {
	out := []UtilityService{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		rows, err := tx.ListUtilityServices(ctx, db.ListUtilityServicesParams{HouseholdID: householdID, IncludeArchived: includeArchived})
		if err != nil {
			return err
		}
		svcs := make([]serviceRow, len(rows))
		for i, r := range rows {
			svcs[i] = serviceRow(r)
		}
		sts, err := s.statuses(ctx, tx, m, svcs)
		if err != nil {
			return err
		}
		for _, r := range svcs {
			out = append(out, serviceFrom(r, sts[r.ID]))
		}
		return nil
	})
	return out, err
}

// GetService returns one service with its status.
func (s *Service) GetService(ctx context.Context, userID, householdID, id int64) (UtilityService, error) {
	var out UtilityService
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		out, err = s.loadService(ctx, tx, m, id)
		return err
	})
	return out, err
}

func (s *Service) loadService(ctx context.Context, tx *store.Tx, m access.Membership, id int64) (UtilityService, error) {
	r, err := getService(ctx, tx, m.HouseholdID, id)
	if err != nil {
		return UtilityService{}, err
	}
	sts, err := s.statuses(ctx, tx, m, []serviceRow{r})
	if err != nil {
		return UtilityService{}, err
	}
	return serviceFrom(r, sts[r.ID]), nil
}

// ── Status ──────────────────────────────────────────────────────────────────

// statusInput is what Status needs of one service.
type statusInput struct {
	Tariff             meter.Tariff
	Prepaid            bool
	Readings           []readingRow // newest first, at most three
	Balance            *readingRow  // the latest reading with a provider balance
	PaidThisMonthMinor int64
	PaidSinceMinor     int64 // linked payments since the day after Balance (confirmed circle payments too)
	// SharedPaidThisMonthMinor: confirmed circle payments for this month's bill.
	SharedPaidThisMonthMinor int64
	LastPaidAt               *time.Time
	Today                    time.Time // civil date in the household's time zone
}

// computeStatus computes a service's UtilityStatus:
//
//   - consumption: between the last two readings (a reset reading's own
//     value); days between them; dailyAverage = consumption / days, half up
//     to a thousandth;
//   - expectedCostMinor: the tariff applied to that consumption, its monthly
//     tier limits scaled to the period's length (meter.TierScale: exactly
//     the tariff for 28–31 days), exact, rounded half up once;
//   - paidThisMonthMinor, lastPaidAt: the linked expenses (in the service's
//     currency for the total) for this month's bill — utility_period = the
//     current month in the household's time zone, whatever day they were paid;
//   - sharedPaidThisMonthMinor: the same bill paid by another household of a
//     family circle and confirmed here (circle_utility_payments, 0012);
//   - prepaid (prepaid services with a recorded balance): the balance + the
//     payments since − the last period's cost per day × the days since the
//     balance reading; daysLeft = how many whole days that lasts;
//   - anomalyPercent: the last period's daily consumption compared with the
//     period before (needs three readings, both periods at least
//     meter.AnomalyMinDays long), when at least 40 % higher.
func computeStatus(in statusInput) UtilityStatus {
	st := UtilityStatus{PaidThisMonthMinor: in.PaidThisMonthMinor, SharedPaidThisMonthMinor: in.SharedPaidThisMonthMinor, LastPaidAt: in.LastPaidAt}
	rs := in.Readings
	if len(rs) > 0 {
		r := readingFrom(rs[0])
		st.LastReading = &r
	}
	var last *meter.Period
	if len(rs) > 1 {
		r := readingFrom(rs[1])
		st.PreviousReading = &r
		p := meter.Between(meterOf(rs[1]), meterOf(rs[0]))
		last = &p
		avg := p.DailyAverage()
		st.Consumption, st.Days, st.DailyAverage = &p.Consumption, &p.Days, &avg
		if c, ok := in.Tariff.CostMinor(p.Consumption, p.Days); ok {
			st.ExpectedCostMinor = &c
		}
	}
	if len(rs) > 2 && last != nil {
		prev := meter.Between(meterOf(rs[2]), meterOf(rs[1]))
		if pct, ok := meter.AnomalyPercent(prev, *last); ok {
			st.AnomalyPercent = &pct
		}
	}
	if in.Prepaid && in.Balance != nil && in.Balance.BalanceMinor != nil {
		elapsed := max(meter.DaysBetween(in.Balance.ReadingOn, in.Today), 0)
		if pp, ok := meter.EstimatePrepaid(in.Tariff, last, *in.Balance.BalanceMinor, in.PaidSinceMinor, elapsed); ok {
			st.PrepaidBalanceMinor, st.PrepaidDaysLeft = &pp.BalanceMinor, pp.DaysLeft
		}
	}
	return st
}

// statuses computes the status of every service in three queries.
func (s *Service) statuses(ctx context.Context, tx *store.Tx, m access.Membership, svcs []serviceRow) (map[int64]UtilityStatus, error) {
	out := make(map[int64]UtilityStatus, len(svcs))
	if len(svcs) == 0 {
		return out, nil
	}
	ids := make([]int64, len(svcs))
	for i, r := range svcs {
		ids[i] = r.ID
	}
	loc := location(m.Timezone)
	today := s.today(m.Timezone)
	readings, err := tx.StatusReadings(ctx, db.StatusReadingsParams{HouseholdID: m.HouseholdID, ServiceIds: ids})
	if err != nil {
		return nil, err
	}
	balances, err := tx.StatusBalanceReadings(ctx, db.StatusBalanceReadingsParams{HouseholdID: m.HouseholdID, ServiceIds: ids})
	if err != nil {
		return nil, err
	}
	payments, err := tx.StatusPayments(ctx, db.StatusPaymentsParams{
		Period: ledger.PeriodOf(today), Tz: loc.String(), HouseholdID: m.HouseholdID, ServiceIds: ids,
	})
	if err != nil {
		return nil, err
	}
	byService := map[int64][]readingRow{}
	for _, r := range readings {
		byService[r.ServiceID] = append(byService[r.ServiceID], readingRow(r))
	}
	balance := map[int64]readingRow{}
	for _, r := range balances {
		balance[r.ServiceID] = readingRow(r)
	}
	paid := map[int64]db.StatusPaymentsRow{}
	for _, p := range payments {
		paid[p.ServiceID] = p
	}
	var since *time.Time // the earliest balance reading: older circle payments matter to no estimate
	for _, b := range balance {
		if since == nil || b.ReadingOn.Before(*since) {
			on := b.ReadingOn
			since = &on
		}
	}
	shared, err := sharedPayments(ctx, tx, m.HouseholdID, ids, ledger.PeriodOf(today), since)
	if err != nil {
		return nil, err
	}
	for _, r := range svcs {
		in := statusInput{
			Tariff: meter.ParseTariff(r.Tariff), Prepaid: r.Prepaid, Readings: byService[r.ID], Today: today,
			PaidThisMonthMinor: paid[r.ID].PaidThisMonthMinor, PaidSinceMinor: paid[r.ID].PaidSinceMinor,
			LastPaidAt: timeOf(paid[r.ID].LastPaidAt),
		}
		b, hasBalance := balance[r.ID]
		if hasBalance {
			in.Balance = &b
		}
		for _, p := range shared[r.ID] {
			if p.currency != r.Currency {
				continue
			}
			if p.period.Equal(ledger.PeriodOf(today)) {
				in.SharedPaidThisMonthMinor += p.amountMinor
			}
			// Money that reached the provider after the balance was read.
			if hasBalance && p.paidOn.After(b.ReadingOn) {
				in.PaidSinceMinor += p.amountMinor
			}
		}
		out[r.ID] = computeStatus(in)
	}
	return out, nil
}

// sharedPayment is a confirmed payment of a service's bill by another
// household of a family circle (circle_utility_payments, 0012).
type sharedPayment struct {
	period, paidOn time.Time
	amountMinor    int64
	currency       string
}

// sharedPaymentsSQL: the confirmed circle payments of the household's services
// for the bill of $3 or paid after $4 (NULL: none). Row-level security lets
// every ledger reader of the household read the payments of its own services.
const sharedPaymentsSQL = `
SELECT service_id, period, paid_on, amount_minor, currency
FROM circle_utility_payments
WHERE service_household_id = $1 AND service_id = ANY($2::bigint[]) AND confirm_status = 'confirmed'
  AND (period = $3::date OR ($4::date IS NOT NULL AND paid_on > $4::date))`

func sharedPayments(ctx context.Context, tx *store.Tx, householdID int64, ids []int64, period time.Time, since *time.Time) (map[int64][]sharedPayment, error) {
	rows, err := tx.Raw.Query(ctx, sharedPaymentsSQL, householdID, ids, period, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]sharedPayment{}
	for rows.Next() {
		var id int64
		var p sharedPayment
		if err := rows.Scan(&id, &p.period, &p.paidOn, &p.amountMinor, &p.currency); err != nil {
			return nil, err
		}
		out[id] = append(out[id], p)
	}
	return out, rows.Err()
}
