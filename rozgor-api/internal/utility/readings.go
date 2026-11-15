package utility

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ReadingInput records (Value required) or corrects a meter reading; absent
// = unchanged. ReadingOn defaults to today in the household's time zone and
// may not be later. BalanceMinor null clears the provider balance.
// PhotoFileID is set by the bot only (a Telegram file_id); the API never
// accepts it.
type ReadingInput struct {
	ReadingOn    *Date                  `json:"readingOn"`
	Value        *meter.Quantity        `json:"value"`
	Reset        *bool                  `json:"reset"`
	BalanceMinor httpx.Optional[int64]  `json:"balanceMinor"`
	Note         *string                `json:"note"`
	PhotoFileID  httpx.Optional[string] `json:"-"`
}

// Empty reports whether the input changes nothing.
func (in ReadingInput) Empty() bool {
	return in.ReadingOn == nil && in.Value == nil && in.Reset == nil && !in.BalanceMinor.Set &&
		in.Note == nil && !in.PhotoFileID.Set
}

// readingTarget is a reading's state after a write.
type readingTarget struct {
	on      time.Time
	value   meter.Quantity
	reset   bool
	balance *int64
	photo   *string
	note    string
}

// applyReading validates in onto t.
func (s *Service) applyReading(f access.Fields, m access.Membership, in ReadingInput, t *readingTarget) {
	if in.ReadingOn != nil {
		d := in.ReadingOn.Time
		switch {
		case !validDate(d):
			f.Set("readingOn", access.ReasonOutOfRange)
		case d.After(s.today(m.Timezone)):
			f.Set("readingOn", ReasonInFuture)
		}
		t.on = d
	}
	if in.Value != nil {
		if *in.Value < 0 || *in.Value > meter.MaxQuantity {
			f.Set("value", access.ReasonOutOfRange)
		}
		t.value = *in.Value
	}
	if in.Reset != nil {
		t.reset = *in.Reset
	}
	if v := in.BalanceMinor; v.Set {
		t.balance = nil
		if !v.Null {
			if v.Value < -ledger.MaxAmountMinor || v.Value > ledger.MaxAmountMinor {
				f.Set("balanceMinor", access.ReasonOutOfRange)
			}
			b := v.Value
			t.balance = &b
		}
	}
	if in.Note != nil {
		note, reason := ledger.CleanNote(*in.Note, maxNote)
		if reason != "" {
			f.Set("note", reason)
		}
		t.note = note
	}
	if v := in.PhotoFileID; v.Set {
		t.photo = nil
		if !v.Null {
			if reason := photoReason(v.Value); reason != "" {
				f.Set("photoFileId", reason)
			}
			p := v.Value
			t.photo = &p
		}
	}
}

func photoReason(id string) string {
	switch {
	case id == "" || httpx.HasControl(id):
		return httpx.ReasonInvalid
	case len(id) > maxPhotoFileID:
		return httpx.ReasonTooLong
	}
	return ""
}

// meteredService loads a service whose readings are being written: it must
// have a meter (value: no_meter) and be active (serviceId archived).
func meteredService(ctx context.Context, tx *store.Tx, householdID, id int64) (serviceRow, error) {
	svc, err := getService(ctx, tx, householdID, id)
	if err != nil {
		return svc, err
	}
	if !svc.HasMeter {
		return svc, access.Invalid("value", ReasonNoMeter)
	}
	return svc, nil
}

