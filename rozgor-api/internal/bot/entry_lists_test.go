package bot

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// listEnv is env with drafts (lists live there).
func listEnv(t *testing.T) *env {
	e := newEnv(t)
	e.m.Drafts = NewDrafts(e.m.Now)
	return e
}

// listData are the callback data of a list reply's buttons, by op.
func listData(r reply, op string) []string {
	var out []string
	for _, b := range buttons(r) {
		if _, data, _ := strings.Cut(b, "|"); strings.HasPrefix(data, op+":") {
			out = append(out, data)
		}
	}
	return out
}

// setCategory is the draft button that picks category cat, made from the
// draft's «Saqlash» button ("ss:<household>:<draft>").
func setCategory(save string, cat int64) string {
	return cbDraftSetCat + strings.TrimPrefix(save, cbDraftSave) + ":" + strconv.FormatInt(cat, 10)
}

func (e *env) txsByNote() map[string]*ledger.Transaction {
	out := map[string]*ledger.Transaction{}
	for _, t := range e.w.txs[e.hh] {
		out[t.Note] = t
	}
	return out
}

func TestEntryListFlow(t *testing.T) {
	e := listEnv(t)
	in := e.incoming("non 5000\nsut 12 ming karta\n\n+5 mln oylik\nkecha taksi 20000\nbozorga bordim")
	r, ok, err := e.m.Message(context.Background(), in)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	showText(t, "list", r.Text)
	// One list, nothing written.
	if len(e.w.txs[e.hh]) != 0 || e.w.creates != 0 {
		t.Fatal("a list wrote")
	}
	if r.ReplyTo != in.MessageID || !r.HTML {
		t.Fatalf("reply: %+v", r)
	}
	mustContain(t, r.Text,
		"✍️ <b>4 ta yozuv</b> · «Bizning uy»",
		"1. ➖ 5 000 soʻm · non → Oziq-ovqat · 👛 Naqd pul",
		"2. ➖ 12 000 soʻm · sut → Oziq-ovqat · 👛 Humo",
		"3. ➕ 5 000 000 soʻm · oylik → Maosh · 👛 Naqd pul",
		"4. kecha · ➖ 20 000 soʻm · taksi → Transport · 👛 Naqd pul",
		"❗ Oʻqilmadi — alohida yuboring: «bozorga bordim»",
		"«Hammasini yozish» 4 ta yozuvni",
		"Raqam tugmasi yozuvni alohida ochadi")
	if strings.Contains(r.Text, "5.") || strings.Contains(r.Text, "⚠️") || strings.Contains(r.Text, "❔") {
		t.Fatalf("unexpected:\n%s", r.Text)
	}
	save, opens, closes := listData(r, cbBatchSave), listData(r, cbBatchOpen), listData(r, cbBatchClose)
	if len(save) != 1 || len(opens) != 4 || len(closes) != 1 || !slices.Contains(buttons(r), "💾 Hammasini yozish (4)|"+save[0]) {
		t.Fatalf("buttons: %v", buttons(r))
	}

	// «Hammasini yozish»: each entry once, with its own key.
	res := e.press(save[0])
	if res.Edit == nil || res.Toast != "Yozildi: 4" {
		t.Fatalf("save: %+v", res)
	}
	mustContain(t, res.Edit.Text, "✅ 1. ➖ 5 000 soʻm · non", "✅ 4. kecha · ➖ 20 000 soʻm · taksi", "✅ Yozildi: 4 ta. Oldin yozilgani: 0 ta.",
		"❗ Oʻqilmadi")
	if len(listData(*res.Edit, cbBatchSave)) != 0 || len(listData(*res.Edit, cbBatchOpen)) != 4 {
		t.Fatalf("after save: %v", buttons(*res.Edit))
	}
	txs := e.txsByNote()
	if len(txs) != 4 || len(e.w.clients[e.hh]) != 4 {
		t.Fatalf("written: %d (%d keys)", len(txs), len(e.w.clients[e.hh]))
	}
	now := e.w.now
	for note, want := range map[string]struct {
		typ      string
		amount   int64
		cat, acc int64
		day      time.Time
	}{
		"non":   {ledger.TypeExpense, 500_000, e.w.cat(e.hh, "food"), e.cash, now},
		"sut":   {ledger.TypeExpense, 1_200_000, e.w.cat(e.hh, "food"), e.card, now},
		"oylik": {ledger.TypeIncome, 500_000_000, e.w.cat(e.hh, "salary"), e.cash, now},
		"taksi": {ledger.TypeExpense, 2_000_000, e.w.cat(e.hh, "transport"), e.cash, now.AddDate(0, 0, -1)},
	} {
		tx := txs[note]
		if tx == nil || tx.Type != want.typ || tx.AmountMinor != want.amount || *tx.CategoryID != want.cat || tx.Account() != want.acc ||
			!tx.OccurredAt.Equal(want.day.UTC()) || tx.Source != ledger.SourceBot || tx.UtilityServiceID != nil {
			t.Errorf("%s: %+v", note, tx)
		}
	}
	for _, no := range []int{1, 2, 4, 5} {
		if _, ok := e.w.clients[e.hh][lineClientID(in.ChatID, in.MessageID, no)]; !ok {
			t.Errorf("line %d: no key", no)
		}
	}
	if _, ok := e.w.clients[e.hh][clientID(in.ChatID, in.MessageID)]; ok {
		t.Error("a line used the message's own key")
	}

	// A second press writes nothing more.
	creates := e.w.creates
	res = e.press(save[0])
	if e.w.creates != creates || res.Toast != T("uz", msgStaleButton) && res.Toast != "Yozildi: 0" {
		t.Fatalf("second press: %+v", res)
	}
	// The same message again (a redelivery): a new list, found on save.
	r2, _, err := e.m.Message(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	res = e.press(listData(r2, cbBatchSave)[0])
	if e.w.creates != creates || res.Toast != "Yozildi: 0" {
		t.Fatalf("redelivered: %+v", res)
	}
	mustContain(t, res.Edit.Text, "1. ➖ 5 000 soʻm · non — oldin yozilgan", "✅ Yozildi: 0 ta. Oldin yozilgani: 4 ta.")
	// Opening a found line shows what was recorded.
	res = e.press(listData(r2, cbBatchOpen)[0])
	if res.Send == nil {
		t.Fatalf("open: %+v", res)
	}
	mustContain(t, res.Send.Text, T("uz", msgTypedAlready), "✅ Xarajat yozildi")
	// The older list was replaced by the newer one.
	if res := e.press(save[0]); res.Toast != T("uz", msgDraftGone) {
		t.Fatalf("old list: %+v", res)
	}
	// «Yopish».
	res = e.press(listData(r2, cbBatchClose)[0])
	mustContain(t, res.Edit.Text, T("uz", msgBatchClosed))
	if res := e.press(listData(r2, cbBatchSave)[0]); res.Toast != T("uz", msgDraftGone) || e.w.creates != creates {
		t.Fatalf("closed list: %+v", res)
	}
}

func TestEntryListOpenLine(t *testing.T) {
	e := listEnv(t)
	e.w.now = time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC) // 15:00 in Tashkent
	r := e.send("kecha non 300\ndorixona 85 ming")
	mustContain(t, r.Text, "1. kecha · ➖ 300 soʻm · non → Oziq-ovqat ⚠️", "👛 Naqd pul\n",
		"2. ➖ 85 000 soʻm · dorixona → Sogʻliq va dori", "⚠️ belgili summa 1 000 soʻmdan kam")
	if strings.Contains(r.Text, " · 👛") {
		t.Fatalf("one account named per line:\n%s", r.Text)
	}
	opens := listData(r, cbBatchOpen)
	res := e.press(opens[0])
	if res.Send == nil || res.Edit != nil {
		t.Fatalf("open: %+v", res)
	}
	d := *res.Send
	showText(t, "line", d.Text)
	mustContain(t, d.Text, "✍️ <b>Yozuv</b> · «Bizning uy»", "➖ Chiqim: <b>300 soʻm</b>",
		"⚠️ Atigi 300 soʻm. 300 000 soʻm demoqchimidingiz?", "👛 Naqd pul", "📝 non", "🏷 Oziq-ovqat", "🕓 kecha, 15:00")
	if strings.Contains(d.Text, "🏪") || strings.Contains(d.Text, "Bank") {
		t.Fatalf("a typed line labelled as a bank message:\n%s", d.Text)
	}
	if len(e.w.txs[e.hh]) != 0 {
		t.Fatal("opening wrote")
	}
	// Saving the opened line writes it with its own key; the list then finds it.
	saves := listData(d, cbDraftSave)
	if len(saves) != 1 {
		t.Fatalf("draft buttons: %v", buttons(d))
	}
	res = e.press(saves[0])
	tx := e.last()
	if tx.Note != "non" || tx.AmountMinor != 30_000 || !tx.OccurredAt.Equal(e.w.now.AddDate(0, 0, -1)) {
		t.Fatalf("saved: %+v", tx)
	}
	mustContain(t, res.Edit.Text, "✅ Xarajat yozildi", "⚠️ Atigi 300 soʻm yozildi")
	res = e.press(listData(r, cbBatchSave)[0])
	if res.Toast != "Yozildi: 1" || len(e.w.txs[e.hh]) != 2 {
		t.Fatalf("list after an opened line: %+v", res)
	}
	mustContain(t, res.Edit.Text, "1. kecha · ➖ 300 soʻm · non — oldin yozilgan", "✅ 2. ➖ 85 000 soʻm · dorixona")
}

