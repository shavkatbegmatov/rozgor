package rates_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "rates")) }

var tashkent, _ = time.LoadLocation("Asia/Tashkent")

// fetchedAt is "now" for the parser: 14 November 2026 in Tashkent.
var fetchedAt = time.Date(2026, 11, 14, 10, 0, 0, 0, tashkent)

var want = map[string]bool{"USD": true, "EUR": true, "RUB": true, "IRR": true, "KRW": true, "VND": true}

// A realistic answer of the bank (fields as it sends them, Cyrillic names
// included; currencies nobody wants are ignored).
const realistic = `[
 {"id":69,"Code":"840","Ccy":"USD","CcyNm_RU":"Доллар США","CcyNm_UZ":"AQSH dollari","CcyNm_UZC":"АҚШ доллари","CcyNm_EN":"US Dollar","Nominal":"1","Rate":"12734.56","Diff":"-10.11","Date":"14.11.2026"},
 {"id":21,"Code":"978","Ccy":"EUR","CcyNm_RU":"Евро","CcyNm_UZ":"EVRO","CcyNm_UZC":"ЕВРО","CcyNm_EN":"Euro","Nominal":"1","Rate":"13450.1","Diff":"5.2","Date":"14.11.2026"},
 {"id":57,"Code":"643","Ccy":"RUB","CcyNm_RU":"Российский рубль","CcyNm_UZ":"Rossiya rubli","CcyNm_UZC":"Россия рубли","CcyNm_EN":"Russian Ruble","Nominal":"1","Rate":"157.89","Diff":"0.3","Date":"14.11.2026"},
 {"id":30,"Code":"364","Ccy":"IRR","Nominal":"10","Rate":"3.07","Diff":"0","Date":"14.11.2026"},
 {"id":31,"Code":"410","Ccy":"KRW","Nominal":10,"Rate":"91.255","Diff":"0","Date":"14.11.2026"},
 {"id":32,"Code":"704","Ccy":"VND","Nominal":"10","Rate":"4.85555","Diff":"0","Date":"14.11.2026"},
 {"id":33,"Code":"999","Ccy":"XAU","Nominal":"1","Rate":"not a number at all","Date":"garbage"}
]`

func TestParseRealistic(t *testing.T) {
	s, err := rates.Parse([]byte(realistic), want, fetchedAt)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Date.Equal(time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date %v", s.Date)
	}
	exp := map[string]string{
		"USD": "12734.5600", "EUR": "13450.1000", "RUB": "157.8900",
		"IRR": "0.3070", "KRW": "9.1255", "VND": "0.4856", // nominal 10; VND rounds half up
	}
	if len(s.Rates) != len(exp) {
		t.Fatalf("rates %v", s.Rates)
	}
	for c, v := range exp {
		if s.Rates[c].String() != v {
			t.Fatalf("%s = %s, want %s", c, s.Rates[c], v)
		}
	}
}

