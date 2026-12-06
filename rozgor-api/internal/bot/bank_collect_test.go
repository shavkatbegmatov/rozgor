package bot

import (
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"
)

// answers records what a Collector answered.
type answers struct {
	mu   sync.Mutex
	got  []burstKey
	size []int
	done chan struct{}
}

func (a *answers) answer(tg, hh int64, b *burst) {
	a.mu.Lock()
	a.got = append(a.got, burstKey{tg: tg, hh: hh})
	a.size = append(a.size, len(b.items))
	a.mu.Unlock()
	if a.done != nil {
		a.done <- struct{}{}
	}
}

func (a *answers) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.got)
}

func addItem(b *burst) { b.items = append(b.items, batchItem{}) }

func waitAnswer(t *testing.T, a *answers) {
	t.Helper()
	select {
	case <-a.done:
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
	}
}

// Messages that come together are answered once, after the quiet time; each
// household of a user is its own burst.
func TestCollectorWindow(t *testing.T) {
	a := &answers{done: make(chan struct{}, 4)}
	c := &Collector{Window: 30 * time.Millisecond, MaxWait: time.Minute, Run: func(f func()) bool { f(); return true }, Answer: a.answer}
	for range 3 {
		if !c.Add(1, 7, 1, "uz", addItem) {
			t.Fatal("add refused")
		}
	}
	c.Add(1, 8, 1, "uz", addItem)
	waitAnswer(t, a)
	waitAnswer(t, a)
	if a.count() != 2 || c.Waiting() != 0 {
		t.Fatalf("answers: %+v", a.got)
	}
	sizes := map[burstKey]int{}
	for i, k := range a.got {
		sizes[k] = a.size[i]
	}
	if sizes[burstKey{1, 7}] != 3 || sizes[burstKey{1, 8}] != 1 {
		t.Fatalf("sizes: %v", sizes)
	}
}

// A burst that keeps growing is answered MaxWait after its first message.
func TestCollectorMaxWait(t *testing.T) {
	a := &answers{done: make(chan struct{}, 1)}
	c := &Collector{Window: time.Hour, MaxWait: 50 * time.Millisecond, Run: func(f func()) bool { f(); return true }, Answer: a.answer}
	c.Add(1, 7, 1, "uz", addItem)
	c.Add(1, 7, 1, "uz", addItem)
	waitAnswer(t, a)
	if a.size[0] != 2 {
		t.Fatalf("size %d", a.size[0])
	}
}

// While the bot drains, a due burst waits for FlushAll; FlushAll answers each
// waiting burst once, and the collector refuses a new user when full.
func TestCollectorDrainAndLimit(t *testing.T) {
	a := &answers{}
	ran := make(chan struct{}, 1)
	c := &Collector{Window: 10 * time.Millisecond, MaxWait: time.Minute, Run: func(func()) bool { ran <- struct{}{}; return false }, Answer: a.answer}
	c.Add(1, 7, 1, "uz", addItem)
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("timer did not fire")
	}
	if c.Waiting() != 1 || a.count() != 0 {
		t.Fatal("a draining collector answered or lost the burst")
	}
	c.FlushAll()
	c.FlushAll()
	if c.Waiting() != 0 || a.count() != 1 {
		t.Fatalf("flush: %d answers", a.count())
	}

	c = &Collector{Window: time.Hour, MaxWait: time.Hour, Run: func(f func()) bool { f(); return true }, Answer: a.answer}
	for tg := range int64(maxDraftUsers) {
		if !c.Add(tg+1, 7, 1, "uz", addItem) {
			t.Fatalf("refused user %d", tg+1)
		}
	}
	if c.Add(maxDraftUsers+1, 7, 1, "uz", addItem) {
		t.Fatal("a full collector took another user")
	}
	if !c.Add(1, 7, 1, "uz", addItem) {
		t.Fatal("a waiting user's next message refused")
	}
	c.FlushAll()
	var nilC *Collector
	if nilC.Add(1, 7, 1, "uz", addItem) || nilC.Waiting() != 0 {
		t.Fatal("nil collector")
	}
	nilC.FlushAll()
}

