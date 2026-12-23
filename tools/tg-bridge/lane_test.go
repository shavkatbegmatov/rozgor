package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotd/td/bin"
	"github.com/gotd/td/tg"
)

const (
	testBot  = "humocardbot"
	notShown = -1
)

// fakeRozgor answers the ingest calls: status decides per attempt (0 = accept,
// notShown = read, but the draft did not reach the chat).
type fakeRozgor struct {
	mu        sync.Mutex
	status    func(text string) int
	attempts  map[string]int
	delivered []string
}

func (f *fakeRozgor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.attempts == nil {
		f.attempts = map[string]int{}
	}
	f.attempts[body.Text]++
	if f.status != nil {
		switch code := f.status(body.Text); code {
		case 0:
		case notShown:
			_, _ = w.Write([]byte(`{"status":"parsed"}`))
			return
		default:
			w.WriteHeader(code)
			return
		}
	}
	f.delivered = append(f.delivered, body.Text)
	_, _ = w.Write([]byte(`{"status":"draft_sent"}`))
}

func (f *fakeRozgor) setStatus(s func(string) int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = s
}

func (f *fakeRozgor) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.delivered)
}

func (f *fakeRozgor) tries(text string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.attempts[text]
}

// fakeTelegram serves messages.getHistory from a list (ascending by ID).
type fakeTelegram struct {
	mu       sync.Mutex
	messages []tg.MessageClass
	fail     int // the first calls that fail
	calls    int
	skipTo   int // the next getDifference skips to this pts (differenceTooLong)
}

func (f *fakeTelegram) Invoke(_ context.Context, in bin.Encoder, out bin.Decoder) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if state, ok := out.(*tg.UpdatesState); ok {
		*state = tg.UpdatesState{Pts: 1, Qts: 1, Date: 1, Seq: 1}
		return nil
	}
	if diff, ok := out.(*tg.UpdatesDifferenceBox); ok {
		diff.Difference = &tg.UpdatesDifferenceEmpty{Date: 1, Seq: 1}
		if f.skipTo > 0 {
			diff.Difference = &tg.UpdatesDifferenceTooLong{Pts: f.skipTo}
			f.skipTo = 0
		}
		return nil
	}
	req, ok := in.(*tg.MessagesGetHistoryRequest)
	if !ok {
		return errors.New("only messages.getHistory is allowed: the bridge is read-only")
	}
	f.calls++
	if f.calls <= f.fail {
		return errors.New("telegram is away")
	}
	var page []tg.MessageClass
	for _, m := range slices.Backward(f.messages) {
		if len(page) == req.Limit {
			break
		}
		if (req.OffsetID == 0 || m.GetID() < req.OffsetID) && m.GetID() > req.MinID {
			page = append(page, m)
		}
	}
	out.(*tg.MessagesMessagesBox).Messages = &tg.MessagesMessages{Messages: page}
	return nil
}

func message(id int, text string) *tg.Message {
	return &tg.Message{ID: id, Message: text, Date: int(time.Now().Unix())}
}

type rig struct {
	*Bridge
	server *fakeRozgor
	tele   *fakeTelegram
	path   string
}

func newRig(t *testing.T, cfg Config, history ...tg.MessageClass) *rig {
	t.Helper()
	server := &fakeRozgor{}
	srv := httptest.NewServer(server)
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := loadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BackfillLimit == 0 {
		cfg.BackfillLimit = 100
	}
	ing := newIngestClient(srv.URL, "rzi_tok", srv.Client())
	ing.backoff = 50 * time.Microsecond
	b := newBridge(cfg, st, ing, slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.retryMin, b.retryMax = time.Millisecond, 2*time.Millisecond
	return &rig{Bridge: b, server: server, tele: &fakeTelegram{messages: history}, path: path}
}

func (r *rig) api() *tg.Client { return tg.NewClient(r.tele) }

// start runs the bot's lane as the live mode does; the error comes on the channel.
func (r *rig) start(t *testing.T, l *lane) <-chan error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		done <- r.runLane(ctx, r.api(), l)
	}()
	t.Cleanup(func() { cancel(); <-finished })
	return done
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
	}
}

func wantDelivered(t *testing.T, r *rig, want ...string) {
	t.Helper()
	waitFor(t, "delivery of "+strings.Join(want, ", "), func() bool { return len(r.server.got()) >= len(want) })
	if got := r.server.got(); !slices.Equal(got, want) {
		t.Fatalf("delivered %q, want %q", got, want)
	}
}

// The server is away (a deploy) longer than Send's quick retries, and more
// messages come meanwhile: none is lost, the order is kept, each is sent once.
func TestOutageLosesNothing(t *testing.T) {
	for _, status := range []int{http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusNotFound} {
		r := newRig(t, Config{})
		if err := r.state.Mark(testBot, 9); err != nil {
			t.Fatal(err)
		}
		r.server.setStatus(func(string) int { return status })
		l := r.watch([]watchedBot{{Username: testBot, UserID: 1}})[0]
		r.start(t, l)

		l.add(10, "ten")
		// Well past maxRefused rounds: an absent server is waited for, not given up on.
		waitFor(t, "retries", func() bool { return r.server.tries("ten") > 5*maxRefused })
		l.add(11, "eleven")
		l.add(12, "twelve")
		if n := r.server.tries("eleven"); n != 0 || r.state.LastID(testBot) != 9 {
			t.Fatalf("HTTP %d: a later message overtook the waiting one (tries %d, cursor %d)", status, n, r.state.LastID(testBot))
		}

		r.server.setStatus(nil)
		wantDelivered(t, r, "ten", "eleven", "twelve")
		waitFor(t, "cursor", func() bool { return r.state.LastID(testBot) == 12 })
	}
}

