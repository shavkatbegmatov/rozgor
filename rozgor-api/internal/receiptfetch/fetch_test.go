package receiptfetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// Every test talks to httptest servers only: no external network.

// A SYNTHETIC answer in the tax system's shape (see smartentry/receiptpage.go).
const answer = `{"data":{"terminalId":"ZZ000000000001","paymentNo":"123","paymentDate":"14.11.2026 12:15:40",` +
	`"cashTotal":0.0,"cardTotal":5990.0,"vatTotal":641.79,"isRefund":0,"paymentDetails":[` +
	`{"name":"Ichimlik SINOV","barcode":"4780000000001","productCode":"02202002001010003","vatPercent":12,` +
	`"packageName":"dona","price":5990,"vat":641.79,"amount":1,"discount":0,"other":0}],` +
	`"extraInfo":{"companyName":"SINOV SAVDO"}},"message":"Successfully","status":200,"success":true}`

func receipt(t *testing.T, ref string) smartentry.Receipt {
	t.Helper()
	r, ok := smartentry.ParseRef(ref)
	if !ok {
		t.Fatalf("bad ref %q", ref)
	}
	return r
}

var plain = "ZZ000000000001:123:20261114121540:100200300400"

// logBuf captures what the fetcher logs.
type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newFetcher(t *testing.T, srv *httptest.Server, path string, o Options) (*Fetcher, *logBuf) {
	t.Helper()
	logs := &logBuf{}
	o.Client = srv.Client()
	o.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if o.AllBurst == 0 { // tests of other limits: the process-wide bucket out of the way
		o.AllBurst, o.AllPerMinute = 1000, 1000
	}
	f, err := New(srv.URL+path, o)
	if err != nil {
		t.Fatal(err)
	}
	return f, logs
}

// noSecrets fails when the logs or the error carry the receipt or the answer.
func noSecrets(t *testing.T, what string, logs *logBuf, err error) {
	t.Helper()
	text := logs.String()
	if err != nil {
		text += err.Error()
	}
	for _, s := range []string{"ZZ000000000001", "100200300400", "20261114121540", "SINOV", "MAXFIY", "paymentNo", "api/payment"} {
		if strings.Contains(text, s) {
			t.Fatalf("%s: %q leaked into %q", what, s, text)
		}
	}
}

func TestDisabled(t *testing.T) {
	f, err := New("", Options{})
	if f != nil || err != nil || f.Enabled() || f.Host() != "" {
		t.Fatalf("empty URL: %v %v", f, err)
	}
	if _, err := f.Fetch(context.Background(), 1, receipt(t, plain)); !errors.Is(err, ErrDisabled) {
		t.Fatalf("nil fetcher: %v", err)
	}
}

func TestCheckURL(t *testing.T) {
	for _, u := range []string{"https://new-ofd.soliq.uz/api/payment", "https://127.0.0.1:8443/x"} {
		if _, err := CheckURL(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range []string{"http://new-ofd.soliq.uz/api/payment", "https://u:p@new-ofd.soliq.uz/api/payment",
		"https://new-ofd.soliq.uz/api/payment?x=1", "https://new-ofd.soliq.uz/api/payment?", "https://new-ofd.soliq.uz/api#x",
		"new-ofd.soliq.uz/api/payment", "https:///api", "https://new-ofd.soliq.uz/a b", "ftp://x/y"} {
		if _, err := CheckURL(u); err == nil {
			t.Errorf("%s accepted", u)
		}
		if f, err := New(u, Options{}); err == nil || f != nil {
			t.Errorf("New(%s) accepted", u)
		}
	}
}

func TestFetch(t *testing.T) {
	var got struct {
		method, path, accept, ctype, ua, cookie string
		body                                    map[string]string
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.method, got.path, got.accept, got.ctype, got.ua, got.cookie = r.Method, r.URL.Path, r.Header.Get("Accept"),
			r.Header.Get("Content-Type"), r.Header.Get("User-Agent"), r.Header.Get("Cookie")
		_ = json.NewDecoder(r.Body).Decode(&got.body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	f, logs := newFetcher(t, srv, "/api/payment", Options{})
	if !f.Enabled() || f.Host() != strings.TrimPrefix(srv.URL, "https://") {
		t.Fatalf("host %q", f.Host())
	}
	p, err := f.Fetch(context.Background(), 1, receipt(t, plain))
	if err != nil {
		t.Fatal(err)
	}
	if p.TotalMinor != 599_000 || p.Merchant != "SINOV SAVDO" || len(p.Items) != 1 || p.Items[0].ProductCode != "02202002001010003" {
		t.Fatalf("page %+v", p)
	}
	want := map[string]string{"terminalId": "ZZ000000000001", "paymentNo": "123", "paymentDate": "20261114121540",
		"fiscalSign": "100200300400", "paymentType": "CHECK"}
	if got.method != "POST" || got.path != "/api/payment" || got.accept != "application/json" || got.ctype != "application/json" ||
		got.ua != "rozgor-receipt/1" || got.cookie != "" || len(got.body) != len(want) {
		t.Fatalf("request %+v", got)
	}
	for k, v := range want {
		if got.body[k] != v {
			t.Fatalf("body %s = %q, want %q", k, got.body[k], v)
		}
	}
	if logs.String() != "" {
		t.Fatalf("a success logs nothing: %s", logs)
	}

	// An /epi receipt is asked for as CHECK_EPI.
	if _, err := f.Fetch(context.Background(), 1, receipt(t, plain+":epi")); err != nil || got.body["paymentType"] != "CHECK_EPI" {
		t.Fatalf("epi: %v %v", err, got.body)
	}
}

func TestFetchAnswerErrors(t *testing.T) {
	var reply atomic.Value
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, reply.Load().(string))
	}))
	defer srv.Close()
	f, logs := newFetcher(t, srv, "/api/payment", Options{Burst: 100, PerMinute: 100})
	for _, c := range []struct {
		body string
		want error
	}{
		{`<!doctype html><html><body><div id="root"></div></body></html>`, smartentry.ErrPageUnreadable},
		{strings.Replace(answer, "ZZ000000000001", "ZZ000000000009", 1), smartentry.ErrPageMismatch},
		{strings.Replace(answer, `"isRefund":0`, `"isRefund":1`, 1), smartentry.ErrPageRefund},
		{`{"data":null,"message":"MAXFIY topilmadi","success":false}`, smartentry.ErrPageUnreadable},
	} {
		reply.Store(c.body)
		_, err := f.Fetch(context.Background(), 1, receipt(t, plain))
		if !errors.Is(err, c.want) {
			t.Fatalf("%.40s: got %v, want %v", c.body, err, c.want)
		}
		noSecrets(t, c.body[:10], logs, err)
	}
}

