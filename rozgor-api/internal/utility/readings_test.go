package utility_test

import (
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func TestReadingOrderOnCreate(t *testing.T) {
	f := newFx(t)
	s := f.meterService(utility.ServiceInput{}).ID
	f.reading(s, "2026-09-01", "1000", false)
	f.reading(s, "2026-10-01", "1200", false)
	f.reading(s, "2026-11-01", "1500", false)
	own := f.user["owner"]
	create := func(on, value string, reset bool) error {
		_, err := f.svc.CreateReading(f.ctx, own, f.hh, s, utility.ReadingInput{ReadingOn: date(on), Value: qty(value), Reset: &reset})
		return err
	}
	is(t, "same day", create("2026-10-01", "1300", false), access.ErrConflict)
	field(t, "below the previous", create("2026-10-15", "1199.999", false), "value", access.ReasonOutOfRange)
	field(t, "above the next", create("2026-10-20", "1500.001", false), "value", access.ReasonOutOfRange)
	field(t, "a reset above the next", create("2026-10-20", "1600", true), "value", access.ReasonOutOfRange)
	if err := create("2026-10-15", "1200", false); err != nil { // equal to the previous is fine
		t.Fatal(err)
	}
	if err := create("2026-11-10", "5", true); err != nil { // meter replaced: below the previous
		t.Fatal(err)
	}
	if err := create("2026-11-12", "7.5", false); err != nil {
		t.Fatal(err)
	}
	field(t, "a reading below the replacement's successor", create("2026-11-11", "8", false), "value", access.ReasonOutOfRange)
	if err := create("2026-11-11", "6", false); err != nil {
		t.Fatal(err)
	}
	field(t, "no value", func() error {
		_, err := f.svc.CreateReading(f.ctx, own, f.hh, s, utility.ReadingInput{ReadingOn: date("2026-08-01")})
		return err
	}(), "value", "required")
	field(t, "negative", create("2026-08-01", "-1", false), "value", access.ReasonOutOfRange)
	field(t, "too large", create("2026-08-01", "100000000000", false), "value", access.ReasonOutOfRange)

	// A service without a meter takes no readings; an archived one takes no new ones.
	plain, err := f.svc.CreateService(f.ctx, own, f.hh, utility.ServiceInput{PropertyID: &f.property, Kind: ptr("internet")})
	if err != nil {
		t.Fatal(err)
	}
	if plain.HasMeter || plain.Unit != "none" || plain.Name != "Internet" {
		t.Fatalf("internet: %+v", plain)
	}
	_, err = f.svc.CreateReading(f.ctx, own, f.hh, plain.ID, utility.ReadingInput{Value: qty("1")})
	field(t, "no meter", err, "value", utility.ReasonNoMeter)
	if _, err := f.svc.UpdateService(f.ctx, own, f.hh, s, utility.ServiceInput{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	is(t, "archived service", create("2026-11-14", "10", false), access.ErrArchived)

	list, err := f.svc.ListReadings(f.ctx, f.user["viewer"], f.hh, s, 0)
	if err != nil || len(list) != 7 || list[0].ReadingOn != "2026-11-12" || list[0].Value.String() != "7.5" || list[6].ReadingOn != "2026-09-01" {
		t.Fatalf("list: %+v %v", list, err)
	}
	if list, _ := f.svc.ListReadings(f.ctx, own, f.hh, s, 2); len(list) != 2 {
		t.Fatalf("limit: %d", len(list))
	}
	field(t, "limit", func() error { _, err := f.svc.ListReadings(f.ctx, own, f.hh, s, 121); return err }(), "limit", access.ReasonOutOfRange)
}

func TestReadingFutureAtTashkentDayBoundary(t *testing.T) {
	f := newFx(t)
	s := f.meterService(utility.ServiceInput{}).ID
	own := f.user["owner"]
	create := func(in utility.ReadingInput) (utility.MeterReading, error) {
		return f.svc.CreateReading(f.ctx, own, f.hh, s, in)
	}
	// 23:59 on 14 November in Tashkent (18:59 UTC): the 15th is still tomorrow.
	f.now = time.Date(2026, 11, 14, 18, 59, 0, 0, time.UTC)
	_, err := create(utility.ReadingInput{ReadingOn: date("2026-11-15"), Value: qty("10")})
	field(t, "tomorrow in Tashkent", err, "readingOn", utility.ReasonInFuture)
	r, err := create(utility.ReadingInput{Value: qty("10")})
	if err != nil || r.ReadingOn != "2026-11-14" {
		t.Fatalf("default date before midnight: %+v %v", r, err)
	}
	// 00:30 on the 15th in Tashkent is still the 14th in UTC.
	f.now = time.Date(2026, 11, 14, 19, 30, 0, 0, time.UTC)
	r, err = create(utility.ReadingInput{Value: qty("11")})
	if err != nil || r.ReadingOn != "2026-11-15" {
		t.Fatalf("default date after midnight: %+v %v", r, err)
	}
	_, err = create(utility.ReadingInput{ReadingOn: date("2026-11-16"), Value: qty("12")})
	field(t, "the 16th", err, "readingOn", utility.ReasonInFuture)
	_, err = f.svc.UpdateReading(f.ctx, own, f.hh, s, r.ID, utility.ReadingInput{ReadingOn: date("2026-11-16")})
	field(t, "moved into the future", err, "readingOn", utility.ReasonInFuture)
}

func TestReadingUpdateAndDeleteKeepOrder(t *testing.T) {
	f := newFx(t)
	s := f.meterService(utility.ServiceInput{}).ID
	own, proxy := f.user["owner"], f.user["proxy"]
	a := f.reading(s, "2026-10-01", "1000", false)
	b := f.reading(s, "2026-10-15", "1100", false)
	c := f.reading(s, "2026-11-01", "1500", false)
	upd := func(id int64, in utility.ReadingInput) (utility.MeterReading, error) {
		return f.svc.UpdateReading(f.ctx, proxy, f.hh, s, id, in)
	}
	_, err := upd(b.ID, utility.ReadingInput{Value: qty("1500.001")})
	field(t, "above the next", err, "value", access.ReasonOutOfRange)
	_, err = upd(b.ID, utility.ReadingInput{Value: qty("999")})
	field(t, "below the previous", err, "value", access.ReasonOutOfRange)
	_, err = upd(b.ID, utility.ReadingInput{ReadingOn: date("2026-11-01")})
	is(t, "onto another reading's day", err, access.ErrConflict)
	_, err = upd(b.ID, utility.ReadingInput{ReadingOn: date("2026-11-05")})
	field(t, "moved past a larger one", err, "value", access.ReasonOutOfRange)
	got, err := upd(b.ID, utility.ReadingInput{Value: qty("1250.5"), Note: ptr(" tuzatildi "), BalanceMinor: opt[int64](-500)})
	if err != nil || got.Value.String() != "1250.5" || got.Note != "tuzatildi" || *got.BalanceMinor != -500 || got.ID != b.ID {
		t.Fatalf("correct value: %+v %v", got, err)
	}
	if got, err = upd(b.ID, utility.ReadingInput{BalanceMinor: null[int64]()}); err != nil || got.BalanceMinor != nil {
		t.Fatalf("clear balance: %+v %v", got, err)
	}

	// A meter replacement between c and d.
	r := f.reading(s, "2026-11-05", "20", true)
	d := f.reading(s, "2026-11-10", "50", false)
	_, err = upd(r.ID, utility.ReadingInput{Reset: ptr(false)})
	field(t, "un-resetting below the previous", err, "value", access.ReasonOutOfRange)
	_, err = upd(r.ID, utility.ReadingInput{ReadingOn: date("2026-11-12")})
	field(t, "moving the replacement past the next reading", err, "readingOn", access.ReasonOutOfRange)
	if _, err := upd(r.ID, utility.ReadingInput{ReadingOn: date("2026-11-06")}); err != nil {
		t.Fatalf("within its gap: %v", err)
	}

	// Deleting the replacement makes the next reading the replacement.
	if err := f.svc.DeleteReading(f.ctx, proxy, f.hh, s, r.ID); err != nil {
		t.Fatal(err)
	}
	list, _ := f.svc.ListReadings(f.ctx, own, f.hh, s, 0)
	if len(list) != 4 || list[0].ID != d.ID || !list[0].Reset {
		t.Fatalf("after deleting the replacement: %+v", list)
	}
	// Deleting an ordinary middle reading changes nothing else.
	if err := f.svc.DeleteReading(f.ctx, own, f.hh, s, b.ID); err != nil {
		t.Fatal(err)
	}
	list, _ = f.svc.ListReadings(f.ctx, own, f.hh, s, 0)
	if len(list) != 3 || list[1].ID != c.ID || list[2].ID != a.ID || list[1].Reset || list[2].Reset {
		t.Fatalf("after deleting b: %+v", list)
	}
	is(t, "delete twice", f.svc.DeleteReading(f.ctx, own, f.hh, s, b.ID), access.ErrNotFound)
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action LIKE 'meter_reading.%'", f.hh); n < 9 {
		t.Fatalf("audit rows: %d", n)
	}
}

func TestReadingPhoto(t *testing.T) {
	f := newFx(t)
	s := f.meterService(utility.ServiceInput{}).ID
	r := f.reading(s, "2026-11-01", "100", false)
	is(t, "no photo", f.svc.SendReadingPhoto(f.ctx, f.user["viewer"], f.hh, s, r.ID), access.ErrNotFound)
	got, err := f.svc.AttachReadingPhoto(f.ctx, f.user["proxy"], f.hh, s, r.ID, "AgACAgIAAxkBAAIB")
	if err != nil || !got.HasPhoto || *got.PhotoFileID != "AgACAgIAAxkBAAIB" {
		t.Fatalf("attach: %+v %v", got, err)
	}
	_, err = f.svc.AttachReadingPhoto(f.ctx, f.user["proxy"], f.hh, s, r.ID, "bad\x00id")
	field(t, "bad file id", err, "photoFileId", "invalid")
	is(t, "viewer attaches", func() error {
		_, err := f.svc.AttachReadingPhoto(f.ctx, f.user["viewer"], f.hh, s, r.ID, "x")
		return err
	}(), access.ErrForbidden)
	if err := f.svc.SendReadingPhoto(f.ctx, f.user["viewer"], f.hh, s, r.ID); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f.st, `SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'reading_photo'
		AND payload->>'photoFileId' = 'AgACAgIAAxkBAAIB' AND (payload->>'readingId')::bigint = $2`, f.user["viewer"], r.ID); n != 1 {
		t.Fatalf("photo notifications: %d", n)
	}
	// The same second: one row.
	_ = f.svc.SendReadingPhoto(f.ctx, f.user["viewer"], f.hh, s, r.ID)
	if n := scalar(t, f.st, "SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'reading_photo'", f.user["viewer"]); n != 1 {
		t.Fatalf("double tap: %d", n)
	}
	is(t, "child", f.svc.SendReadingPhoto(f.ctx, f.user["child"], f.hh, s, r.ID), access.ErrForbidden)
	off := &utility.Service{Store: f.st, Now: f.svc.Now}
	is(t, "no bot", off.SendReadingPhoto(f.ctx, f.user["owner"], f.hh, s, r.ID), utility.ErrBotUnavailable)
	if _, err := f.svc.AttachReadingPhoto(f.ctx, f.user["owner"], f.hh, s, r.ID, ""); err != nil {
		t.Fatal(err)
	}
	is(t, "photo removed", f.svc.SendReadingPhoto(f.ctx, f.user["owner"], f.hh, s, r.ID), access.ErrNotFound)
}