func getReading(ctx context.Context, tx *store.Tx, householdID, serviceID, id int64) (readingRow, error) {
	r, err := tx.GetMeterReading(ctx, db.GetMeterReadingParams{ID: id, ServiceID: serviceID, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

// neighbours returns the readings right before and after date on (not id).
func neighbours(ctx context.Context, tx *store.Tx, householdID, serviceID, id int64, on time.Time) (prev, next *readingRow, err error) {
	p, err := tx.PrevMeterReading(ctx, db.PrevMeterReadingParams{HouseholdID: householdID, ServiceID: serviceID, Before: on, ExcludeID: id})
	switch {
	case err == nil:
		r := readingRow(p)
		prev = &r
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, err
	}
	n, err := tx.NextMeterReading(ctx, db.NextMeterReadingParams{HouseholdID: householdID, ServiceID: serviceID, After: on, ExcludeID: id})
	switch {
	case err == nil:
		r := readingRow(n)
		next = &r
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, nil, err
	}
	return prev, next, nil
}

// checkOrder: a reading may not be below the one before it (unless it is a
// reset) nor above the one after it (unless that one is a reset).
func checkOrder(prev, next *readingRow, t readingTarget) error {
	if prev != nil && !t.reset && t.value < meter.Quantity(prev.ValueMilli) {
		return access.Invalid("value", access.ReasonOutOfRange)
	}
	if next != nil && !next.IsReset && meter.Quantity(next.ValueMilli) < t.value {
		return access.Invalid("value", access.ReasonOutOfRange)
	}
	return nil
}

// lockReadings serialises the writes of one service's readings.
func lockReadings(ctx context.Context, tx *store.Tx, serviceID int64) error {
	return access.XactLock(ctx, tx, access.LockClassMeterReadings, serviceID)
}

// ListReadings returns a service's readings, newest first (limit 0: DefaultReadingsLimit).
func (s *Service) ListReadings(ctx context.Context, userID, householdID, serviceID int64, limit int) ([]MeterReading, error) {
	if limit == 0 {
		limit = DefaultReadingsLimit
	}
	if limit < 1 || limit > MaxReadingsLimit {
		return nil, access.Invalid("limit", access.ReasonOutOfRange)
	}
	out := []MeterReading{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permRead); err != nil {
			return err
		}
		if _, err := getService(ctx, tx, householdID, serviceID); err != nil {
			return err
		}
		rows, err := tx.ListMeterReadings(ctx, db.ListMeterReadingsParams{HouseholdID: householdID, ServiceID: serviceID, Lim: int32(limit)})
		for _, r := range rows {
			out = append(out, readingFrom(readingRow(r)))
		}
		return err
	})
	return out, err
}

// CreateReading records a meter reading (owner, adult, proxy): one per day
// (ErrConflict), not below the previous reading unless Reset, not above the
// next one (value: out_of_range), not in the future. A reading that becomes
// the service's latest and shows an anomaly notifies the owners
// (notify.KindUtilityAnomaly, once per reading).
func (s *Service) CreateReading(ctx context.Context, userID, householdID, serviceID int64, in ReadingInput) (MeterReading, error) {
	var out MeterReading
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permWrite)
		if err != nil {
			return err
		}
		svc, err := meteredService(ctx, tx, householdID, serviceID)
		if err != nil {
			return err
		}
		f := access.Fields{}
		if in.Value == nil {
			f.Set("value", httpx.ReasonRequired)
		}
		t := readingTarget{on: s.today(m.Timezone)}
		s.applyReading(f, m, in, &t)
		if err := f.Err(); err != nil {
			return err
		}
		if svc.ArchivedAt != nil || svc.PropertyArchivedAt != nil {
			return access.Archived("serviceId")
		}
		if err := lockReadings(ctx, tx, serviceID); err != nil {
			return err
		}
		dup, err := tx.MeterReadingOnDay(ctx, db.MeterReadingOnDayParams{HouseholdID: householdID, ServiceID: serviceID, ReadingOn: t.on})
		if err != nil {
			return err
		}
		if dup {
			return access.ErrConflict
		}
		prev, next, err := neighbours(ctx, tx, householdID, serviceID, 0, t.on)
		if err != nil {
			return err
		}
		if err := checkOrder(prev, next, t); err != nil {
			return err
		}
		id, err := tx.CreateMeterReading(ctx, db.CreateMeterReadingParams{
			HouseholdID: householdID, ServiceID: serviceID, ReadingOn: t.on, ValueMilli: int64(t.value),
			IsReset: t.reset, BalanceMinor: t.balance, PhotoFileID: t.photo, Note: t.note, CreatedBy: m.ID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrConflict // the same day, committed concurrently
		}
		if err != nil {
			return err
		}
		row, err := getReading(ctx, tx, householdID, serviceID, id)
		if err != nil {
			return err
		}
		out = readingFrom(row)
		if err := ledger.Audit(ctx, tx, householdID, m.ID, "meter_reading.create", id, nil, out); err != nil {
			return err
		}
		if next == nil {
			return s.notifyAnomaly(ctx, tx, m, svc, row)
		}
		return nil
	})
	return out, err
}