func TestEntryListShape(t *testing.T) {
	e := listEnv(t)
	// One amount and a line of words: one entry, as before.
	r := e.send("150 ming bozor\nnaqd")
	mustContain(t, r.Text, "✅ Xarajat yozildi", "👛 Naqd pul")
	if tx := e.last(); tx.AmountMinor != 15_000_000 {
		t.Fatalf("one entry: %+v", tx)
	}
	// One line with two amounts stays a question.
	if r := e.send("non 5000 sut 12000"); r.Text != T("uz", msgAmbiguousAmount) {
		t.Fatalf("two amounts on a line: %q", r.Text)
	}
	// Without drafts (no Drafts store) the message is read as one entry.
	e.m.Drafts = nil
	if r := e.send("non 5000\nsut 12000"); r.Text != T("uz", msgAmbiguousAmount) {
		t.Fatalf("no drafts: %q", r.Text)
	}
	e.m.Drafts = NewDrafts(e.m.Now)

	// More lines than a list holds: the rest are counted.
	var b strings.Builder
	for i := range quickentry.MaxLines + 3 {
		fmt.Fprintf(&b, "non %d000\n", i+1)
	}
	r = e.send(b.String())
	mustContain(t, r.Text, "✍️ <b>25 ta yozuv</b>", "25. ➖ 25 000 soʻm · non",
		"Bitta xabardan koʻpi bilan 25 ta yozuv oʻqiladi: qolgan 3 qatorni alohida yuboring.")
	checkFits(t, "list of 25", r.Text)

	// A viewer writes nothing.
	viewerTg := int64(901)
	e.another(viewerTg, e.hh, "viewer")
	r, _, err := e.m.Message(context.Background(), Incoming{ChatID: viewerTg, ChatType: "private", MessageID: 1,
		From: auth.TelegramUser{ID: viewerTg}, Text: "non 5000\nsut 12000"})
	refusal := roleRefusal("uz", Membership{HouseholdName: "Bizning uy", Role: "viewer"}, msgForbiddenWrite)
	if err != nil || r.Text != refusal.Text || r.Markup != nil {
		t.Fatalf("viewer: %+v %v", r, err)
	}

	// A currency with no account: the line waits to be opened.
	r = e.send("non 5000\nsovgʻa 100$")
	mustContain(t, r.Text, "2. ➖ 100 USD · sovgʻa — ❔ hisob tanlanmagan", "«Hammasini yozish» 1 ta yozuvni",
		"❔ belgili yozuvning hisobi aniqlanmadi")
	if !slices.ContainsFunc(buttons(r), func(b string) bool { return strings.HasPrefix(b, "❔2|") }) {
		t.Fatalf("buttons: %v", buttons(r))
	}
	res := e.press(listData(r, cbBatchOpen)[1])
	mustContain(t, res.Send.Text, "hisobi yoʻq, shuning uchun hech narsa yozilmadi")
}

