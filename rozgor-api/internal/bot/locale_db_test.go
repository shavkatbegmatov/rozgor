package bot

import (
	"context"
	"strings"
	"testing"
)

// /til on the real database: the choice is the user's users.locale (the
// app's settings read and write the same field), and the bot answers in it.
func TestDBLanguage(t *testing.T) {
	f := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))
	locale := func(user int64) string {
		var l string
		if err := f.st.Pool.QueryRow(context.Background(), "SELECT locale FROM users WHERE id = $1", user).Scan(&l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	other := newDBFx(t, clockAt("2026-11-15T07:00:00Z"))

	mustContain(t, f.send("150 ming bozor").Text, "✅ Xarajat yozildi")
	f.press("lg:ru")
	if locale(f.user) != "ru" || locale(other.user) != "uz" {
		t.Fatalf("locales: %s, %s", locale(f.user), locale(other.user))
	}
	mustContain(t, f.send("20 ming taksi").Text, "✅ Расход записан", "сум")

	// Changed in the app (users.locale), read on the next message.
	if _, err := f.st.Pool.Exec(context.Background(), "UPDATE users SET locale = 'uz-Cyrl' WHERE id = $1", f.user); err != nil {
		t.Fatal(err)
	}
	if r := f.send("/bugun"); !strings.Contains(r.Text, "Бугун, 15-ноябрь") {
		t.Fatalf("uz-Cyrl /bugun:\n%s", r.Text)
	}
	u, err := f.m.Data.User(context.Background(), f.tg)
	if err != nil || u.Locale != "uz-Cyrl" || u.ID != f.user {
		t.Fatalf("DBData.User: %+v %v", u, err)
	}
}