// notifyAnomaly enqueues utility_anomaly for the owners when the period
// ending at the service's new latest reading r is an anomaly.
func (s *Service) notifyAnomaly(ctx context.Context, tx *store.Tx, m access.Membership, svc serviceRow, r readingRow) error {
	rows, err := tx.StatusReadings(ctx, db.StatusReadingsParams{HouseholdID: m.HouseholdID, ServiceIds: []int64{svc.ID}})
	if err != nil || len(rows) < 3 || rows[0].ID != r.ID {
		return err
	}
	last := meter.Between(meterOf(readingRow(rows[1])), meterOf(readingRow(rows[0])))
	prev := meter.Between(meterOf(readingRow(rows[2])), meterOf(readingRow(rows[1])))
	pct, ok := meter.AnomalyPercent(prev, last)
	if !ok {
		return nil
	}
	prop, err := getProperty(ctx, tx, m.HouseholdID, svc.PropertyID)
	if err != nil {
		return err
	}
	owners, err := tx.ListOwnerUsers(ctx, m.HouseholdID)
	if err != nil {
		return err
	}
	payload := notify.UtilityAnomalyPayload{
		HouseholdID: m.HouseholdID, ServiceID: svc.ID, ServiceName: svc.Name, PropertyName: prop.Name, Unit: svc.Unit,
		ReadingID: r.ID, ReadingOn: formatDate(r.ReadingOn), Consumption: last.Consumption, Days: last.Days,
		DailyAverage: last.DailyAverage(), PreviousDailyAverage: prev.DailyAverage(), Percent: pct,
		RecordedByMemberID: r.CreatedBy,
	}
	key := notify.KindUtilityAnomaly + ":" + strconv.FormatInt(r.ID, 10)
	for _, u := range owners {
		if _, err := notify.Enqueue(ctx, tx, m.HouseholdID, u, notify.KindUtilityAnomaly, payload, key, s.now()); err != nil {
			return err
		}
	}
	return nil
}

// UpdateReading corrects a reading (owner, adult, proxy). The corrected
// reading must fit between its new neighbours (value: out_of_range), and
// moving it away must leave its old neighbours in order (readingOn:
// out_of_range) — e.g. a meter replacement cannot be moved past the next
// reading.
func (s *Service) UpdateReading(ctx context.Context, userID, householdID, serviceID, id int64, in ReadingInput) (MeterReading, error) {
	var out MeterReading
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permWrite)
		if err != nil {
			return err
		}
		if _, err := getService(ctx, tx, householdID, serviceID); err != nil {
			return err
		}
		if err := lockReadings(ctx, tx, serviceID); err != nil {
			return err
		}
		cur, err := getReading(ctx, tx, householdID, serviceID, id)
		if err != nil {
			return err
		}
		t := readingTarget{
			on: cur.ReadingOn, value: meter.Quantity(cur.ValueMilli), reset: cur.IsReset,
			balance: cur.BalanceMinor, photo: cur.PhotoFileID, note: cur.Note,
		}
		f := access.Fields{}
		s.applyReading(f, m, in, &t)
		if err := f.Err(); err != nil {
			return err
		}
		if !t.on.Equal(cur.ReadingOn) {
			dup, err := tx.MeterReadingOnDay(ctx, db.MeterReadingOnDayParams{HouseholdID: householdID, ServiceID: serviceID, ReadingOn: t.on, ExcludeID: id})
			if err != nil {
				return err
			}
			if dup {
				return access.ErrConflict
			}
			// The gap the reading leaves: its old neighbours become adjacent.
			oldPrev, oldNext, err := neighbours(ctx, tx, householdID, serviceID, id, cur.ReadingOn)
			if err != nil {
				return err
			}
			stays := (oldPrev == nil || t.on.After(oldPrev.ReadingOn)) && (oldNext == nil || t.on.Before(oldNext.ReadingOn))
			if !stays && oldPrev != nil && oldNext != nil && !oldNext.IsReset && oldNext.ValueMilli < oldPrev.ValueMilli {
				return access.Invalid("readingOn", access.ReasonOutOfRange)
			}
		}
		prev, next, err := neighbours(ctx, tx, householdID, serviceID, id, t.on)
		if err != nil {
			return err
		}
		if err := checkOrder(prev, next, t); err != nil {
			return err
		}
		before := readingFrom(cur)
		n, err := tx.UpdateMeterReading(ctx, db.UpdateMeterReadingParams{
			ReadingOn: t.on, ValueMilli: int64(t.value), IsReset: t.reset, BalanceMinor: t.balance,
			PhotoFileID: t.photo, Note: t.note, ID: id, ServiceID: serviceID, HouseholdID: householdID,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return access.ErrNotFound
		}
		row, err := getReading(ctx, tx, householdID, serviceID, id)
		if err != nil {
			return err
		}
		out = readingFrom(row)
		return ledger.Audit(ctx, tx, householdID, m.ID, "meter_reading.update", id, before, out)
	})
	return out, err
}

