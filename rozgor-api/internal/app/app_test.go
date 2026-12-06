package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "app")) }

type fakeBot string

func (f fakeBot) Username() string { return string(f) }

func newServer(t *testing.T, env map[string]string, bot auth.BotInfo) (*httptest.Server, *App, *store.Store) {
	t.Helper()
	st := testdb.Store(t)
	cfg, err := config.Load(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	a := New(Deps{
		Config: cfg, Store: st, Version: "test",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Bot: bot,
		Receipts: testReceipts,
	})
	srv := httptest.NewServer(a.Handler)
	t.Cleanup(srv.Close)
	return srv, a, st
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func newClient(t *testing.T, srv *httptest.Server) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: srv.URL, http: &http.Client{Jar: jar}}
}

type resp struct {
	status int
	header http.Header
	body   map[string]any
	raw    string
}

func (c *client) do(method, path string, body any, hdr map[string]string) resp {
	c.t.Helper()
	var rd io.Reader
	if s, ok := body.(string); ok {
		rd = strings.NewReader(s)
	} else if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	r := resp{status: res.StatusCode, header: res.Header, raw: string(raw)}
	_ = json.Unmarshal(raw, &r.body)
	return r
}

func (r resp) errCode() string {
	e, _ := r.body["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func expect(t *testing.T, what string, r resp, status int, code string) {
	t.Helper()
	if r.status != status || (code != "" && r.errCode() != code) {
		t.Fatalf("%s: got %d %s, want %d %s", what, r.status, r.raw, status, code)
	}
}

// expectArchivedField: 422 archived naming the archived thing in
// details.fields ({field: "archived"}).
func expectArchivedField(t *testing.T, what string, r resp, field string) {
	t.Helper()
	expect(t, what, r, 422, httpx.CodeArchived)
	e, _ := r.body["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	f, _ := d["fields"].(map[string]any)
	if len(f) != 1 || f[field] != "archived" {
		t.Fatalf("%s: details %s, want fields.%s = archived", what, r.raw, field)
	}
}

// expectField: 422 validation_failed with details.fields[field] = reason.
func expectField(t *testing.T, what string, r resp, field, reason string) {
	t.Helper()
	expect(t, what, r, 422, "validation_failed")
	e, _ := r.body["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	f, _ := d["fields"].(map[string]any)
	if f[field] != reason {
		t.Fatalf("%s: details %s, want fields.%s = %s", what, r.raw, field, reason)
	}
}

var devEnv = map[string]string{"APP_ENV": "development", "AUTH_DEV_LOGIN": "true"}

func TestEndToEnd(t *testing.T) {
	srv, _, _ := newServer(t, devEnv, nil)
	a := newClient(t, srv)
	b := newClient(t, srv)
	anon := newClient(t, srv)

	r := anon.do("GET", "/api/v1/config", nil, nil)
	expect(t, "config", r, 200, "")
	if r.body["botUsername"] != nil || r.body["devLogin"] != true || r.body["version"] != "test" {
		t.Fatalf("config body: %s", r.raw)
	}
	if !strings.Contains(r.header.Get("Content-Security-Policy"), "frame-ancestors 'self' https://web.telegram.org") {
		t.Fatalf("CSP missing: %v", r.header)
	}
	expect(t, "healthz", anon.do("GET", "/healthz", nil, nil), 200, "")

	expect(t, "me unauthenticated", anon.do("GET", "/api/v1/me", nil, nil), 401, httpx.CodeUnauthorized)
	expect(t, "households unauthenticated", anon.do("GET", "/api/v1/households", nil, nil), 401, httpx.CodeUnauthorized)
	expect(t, "bogus bearer", anon.do("GET", "/api/v1/me", nil, map[string]string{"Authorization": "Bearer nope"}), 401, httpx.CodeUnauthorized)

	expect(t, "telegram not configured", anon.do("POST", "/api/v1/auth/telegram", map[string]any{"initData": "x"}, nil), 503, httpx.CodeTelegramNotConfigured)
	expect(t, "login link not configured", anon.do("POST", "/api/v1/auth/login-links", nil, nil), 503, httpx.CodeTelegramNotConfigured)
	expect(t, "dev login invalid", anon.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 0, "firstName": ""}, nil), 422, httpx.CodeValidationFailed)

	r = a.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550001, "firstName": "Aziza"}, nil)
	expect(t, "dev login A", r, 200, "")
	sc := r.header.Get("Set-Cookie")
	if !strings.Contains(sc, auth.CookieName+"=") || !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Lax") || strings.Contains(sc, "Secure") {
		t.Fatalf("cookie attributes: %s", sc)
	}
	expect(t, "dev login B", b.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550002, "firstName": "Bobur"}, nil), 200, "")

	r = a.do("GET", "/api/v1/me", nil, nil)
	expect(t, "me", r, 200, "")
	if u := r.body["user"].(map[string]any); u["firstName"] != "Aziza" || u["locale"] != "uz" || u["timezone"] != "Asia/Tashkent" {
		t.Fatalf("me user: %s", r.raw)
	}
	if h := r.body["households"].([]any); len(h) != 0 {
		t.Fatalf("me households: %s", r.raw)
	}

	expect(t, "create empty name", a.do("POST", "/api/v1/households", map[string]any{"name": "  "}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "create bad currency", a.do("POST", "/api/v1/households", map[string]any{"name": "Uy", "baseCurrency": "usd"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "create bad tz", a.do("POST", "/api/v1/households", map[string]any{"name": "Uy", "timezone": "Mars/Base"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "create unknown field", a.do("POST", "/api/v1/households", map[string]any{"name": "Uy", "evil": 1}, nil), 400, httpx.CodeBadRequest)
	expect(t, "create malformed", a.do("POST", "/api/v1/households", `{"name":`, nil), 400, httpx.CodeBadRequest)

	r = a.do("POST", "/api/v1/households", map[string]any{"name": " Bizning uy ", "baseCurrency": "USD"}, nil)
	expect(t, "create", r, 201, "")
	homeA := int64(r.body["id"].(float64))
	members := r.body["members"].([]any)
	m0 := members[0].(map[string]any)
	if r.body["name"] != "Bizning uy" || r.body["myRole"] != "owner" || r.body["memberCount"] != float64(1) ||
		len(members) != 1 || m0["isMe"] != true || m0["displayName"] != "Aziza" || m0["isVirtual"] != false {
		t.Fatalf("create body: %s", r.raw)
	}

	r = a.do("GET", "/api/v1/households", nil, nil)
	expect(t, "list", r, 200, "")
	if items := r.body["items"].([]any); len(items) != 1 {
		t.Fatalf("list: %s", r.raw)
	}
	expect(t, "get", a.do("GET", "/api/v1/households/"+strconv.FormatInt(homeA, 10), nil, nil), 200, "")

	r = b.do("POST", "/api/v1/households", map[string]any{"name": "B uy", "displayName": "Bobur aka"}, nil)
	expect(t, "create B", r, 201, "")
	homeB := int64(r.body["id"].(float64))

	expect(t, "B gets A's household", b.do("GET", "/api/v1/households/"+strconv.FormatInt(homeA, 10), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "A gets B's household", a.do("GET", "/api/v1/households/"+strconv.FormatInt(homeB, 10), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "non-numeric id", a.do("GET", "/api/v1/households/abc", nil, nil), 404, httpx.CodeNotFound)
	if r = b.do("GET", "/api/v1/households", nil, nil); len(r.body["items"].([]any)) != 1 {
		t.Fatalf("B list: %s", r.raw)
	}

	// Cross-origin cookie POST is rejected; same-origin and Bearer are fine.
	cross := map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}
	expect(t, "cross-origin cookie POST", a.do("POST", "/api/v1/households", map[string]any{"name": "CSRF"}, cross), 403, httpx.CodeForbidden)
	expect(t, "same-origin POST", a.do("PATCH", "/api/v1/me", map[string]any{"locale": "ru"}, map[string]string{"Sec-Fetch-Site": "same-origin"}), 200, "")
	expect(t, "trusted PUBLIC_BASE_URL origin", a.do("PATCH", "/api/v1/me", map[string]any{"timezone": "Europe/Moscow"},
		map[string]string{"Origin": "http://localhost:5173", "Sec-Fetch-Site": "same-site"}), 200, "")
	expect(t, "patch me empty", a.do("PATCH", "/api/v1/me", map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "patch me bad locale", a.do("PATCH", "/api/v1/me", map[string]any{"locale": "en"}, nil), 422, httpx.CodeValidationFailed)

	// The language is the user's own: it sticks (GET /me) and is nobody else's.
	for _, locale := range []string{"uz-Cyrl", "ru", "uz"} {
		r = a.do("PATCH", "/api/v1/me", map[string]any{"locale": locale}, nil)
		if r.status != 200 || r.body["locale"] != locale {
			t.Fatalf("patch locale %s: %d %s", locale, r.status, r.raw)
		}
		if me := a.do("GET", "/api/v1/me", nil, nil); me.body["user"].(map[string]any)["locale"] != locale {
			t.Fatalf("GET /me after %s: %s", locale, me.raw)
		}
	}
	a.do("PATCH", "/api/v1/me", map[string]any{"locale": "ru"}, nil)
	if me := b.do("GET", "/api/v1/me", nil, nil); me.body["user"].(map[string]any)["locale"] != "uz" {
		t.Fatalf("B's locale changed: %s", me.raw)
	}
	a.do("PATCH", "/api/v1/me", map[string]any{"locale": "uz"}, nil)

	// Household limit: A has 1, may create 9 more, the 11th is 409.
	for i := 2; i <= 10; i++ {
		expect(t, "create #"+strconv.Itoa(i), a.do("POST", "/api/v1/households", map[string]any{"name": "Uy " + strconv.Itoa(i)}, nil), 201, "")
	}
	expect(t, "household limit", a.do("POST", "/api/v1/households", map[string]any{"name": "Uy 11"}, nil), 409, httpx.CodeHouseholdLimit)

	// Routing: JSON 404s for API-ish paths, SPA fallback elsewhere.
	expect(t, "unknown api path", anon.do("GET", "/api/v1/nope", nil, nil), 404, httpx.CodeNotFound)
	expect(t, "unknown tg path", anon.do("GET", "/tg/nope", nil, nil), 404, httpx.CodeNotFound)
	expect(t, "webhook disabled", anon.do("POST", "/tg/webhook", "{}", nil), 404, httpx.CodeNotFound)
	r = anon.do("GET", "/households/42", nil, nil)
	if r.status != 200 || !strings.HasPrefix(r.header.Get("Content-Type"), "text/html") || r.header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("spa fallback: %d %v", r.status, r.header)
	}

	r = a.do("POST", "/api/v1/auth/logout", nil, nil)
	expect(t, "logout", r, 204, "")
	expect(t, "me after logout", a.do("GET", "/api/v1/me", nil, nil), 401, httpx.CodeUnauthorized)
	expect(t, "logout again", a.do("POST", "/api/v1/auth/logout", nil, nil), 401, httpx.CodeUnauthorized)
}

func TestBearerAndBlocked(t *testing.T) {
	srv, a, st := newServer(t, devEnv, nil)
	c := newClient(t, srv)
	r := c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550101, "firstName": "Bearer"}, nil)
	expect(t, "dev login", r, 200, "")
	userID := int64(r.body["user"].(map[string]any)["id"].(float64))

	var token string
	if err := st.WithSystem(context.Background(), func(tx *store.Tx) error {
		var err error
		token, _, err = a.Sessions.Create(context.Background(), tx, userID, auth.KindMiniApp, "", netip.Addr{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	bare := &client{t: t, base: srv.URL, http: http.DefaultClient}
	bearer := map[string]string{"Authorization": "Bearer " + token, "Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}
	expect(t, "bearer is exempt from CSRF", bare.do("POST", "/api/v1/households", map[string]any{"name": "Mini"}, bearer), 201, "")

	if _, err := st.Pool.Exec(context.Background(), "UPDATE users SET blocked_at = now() WHERE id = $1", userID); err != nil {
		t.Fatal(err)
	}
	expect(t, "blocked", bare.do("GET", "/api/v1/me", nil, map[string]string{"Authorization": "Bearer " + token}), 403, httpx.CodeUserBlocked)
	expect(t, "blocked dev login", c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550101, "firstName": "Bearer"}, nil), 403, httpx.CodeUserBlocked)
}

func TestDevLoginDisabled(t *testing.T) {
	for _, env := range []map[string]string{
		{"APP_ENV": "development"},
		{"APP_ENV": "production", "AUTH_DEV_LOGIN": "true", "PUBLIC_BASE_URL": "https://rozgor.example"},
	} {
		srv, _, _ := newServer(t, env, nil)
		c := newClient(t, srv)
		expect(t, "dev login off", c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 1, "firstName": "X"}, nil), 404, httpx.CodeNotFound)
		if r := c.do("GET", "/api/v1/config", nil, nil); r.body["devLogin"] != false {
			t.Fatalf("config devLogin: %s", r.raw)
		}
	}
}

const testBotToken = "424242:e2e-token"

func signInitData(fields map[string]string, token string) string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	v := url.Values{}
	for i, k := range keys {
		pairs[i] = k + "=" + fields[k]
		v.Set(k, fields[k])
	}
	v.Set("hash", hex.EncodeToString(auth.InitDataHash(strings.Join(pairs, "\n"), token)))
	return v.Encode()
}

func TestTelegramAuthAndLoginLink(t *testing.T) {
	env := map[string]string{"APP_ENV": "development", "TELEGRAM_BOT_TOKEN": testBotToken, "TELEGRAM_MODE": "off"}
	srv, a, _ := newServer(t, env, fakeBot("rozgor_test_bot"))
	c := newClient(t, srv)

	r := c.do("GET", "/api/v1/config", nil, nil)
	if r.body["botUsername"] != "rozgor_test_bot" {
		t.Fatalf("config: %s", r.raw)
	}

	initData := signInitData(map[string]string{
		"auth_date": strconv.FormatInt(time.Now().Unix(), 10),
		"user":      `{"id":5550201,"first_name":"Mini","username":"mini_user"}`,
	}, testBotToken)
	expect(t, "bad initData", c.do("POST", "/api/v1/auth/telegram", map[string]any{"initData": initData + "0"}, nil), 401, httpx.CodeInvalidInitData)
	r = c.do("POST", "/api/v1/auth/telegram", map[string]any{"initData": initData}, nil)
	expect(t, "telegram auth", r, 200, "")
	if r.header.Get("Set-Cookie") != "" {
		t.Fatal("Mini App auth must not set a cookie")
	}
	token, _ := r.body["token"].(string)
	bare := &client{t: t, base: srv.URL, http: http.DefaultClient}
	r = bare.do("GET", "/api/v1/me", nil, map[string]string{"Authorization": "Bearer " + token})
	expect(t, "me via bearer", r, 200, "")
	if u := r.body["user"].(map[string]any); u["username"] != "mini_user" {
		t.Fatalf("me: %s", r.raw)
	}

	// Browser login via the bot.
	r = c.do("POST", "/api/v1/auth/login-links", nil, nil)
	expect(t, "create login link", r, 201, "")
	deepLink, _ := r.body["deepLink"].(string)
	pollToken, _ := r.body["pollToken"].(string)
	matchCode, _ := r.body["matchCode"].(string)
	if !auth.ValidMatchCode(matchCode) {
		t.Fatalf("matchCode: %s", r.raw)
	}
	if !strings.HasPrefix(deepLink, "https://t.me/rozgor_test_bot?start=login_") || pollToken == "" || r.body["pollIntervalMs"] != float64(2000) {
		t.Fatalf("login link: %s", r.raw)
	}
	code := strings.TrimPrefix(deepLink, "https://t.me/rozgor_test_bot?start=login_")

	expect(t, "poll pending", c.do("POST", "/api/v1/auth/login-links/poll", map[string]any{"pollToken": pollToken}, nil), 200, "")
	if _, err := a.LoginLinks.Approve(context.Background(), code, matchCode, auth.TelegramUser{ID: 5550202, FirstName: "Brauzer"}); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", "/api/v1/auth/login-links/poll", map[string]any{"pollToken": pollToken}, nil)
	if r.status != 200 || r.body["status"] != "approved" || !strings.Contains(r.header.Get("Set-Cookie"), auth.CookieName) {
		t.Fatalf("poll approved: %d %s", r.status, r.raw)
	}
	r = c.do("POST", "/api/v1/auth/login-links/poll", map[string]any{"pollToken": pollToken}, nil)
	if r.body["status"] != "expired" || r.header.Get("Set-Cookie") != "" {
		t.Fatalf("poll after approval: %s", r.raw)
	}
	r = c.do("GET", "/api/v1/me", nil, nil)
	if r.status != 200 || r.body["user"].(map[string]any)["firstName"] != "Brauzer" {
		t.Fatalf("me via cookie after bot login: %s", r.raw)
	}
	expect(t, "poll without token", c.do("POST", "/api/v1/auth/login-links/poll", map[string]any{}, nil), 422, httpx.CodeValidationFailed)
}

func TestAuthRateLimit(t *testing.T) {
	srv, _, _ := newServer(t, devEnv, nil)
	c := newClient(t, srv)
	var last resp
	for range 12 {
		last = c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550301, "firstName": "R"}, nil)
	}
	expect(t, "rate limited", last, 429, httpx.CodeRateLimited)
	if last.header.Get("Retry-After") == "" {
		t.Fatal("Retry-After missing")
	}
	// Non-auth endpoints are not limited.
	expect(t, "config not limited", c.do("GET", "/api/v1/config", nil, nil), 200, "")
}

func TestHousekeeping(t *testing.T) {
	_, _, st := newServer(t, devEnv, nil)
	ctx := context.Background()
	var uid int64
	if err := st.Pool.QueryRow(ctx, "INSERT INTO users (telegram_id, first_name) VALUES (5550401, 'H') RETURNING id").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `INSERT INTO sessions (user_id, token_hash, kind, expires_at, revoked_at) VALUES
		($1, '\xa1', 'dev', now() - interval '8 days', NULL),
		($1, '\xa2', 'dev', now() + interval '1 day', now() - interval '8 days'),
		($1, '\xa3', 'dev', now() - interval '1 day', NULL),
		($1, '\xa4', 'dev', now() + interval '1 day', NULL)`, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `INSERT INTO login_requests (code_hash, poll_hash, match_code, expires_at) VALUES
		('\xb1', '\xc1', '11', now() - interval '1 minute'), ('\xb2', '\xc2', '22', now() + interval '1 minute')`); err != nil {
		t.Fatal(err)
	}
	sessions, logins, err := Housekeep(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	if sessions < 2 || logins < 1 {
		t.Fatalf("deleted sessions=%d logins=%d", sessions, logins)
	}
	var left int
	_ = st.Pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE user_id = $1", uid).Scan(&left)
	if left != 2 {
		t.Fatalf("sessions left for user: %d, want 2", left)
	}
}

func TestControlCharactersAre422(t *testing.T) {
	srv, _, _ := newServer(t, devEnv, nil)
	c := newClient(t, srv)
	expect(t, "dev login NUL", c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550501, "firstName": "A\x00"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "dev login", c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550501, "firstName": "Ctl"}, nil), 200, "")

	for name, body := range map[string]map[string]any{
		"name NUL":        {"name": "Uy\x00"},
		"name newline":    {"name": "Uy\nikki"},
		"displayName BEL": {"name": "Uy", "displayName": "\aOta"},
		"displayName NUL": {"name": "Uy", "displayName": "Ota\x00"},
		"timezone NUL":    {"name": "Uy", "timezone": "Asia/Tashkent\x00"},
		"name C1 control": {"name": "Uy\u0085"},
	} {
		r := c.do("POST", "/api/v1/households", body, nil)
		expect(t, name, r, 422, httpx.CodeValidationFailed)
	}
	expect(t, "patch tz NUL", c.do("PATCH", "/api/v1/me", map[string]any{"timezone": "Asia/Tashkent\x00"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "valid still works", c.do("POST", "/api/v1/households", map[string]any{"name": "Roʻzgʻor uyi"}, nil), 201, "")
}

func TestAuthLimitsAreSplit(t *testing.T) {
	env := map[string]string{"APP_ENV": "development", "AUTH_DEV_LOGIN": "true", "TELEGRAM_BOT_TOKEN": testBotToken, "TELEGRAM_MODE": "off"}
	srv, _, _ := newServer(t, env, fakeBot("rozgor_test_bot"))
	c := newClient(t, srv)

	// Login-link creation: burst 5.
	for i := range 5 {
		expect(t, "create link "+strconv.Itoa(i), c.do("POST", "/api/v1/auth/login-links", nil, nil), 201, "")
	}
	expect(t, "create link over limit", c.do("POST", "/api/v1/auth/login-links", nil, nil), 429, httpx.CodeRateLimited)

	// Mini App sign-in has its own, larger bucket (burst 40) and is unaffected.
	for i := range 40 {
		r := c.do("POST", "/api/v1/auth/telegram", map[string]any{"initData": "x"}, nil)
		expect(t, "telegram "+strconv.Itoa(i), r, 401, httpx.CodeInvalidInitData)
	}
	expect(t, "telegram over limit", c.do("POST", "/api/v1/auth/telegram", map[string]any{"initData": "x"}, nil), 429, httpx.CodeRateLimited)

	// Dev login / logout bucket is separate again.
	expect(t, "dev login unaffected", c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": 5550601, "firstName": "L"}, nil), 200, "")
}
