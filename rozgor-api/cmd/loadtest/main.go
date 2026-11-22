// Command loadtest fills a local development server with years of synthetic history and measures
// the read endpoints (docs/HOLAT.md, "Unumdorlik"). Development only: it signs in with the dev login
// (APP_ENV=development, AUTH_DEV_LOGIN=true) and refuses any server that is not on this machine.
//
//	go run ./cmd/loadtest seed  -base http://127.0.0.1:18090 -years 3
//	go run ./cmd/loadtest bench -base http://127.0.0.1:18090 -n 100
//
// Run the server against a separate database (DB_NAME=rozgor_perf), never the everyday one: seed
// writes thousands of transactions to the dev user's first household. Seeding again adds another
// layer over the same days. Run ANALYZE after a large seed before measuring.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	base   string
	client *http.Client
	tz     = time.FixedZone("UZT", 5*3600)
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func call(method, path string, body any) (int, []byte) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		must(err)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, base+path, r)
	must(err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	must(err)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	must(err)
	return resp.StatusCode, b
}

func ok(method, path string, body any) map[string]any {
	st, b := call(method, path, body)
	if st >= 300 {
		fmt.Fprintf(os.Stderr, "%s %s -> %d %s\n", method, path, st, b)
		os.Exit(1)
	}
	var m map[string]any
	if len(b) > 0 && b[0] == '{' {
		must(json.Unmarshal(b, &m))
	}
	return m
}

func items(m map[string]any, keys ...string) []map[string]any {
	for _, k := range keys {
		if arr, ok := m[k].([]any); ok {
			out := make([]map[string]any, 0, len(arr))
			for _, x := range arr {
				if mm, ok := x.(map[string]any); ok {
					out = append(out, mm)
				}
			}
			return out
		}
	}
	return nil
}

func id(m map[string]any) int64 { f, _ := m["id"].(float64); return int64(f) }

// checkLocal refuses a server that is not on this machine: seed writes data.
func checkLocal() {
	u, err := url.Parse(base)
	must(err)
	host := u.Hostname()
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		must(fmt.Errorf("-base %q: only a server on this machine (localhost, 127.0.0.1, ::1)", base))
	}
}

