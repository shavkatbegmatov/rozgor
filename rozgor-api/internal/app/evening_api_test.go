package app

import (
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// The evening reminder (0020) is a setting of the user's own (User,
// updateMe): every role may set it, a child too.
func TestEveningReminderAPI(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	hourOf := func(what string, u map[string]any) any {
		t.Helper()
		v, ok := u["eveningReminderHour"]
		if !ok {
			t.Fatalf("%s: no eveningReminderHour in %v", what, u)
		}
		return v
	}
	me := func(c actor) any {
		t.Helper()
		r := c.do("GET", "/api/v1/me", nil, nil)
		expect(t, "me", r, 200, "")
		return hourOf("me", r.body["user"].(map[string]any))
	}

	// Sign-in (the dev login shares auth.NewUserJSON with the Telegram ones)
	// and getMe carry it; off by default.
	r := newClient(t, w.srv).do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": tgSeq.Add(1), "firstName": "Yangi"}, nil)
	expect(t, "dev login", r, 200, "")
	if h := hourOf("dev login", r.body["user"].(map[string]any)); h != nil {
		t.Fatalf("new user's hour: %v", h)
	}
	if h := me(o); h != nil {
		t.Fatalf("owner's hour: %v", h)
	}

	for _, h := range []any{0, 23, 21} {
		r := o.do("PATCH", "/api/v1/me", map[string]any{"eveningReminderHour": h}, nil)
		expect(t, "set hour", r, 200, "")
		if got := hourOf("updateMe", r.body); got != float64(h.(int)) {
			t.Fatalf("set %v: %s", h, r.raw)
		}
	}
	if h := me(o); h != float64(21) {
		t.Fatalf("after setting 21: %v", h)
	}
	// Other fields keep it, and it keeps them.
	if r := o.do("PATCH", "/api/v1/me", map[string]any{"locale": "ru"}, nil); r.status != 200 || r.body["eveningReminderHour"] != float64(21) {
		t.Fatalf("locale only: %s", r.raw)
	}
	r = o.do("PATCH", "/api/v1/me", map[string]any{"eveningReminderHour": nil}, nil)
	expect(t, "turn off", r, 200, "")
	if r.body["eveningReminderHour"] != nil || r.body["locale"] != "ru" {
		t.Fatalf("turn off: %s", r.raw)
	}
	if h := me(o); h != nil {
		t.Fatalf("after turning off: %v", h)
	}
	o.do("PATCH", "/api/v1/me", map[string]any{"locale": "uz"}, nil)

	// Out of range: 422; not an integer: a malformed body (400), like every
	// typed field. Nothing changes.
	o.do("PATCH", "/api/v1/me", map[string]any{"eveningReminderHour": 20}, nil)
	for _, h := range []int{-1, 24} {
		expectField(t, "out of range", o.do("PATCH", "/api/v1/me", map[string]any{"eveningReminderHour": h}, nil), "eveningReminderHour", "out_of_range")
	}
	expectField(t, "out of range beside a valid field",
		o.do("PATCH", "/api/v1/me", map[string]any{"eveningReminderHour": 99, "locale": "ru"}, nil), "eveningReminderHour", "out_of_range")
	for _, body := range []string{`{"eveningReminderHour":"21"}`, `{"eveningReminderHour":21.5}`, `{"eveningReminderHour":true}`} {
		expect(t, "not an integer "+body, o.do("PATCH", "/api/v1/me", body, nil), 400, httpx.CodeBadRequest)
	}
	if h := me(o); h != float64(20) {
		t.Fatalf("after the rejected updates: %v", h)
	}
	if r := o.do("GET", "/api/v1/me", nil, nil); r.body["user"].(map[string]any)["locale"] != "uz" {
		t.Fatalf("a rejected update changed the locale: %s", r.raw)
	}

	// Every role sets its own, a child too; nobody else's changes.
	for _, role := range []string{"adult", "proxy", "viewer", "child"} {
		c := w.roles[role]
		r := c.do("PATCH", "/api/v1/me", map[string]any{"eveningReminderHour": 19}, nil)
		expect(t, role+" sets own", r, 200, "")
		if h := me(c); h != float64(19) {
			t.Fatalf("%s: %v", role, h)
		}
	}
	if h := me(o); h != float64(20) {
		t.Fatalf("owner's hour after the others': %v", h)
	}
	if h := me(w.outsider); h != nil {
		t.Fatalf("outsider's hour: %v", h)
	}
}
