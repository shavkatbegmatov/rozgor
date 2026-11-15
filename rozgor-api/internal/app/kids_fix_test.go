package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// TestChildDebtMasked: a parent's debt movement on the kid's wallet shows
// the kid no debt link, and the debtId filter shows it nothing.
func TestChildDebtMasked(t *testing.T) {
	w := newKidsWorld(t)
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	debt := w.freshDebt()
	r := w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_out", "amountMinor": 300, "accountId": w.kidCash, "debtId": debt}, nil)
	expect(t, "parent's debt_out from the kid's wallet", r, 201, "")
	id := num(r, "id")
	if num(r, "debtId") != debt {
		t.Fatalf("parent sees the debt: %s", r.raw)
	}
	g := w.kid.do("GET", w.pa+"/transactions/"+s(id), nil, nil)
	if g.status != 200 || g.body["debtId"] != nil || g.body["debtDeltaMinor"] != nil {
		t.Fatalf("kid's view of the debt movement: %s", g.raw)
	}
	for _, k := range []string{"debtId", "debtDeltaMinor"} {
		if _, ok := g.body[k]; !ok {
			t.Fatalf("%s missing (must be null): %s", k, g.raw)
		}
	}
	l := w.kid.do("GET", w.pa+"/transactions?limit=100", nil, nil)
	found := false
	for _, it := range l.body["items"].([]any) {
		tx := it.(map[string]any)
		if int64(tx["id"].(float64)) == id {
			found = true
		}
		if tx["debtId"] != nil || tx["debtDeltaMinor"] != nil {
			t.Fatalf("debt link in the kid's history: %v", tx)
		}
	}
	if !found {
		t.Fatalf("the movement on its wallet is not in the kid's history: %s", l.raw)
	}
	if f := w.kid.do("GET", w.pa+"/transactions?debtId="+s(debt), nil, nil); f.status != 200 || len(f.body["items"].([]any)) != 0 {
		t.Fatalf("debtId filter for the kid: %s", f.raw)
	}
	// The parent's view is untouched.
	if f := w.owner.do("GET", w.pa+"/transactions?debtId="+s(debt), nil, nil); len(f.body["items"].([]any)) < 2 {
		t.Fatalf("debtId filter for the parent: %s", f.raw)
	}
}

// TestChildTightenedPolicies: the three policies the migration tightens for
// a real child, directly in SQL as the application role.
func TestChildTightenedPolicies(t *testing.T) {
	w := newKidsWorld(t)
	ctx := context.Background()
	sqlID(t, w.st, "INSERT INTO household_chats (household_id, chat_id, title, linked_by) VALUES ($1, $2, 'A guruh', $3) RETURNING id",
		w.a, chatSeq.Add(-1), w.owner.memberID)
	enqueue := `INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key, send_after)
		VALUES ($1, $2, $3, '{}'::jsonb, $4, now())`
	for i, kind := range []string{"household_backup", "export_csv", "confirm_request", "reading_photo", "utility_anomaly"} {
		asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
			if _, err := tx.Exec(ctx, enqueue, w.a, w.owner.userID, kind, "forged:"+strconv.Itoa(i)); err == nil || !strings.Contains(err.Error(), "row-level security") {
				t.Fatalf("a child queued %s: %v", kind, err)
			}
		})
	}
	asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
		if _, err := tx.Exec(ctx, enqueue, w.a, w.owner.userID, "confirm_rejected", "legit:1"); err != nil {
			t.Fatalf("a child's confirm_rejected: %v", err)
		}
	})
	audit := `INSERT INTO audit_log (household_id, actor_member_id, action, entity_id) VALUES ($1, $2, $3, 1)`
	for _, action := range []string{"member.update", "invite.create", "household.update", "account.create", "member.leavex"} {
		asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
			if _, err := tx.Exec(ctx, audit, w.a, w.kid.memberID, action); err == nil || !strings.Contains(err.Error(), "row-level security") {
				t.Fatalf("a child wrote audit %s: %v", action, err)
			}
		})
	}
	for _, action := range []string{"transaction.create", "goal.update", "member.leave"} {
		asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
			if _, err := tx.Exec(ctx, audit, w.a, w.kid.memberID, action); err != nil {
				t.Fatalf("a child's audit %s: %v", action, err)
			}
		})
	}
	asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
		if n := count(t, tx, "SELECT count(*) FROM household_chats"); n != 0 {
			t.Fatalf("household_chats visible to a child: %d", n)
		}
	})
	asApp(t, w.world, w.owner.userID, func(tx pgx.Tx) {
		if n := count(t, tx, "SELECT count(*) FROM household_chats WHERE household_id = $1", w.a); n != 1 {
			t.Fatalf("household_chats for the parent: %d", n)
		}
	})
}

type captured struct {
	mu  sync.Mutex
	got []notify.Notification
}

func (c *captured) Enabled() bool { return true }

func (c *captured) Notify(_ context.Context, n notify.Notification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, n)
	return nil
}

// TestChildRejectReachesParent: the kid rejects the parent's transfer
// through the API, and the scheduler delivers the notice to the parent.
func TestChildRejectReachesParent(t *testing.T) {
	w := newKidsWorld(t)
	r := w.kid.do("POST", w.pa+"/transactions/"+strconv.FormatInt(w.allowance, 10)+"/confirm", map[string]any{"accept": false}, nil)
	if r.status != 200 || r.body["confirmStatus"] != "rejected" {
		t.Fatalf("kid rejects: %s", r.raw)
	}
	c := &captured{}
	s := &notify.Scheduler{Store: w.st, Notifier: c, Now: func() time.Time { return time.Now().Add(time.Minute) }}
	// The package's database holds other tests' rows too: deliver until
	// nothing is left.
	for range 100 {
		sent, failed, err := s.Deliver(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if sent+failed == 0 {
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range c.got {
		if n.Kind == notify.KindConfirmRejected && n.UserID == w.owner.userID &&
			strings.Contains(string(n.Payload), `"transactionId": `+strconv.FormatInt(w.allowance, 10)) {
			return
		}
	}
	t.Fatalf("the parent got no rejection notice (%d delivered)", len(c.got))
}

// TestNoQueryOrShareBodyInLogs: the access log carries the path only — a
// share target opened as /tx/bank?text=… never logs the bank text — and a
// share-target POST no service worker took is a 303 with nothing logged.
func TestNoQueryOrShareBodyInLogs(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}), &slog.HandlerOptions{Level: slog.LevelDebug}))
	prev := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(prev)
	st := testdb.Store(t)
	cfg, err := config.Load(func(k string) string { return devEnv[k] })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(Deps{Config: cfg, Store: st, Version: "test", Log: logger}).Handler)
	defer srv.Close()
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, p := range []string{"/tx/bank?text=MAXFIY1+50000+UZS", "/api/v1/config?x=MAXFIY2", "/sw.js?v=MAXFIY3"} {
		res, err := noRedirect.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		res.Body.Close()
	}
	res, err := noRedirect.Post(srv.URL+"/share-target", "application/x-www-form-urlencoded", strings.NewReader("text=Oplata+MAXFIY4+50+000+UZS"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 303 || res.Header.Get("Location") != "/tx/bank" || res.Header.Get("Cache-Control") != "no-store" || bytes.Contains(body, []byte("MAXFIY")) {
		t.Fatalf("share target: %d %v %q", res.StatusCode, res.Header, body)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Contains(buf.String(), "MAXFIY") {
		t.Fatalf("a query or a body reached the log:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "path=/tx/bank") {
		t.Fatalf("no access log line:\n%s", buf.String())
	}
}
