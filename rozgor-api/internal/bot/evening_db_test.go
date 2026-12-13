package bot

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// eveningHour is the user's stored evening reminder hour (-1: off).
func eveningHour(t *testing.T, s *smartFx, user int64) int64 {
	t.Helper()
	return dbScalar(t, s.st, "SELECT COALESCE(evening_reminder_hour, -1) FROM users WHERE id = $1", user)
}

// eveningFx is a smartFx on a clock the test moves; every evening reminder
// is turned off when it ends (the package's other tests count what
// EnqueueReminders inserts). The fixture's own entries are moved to
// 1 November: "today" starts empty.
func eveningFx(t *testing.T, start string) (*smartFx, func(string)) {
	t.Helper()
	var mu sync.Mutex
	now, _ := time.Parse(time.RFC3339, start)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	set := func(s string) {
		t.Helper()
		tm, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		now = tm
		mu.Unlock()
	}
	s := newSmartFxAt(t, clock)
	t.Cleanup(func() {
		ctx := context.Background()
		if _, err := s.st.Pool.Exec(ctx, "UPDATE users SET evening_reminder_hour = NULL WHERE evening_reminder_hour IS NOT NULL"); err != nil {
			t.Error(err)
		}
		if _, err := s.st.Pool.Exec(ctx, "DELETE FROM notifications WHERE kind = 'evening_reminder'"); err != nil {
			t.Error(err)
		}
	})
	s.moveEntries("2026-11-01T00:00:00Z")
	return s, set
}

// moveEntries sets created_at of the household's entries (the evening
// reminder reads it; the database stamps it with its own clock).
func (s *smartFx) moveEntries(at string) {
	s.t.Helper()
	if _, err := s.st.Pool.Exec(context.Background(), "UPDATE transactions SET created_at = $2 WHERE household_id = $1", s.hh, at); err != nil {
		s.t.Fatal(err)
	}
}

// remind runs the scheduler (enqueue, then deliver) and returns the
// evening reminders it sent, by chat.
func (s *smartFx) remind() map[string]sentMsg {
	s.t.Helper()
	ctx := context.Background()
	if _, err := s.sched.EnqueueReminders(ctx); err != nil {
		s.t.Fatal(err)
	}
	if _, _, err := s.sched.Deliver(ctx); err != nil {
		s.t.Fatal(err)
	}
	out := map[string]sentMsg{}
	for _, c := range s.api.take("sendMessage") {
		if m := decodeSent(s.t, c); len(m.data("eo:")) > 0 {
			out[c.fields["chat_id"]] = m
		}
	}
	return out
}