func TestFetchHTTPFailures(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the other host was called")
	}))
	defer other.Close()
	var mode atomic.Value
	release := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load().(string) {
		case "status":
			http.Error(w, "MAXFIY forbidden", http.StatusForbidden)
		case "redirect other host":
			http.Redirect(w, r, other.URL+"/api/payment", http.StatusTemporaryRedirect)
		case "redirect to http":
			http.Redirect(w, r, "http://"+r.Host+"/api/payment", http.StatusTemporaryRedirect)
		case "redirect loop":
			http.Redirect(w, r, "/api/payment", http.StatusTemporaryRedirect)
		case "same host redirect":
			if r.URL.Path == "/api/payment" {
				http.Redirect(w, r, "/api/v2/payment", http.StatusPermanentRedirect)
				return
			}
			_, _ = io.WriteString(w, answer)
		case "slow":
			select {
			case <-release:
			case <-r.Context().Done():
			}
		case "big":
			_, _ = io.WriteString(w, `{"data":{"x":"`+strings.Repeat("MAXFIY", 400)+`"}}`)
		case "big declared":
			w.Header().Set("Content-Length", "100000")
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	defer close(release)
	f, logs := newFetcher(t, srv, "/api/payment", Options{Timeout: 300 * time.Millisecond, MaxBody: 1024, Burst: 100, PerMinute: 100})
	for _, m := range []string{"status", "redirect other host", "redirect to http", "redirect loop", "slow", "big", "big declared"} {
		mode.Store(m)
		start := time.Now()
		_, err := f.Fetch(context.Background(), 1, receipt(t, plain))
		if !errors.Is(err, ErrUnavailable) {
			t.Fatalf("%s: %v", m, err)
		}
		if time.Since(start) > 3*time.Second {
			t.Fatalf("%s: took %v", m, time.Since(start))
		}
		noSecrets(t, m, logs, err)
	}
	for m, reason := range map[string]string{"redirect other host": "redirect refused", "slow": "timeout", "big": "too large", "status": "status 403"} {
		if !strings.Contains(logs.String(), reason) {
			t.Fatalf("%s: log lacks %q: %s", m, reason, logs)
		}
	}
	// A redirect within the configured host over https is followed.
	mode.Store("same host redirect")
	if p, err := f.Fetch(context.Background(), 1, receipt(t, plain)); err != nil || p.TotalMinor != 599_000 {
		t.Fatalf("same host: %v %+v", err, p)
	}
}