// DeleteReading removes a reading (owner, adult, proxy). When it was a meter
// replacement and the next reading is now below the previous one, the next
// reading becomes the replacement (reset), so the sequence stays consistent.
func (s *Service) DeleteReading(ctx context.Context, userID, householdID, serviceID, id int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permWrite)
		if err != nil {
			return err
		}
		if _, err := getService(ctx, tx, householdID, serviceID); err != nil {
			return err
		}
		if err := lockReadings(ctx, tx, serviceID); err != nil {
			return err
		}
		cur, err := getReading(ctx, tx, householdID, serviceID, id)
		if err != nil {
			return err
		}
		prev, next, err := neighbours(ctx, tx, householdID, serviceID, id, cur.ReadingOn)
		if err != nil {
			return err
		}
		if err := ledger.Audit(ctx, tx, householdID, m.ID, "meter_reading.delete", id, readingFrom(cur), nil); err != nil {
			return err
		}
		n, err := tx.DeleteMeterReading(ctx, db.DeleteMeterReadingParams{ID: id, ServiceID: serviceID, HouseholdID: householdID})
		if err != nil {
			return err
		}
		if n != 1 {
			return access.ErrNotFound
		}
		if prev != nil && next != nil && !next.IsReset && next.ValueMilli < prev.ValueMilli {
			if err := tx.SetMeterReadingReset(ctx, db.SetMeterReadingResetParams{ID: next.ID, ServiceID: serviceID, HouseholdID: householdID}); err != nil {
				return err
			}
			after := readingFrom(*next)
			after.Reset = true
			return ledger.Audit(ctx, tx, householdID, m.ID, "meter_reading.update", next.ID, readingFrom(*next), after)
		}
		return nil
	})
}

// AttachReadingPhoto sets (or, with "", removes) the Telegram photo of a
// reading (owner, adult, proxy). For the bot: fileID is a file_id of a photo
// the user sent to it.
func (s *Service) AttachReadingPhoto(ctx context.Context, userID, householdID, serviceID, readingID int64, fileID string) (MeterReading, error) {
	in := ReadingInput{PhotoFileID: httpx.Optional[string]{Set: true, Null: fileID == "", Value: fileID}}
	return s.UpdateReading(ctx, userID, householdID, serviceID, readingID, in)
}

// SendReadingPhoto enqueues the reading's photo for the caller
// (notify.KindReadingPhoto); the bot sends it. A reading without a photo is
// ErrNotFound; without a configured bot, ErrBotUnavailable. Any role that
// can read the ledger may ask.
func (s *Service) SendReadingPhoto(ctx context.Context, userID, householdID, serviceID, readingID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permRead); err != nil {
			return err
		}
		svc, err := getService(ctx, tx, householdID, serviceID)
		if err != nil {
			return err
		}
		r, err := getReading(ctx, tx, householdID, serviceID, readingID)
		if err != nil {
			return err
		}
		if r.PhotoFileID == nil {
			return access.ErrNotFound
		}
		if s.BotEnabled == nil || !s.BotEnabled() {
			return ErrBotUnavailable
		}
		prop, err := getProperty(ctx, tx, householdID, svc.PropertyID)
		if err != nil {
			return err
		}
		now := s.now()
		// One send per reading and second: a double tap sends once.
		key := notify.KindReadingPhoto + ":" + strconv.FormatInt(r.ID, 10) + ":" + strconv.FormatInt(now.Unix(), 10)
		_, err = notify.Enqueue(ctx, tx, householdID, userID, notify.KindReadingPhoto, notify.ReadingPhotoPayload{
			HouseholdID: householdID, ServiceID: svc.ID, ServiceName: svc.Name, PropertyName: prop.Name, Unit: svc.Unit,
			ReadingID: r.ID, ReadingOn: formatDate(r.ReadingOn), Value: meter.Quantity(r.ValueMilli), PhotoFileID: *r.PhotoFileID,
		}, key, now)
		return err
	})
}