func TestBotEveningReminder(t *testing.T) {
	s, at := eveningFx(t, "2026-11-15T16:00:00Z") // 21:00 in Tashkent
	u := strconv.FormatInt(s.user, 10)
	tg := strconv.FormatInt(s.tg, 10)

	// /eslatma: off; six hours, no off button.
	v := s.say(s.tg, "/eslatma", false)
	if !strings.Contains(v.text, "Kechki eslatma") || !strings.Contains(v.text, "Oʻchiq") || strings.Contains(v.text, "⚠️") {
		t.Fatalf("view: %q", v.text)
	}
	if got := strings.Join(v.data(""), " "); got != "eh:"+u+":19 eh:"+u+":20 eh:"+u+":21 eh:"+u+":22 eh:"+u+":23 eh:"+u+":24" {
		t.Fatalf("view buttons: %s", got)
	}
	// /reminder is the same.
	if r := s.say(s.tg, "/reminder", false); r.text != v.text {
		t.Fatalf("/reminder: %q", r.text)
	}

	// 21:00 chosen: the view shows it; the setting is saved.
	v = s.press(s.tg, "eh:"+u+":22")
	if !v.edited || !strings.Contains(v.text, "<b>21:00</b>") || !strings.Contains(v.toast, "21:00") ||
		!strings.Contains(strings.Join(v.buttons, " "), "✅ 21:00|eh:"+u+":22|") || len(v.data("eo:"+u+":2")) != 1 {
		t.Fatalf("set 21:00: %+v", v)
	}
	if h := eveningHour(t, s, s.user); h != 21 {
		t.Fatalf("stored hour: %d", h)
	}

	// The reminder: nothing recorded today.
	sent := s.remind()
	m, ok := sent[tg]
	if !ok || len(sent) != 1 || !strings.Contains(m.text, "Bugun hali hech narsa yozmadingiz") || !strings.Contains(m.text, "<code>non 5000</code>") {
		t.Fatalf("reminder: %+v", sent)
	}
	if len(m.data("eo:"+u+":1")) != 1 || len(m.buttons) != 2 || !strings.HasPrefix(m.buttons[1], T("uz", msgOpenAppButton)+"|") {
		t.Fatalf("reminder buttons: %v", m.buttons)
	}
	if again := s.remind(); len(again) != 0 {
		t.Fatalf("a second run sent %+v", again)
	}

	// Someone else's press changes nothing; a malformed one neither.
	other, _, _ := s.addMember("adult", "Ona")
	if r := s.press(other, "eo:"+u+":1"); r.edited || r.toast != T("uz", msgStaleButton) {
		t.Fatalf("another user's press: %+v", r)
	}
	for _, data := range []string{"eh:" + u + ":25", "eo:" + u + ":3", "eh:" + u + ":0"} {
		if r := s.press(s.tg, data); r.edited || r.toast != T("uz", msgStaleButton) {
			t.Fatalf("%s: %+v", data, r)
		}
	}
	if h := eveningHour(t, s, s.user); h != 21 {
		t.Fatalf("hour after stale presses: %d", h)
	}

	// «Eslatmani oʻchirish» on the reminder, twice (a repeated press is harmless).
	for range 2 {
		r := s.press(s.tg, "eo:"+u+":1")
		if !r.edited || r.text != T("uz", msgEveningStopped) || r.toast != T("uz", msgEveningOffToast) {
			t.Fatalf("off: %+v", r)
		}
		if h := eveningHour(t, s, s.user); h != -1 {
			t.Fatalf("hour after off: %d", h)
		}
	}

	// An hour the app chose (outside 18–23) is shown as the current one; the
	// view's own off button turns it off and draws the view again.
	if _, err := s.st.Pool.Exec(context.Background(), "UPDATE users SET evening_reminder_hour = 7 WHERE id = $1", s.user); err != nil {
		t.Fatal(err)
	}
	v = s.say(s.tg, "/eslatma", false)
	if !strings.HasPrefix(v.buttons[0], "✅ 07:00|eh:"+u+":8|") || len(v.buttons) != 8 {
		t.Fatalf("07:00 view: %v", v.buttons)
	}
	v = s.press(s.tg, "eo:"+u+":2")
	if !v.edited || !strings.Contains(v.text, "Oʻchiq") || len(v.data("eo:")) != 0 || eveningHour(t, s, s.user) != -1 {
		t.Fatalf("off from the view: %+v", v)
	}

	// The next day, at 22:00: recorded something after the reminder was queued.
	s.press(s.tg, "eh:"+u+":23")
	at("2026-11-16T17:00:00Z")
	if _, err := s.sched.EnqueueReminders(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.say(s.tg, "non 5000", false)
	s.moveEntries("2026-11-16T17:05:00Z")
	if sent := s.remind(); len(sent) != 0 {
		t.Fatalf("sent after an entry: %+v", sent)
	}

	// Russian, the day after.
	if _, err := s.st.Pool.Exec(context.Background(), "UPDATE users SET locale = 'ru' WHERE id = $1", s.user); err != nil {
		t.Fatal(err)
	}
	at("2026-11-17T17:00:00Z")
	sent = s.remind()
	if m := sent[tg]; !strings.Contains(m.text, "Сегодня вы ещё ничего не записали") || !strings.Contains(strings.Join(m.buttons, " "), "🔕 Выключить напоминание") {
		t.Fatalf("ru reminder: %+v", sent)
	}
	if r := s.press(s.tg, "eo:"+u+":1"); r.text != T("ru", msgEveningStopped) {
		t.Fatalf("ru off: %+v", r)
	}
}

func TestBotEveningReminderChildAndViewer(t *testing.T) {
	s, _ := eveningFx(t, "2026-11-15T15:00:00Z") // 20:00 in Tashkent
	k := &kidFx{smartFx: s}
	k.kidTg, k.kidUser, k.kid = k.addMember("child", "Bola")
	kid := strconv.FormatInt(k.kidUser, 10)

	// A child sets its own reminder and gets it.
	v := k.say(k.kidTg, "/eslatma", false)
	if !strings.Contains(v.text, "Kechki eslatma") || strings.Contains(v.text, "⚠️") || len(v.data("eh:"+kid+":")) != 6 {
		t.Fatalf("child's view: %+v", v)
	}
	if r := k.press(k.kidTg, "eh:"+kid+":21"); !r.edited || eveningHour(t, s, k.kidUser) != 20 {
		t.Fatalf("child sets 20:00: %+v", r)
	}
	sent := k.remind()
	if m, ok := sent[strconv.FormatInt(k.kidTg, 10)]; !ok || len(m.data("eo:"+kid+":1")) != 1 {
		t.Fatalf("child's reminder: %+v", sent)
	}

	// A viewer may choose an hour, but is told nothing would come.
	vtg, vuser, _ := s.addMember("viewer", "Buvi")
	v = s.say(vtg, "/eslatma", false)
	if !strings.Contains(v.text, T("uz", msgEveningNoHousehold)) {
		t.Fatalf("viewer's view: %q", v.text)
	}
	vu := strconv.FormatInt(vuser, 10)
	if r := s.press(vtg, "eh:"+vu+":21"); !r.edited || !strings.Contains(r.text, "⚠️") || eveningHour(t, s, vuser) != 20 {
		t.Fatalf("viewer sets 20:00: %+v", r)
	}
	if sent := s.remind(); len(sent) != 0 {
		t.Fatalf("sent to a viewer: %+v", sent)
	}
}
