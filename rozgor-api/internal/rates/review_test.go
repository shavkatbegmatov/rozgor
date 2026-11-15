package rates_test

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// GET /rates shows the standard currencies and those of the caller's own
// households' accounts only: another household's currencies stay private.
func TestLatestHidesOtherHouseholdsCurrencies(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	for _, r := range []struct{ ccy, v string }{
		{"USD", "12000"}, {"EUR", "13000"}, {"RUB", "150"}, {"KZT", "25"}, {"GEL", "4500"}, {"CNY", "1700"},
	} {
		if _, err := st.Pool.Exec(ctx, "INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES ('2150-01-01', $1, $2::numeric)", r.ccy, r.v); err != nil {
			t.Fatal(err)
		}
	}
	user := func(tg int64) int64 {
		var id int64
		if err := st.Pool.QueryRow(ctx, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'U') RETURNING id", tg).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	household := func(owner int64, ccy string) {
		var hh int64
		if err := st.Pool.QueryRow(ctx, "INSERT INTO households (name, created_by) VALUES ('H', $1) RETURNING id", owner).Scan(&hh); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Pool.Exec(ctx, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'O')", hh, owner); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Pool.Exec(ctx, "INSERT INTO accounts (household_id, name, type, currency) VALUES ($1, 'A', 'cash', $2)", hh, ccy); err != nil {
			t.Fatal(err)
		}
	}
	mine, theirs, nobody := user(9400101), user(9400102), user(9400103)
	household(mine, "KZT")
	household(theirs, "GEL")
	household(theirs, "CNY")
	s := &rates.Service{Store: st}
	on, _ := time.Parse(time.DateOnly, "2150-01-01")
	for _, c := range []struct {
		user int64
		want []string
	}{
		{mine, []string{"EUR", "KZT", "RUB", "USD"}},
		{theirs, []string{"CNY", "EUR", "GEL", "RUB", "USD"}},
		{nobody, []string{"EUR", "RUB", "USD"}},
	} {
		r, err := s.Latest(ctx, c.user, &on)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Sorted(maps.Keys(r.Rates)); !slices.Equal(got, c.want) {
			t.Fatalf("user %d sees %v, want %v", c.user, got, c.want)
		}
	}
}

// The fetcher follows no redirect to another host (or to plain http): the
// answer is believed, so it must come from the configured source.
func TestHTTPFetcherRefusesForeignRedirects(t *testing.T) {
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(realistic)) }))
	defer foreign.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, foreign.URL+"/rates.json", http.StatusFound)
	}))
	defer origin.Close()
	f := &rates.HTTPFetcher{URL: origin.URL, Now: func() time.Time { return fetchedAt }}
	if _, err := f.Fetch(context.Background(), want); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("followed a redirect to another host: %v", err)
	}
	// The same host over plain http: refused as well (https only).
	mux := http.NewServeMux()
	mux.HandleFunc("/old", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/new", http.StatusFound) })
	mux.HandleFunc("/new", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(realistic)) })
	same := httptest.NewServer(mux)
	defer same.Close()
	f = &rates.HTTPFetcher{URL: same.URL + "/old", Now: f.Now}
	if _, err := f.Fetch(context.Background(), want); err == nil {
		t.Fatal("followed a redirect to plain http")
	}
	// A same-host https redirect (the bank moving a path) is followed.
	tls := httptest.NewTLSServer(mux)
	defer tls.Close()
	client := tls.Client()
	client.CheckRedirect = nil // the fetcher's own policy applies
	f = &rates.HTTPFetcher{URL: tls.URL + "/old", Client: client, Now: f.Now}
	if s, err := f.Fetch(context.Background(), want); err != nil || s.Rates["USD"].String() != "12734.5600" {
		t.Fatalf("same-host https redirect: %+v %v", s, err)
	}
}

// A new rate too far from the previous stored one (a misplaced decimal
// point, a hostile source) is not stored; it is logged and the previous
// rate stays the latest. Other currencies of the same answer are stored.
func TestJobRejectsImplausibleJumps(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	if _, err := st.Pool.Exec(ctx, `INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES
		('2160-01-01', 'USD', 12000), ('2160-01-01', 'EUR', 13000)`); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2160, 1, 2, 0, 0, 0, 0, time.UTC)
	usd, _ := rates.ParseDecimal("120000") // ×10
	eur, _ := rates.ParseDecimal("13100")
	fk := &fake{snap: rates.Snapshot{Date: day, Rates: map[string]rates.Decimal{"USD": usd, "EUR": eur}}}
	var logs bytes.Buffer
	now := time.Date(2160, 1, 2, 9, 0, 0, 0, tashkent)
	j := &rates.Job{Store: st, Fetcher: fk, Now: func() time.Time { return now }, Log: slog.New(slog.NewTextHandler(&logs, nil))}
	if n, attempted, err := j.Tick(ctx); err != nil || !attempted || n != 1 {
		t.Fatalf("tick: %d %v %v", n, attempted, err)
	}
	var v string
	if err := st.Pool.QueryRow(ctx, "SELECT uzs_per_unit::text FROM exchange_rates WHERE currency = 'USD' AND rate_on <= $1 ORDER BY rate_on DESC LIMIT 1", day).Scan(&v); err != nil || v != "12000.0000" {
		t.Fatalf("latest USD %s %v", v, err)
	}
	if count(t, st, day) != 1 {
		t.Fatal("EUR not stored")
	}
	if !strings.Contains(logs.String(), "exchange rate rejected") || !strings.Contains(logs.String(), "USD") {
		t.Fatalf("not logged: %s", logs.String())
	}
	for _, c := range []struct {
		prev, next string
		ok         bool
	}{
		{"12000", "24000", true}, {"12000", "24000.0001", false}, {"12000", "6000", true}, {"12000", "5999.9999", false},
		{"12000", "12345", true},
	} {
		p, _ := rates.ParseDecimal(c.prev)
		n, _ := rates.ParseDecimal(c.next)
		if rates.Plausible(p, n) != c.ok {
			t.Errorf("Plausible(%s, %s) = %v", c.prev, c.next, !c.ok)
		}
	}
}
