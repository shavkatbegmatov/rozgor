package bot

import (
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Several entries in one message, through the webhook and the real ledger:
// one list, nothing written before a press; a line opened, corrected and
// saved teaches its note and is found by the list; each line once.
func TestBotEntryListDB(t *testing.T) {
	s := newSmartFx(t)
	l := s.say(s.tg, "non 5000\ntaksi 20 ming karta\nkecha dorixona 85 000\nbozorga bordim", false)
	mustContain(t, l.text, "✍️ <b>3 ta yozuv</b> · «Uy»", "1. ➖ 5 000 soʻm · non → Oziq-ovqat · 👛 ",
		"2. ➖ 20 000 soʻm · taksi → Transport · 👛 Humo ·1234", "3. kecha · ➖ 85 000 soʻm · dorixona → ",
		"❗ Oʻqilmadi — alohida yuboring: «bozorga bordim»")
	checkCallbackLengths(t, l)
	if n := s.count(""); n != 0 {
		t.Fatalf("a list wrote %d transactions", n)
	}
	save, opens := l.data("bw:"), l.data("bo:")
	if len(save) != 1 || len(opens) != 3 {
		t.Fatalf("list buttons: %v", l.buttons)
	}

	// Line 1 opened on its own, its category picked by hand, saved.
	_, sent := s.pressSend(s.tg, opens[0])
	if len(sent) != 1 {
		t.Fatalf("open: %d messages", len(sent))
	}
	d := sent[0]
	mustContain(t, d.text, "✍️ <b>Yozuv</b> · «Uy»", "➖ Chiqim: <b>5 000 soʻm</b>", "📝 non", "🏷 Oziq-ovqat", "🕓 bugun, 15:00")
	checkCallbackLengths(t, d)
	p := s.press(s.tg, setCategory(d.data("ss:")[0], s.cats["kids"]))
	if !p.edited {
		t.Fatalf("set category: %+v", p)
	}
	p = s.press(s.tg, p.data("ss:")[0])
	mustContain(t, p.text, "✅ Xarajat yozildi", "🧠 «non» bundan keyin")
	if n := s.count(" AND note = 'non' AND category_id = $2 AND source = 'bot'", s.cats["kids"]); n != 1 {
		t.Fatal("the opened line was not saved as corrected")
	}
	if n := dbScalar(t, s.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND phrase = 'non' AND category_id = $2", s.hh, s.cats["kids"]); n != 1 {
		t.Fatal("the picked category was not learned for the note")
	}
	hits := dbScalar(t, s.st, "SELECT hits FROM entry_aliases WHERE household_id = $1 AND phrase = 'non'", s.hh)

	// «Hammasini yozish»: the rest, the saved line found.
	p = s.press(s.tg, save[0])
	if p.toast != "Yozildi: 2" {
		t.Fatalf("save: %+v", p)
	}
	mustContain(t, p.text, "1. ➖ 5 000 soʻm · non — oldin yozilgan", "✅ 2. ➖ 20 000 soʻm · taksi",
		"✅ Yozildi: 2 ta. Oldin yozilgani: 1 ta.")
	if n := s.count(""); n != 3 {
		t.Fatalf("%d transactions, want 3", n)
	}
	if n := dbScalar(t, s.st, "SELECT count(DISTINCT client_id) FROM transactions WHERE household_id = $1 AND source = 'bot'", s.hh); n != 3 {
		t.Fatalf("%d keys for 3 lines", n)
	}
	yesterday := clockAt(smartNow)().AddDate(0, 0, -1)
	if n := s.count(" AND note = 'dorixona' AND occurred_at = $2 AND category_id = $3", yesterday, s.cats["health"]); n != 1 {
		t.Fatal("kecha: not yesterday")
	}
	if n := s.count(" AND note = 'taksi' AND account_id = $2", s.humo); n != 1 {
		t.Fatal("karta: not the card")
	}
	// A second press writes nothing.
	if p = s.press(s.tg, save[0]); p.toast != "Yozildi: 0" || s.count("") != 3 {
		t.Fatalf("second press: %+v", p)
	}

	// The same message delivered again: a new list that finds every line.
	s.msg--
	again := s.say(s.tg, "non 5000\ntaksi 20 ming karta\nkecha dorixona 85 000\nbozorga bordim", false)
	p = s.press(s.tg, again.data("bw:")[0])
	if p.toast != "Yozildi: 0" || s.count("") != 3 {
		t.Fatalf("redelivered: %+v", p)
	}
	mustContain(t, p.text, "✅ Yozildi: 0 ta. Oldin yozilgani: 3 ta.")

	// The learned phrase is looked up for the next list, not counted.
	next := s.say(s.tg, "non 7000\nsut 3000", false)
	mustContain(t, next.text, "1. ➖ 7 000 soʻm · non → Bolalar")
	if h := dbScalar(t, s.st, "SELECT hits FROM entry_aliases WHERE household_id = $1 AND phrase = 'non'", s.hh); h != hits {
		t.Fatalf("a list counted a phrase use: %d → %d", hits, h)
	}
	if n := s.count(""); n != 3 {
		t.Fatal("a list wrote")
	}
	if logs := s.logText(); strings.Contains(logs, "bozorga") || strings.Contains(logs, "dorixona") {
		t.Fatalf("an entry's words in the log:\n%s", logs)
	}
}

// A child's list goes into its own wallet, uses no taught phrase and links no
// utility bill, and its corrections teach nothing.
func TestBotChildEntryList(t *testing.T) {
	k := newKidFx(t)
	ctx := t.Context()
	us := &utility.Service{Store: k.st, Now: clockAt(smartNow), BotEnabled: func() bool { return true }}
	k.bot.money.Utilities = us
	prop, err := us.CreateProperty(ctx, k.user, k.hh, utility.PropertyInput{Name: ptr("Hovli")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := us.CreateService(ctx, k.user, k.hh, utility.ServiceInput{PropertyID: &prop.ID, Kind: ptr("electricity")}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.st.Pool.Exec(ctx, "INSERT INTO entry_aliases (household_id, phrase, category_id) VALUES ($1, 'non', $2)",
		k.hh, k.cats["transport"]); err != nil {
		t.Fatal(err)
	}
	// The parent's list links the bill and uses the phrase (nothing written).
	l := k.say(k.tg, "svet puli 85 ming\nnon 5000", false)
	mustContain(t, l.text, "· 🔗 ", "2. ➖ 5 000 soʻm · non → Transport")

	l = k.say(k.kidTg, "svet puli 85 ming\nnon 5000\nmuzqaymoq 8000\nkecha daftar 12 ming karta", false)
	mustContain(t, l.text, "✍️ <b>4 ta yozuv</b>", "👛 Choʻntak\n", "2. ➖ 5 000 soʻm · non → Oziq-ovqat")
	if strings.Contains(l.text, "🔗") {
		t.Fatalf("a child's line linked:\n%s", l.text)
	}
	// One line opened and corrected: saved, nothing learned.
	_, sent := k.pressSend(k.kidTg, l.data("bo:")[2])
	p := k.press(k.kidTg, setCategory(sent[0].data("ss:")[0], k.cats["kids"]))
	p = k.press(k.kidTg, p.data("ss:")[0])
	mustContain(t, p.text, "✅ Xarajat yozildi", "👛 Choʻntak")
	if p = k.press(k.kidTg, l.data("bw:")[0]); p.toast != "Yozildi: 3" {
		t.Fatalf("child save: %+v", p)
	}
	if n := k.count(" AND created_by = $2 AND account_id = $3 AND utility_service_id IS NULL", k.kid, k.kidCash); n != 4 {
		t.Fatalf("%d of the child's 4 lines in its wallet, unlinked", n)
	}
	if n := k.count(" AND created_by = $2 AND account_id <> $3", k.kid, k.kidCash); n != 0 {
		t.Fatal("a child's line left its wallet")
	}
	if n := dbScalar(t, k.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", k.hh); n != 1 {
		t.Fatalf("a child taught a phrase (%d)", n)
	}
	if n := dbScalar(t, k.st, "SELECT hits FROM entry_aliases WHERE household_id = $1", k.hh); n != 1 {
		t.Fatal("a child's list used a taught phrase")
	}
}