// The forward's date is the bank's send time, whatever the origin type.
func TestForwardDate(t *testing.T) {
	at := time.Date(2026, 12, 6, 13, 37, 0, 0, time.UTC)
	unix := int(at.Unix())
	for name, o := range map[string]*models.MessageOrigin{
		"user":        {Type: models.MessageOriginTypeUser, MessageOriginUser: &models.MessageOriginUser{Date: unix}},
		"hidden user": {Type: models.MessageOriginTypeHiddenUser, MessageOriginHiddenUser: &models.MessageOriginHiddenUser{Date: unix}},
		"chat":        {Type: models.MessageOriginTypeChat, MessageOriginChat: &models.MessageOriginChat{Date: unix}},
		"channel":     {Type: models.MessageOriginTypeChannel, MessageOriginChannel: &models.MessageOriginChannel{Date: unix}},
	} {
		if got := forwardDate(o); !got.Equal(at) {
			t.Errorf("%s: %v", name, got)
		}
	}
	if !forwardDate(nil).IsZero() || !forwardDate(&models.MessageOrigin{Type: models.MessageOriginTypeUser}).IsZero() {
		t.Error("no date must be zero")
	}
	in := incoming(&models.Message{ID: 1, Text: "x", ForwardOrigin: &models.MessageOrigin{
		Type: models.MessageOriginTypeHiddenUser, MessageOriginHiddenUser: &models.MessageOriginHiddenUser{Date: unix}}})
	if !in.Forwarded || !in.ForwardedAt.Equal(at) {
		t.Fatalf("incoming: %+v", in)
	}
}

// List buttons are parsed as strictly as the draft buttons.
func TestBankListCallbackParse(t *testing.T) {
	for data, valid := range map[string]bool{
		"bw:1:5": true, "bx:1:999999999": true, "bv:1:5": true, "bo:1:5:1": true, "bo:1:5:25": true,
		"bj:1:5:9223372036854775807": true,
		"bw:1:0":                     false, "bw:0:5": false, "bw:1:1000000000": false, "bo:1:5:0": false, "bo:1:5": false,
		"bj:1:5:-1": false, "bj:1:5": false, "bv:1:5:6": false, "bx:1:x": false,
	} {
		_, known, ok := parseAction(data)
		if !known || ok != valid {
			t.Errorf("%q: known=%v valid=%v, want valid=%v", data, known, ok, valid)
		}
	}
}

// A list outlives the user's other drafts, and a newer list of its kind
// replaces the older.
func TestDraftsKeepLists(t *testing.T) {
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	s := NewDrafts(func() time.Time { return now })
	list, _ := s.Open(1, smartDraft{kind: draftBatch, hh: 7})
	bal, _ := s.Open(1, smartDraft{kind: draftBalances, hh: 7})
	var last smartDraft
	for range draftsPerUser * 2 {
		last, _ = s.Open(1, smartDraft{kind: draftBank, hh: 7})
	}
	for _, tok := range []int64{list.token, bal.token, last.token} {
		if _, ok := s.Get(1, 7, tok); !ok {
			t.Fatalf("draft %d dropped", tok)
		}
	}
	list2, _ := s.Open(1, smartDraft{kind: draftBatch, hh: 7})
	if _, ok := s.Get(1, 7, list.token); ok {
		t.Fatal("the older list kept")
	}
	if _, ok := s.Get(1, 7, list2.token); !ok {
		t.Fatal("the newer list dropped")
	}
	if _, ok := s.Get(1, 7, bal.token); !ok {
		t.Fatal("a list of the other kind dropped")
	}
}

// A balance list is its own kind of message; a single card needs a balance
// sign.
func TestClassifyBalances(t *testing.T) {
	for text, want := range map[string]smartKind{
		"🔷 HUMOCARD *8015\n💵 301'150.01 UZS\n\n🔷 HUMOCARD *7831\n💵 1'201'150.01 UZS": smartBalances,
		"🔷 HUMOCARD *8015\n💵 301'150.01 UZS":                                         smartBalances,
		"Karta *1234\nBalans: 1 500 000,00 soʻm":                                     smartBalances,
		"Karta *1234 bloklandi 3 kunga":                                              smartBankUnreadable,
		"💳 Karta: 1234\nBalans: 100":                                                 smartBankUnreadable,
	} {
		if got := classifySmart(text, true); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
}