func login() {
	checkLocal()
	jar, err := cookiejar.New(nil)
	must(err)
	client = &http.Client{Jar: jar, Timeout: 60 * time.Second}
	ok("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 990000001, "firstName": "Ota"})
}

func household() int64 {
	m := ok("GET", "/api/v1/households", nil)
	if hs := items(m, "households", "items"); len(hs) > 0 {
		return id(hs[0])
	}
	return 0
}

func seed(years int) {
	login()
	hh := household()
	if hh == 0 {
		h := ok("POST", "/api/v1/households", map[string]any{"name": "Perf oila", "displayName": "Ota", "baseCurrency": "UZS", "timezone": "Asia/Tashkent"})
		hh = id(h)
	}
	p := "/api/v1/households/" + strconv.FormatInt(hh, 10)
	if len(items(ok("GET", p, nil), "members", "items")) < 2 {
		ok("POST", p+"/members", map[string]any{"displayName": "Ona", "role": "adult"})
	}
	for _, a := range []map[string]any{
		{"name": "Humo karta", "type": "card"}, {"name": "Uzcard", "type": "card"},
		{"name": "Jamgʻarma", "type": "deposit"}, {"name": "Dollar", "type": "cash", "currency": "USD"},
	} {
		if len(items(ok("GET", p+"/accounts", nil), "accounts", "items")) >= 6 {
			break
		}
		ok("POST", p+"/accounts", a)
	}
	accs := items(ok("GET", p+"/accounts", nil), "accounts", "items")
	cats := items(ok("GET", p+"/categories", nil), "categories", "items")
	var uzs, usd []int64
	for _, a := range accs {
		if a["currency"] == "USD" {
			usd = append(usd, id(a))
		} else if a["type"] != "deposit" {
			uzs = append(uzs, id(a))
		}
	}
	var exp, inc []int64
	for _, c := range cats {
		if c["archived"] == true {
			continue
		}
		if c["kind"] == "expense" {
			exp = append(exp, id(c))
		} else {
			inc = append(inc, id(c))
		}
	}
	var mids []int64
	for _, m := range items(ok("GET", p, nil), "members", "items") {
		mids = append(mids, id(m))
	}
	fmt.Printf("household %d: %d UZS accounts, %d USD, %d expense categories, %d income, %d members\n", hh, len(uzs), len(usd), len(exp), len(inc), len(mids))

	type job map[string]any
	jobs := make(chan job, 256)
	var done, failed atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				st, b := call("POST", p+"/transactions", j)
				if st >= 300 {
					if failed.Add(1) < 5 {
						fmt.Fprintf(os.Stderr, "transaction: %d %s\n", st, b)
					}
					continue
				}
				done.Add(1)
			}
		}()
	}
	start := time.Now()
	end := time.Now().In(tz).AddDate(0, 0, -1)
	day := end.AddDate(-years, 0, 0)
	notes := []string{"bozor", "non va sut", "taksi", "dorixona", "kiyim", "benzin", "internet", "tushlik", "sovgʻa", "kommunal", ""}
	r := rand.New(rand.NewPCG(1, 2))
	for ; !day.After(end); day = day.AddDate(0, 0, 1) {
		at := func() string {
			return time.Date(day.Year(), day.Month(), day.Day(), 8+r.IntN(13), r.IntN(60), 0, 0, tz).Format(time.RFC3339)
		}
		// Per day: 8–16 expenses, an income on the 5th and the 20th, a transfer every third day and
		// a dollar expense every tenth.
		for i := 0; i < 8+r.IntN(9); i++ {
			jobs <- job{"type": "expense", "amountMinor": int64(5_000+r.IntN(495_000)) * 100, "accountId": uzs[r.IntN(len(uzs))],
				"categoryId": exp[r.IntN(len(exp))], "memberId": mids[r.IntN(len(mids))], "occurredAt": at(), "note": notes[r.IntN(len(notes))]}
		}
		if day.Day() == 5 || day.Day() == 20 {
			jobs <- job{"type": "income", "amountMinor": int64(6_000_000+r.IntN(4_000_000)) * 100, "accountId": uzs[0], "categoryId": inc[0], "occurredAt": at()}
		}
		if r.IntN(3) == 0 {
			jobs <- job{"type": "transfer", "amountMinor": int64(100_000+r.IntN(900_000)) * 100, "accountId": uzs[1%len(uzs)], "toAccountId": uzs[0], "occurredAt": at()}
		}
		if len(usd) > 0 && r.IntN(10) == 0 {
			jobs <- job{"type": "expense", "amountMinor": int64(5+r.IntN(200)) * 100, "accountId": usd[0], "categoryId": exp[r.IntN(len(exp))], "occurredAt": at()}
		}
	}
	close(jobs)
	wg.Wait()
	took := time.Since(start)
	fmt.Printf("transactions: %d written, %d failed, %s (%.0f/s)\n", done.Load(), failed.Load(), took.Round(time.Second), float64(done.Load())/took.Seconds())
	// An overall budget and five category budgets (a second seed finds them in place).
	if len(items(ok("GET", p+"/budgets", nil), "budgets", "items")) == 0 {
		ok("POST", p+"/budgets", map[string]any{"currency": "UZS", "amountMinor": int64(15_000_000) * 100})
		for _, c := range exp[:min(5, len(exp))] {
			ok("POST", p+"/budgets", map[string]any{"categoryId": c, "currency": "UZS", "amountMinor": int64(2_000_000) * 100})
		}
	}
}

// percentile returns the q-th percentile (nearest rank) of sorted durations.
func percentile(ds []time.Duration, q int) time.Duration {
	return ds[max(0, (len(ds)*q+99)/100-1)]
}