// Missed messages go before a live one, even when Telegram fails at first.
func TestCatchUpBeforeLiveMessages(t *testing.T) {
	r := newRig(t, Config{}, message(3, "old"), message(5, "five"), message(6, "six"), message(7, "seven"))
	r.tele.fail = 3
	if err := r.state.Mark(testBot, 3); err != nil {
		t.Fatal(err)
	}
	l := r.watch([]watchedBot{{Username: testBot, UserID: 1}})[0]
	l.add(7, "seven") // came on the stream before the history was read
	r.start(t, l)
	wantDelivered(t, r, "five", "six", "seven")

	l.add(8, "eight")
	l.add(8, "eight")
	wantDelivered(t, r, "five", "six", "seven", "eight")
}

// What was waiting when the bridge stopped is still after the cursor.
func TestRestartContinuesFromCursor(t *testing.T) {
	r := newRig(t, Config{Once: true}, message(1, "one"), message(2, "two"), message(3, "three"))
	r.server.setStatus(func(text string) int {
		if text == "two" {
			return http.StatusServiceUnavailable
		}
		return 0
	})
	if err := r.state.Mark(testBot, 0); err != nil {
		t.Fatal(err)
	}
	run := func() error {
		l := newLane(watchedBot{Username: testBot, UserID: 1})
		return r.sync(context.Background(), r.api(), l)
	}
	if err := run(); err == nil || r.state.LastID(testBot) != 1 {
		t.Fatalf("err %v, cursor %d", err, r.state.LastID(testBot))
	}
	r.server.setStatus(nil)
	saved, err := loadState(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.state = saved
	if err := run(); err != nil {
		t.Fatal(err)
	}
	wantDelivered(t, r, "one", "two", "three")
}

// A message the server cannot handle, or cannot show, holds the later ones back
// only for a while.
func TestRefusedMessageIsSkippedEventually(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, notShown} {
		r := newRig(t, Config{})
		r.server.setStatus(func(text string) int {
			if text == "bad" {
				return status
			}
			return 0
		})
		l := r.watch([]watchedBot{{Username: testBot, UserID: 1}})[0]
		r.start(t, l)
		l.add(1, "bad")
		l.add(2, "good")
		wantDelivered(t, r, "good")
		if n, want := r.server.tries("bad"), maxRefused*(r.ingest.retries+1); n != want {
			t.Fatalf("status %d: attempts %d, want %d", status, n, want)
		}
		waitFor(t, "cursor", func() bool { return r.state.LastID(testBot) == 2 })
	}
}

// Right after a deploy the server reads messages before its bot can show them:
// the message waits for the bot instead of being counted as delivered.
func TestMessageWaitsForTheBot(t *testing.T) {
	r := newRig(t, Config{})
	r.server.setStatus(func(string) int { return notShown })
	l := r.watch([]watchedBot{{Username: testBot, UserID: 1}})[0]
	r.start(t, l)
	l.add(1, "one")
	l.add(2, "two")
	waitFor(t, "a second round", func() bool { return r.server.tries("one") > r.ingest.retries+1 })
	if r.state.LastID(testBot) != 0 || r.server.tries("two") != 0 {
		t.Fatalf("cursor %d, tries of the next %d", r.state.LastID(testBot), r.server.tries("two"))
	}
	r.server.setStatus(nil)
	wantDelivered(t, r, "one", "two")
}