func TestFetchRateLimit(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	f, _ := newFetcher(t, srv, "/api/payment", Options{Burst: 2, PerMinute: 1, Now: clock})
	ctx := context.Background()
	for i := range 2 {
		if _, err := f.Fetch(ctx, 7, receipt(t, plain)); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	_, err := f.Fetch(ctx, 7, receipt(t, plain))
	var le *LimitError
	if !errors.As(err, &le) || le.RetryAfter < 59*time.Second || le.RetryAfter > time.Minute {
		t.Fatalf("third call: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("the refused call reached the server: %d", calls.Load())
	}
	// Another user has a bucket of their own.
	if _, err := f.Fetch(ctx, 8, receipt(t, plain)); err != nil {
		t.Fatalf("other user: %v", err)
	}
	mu.Lock()
	now = now.Add(time.Minute)
	mu.Unlock()
	if _, err := f.Fetch(ctx, 7, receipt(t, plain)); err != nil {
		t.Fatalf("after a minute: %v", err)
	}
}

func TestFetchConcurrency(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-release
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	// User 2 has a single token: being refused while the server is busy
	// must not spend it.
	f, _ := newFetcher(t, srv, "/api/payment", Options{MaxConcurrent: 1, Burst: 1, PerMinute: 1})
	done := make(chan error, 1)
	go func() {
		_, err := f.Fetch(context.Background(), 1, receipt(t, plain))
		done <- err
	}()
	<-entered
	_, err := f.Fetch(context.Background(), 2, receipt(t, plain))
	var le *LimitError
	if !errors.As(err, &le) {
		t.Fatalf("second request while one is in flight: %v", err)
	}
	if got := f.limit.tokensOf(2); got != 1 {
		t.Fatalf("the busy refusal spent user 2's token: %v left", got)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	go func() { <-entered }() // the next request enters freely
	if _, err := f.Fetch(context.Background(), 2, receipt(t, plain)); err != nil {
		t.Fatalf("user 2 after the busy moment: %v", err)
	}
}

// Many accounts together are held by the process-wide bucket; a refusal by
// it gives the user's token back.
func TestFetchProcessWideLimit(t *testing.T) {
	var calls atomic.Int64
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	f, _ := newFetcher(t, srv, "/api/payment", Options{Burst: 10, PerMinute: 10, AllBurst: 3, AllPerMinute: 60, Now: clock})
	ctx := context.Background()
	for user := int64(1); user <= 3; user++ {
		if _, err := f.Fetch(ctx, user, receipt(t, plain)); err != nil {
			t.Fatalf("user %d: %v", user, err)
		}
	}
	_, err := f.Fetch(ctx, 4, receipt(t, plain))
	var le *LimitError
	if !errors.As(err, &le) || le.RetryAfter <= 0 || le.RetryAfter > time.Second {
		t.Fatalf("a fourth account at once: %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("%d requests reached the tax system", calls.Load())
	}
	if got := f.limit.tokensOf(4); got != 10 {
		t.Fatalf("the process-wide refusal spent user 4's token: %v left", got)
	}
	mu.Lock()
	now = now.Add(time.Second)
	mu.Unlock()
	if _, err := f.Fetch(ctx, 4, receipt(t, plain)); err != nil {
		t.Fatalf("a second later: %v", err)
	}
	// The defaults: one a second on average, five at once.
	d, err := New("https://new-ofd.soliq.uz/api/payment", Options{})
	if err != nil || d.all.rate != float64(DefaultAllPerMinute)/60 || d.all.burst != DefaultAllBurst || DefaultAllPerMinute > 120 || DefaultAllBurst > 10 {
		t.Fatalf("process-wide defaults: %+v %v", d.all, err)
	}
}

// The redirect rule itself: only the configured host, only https, at most
// maxRedirects hops (dropping any of the three checks fails here).
func TestSameHostRedirect(t *testing.T) {
	req := func(raw string) *http.Request {
		r, err := http.NewRequest(http.MethodPost, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := req("https://new-ofd.soliq.uz/api/payment")
	for _, c := range []struct {
		name string
		next string
		hops int
		ok   bool
	}{
		{"same host, https", "https://new-ofd.soliq.uz/api/v2/payment", 1, true},
		{"same host, other case", "https://NEW-OFD.soliq.uz/api/payment", 2, true},
		{"same host over http", "http://new-ofd.soliq.uz/api/payment", 1, false},
		{"another host", "https://evil.example/api/payment", 1, false},
		{"a look-alike host", "https://new-ofd.soliq.uz.evil.example/api/payment", 1, false},
		{"another port", "https://new-ofd.soliq.uz:8443/api/payment", 1, false},
		{"one hop too many", "https://new-ofd.soliq.uz/api/payment", maxRedirects + 1, false},
	} {
		via := make([]*http.Request, c.hops)
		for i := range via {
			via[i] = first
		}
		err := sameHostRedirect(req(c.next), via)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
		if err != nil && !errors.Is(err, errRedirect) {
			t.Errorf("%s: not errRedirect: %v", c.name, err)
		}
	}
}

func TestLimiterBounded(t *testing.T) {
	now := time.Date(2026, 11, 17, 9, 0, 0, 0, time.UTC)
	l := newLimiter(1, 1, 2, func() time.Time { return now })
	if ok, _ := l.allow(1); !ok {
		t.Fatal("1")
	}
	if ok, _ := l.allow(2); !ok {
		t.Fatal("2")
	}
	if ok, _ := l.allow(3); ok {
		t.Fatal("a third user while full")
	}
	now = now.Add(time.Hour) // idle buckets are swept
	if ok, _ := l.allow(3); !ok {
		t.Fatal("after the sweep")
	}
}
