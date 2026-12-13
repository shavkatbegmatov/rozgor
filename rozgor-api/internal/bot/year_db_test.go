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
	pf.expense("food", 1_000_000_00, pf.cash, "2025-03-05T07:00:00Z")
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
		"📈 2024-yilda xarajat yozilmagan edi (soʻm)", "✍️ 1 kunda yozuv · 1 ta amal")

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
