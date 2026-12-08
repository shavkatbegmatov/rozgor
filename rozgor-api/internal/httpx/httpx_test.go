package httpx

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestDecodeJSONStrict(t *testing.T) {
	type in struct {
		Name string `json:"name"`
	}
	cases := map[string]bool{ // body -> ok
		`{"name":"x"}`:            true,
		`{"name":"x","extra":1}`:  false,
		`{"name":1}`:              false,
		`{"name":"x"} {"name":2}`: false,
		`{`:                       false,
		strings.Repeat(" ", MaxBodyBytes+1) + `{}`: false,
	}
	for body, ok := range cases {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		var v in
		err := DecodeJSON(r, &v)
		if (err == nil) != ok {
			t.Errorf("%.40q: err=%v, want ok=%v", body, err, ok)
		}
		if err != nil {
			if e, isE := err.(*Error); !isE || e.Status != 400 || e.Code != CodeBadRequest {
				t.Errorf("%.40q: want 400 bad_request, got %v", body, err)
			}
		}
	}
}

// TestLargeBody: under BodyLimit a route wrapped in LargeBody reads up to its
// own limit (more or less than MaxBodyBytes), the others up to MaxBodyBytes.
func TestLargeBody(t *testing.T) {
	for _, c := range []struct {
		name  string
		limit int64 // 0: not wrapped
		n     int
		ok    bool
	}{
		{"plain, at the limit", 0, MaxBodyBytes, true},
		{"plain, over it", 0, MaxBodyBytes + 1, false},
		{"large, over the plain limit", 3 * MaxBodyBytes, 3 * MaxBodyBytes, true},
		{"large, over its own", 3 * MaxBodyBytes, 3*MaxBodyBytes + 1, false},
		{"smaller", 10, 11, false},
	} {
		var err error
		var h http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
			_, err = io.Copy(io.Discard, r.Body)
		}
		if c.limit > 0 {
			h = LargeBody(c.limit, h)
		}
		BodyLimit(h).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/", strings.NewReader(strings.Repeat("x", c.n))))
		var mbe *http.MaxBytesError
		if (err == nil) != c.ok || (err != nil && !errors.As(err, &mbe)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestWriteErrorFormat(t *testing.T) {
	w := httptest.NewRecorder()
	WriteError(w, httptest.NewRequest("GET", "/", nil), Validation(map[string]string{"name": ReasonRequired}))
	var body struct {
		Error struct {
			Code    string         `json:"code"`
			Message string         `json:"message"`
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if w.Code != 422 || body.Error.Code != CodeValidationFailed || body.Error.Message == "" ||
		body.Error.Details["fields"].(map[string]any)["name"] != ReasonRequired {
		t.Fatalf("unexpected: %d %s", w.Code, w.Body.String())
	}
	// Unknown errors are hidden behind 500 internal.
	w = httptest.NewRecorder()
	WriteError(w, httptest.NewRequest("GET", "/", nil), http.ErrBodyNotAllowed)
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"internal"`) || strings.Contains(w.Body.String(), "body not allowed") {
		t.Fatalf("internal: %d %s", w.Code, w.Body.String())
	}
}

func TestRateLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewRateLimiter(20, 10)
	l.now = func() time.Time { return now }
	ip := netip.MustParseAddr("192.0.2.1")
	for i := range 10 {
		if ok, _ := l.Allow(ip); !ok {
			t.Fatalf("burst request %d rejected", i)
		}
	}
	ok, wait := l.Allow(ip)
	if ok || wait <= 0 || wait > 3*time.Second {
		t.Fatalf("11th: ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.Allow(netip.MustParseAddr("192.0.2.2")); !ok {
		t.Fatal("other IP must have its own bucket")
	}
	now = now.Add(3 * time.Second) // 20/min = one token per 3 s
	if ok, _ := l.Allow(ip); !ok {
		t.Fatal("token must refill")
	}
	now = now.Add(time.Hour)
	l.Cleanup()
	if l.Len() != 0 {
		t.Fatalf("idle buckets not cleaned: %d", l.Len())
	}
}

func TestClientIP(t *testing.T) {
	get := func(trust bool, xff ...string) string {
		var got netip.Addr
		h := ClientIPs(trust)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = ClientIP(r) }))
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = "10.0.0.5:1234"
		for _, v := range xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
		return got.String()
	}
	if ip := get(false, "1.2.3.4"); ip != "10.0.0.5" {
		t.Errorf("untrusted XFF used: %s", ip)
	}
	if ip := get(true, "6.6.6.6, 1.2.3.4"); ip != "1.2.3.4" {
		t.Errorf("rightmost XFF: %s", ip)
	}
	if ip := get(true, "6.6.6.6", "5.5.5.5"); ip != "5.5.5.5" {
		t.Errorf("rightmost XFF across headers: %s", ip)
	}
	if ip := get(true, "garbage"); ip != "10.0.0.5" {
		t.Errorf("garbage XFF: %s", ip)
	}
	if ip := get(true); ip != "10.0.0.5" {
		t.Errorf("no XFF: %s", ip)
	}
}

func TestSecurityHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	SecurityHeaders(true)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Header().Get("Content-Security-Policy") != ContentSecurityPolicy || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
		w.Header().Get("Strict-Transport-Security") == "" || w.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("headers: %v", w.Header())
	}
}

func TestRecover(t *testing.T) {
	w := httptest.NewRecorder()
	h := Recover(discardLogger())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"internal"`) {
		t.Fatalf("recover: %d %s", w.Code, w.Body.String())
	}
}

func TestHasControl(t *testing.T) {
	for s, want := range map[string]bool{
		"Bizning uy":      false,
		"Roʻzgʻor — aʼzo": false,
		"Asia/Tashkent":   false,
		"a\x00b":          true,
		"bell\a":          true,
		"tab\t":           true,
		"new\nline":       true,
		"del\x7f":         true,
		"c1\u0085":        true,
		"bad utf8 \xff":   true,
	} {
		if got := HasControl(s); got != want {
			t.Errorf("HasControl(%q) = %v", s, got)
		}
	}
	if got := StripControl("A\x00l\ni\xff"); got != "Ali" {
		t.Errorf("StripControl: %q", got)
	}
}

func TestOrthography(t *testing.T) {
	for locale, msgs := range messages {
		for key, s := range msgs {
			for _, bad := range []string{"'", "`", "‘", "’"} {
				if strings.Contains(s, bad) {
					t.Errorf("%s/%s contains %q: %q", locale, key, bad, s)
				}
			}
		}
	}
}

// TestCSPServiceWorker (6-bosqich, PWA): the policy lets the app register its
// own worker and read its own manifest, and nothing else (no blob:, data:
// or other origins for workers).
func TestCSPServiceWorker(t *testing.T) {
	directives := map[string]string{}
	for _, d := range strings.Split(ContentSecurityPolicy, ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(d), " ")
		directives[name] = value
	}
	if directives["worker-src"] != "'self'" || directives["manifest-src"] != "'self'" {
		t.Fatalf("worker-src %q manifest-src %q", directives["worker-src"], directives["manifest-src"])
	}
	if directives["default-src"] != "'self'" || directives["connect-src"] != "'self'" ||
		directives["script-src"] != "'self' https://telegram.org" {
		t.Fatalf("other directives changed: %v", directives)
	}
}