// A list links a utility bill by the single entry's rule, line by line.
func TestEntryListUtilityLink(t *testing.T) {
	e := newUtilEnv(t)
	e.m.Drafts = NewDrafts(e.m.Now)
	e.w.aliases[e.hh]["svet"] = e.w.cat(e.hh, "transport") // a phrase taught for something else
	r := e.send("svet puli 85 ming\ngaz puli 40 ming\nsvet 60 ming\nbozor 50 ming\n+20 ming svet puli")
	showText(t, "links", r.Text)
	mustContain(t, r.Text,
		"1. ➖ 85 000 soʻm · svet puli → Kommunal toʻlovlar · 🔗 Elektr energiyasi",
		"2. ➖ 40 000 soʻm · gaz puli → Kommunal toʻlovlar · 🔗 Gaz",
		"3. ➖ 60 000 soʻm · svet → Transport\n",
		"4. ➖ 50 000 soʻm · bozor → Oziq-ovqat\n")
	if strings.Count(r.Text, "🔗") != 2 || e.w.hits[e.hh]["svet"] != 0 {
		t.Fatalf("links (alias uses %d):\n%s", e.w.hits[e.hh]["svet"], r.Text)
	}
	// Opening the first line shows its link; picking a category that does
	// not allow it drops it, in the view and when saved.
	opens := listData(r, cbBatchOpen)
	d := *e.press(opens[0]).Send
	mustContain(t, d.Text, "🔗 <b>Elektr energiyasi</b> toʻlovi sifatida bogʻlanadi", "📝 svet puli")
	v := e.press(setCategory(listData(d, cbDraftSave)[0], e.w.cat(e.hh, "food"))).Edit
	if strings.Contains(v.Text, "🔗") {
		t.Fatalf("link kept in another category:\n%s", v.Text)
	}
	e.press(listData(*v, cbDraftSave)[0])
	if tx := e.w.onlyTx(e.hh); tx.UtilityServiceID != nil || *tx.CategoryID != e.w.cat(e.hh, "food") {
		t.Fatalf("saved with a link: %+v", tx)
	}
	// The list writes the rest, linked only where the category allows it.
	e.press(listData(r, cbBatchSave)[0])
	byNote := map[string]*ledger.Transaction{}
	for _, tx := range e.w.txs[e.hh] {
		byNote[tx.Note] = tx
	}
	for note, want := range map[string]int64{"gaz puli": e.gas.ID, "svet": 0, "bozor": 0, "svet puli": 0} {
		tx := byNote[note]
		if tx == nil || (want == 0) != (tx.UtilityServiceID == nil) || (want != 0 && *tx.UtilityServiceID != want) {
			t.Errorf("%s: %+v", note, tx)
		}
	}
	if len(e.w.txs[e.hh]) != 5 {
		t.Fatalf("written: %d", len(e.w.txs[e.hh]))
	}

	// A service archived after the list was made: the line is written
	// without the link rather than not at all.
	r = e.send("svet puli 90 ming\nbozor 10 ming")
	mustContain(t, r.Text, "🔗 Elektr energiyasi")
	e.elec.Archived = true
	if res := e.press(listData(r, cbBatchSave)[0]); res.Toast != "Yozildi: 2" {
		t.Fatalf("archived service: %+v", res)
	}
	for _, tx := range e.w.txs[e.hh] {
		if tx.AmountMinor == 9_000_000 && (tx.UtilityServiceID != nil || *tx.CategoryID != e.utilCat) {
			t.Fatalf("archived link: %+v", tx)
		}
	}
}
