package bot

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// «Yil yakuni» through the real planning service: /yil privately and in the
// linked group, and the 1 January report to the group, once.
func TestDBYearSummary(t *testing.T) {
	ctx := context.Background()
	pf := newPlanDBFx(t, "2026-12-20T07:00:00Z")
	for m := time.January; m <= time.December; m++ { // the whole of 2025 is recorded: 1 000 000 in all
		amount := int64(10_000_00)
		if m == time.March {
			amount = 890_000_00
		}
		pf.expense("food", amount, pf.cash, time.Date(2025, m, 5, 7, 0, 0, 0, time.UTC).Format(time.RFC3339))
	}
	pf.expense("food", 1_140_000_00, pf.cash, "2026-03-05T07:00:00Z")
	pf.expense("transport", 500_000_00, pf.cash, "2026-07-06T07:00:00Z")
	on := time.Date(2026, 2, 1, 7, 0, 0, 0, time.UTC)
	if _, _, err := pf.svc.CreateTransaction(ctx, pf.user, pf.hh, ledger.NewTransaction{
		Type: ledger.TypeIncome, AmountMinor: 2_000_000_00, AccountID: pf.cash, CategoryID: pf.cats["salary"], OccurredAt: &on, Note: "maxfiy izoh",
	}); err != nil {
		t.Fatal(err)
	}

	// What every message about 2026 has, and what only the year so far has.
	whole := []string{
		"Xarajat: <b>1 640 000 soʻm</b>", "Daromad: <b>2 000 000 soʻm</b>",
		"💰 Jamgʻarildi: <b>360 000 soʻm</b> — daromadning 18%",
		"📅 Eng koʻp sarflangan oy: mart — 1 140 000 soʻm",
		"\n1. Oziq-ovqat — 1 140 000 soʻm (", ") · +14%\n2. Transport — 500 000 soʻm (", ") · yangi",
		"✍️ 3 kunda yozuv · 3 ta amal",
	}
	head := slices.Concat(whole, []string{
		"📈 Xarajat 2025-yilning shu davridagidan 64% koʻp (1 000 000 soʻm)",
		"<b>Eng koʻp xarajat (soʻm)</b> · 2025-yilning shu davriga nisbatan\n1. ",
	})
	r := pf.send("/yil")
	mustContain(t, r.Text, slices.Concat(head, []string{"📅 <b>2026-yil: 1-yanvar – 20-dekabr</b> · «Uy»",
		"<b>Eng katta bir martalik xarajatlar (soʻm)</b>\n• Oziq-ovqat — 1 140 000 soʻm, 5-mart\n• Transport — 500 000 soʻm, 6-iyul",
		"<b>Kim qancha sarfladi</b>\n• Ega: 1 640 000 soʻm"})...)
	if strings.Contains(r.Text, "maxfiy") {
		t.Fatalf("a note:\n%s", r.Text)
	}
	showText(t, "DB /yil", r.Text)
	mustContain(t, pf.send("/yil 2025").Text, "🎆 <b>2025-yil yakuni</b> · «Uy»", "Xarajat: <b>1 000 000 soʻm</b>",
		"📈 2024-yilda xarajat yozilmagan edi (soʻm)", "✍️ 12 kunda yozuv · 12 ta amal")

	// In the linked group: household level.
	if _, ok := pf.group(pf.tg, pf.chat, "/ulash"); !ok {
		t.Fatal("not linked")
	}
	r, ok := pf.group(pf.tg, pf.chat, "/yil")
	if !ok {
		t.Fatal("group /yil silent")
	}
	mustContain(t, r.Text, head...)
	for _, s := range []string{"Eng katta", "Ega", "maxfiy"} {
		if strings.Contains(r.Text, s) {
			t.Fatalf("%q in the group:\n%s", s, r.Text)
		}
	}

	// 1 January 2027, 12:00 in Tashkent: the report about 2026 to the group
	// (after that morning's monthly report), never privately, once. Other
	// households of the package get theirs: only our chats count.
	pf.now = time.Date(2027, 1, 1, 7, 0, 0, 0, time.UTC)
	for range 2 {
		if _, err := pf.sched.EnqueuePlanning(ctx); err != nil {
			t.Fatal(err)
		}
		pf.drain()
		pf.now = pf.now.Add(10 * time.Minute)
	}
	var reports []string
	for _, c := range pf.api.take("sendMessage") {
		text, chat := c.fields["text"], c.fields["chat_id"]
		switch {
		case !strings.Contains(text, "yil yakuni"):
		case chat == id64(pf.tg):
			t.Fatalf("the year report went privately:\n%s", text)
		case chat == id64(pf.chat):
			if c.fields["reply_markup"] != "" {
				t.Fatal("buttons in the group")
			}
			reports = append(reports, text)
		}
	}
	if len(reports) != 1 {
		t.Fatalf("year reports: %q", reports)
	}
	text := reports[0]
	mustContain(t, text, slices.Concat(whole, []string{"🎆 <b>2026-yil yakuni</b> · «Uy»", "📈 Xarajat 2025-yildagidan 64% koʻp (1 000 000 soʻm)",
		"<b>Eng koʻp xarajat (soʻm)</b> · 2025-yilga nisbatan\n1. ", "<b>Kim qancha sarfladi</b>\n• Ega: 1 640 000 soʻm",
		"✍️ 3 kunda yozuv · 3 ta amal\n\nYangi yil muborak! 🎄"})...)
	if strings.Contains(text, "Eng katta") || strings.Contains(text, "maxfiy") {
		t.Fatalf("single expenses in the group:\n%s", text)
	}
	showText(t, "DB year_report (guruh)", text)
}