func bench(n int) {
	login()
	hh := household()
	if hh == 0 {
		must(fmt.Errorf("no household: run seed first"))
	}
	p := "/api/v1/households/" + strconv.FormatInt(hh, 10)
	now := time.Now().In(tz)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, tz)
	q := func(t time.Time) string { return url.QueryEscape(t.Format(time.RFC3339)) }
	from, to := q(monthStart), q(monthStart.AddDate(0, 1, 0))
	yearFrom := q(monthStart.AddDate(-1, 0, 0))
	var food int64
	for _, c := range items(ok("GET", p+"/categories", nil), "categories", "items") {
		if c["systemKey"] == "food" {
			food = id(c)
		}
	}
	acc := id(items(ok("GET", p+"/accounts", nil), "accounts", "items")[0])
	m12 := monthStart.AddDate(0, -11, 0).Format("2006-01")
	paths := []struct{ name, path string }{
		{"me", "/api/v1/me"},
		{"household", p},
		{"accounts", p + "/accounts"},
		{"categories", p + "/categories"},
		{"history page", p + "/transactions"},
		{"history type", p + "/transactions?type=expense"},
		{"history category", p + "/transactions?categoryId=" + strconv.FormatInt(food, 10)},
		{"history account", p + "/transactions?accountId=" + strconv.FormatInt(acc, 10)},
		{"history month", p + "/transactions?from=" + from + "&to=" + to},
		{"history search", p + "/transactions?q=dorixona"},
		{"summary month", p + "/summary?from=" + from + "&to=" + to},
		{"summary year", p + "/summary?from=" + yearFrom + "&to=" + to},
		{"monthly 12", p + "/analytics/monthly?from=" + m12 + "&to=" + now.Format("2006-01")},
		{"breakdown cat", p + "/analytics/breakdown?by=category&from=" + from + "&to=" + to},
		{"breakdown day", p + "/analytics/breakdown?by=day&from=" + from + "&to=" + to},
		{"breakdown member yr", p + "/analytics/breakdown?by=member&from=" + yearFrom + "&to=" + to},
		{"budgets", p + "/budgets"},
		{"debts", p + "/debts"},
		{"goals", p + "/goals"},
		{"utility services", p + "/utility-services"},
		{"pocket money", p + "/pocket-money"},
		{"circles overview", "/api/v1/circles/overview"},
		{"export csv year", p + "/export/transactions.csv?from=" + yearFrom + "&to=" + to},
		{"export xlsx year", p + "/export/transactions.xlsx?from=" + yearFrom + "&to=" + to},
	}
	fmt.Printf("%-20s %6s %8s %8s %8s %9s\n", "endpoint", "status", "p50", "p95", "max", "bytes")
	round := func(d time.Duration) time.Duration { return d.Round(100 * time.Microsecond) }
	for _, e := range paths {
		k := n
		if strings.HasPrefix(e.name, "export") {
			k = max(1, n/10) // a year of rows each: fewer runs, and the 50 ms budget does not apply
		}
		for i := 0; i < 3; i++ { // warm-up
			call("GET", e.path, nil)
		}
		ds := make([]time.Duration, 0, k)
		var status, size int
		for i := 0; i < k; i++ {
			t := time.Now()
			st, b := call("GET", e.path, nil)
			ds = append(ds, time.Since(t))
			status, size = st, len(b)
		}
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		mark := ""
		if percentile(ds, 95) > 50*time.Millisecond && !strings.HasPrefix(e.name, "export") {
			mark = "  <-- p95 > 50 ms"
		}
		fmt.Printf("%-20s %6d %8s %8s %8s %9d%s\n", e.name, status, round(percentile(ds, 50)), round(percentile(ds, 95)), round(ds[len(ds)-1]), size, mark)
	}
	// Concurrency: 8 clients at once on the history page and the month summary.
	for _, e := range []struct{ name, path string }{{"history page x8", p + "/transactions"}, {"summary month x8", p + "/summary?from=" + from + "&to=" + to}} {
		var mu sync.Mutex
		var ds []time.Duration
		var wg sync.WaitGroup
		for w := 0; w < 8; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < max(1, n/2); i++ {
					t := time.Now()
					call("GET", e.path, nil)
					d := time.Since(t)
					mu.Lock()
					ds = append(ds, d)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		fmt.Printf("%-20s %6s %8s %8s %8s\n", e.name, "", round(percentile(ds, 50)), round(percentile(ds, 95)), round(ds[len(ds)-1]))
	}
}

func main() {
	if len(os.Args) < 2 || (os.Args[1] != "seed" && os.Args[1] != "bench") {
		fmt.Fprintln(os.Stderr, "usage: loadtest seed|bench [-base URL] [-years N] [-n N]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	fs.StringVar(&base, "base", "http://127.0.0.1:18090", "server address (this machine only)")
	years := fs.Int("years", 3, "seed: years of history")
	n := fs.Int("n", 100, "bench: requests per endpoint")
	must(fs.Parse(os.Args[2:]))
	base = strings.TrimRight(base, "/")
	if os.Args[1] == "seed" {
		seed(*years)
	} else {
		bench(*n)
	}
}