// The live mode end to end, with gotd's own update manager: only the watched
// bot's incoming messages are sent, and a rejected token stops everything.
func TestListen(t *testing.T) {
	r := newRig(t, Config{}, message(5, "missed"))
	if err := r.state.Mark(testBot, 4); err != nil {
		t.Fatal(err)
	}
	gaps := r.stream()
	lanes := r.watch([]watchedBot{{Username: testBot, UserID: 1}})
	done := make(chan error, 1)
	go func() { done <- r.listen(t.Context(), gaps, r.api(), 99, lanes) }()
	wantDelivered(t, r, "missed")

	pts := 1
	push := func(userID int64, m *tg.Message) {
		pts++
		m.PeerID = &tg.PeerUser{UserID: userID}
		if err := gaps.Handle(t.Context(), &tg.Updates{
			Updates: []tg.UpdateClass{&tg.UpdateNewMessage{Message: m, Pts: pts, PtsCount: 1}},
			Users:   []tg.UserClass{&tg.User{ID: userID, AccessHash: 1}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	push(2, message(6, "somebody else"))
	push(1, &tg.Message{ID: 7, Message: "/start", Out: true})
	push(1, message(8, "live"))
	wantDelivered(t, r, "missed", "live")
	if n := r.server.tries("somebody else") + r.server.tries("/start"); n != 0 {
		t.Fatalf("%d messages that are not the bot's were sent", n)
	}

	// The computer slept: Telegram skips the updates of message 9, and the first
	// attempts to read it from the history fail. Message 10 has to wait for it.
	r.tele.mu.Lock()
	r.tele.messages = append(r.tele.messages, message(8, "live"), message(9, "slept through"))
	r.tele.skipTo, r.tele.fail = 50, r.tele.calls+3
	r.tele.mu.Unlock()
	if err := gaps.Handle(t.Context(), &tg.UpdatesTooLong{}); err != nil {
		t.Fatal(err)
	}
	pts = 50
	push(1, message(10, "awake"))
	wantDelivered(t, r, "missed", "live", "slept through", "awake")

	r.server.setStatus(func(string) int { return http.StatusUnauthorized })
	push(1, message(11, "after the token was revoked"))
	select {
	case err := <-done:
		if !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("listen did not stop")
	}
}

func TestRejectedTokenStopsTheLane(t *testing.T) {
	r := newRig(t, Config{})
	r.server.setStatus(func(string) int { return http.StatusUnauthorized })
	l := r.watch([]watchedBot{{Username: testBot, UserID: 1}})[0]
	done := r.start(t, l)
	l.add(1, "one")
	select {
	case err := <-done:
		if !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the lane did not stop")
	}
	if r.state.LastID(testBot) != 0 || r.server.tries("one") != 1 {
		t.Fatalf("cursor %d, tries %d", r.state.LastID(testBot), r.server.tries("one"))
	}
}

// The first run without a backfill sends only what comes later, also when the
// chat was empty, and a dry run never writes the state file.
func TestBaseline(t *testing.T) {
	ctx, bot := context.Background(), watchedBot{Username: testBot, UserID: 1}

	r := newRig(t, Config{}, message(4, "old"), message(5, "last"))
	if err := r.baseline(ctx, r.api(), bot); err != nil {
		t.Fatal(err)
	}
	r.tele.messages = append(r.tele.messages, message(6, "new"))
	r.start(t, r.watch([]watchedBot{bot})[0])
	wantDelivered(t, r, "new")

	empty := newRig(t, Config{})
	if err := empty.baseline(ctx, empty.api(), bot); err != nil {
		t.Fatal(err)
	}
	empty.tele.messages = append(empty.tele.messages, message(1, "first ever"))
	empty.start(t, empty.watch([]watchedBot{bot})[0])
	wantDelivered(t, empty, "first ever")

	dry := newRig(t, Config{DryRun: true}, message(4, "old"))
	if err := dry.baseline(ctx, dry.api(), bot); err != nil {
		t.Fatal(err)
	}
	l := newLane(bot)
	l.add(5, "new")
	if err := dry.sync(ctx, dry.api(), l); err != nil || dry.stats.DryRun != 1 || len(dry.server.got()) != 0 {
		t.Fatalf("dry run: err %v, stats %d, sent %q", err, dry.stats.DryRun, dry.server.got())
	}
	if _, err := os.Stat(dry.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a dry run wrote the state file: %v", err)
	}
}

func TestCatchUpPagesAndLimits(t *testing.T) {
	var history []tg.MessageClass
	for id := 1; id <= 250; id++ {
		switch {
		case id%50 == 0:
			history = append(history, &tg.MessageService{ID: id}) // takes a place in its page
		case id == 7:
			history = append(history, &tg.Message{ID: id, Message: "/start", Out: true, Date: int(time.Now().Unix())})
		default:
			history = append(history, message(id, "text"))
		}
	}
	ids := func(cfg Config, cursor int) []queued {
		r := newRig(t, cfg, history...)
		if err := r.state.Mark(testBot, cursor); err != nil {
			t.Fatal(err)
		}
		l := newLane(watchedBot{Username: testBot, UserID: 1})
		if err := r.catchUp(context.Background(), r.api(), l); err != nil {
			t.Fatal(err)
		}
		return l.items
	}

	all := ids(Config{BackfillLimit: 500}, 2)
	if len(all) != 243 || all[0].id != 3 || all[len(all)-1].id != 249 || !slices.IsSortedFunc(all, func(a, b queued) int { return a.id - b.id }) {
		t.Fatalf("all after the cursor: %d messages, %v … %v", len(all), all[0], all[len(all)-1])
	}
	if all[4].id != 7 || all[4].text != "" {
		t.Fatalf("the user's own message must not be sent: %+v", all[4])
	}
	if got := ids(Config{BackfillLimit: 10}, 2); len(got) != 10 || got[9].id != 249 {
		t.Fatalf("limit: %+v", got)
	}
	history[99] = &tg.Message{ID: 100, Message: "text", Date: int(time.Now().AddDate(0, 0, -5).Unix())}
	if got := ids(Config{BackfillLimit: 500, BackfillDays: 3}, 0); got[0].id != 101 {
		t.Fatalf("cutoff: starts at %d", got[0].id)
	}
}