func TestParseRejects(t *testing.T) {
	usd := func(fields string) string {
		return `[{"Ccy":"USD",` + fields + `}]`
	}
	ok := `"Nominal":"1","Rate":"12734.56","Date":"14.11.2026"`
	if _, err := rates.Parse([]byte(usd(ok)), want, fetchedAt); err != nil {
		t.Fatalf("baseline: %v", err)
	}
	for name, body := range map[string]string{
		"object, not array":   `{"Ccy":"USD"}`,
		"empty array":         `[]`,
		"trailing data":       usd(ok) + `[]`,
		"rate as number":      usd(`"Nominal":"1","Rate":12734.56,"Date":"14.11.2026"`),
		"ccy as number":       `[{"Ccy":840,"Nominal":"1","Rate":"1","Date":"14.11.2026"}]`,
		"date as number":      usd(`"Nominal":"1","Rate":"12734.56","Date":20261114`),
		"nominal as bool":     usd(`"Nominal":true,"Rate":"12734.56","Date":"14.11.2026"`),
		"missing rate":        usd(`"Nominal":"1","Date":"14.11.2026"`),
		"missing nominal":     usd(`"Rate":"12734.56","Date":"14.11.2026"`),
		"missing date":        usd(`"Nominal":"1","Rate":"12734.56"`),
		"missing ccy":         `[{"Nominal":"1","Rate":"1","Date":"14.11.2026"}]`,
		"lowercase ccy":       `[{"Ccy":"usd","Nominal":"1","Rate":"1","Date":"14.11.2026"}]`,
		"zero rate":           usd(`"Nominal":"1","Rate":"0","Date":"14.11.2026"`),
		"negative rate":       usd(`"Nominal":"1","Rate":"-12734.56","Date":"14.11.2026"`),
		"exponent":            usd(`"Nominal":"1","Rate":"1.2e4","Date":"14.11.2026"`),
		"comma decimal":       usd(`"Nominal":"1","Rate":"12734,56","Date":"14.11.2026"`),
		"absurdly high":       usd(`"Nominal":"1","Rate":"99999999999.99","Date":"14.11.2026"`),
		"absurdly low":        usd(`"Nominal":"1000000","Rate":"0.00001","Date":"14.11.2026"`),
		"nominal zero":        usd(`"Nominal":"0","Rate":"12734.56","Date":"14.11.2026"`),
		"nominal huge":        usd(`"Nominal":"100000000","Rate":"12734.56","Date":"14.11.2026"`),
		"nominal fraction":    usd(`"Nominal":"1.5","Rate":"12734.56","Date":"14.11.2026"`),
		"iso date":            usd(`"Nominal":"1","Rate":"12734.56","Date":"2026-11-14"`),
		"impossible date":     usd(`"Nominal":"1","Rate":"12734.56","Date":"31.02.2026"`),
		"stale date":          usd(`"Nominal":"1","Rate":"12734.56","Date":"01.01.2020"`),
		"future date":         usd(`"Nominal":"1","Rate":"12734.56","Date":"14.12.2026"`),
		"duplicate currency":  `[{"Ccy":"USD",` + ok + `},{"Ccy":"USD",` + ok + `}]`,
		"dates differ":        `[{"Ccy":"USD",` + ok + `},{"Ccy":"EUR","Nominal":"1","Rate":"1","Date":"13.11.2026"}]`,
		"no USD":              `[{"Ccy":"EUR",` + ok + `}]`,
		"not JSON":            `<html>maintenance</html>`,
		"too many entries":    "[" + manyCodes(500) + `{"Ccy":"USD",` + ok + `}]`,
		"wanted entry broken": `[{"Ccy":"USD",` + ok + `},{"Ccy":"EUR","Nominal":"1","Rate":"abc","Date":"14.11.2026"}]`,
	} {
		_, err := rates.Parse([]byte(body), want, fetchedAt)
		if !errors.Is(err, rates.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDecimal(t *testing.T) {
	for _, s := range []string{"0.0001", "12734.5600", "157.8900", "10000000.0000"} {
		d, err := rates.ParseDecimal(s)
		if err != nil || d.String() != s {
			t.Fatalf("%s: %s %v", s, d, err)
		}
	}
	if d, _ := rates.ParseDecimal("12.5"); d.String() != "12.5000" {
		t.Fatalf("12.5: %s", d)
	}
	for _, s := range []string{"", "1e5", "-1", "1.23456", "abc"} {
		if _, err := rates.ParseDecimal(s); err == nil {
			t.Fatalf("%q parsed", s)
		}
	}
}

func TestHTTPFetcher(t *testing.T) {
	var (
		mu     sync.Mutex
		status = http.StatusOK
		body   = realistic
		delay  time.Duration
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		st, b, d := status, body, delay
		mu.Unlock()
		if d > 0 {
			select {
			case <-time.After(d):
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(st)
		_, _ = w.Write([]byte(b))
	}))
	defer srv.Close()
	set := func(st int, b string, d time.Duration) { mu.Lock(); status, body, delay = st, b, d; mu.Unlock() }
	f := &rates.HTTPFetcher{URL: srv.URL, Now: func() time.Time { return fetchedAt }}
	ctx := context.Background()
	if s, err := f.Fetch(ctx, want); err != nil || s.Rates["USD"].String() != "12734.5600" {
		t.Fatalf("fetch: %+v %v", s, err)
	}
	set(http.StatusServiceUnavailable, `[]`, 0)
	if _, err := f.Fetch(ctx, want); err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("503: %v", err)
	}
	// A huge body is cut at MaxBody and rejected.
	set(http.StatusOK, "["+strings.Repeat(`{"Ccy":"ABC","Rate":"1"},`, 50000)+"]", 0)
	if _, err := f.Fetch(ctx, want); !errors.Is(err, rates.ErrInvalid) || !strings.Contains(err.Error(), "larger") {
		t.Fatalf("huge body: %v", err)
	}
	// A slow server times out.
	set(http.StatusOK, realistic, 2*time.Second)
	slow := &rates.HTTPFetcher{URL: srv.URL, Client: &http.Client{Timeout: 200 * time.Millisecond}, Now: f.Now}
	start := time.Now()
	if _, err := slow.Fetch(ctx, want); err == nil || time.Since(start) > time.Second {
		t.Fatalf("slow server: %v after %v", err, time.Since(start))
	}
}

// fake is a Fetcher with a programmable answer.
type fake struct {
	mu    sync.Mutex
	calls int
	want  map[string]bool
	snap  rates.Snapshot
	err   error
}

func (f *fake) Fetch(_ context.Context, want map[string]bool) (rates.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.want = want
	return f.snap, f.err
}

func snapshot(day time.Time, usd string) rates.Snapshot {
	d, _ := rates.ParseDecimal(usd)
	return rates.Snapshot{Date: day, Rates: map[string]rates.Decimal{"USD": d}}
}

func count(t *testing.T, st *store.Store, day time.Time) int {
	t.Helper()
	var n int
	if err := st.Pool.QueryRow(context.Background(), "SELECT count(*) FROM exchange_rates WHERE rate_on = $1", day).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestJobOncePerDay(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	// A currency some account uses is wanted too.
	var user, hh int64
	_ = st.Pool.QueryRow(ctx, "INSERT INTO users (telegram_id, first_name) VALUES (9400001, 'K') RETURNING id").Scan(&user)
	_ = st.Pool.QueryRow(ctx, "INSERT INTO households (name, created_by) VALUES ('K', $1) RETURNING id", user).Scan(&hh)
	if _, err := st.Pool.Exec(ctx, "INSERT INTO accounts (household_id, name, type, currency) VALUES ($1, 'Tenge', 'cash', 'KZT')", hh); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2030, 3, 10, 0, 10, 0, 0, tashkent)
	day := time.Date(2030, 3, 10, 0, 0, 0, 0, time.UTC)
	fk := &fake{snap: snapshot(day, "12000.5")}
	j := &rates.Job{Store: st, Fetcher: fk, Now: func() time.Time { return now }}

	// Startup without today's rates: fetch at once (even before FetchAfter).
	n, attempted, err := j.Tick(ctx)
	if err != nil || !attempted || n != 1 || fk.calls != 1 || count(t, st, day) != 1 {
		t.Fatalf("startup fetch: %d %v %v calls=%d", n, attempted, err, fk.calls)
	}
	for _, c := range []string{"USD", "EUR", "RUB", "KZT"} {
		if !fk.want[c] {
			t.Fatalf("%s not wanted: %v", c, fk.want)
		}
	}
	if fk.want["UZS"] {
		t.Fatal("UZS wanted")
	}
	// The same day again: nothing.
	now = now.Add(12 * time.Hour)
	if _, attempted, _ := j.Tick(ctx); attempted || fk.calls != 1 {
		t.Fatal("fetched twice in a day")
	}
	// The next day: not before FetchAfter, then once.
	now = time.Date(2030, 3, 11, 0, 20, 0, 0, tashkent)
	if _, attempted, _ := j.Tick(ctx); attempted {
		t.Fatal("fetched before FetchAfter")
	}
	now = time.Date(2030, 3, 11, 0, 31, 0, 0, tashkent)
	// The bank still answers with yesterday's rates (a holiday): stored
	// nothing new, but the day counts as done.
	n, attempted, err = j.Tick(ctx)
	if err != nil || !attempted || n != 0 || fk.calls != 2 {
		t.Fatalf("second day: %d %v %v", n, attempted, err)
	}
	if _, attempted, _ := j.Tick(ctx); attempted {
		t.Fatal("fetched again on the second day")
	}
	var v string
	_ = st.Pool.QueryRow(ctx, "SELECT uzs_per_unit::text FROM exchange_rates WHERE rate_on = $1 AND currency = 'USD'", day).Scan(&v)
	if v != "12000.5000" {
		t.Fatalf("stored %s", v)
	}

	// A new process on a day whose rates are stored: no fetch.
	j2 := &rates.Job{Store: st, Fetcher: fk, Now: func() time.Time { return time.Date(2030, 3, 10, 23, 0, 0, 0, tashkent) }}
	if _, attempted, err := j2.Tick(ctx); attempted || err != nil || fk.calls != 2 {
		t.Fatalf("startup with rates: %v %v", attempted, err)
	}
}

func TestJobBackoff(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	now := time.Date(2031, 5, 5, 9, 0, 0, 0, tashkent)
	fk := &fake{err: errors.New("bank down")}
	j := &rates.Job{Store: st, Fetcher: fk, Now: func() time.Time { return now }}
	if _, attempted, err := j.Tick(ctx); !attempted || err == nil {
		t.Fatalf("first failure: %v %v", attempted, err)
	}
	now = now.Add(59 * time.Second)
	if _, attempted, _ := j.Tick(ctx); attempted {
		t.Fatal("retried within a minute")
	}
	now = now.Add(2 * time.Second)
	if _, attempted, err := j.Tick(ctx); !attempted || err == nil || fk.calls != 2 {
		t.Fatalf("second attempt: %v %v", attempted, err)
	}
	now = now.Add(90 * time.Second) // the second backoff is 2 minutes
	if _, attempted, _ := j.Tick(ctx); attempted {
		t.Fatal("ignored the doubled backoff")
	}
	now = now.Add(31 * time.Second)
	fk.err = nil
	fk.snap = snapshot(time.Date(2031, 5, 5, 0, 0, 0, 0, time.UTC), "13000")
	if n, attempted, err := j.Tick(ctx); !attempted || err != nil || n != 1 {
		t.Fatalf("recovery: %d %v %v", n, attempted, err)
	}
	for _, c := range []struct {
		n    int
		want time.Duration
	}{{1, time.Minute}, {2, 2 * time.Minute}, {3, 4 * time.Minute}, {7, time.Hour}, {50, time.Hour}} {
		if got := rates.Backoff(c.n); got != c.want {
			t.Fatalf("Backoff(%d) = %v", c.n, got)
		}
	}
}

func TestJobDisabled(t *testing.T) {
	if j := rates.NewJob("", nil, nil); j != nil {
		t.Fatal("job without a URL")
	}
	done := make(chan struct{})
	go func() {
		var j *rates.Job
		j.Run(context.Background(), time.Millisecond)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("a disabled job keeps running")
	}
}

func TestJobWithHTTP(t *testing.T) {
	st := testdb.Store(t)
	body := strings.ReplaceAll(realistic, "14.11.2026", "07.07.2032")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
	defer srv.Close()
	now := time.Date(2032, 7, 7, 8, 0, 0, 0, tashkent)
	j := rates.NewJob(srv.URL, st, nil)
	j.Now = func() time.Time { return now }
	j.Fetcher.(*rates.HTTPFetcher).Now = j.Now
	if n, attempted, err := j.Tick(context.Background()); err != nil || !attempted || n != 3 { // USD, EUR, RUB
		t.Fatalf("tick: %d %v %v", n, attempted, err)
	}
}

func TestLatest(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	for _, r := range []struct{ day, ccy, v string }{
		{"2099-01-10", "USD", "12000.0000"}, {"2099-01-10", "EUR", "13000.1234"},
		{"2099-01-12", "USD", "12100.0000"},
	} {
		if _, err := st.Pool.Exec(ctx, "INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES ($1, $2, $3::numeric)", r.day, r.ccy, r.v); err != nil {
			t.Fatal(err)
		}
	}
	var user int64
	_ = st.Pool.QueryRow(ctx, "INSERT INTO users (telegram_id, first_name) VALUES (9400002, 'L') RETURNING id").Scan(&user)
	s := &rates.Service{Store: st}
	on := func(d string) *time.Time { t, _ := time.Parse(time.DateOnly, d); return &t }
	for _, c := range []struct {
		on   *time.Time
		date string
		usd  string
		n    int
	}{
		{nil, "2099-01-12", "12100.0000", 1},
		{on("2099-01-11"), "2099-01-10", "12000.0000", 2},
		{on("2099-01-12"), "2099-01-12", "12100.0000", 1},
		{on("2099-02-01"), "2099-01-12", "12100.0000", 1},
	} {
		r, err := s.Latest(ctx, user, c.on)
		if err != nil || r.Date == nil || *r.Date != c.date || r.Rates["USD"] != c.usd || len(r.Rates) != c.n || r.Base != "UZS" {
			t.Fatalf("%v: %+v %v", c.on, r, err)
		}
	}
	if r, err := s.Latest(ctx, user, on("1990-01-01")); err != nil || r.Date != nil || len(r.Rates) != 0 {
		t.Fatalf("before any: %+v %v", r, err)
	}
	snap, ok, err := s.Lookup(ctx, user, on("2099-01-11"))
	if err != nil || !ok || snap.Rates["EUR"].String() != "13000.1234" {
		t.Fatalf("lookup: %+v %v %v", snap, ok, err)
	}
	// The application role cannot write rates.
	err = st.WithUser(ctx, user, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES ('2099-03-01', 'USD', 1)")
		return err
	})
	if err == nil {
		t.Fatal("rozgor_app wrote a rate")
	}
}

// manyCodes is n distinct currency entries nobody wants ("AAA", "AAB", …).
func manyCodes(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(`{"Ccy":"` + string(rune('A'+i/676)) + string(rune('A'+i/26%26)) + string(rune('A'+i%26)) + `"},`)
	}
	return b.String()
}