// New Year's Day of a household without a group whose history starts in
// December of the year before last: stepped through every half hour, its
// owner gets December's report at 09:00, the copy at 10:00 and the year at
// 12:00, each once and about the right period; and Sunday's evening sends
// nothing (the digest is the group's).
func TestDBNewYearsDay(t *testing.T) {
	ctx := context.Background()
	pf := newPlanDBFx(t, "2026-12-31T18:55:00Z") // 23:55 in Tashkent
	pf.expense("food", 900_000_00, pf.cash, "2025-12-10T07:00:00Z")
	pf.expense("food", 700_000_00, pf.cash, "2026-11-10T07:00:00Z")
	pf.expense("food", 2_500_000_00, pf.cash, "2026-12-29T15:00:00Z")
	pf.expense("transport", 45_000_00, pf.cash, "2026-12-31T18:50:00Z") // 23:50, the old year's last expense
	pf.expense("transport", 20_000_00, pf.cash, "2026-12-31T19:05:00Z") // 00:05: already 2027, in UTC not yet
	type got struct{ at, method, text string }
	var all []got
	tk := time.FixedZone("Tashkent", 5*3600)
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, tk)
	for pf.now = start; pf.now.Before(start.AddDate(0, 0, 3)); pf.now = pf.now.Add(30 * time.Minute) {
		if _, err := pf.sched.EnqueuePlanning(ctx); err != nil {
			t.Fatal(err)
		}
		pf.drain()
		pf.api.mu.Lock()
		calls := pf.api.calls
		pf.api.calls = nil
		pf.api.mu.Unlock()
		for _, c := range calls {
			if c.fields["chat_id"] == id64(pf.tg) {
				all = append(all, got{pf.now.Format("2006-01-02 15:04"), c.method, c.fields["text"] + c.fields["caption"]})
			}
		}
	}
	want := []struct {
		at, method string
		has        []string
	}{
		{"2027-01-01 09:00", "sendMessage", []string{"📊 <b>Oylik hisobot: dekabr 2026</b> · «Uy»", "Xarajat: <b>2 545 000 soʻm</b>"}},
		{"2027-01-01 10:00", "sendDocument", []string{"2027"}},
		{"2027-01-01 12:00", "sendMessage", []string{"🎆 <b>2026-yil yakuni</b> · «Uy»", "Xarajat: <b>3 245 000 soʻm</b>",
			"ℹ️ 2025-yil toʻliq yozilmagan, shuning uchun solishtirilmadi\n📅 Eng koʻp sarflangan oy: dekabr — 2 545 000 soʻm",
			"<b>Eng koʻp xarajat (soʻm)</b>\n1. Oziq-ovqat — 3 200 000 soʻm (98%)\n2. Transport — 45 000 soʻm (1%)\n",
			"✍️ 3 kunda yozuv · 3 ta amal\n\nYangi yil muborak! 🎄"}},
	}
	if len(all) != len(want) {
		t.Fatalf("got %d: %+v", len(all), all)
	}
	for i, w := range want {
		if all[i].at != w.at || all[i].method != w.method {
			t.Fatalf("%d: %+v, want %s %s", i, all[i], w.at, w.method)
		}
		mustContain(t, all[i].text, w.has...)
		showText(t, "1-yanvar "+all[i].at, all[i].text)
	}
}
