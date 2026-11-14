package bot

import (
	"context"
	"errors"
	mrand "math/rand/v2"
	"net/netip"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// fakeLogins mirrors auth.LoginLinks' decision rules in memory; the number
// rule itself is the real auth.MatchPick.
type fakeLogins struct {
	pending  map[string]auth.PendingRequest
	approved map[string]int64
	rejected map[string]bool
	blocked  bool
}

func (f *fakeLogins) Pending(_ context.Context, code string) (auth.PendingRequest, error) {
	p, ok := f.pending[code]
	if !ok {
		return auth.PendingRequest{}, auth.ErrLoginNotPending
	}
	return p, nil
}

func (f *fakeLogins) Approve(_ context.Context, code, pick string, tg auth.TelegramUser) (db.User, error) {
	p, ok := f.pending[code]
	if !ok {
		return db.User{}, auth.ErrLoginNotPending
	}
	if !auth.MatchPick(p.MatchCode, pick) {
		delete(f.pending, code)
		f.rejected[code] = true
		return db.User{}, auth.ErrMatchMismatch
	}
	if f.blocked {
		return db.User{}, auth.ErrBlocked
	}
	delete(f.pending, code)
	f.approved[code] = tg.ID
	return db.User{TelegramID: tg.ID}, nil
}

func (f *fakeLogins) Reject(_ context.Context, code string) error {
	if _, ok := f.pending[code]; !ok {
		return auth.ErrLoginNotPending
	}
	delete(f.pending, code)
	f.rejected[code] = true
	return nil
}

func newFake() *fakeLogins {
	return &fakeLogins{pending: map[string]auth.PendingRequest{}, approved: map[string]int64{}, rejected: map[string]bool{}}
}

func TestNumberChoices(t *testing.T) {
	for i := range 5000 {
		match := auth.NewMatchCode()
		intn := mrand.IntN
		if i%2 == 1 {
			// Adversarial source: keeps proposing the real code as a decoy.
			calls := 0
			m := int(match[0]-'0')*10 + int(match[1]-'0') - 10
			intn = func(n int) int {
				calls++
				if n == 90 && calls < 4 {
					return m
				}
				return mrand.IntN(n)
			}
		}
		got := numberChoices(match, intn)
		if len(got) != choiceCount {
			t.Fatalf("len %d", len(got))
		}
		seen, real := map[string]bool{}, 0
		for _, c := range got {
			if !auth.ValidMatchCode(c) || seen[c] {
				t.Fatalf("choices %v (match %s): invalid or duplicate", got, match)
			}
			seen[c] = true
			if c == match {
				real++
			}
		}
		if real != 1 {
			t.Fatalf("choices %v must contain the real code %s exactly once (decoys never equal it)", got, match)
		}
	}
	// The real code does not sit in a fixed position.
	pos := map[int]bool{}
	for range 300 {
		for i, c := range numberChoices("42", mrand.IntN) {
			if c == "42" {
				pos[i] = true
			}
		}
	}
	if len(pos) != choiceCount {
		t.Fatalf("real code positions: %v", pos)
	}
}

const testCode = "AbCdEfGhIjKlMnOpQrStUvWx" // same shape as a real 24-char login code

func TestLoginPrompt(t *testing.T) {
	f := newFake()
	f.pending[testCode] = auth.PendingRequest{
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/130.0 Safari/537.36",
		IP:        netip.MustParseAddr("203.0.113.7"),
		MatchCode: "57",
	}
	r, err := startLogin(context.Background(), f, "uz", testCode, mrand.IntN)
	if err != nil || r.Markup == nil || len(r.Markup.InlineKeyboard) != 2 {
		t.Fatalf("prompt: %+v %v", r, err)
	}
	for _, want := range []string{"Chrome · Windows", "203.0.113.7", "koʻrsatilgan raqamni tanlang", "boshqa birov yuborgan", "davom etmang"} {
		if !strings.Contains(r.Text, want) {
			t.Fatalf("prompt text lacks %q: %q", want, r.Text)
		}
	}
	nums := r.Markup.InlineKeyboard[0]
	if len(nums) != 3 {
		t.Fatalf("want 3 number buttons, got %+v", nums)
	}
	found := false
	for _, b := range nums {
		if b.CallbackData != "lp:"+testCode+":"+b.Text || len(b.CallbackData) > maxCallbackData {
			t.Fatalf("number button %+v", b)
		}
		found = found || b.Text == "57"
	}
	cancel := r.Markup.InlineKeyboard[1]
	if !found || len(cancel) != 1 || cancel[0].Text != "Bekor qilish" || cancel[0].CallbackData != "lc:"+testCode {
		t.Fatalf("buttons: %+v", r.Markup.InlineKeyboard)
	}

	f.pending["noip"] = auth.PendingRequest{MatchCode: "12"}
	r, _ = startLogin(context.Background(), f, "uz", "noip", mrand.IntN)
	if !strings.Contains(r.Text, "nomaʼlum qurilma") || !strings.Contains(r.Text, "IP manzil: nomaʼlum") {
		t.Fatalf("unknown device/IP: %q", r.Text)
	}
}

func TestDecideLogin(t *testing.T) {
	ctx := context.Background()
	from := auth.TelegramUser{ID: 42, FirstName: "A"}
	pending := func(f *fakeLogins, code, match string) { f.pending[code] = auth.PendingRequest{MatchCode: match} }

	t.Run("right pick approves", func(t *testing.T) {
		f := newFake()
		pending(f, "c1", "57")
		text, ok, err := decideLogin(ctx, f, "uz", "lp:c1:57", from)
		if err != nil || !ok || text != T("uz", msgLoginApproved) || f.approved["c1"] != 42 {
			t.Fatalf("%q %v %v", text, ok, err)
		}
		// Already decided: a second press changes nothing.
		if text, _, _ := decideLogin(ctx, f, "uz", "lp:c1:57", from); text != T("uz", msgLoginNotPending) {
			t.Fatalf("second press: %q", text)
		}
	})

	t.Run("wrong pick rejects without a second attempt", func(t *testing.T) {
		f := newFake()
		pending(f, "c2", "57")
		text, ok, err := decideLogin(ctx, f, "uz", "lp:c2:75", from)
		if err != nil || !ok || text != T("uz", msgLoginMismatch) || !f.rejected["c2"] || f.approved["c2"] != 0 {
			t.Fatalf("%q %v %v", text, ok, err)
		}
		if !strings.Contains(text, "mos kelmadi") {
			t.Fatalf("mismatch text: %q", text)
		}
		if text, _, _ := decideLogin(ctx, f, "uz", "lp:c2:57", from); text != T("uz", msgLoginNotPending) || f.approved["c2"] != 0 {
			t.Fatalf("retry after wrong pick: %q", text)
		}
	})

	t.Run("cancel rejects", func(t *testing.T) {
		f := newFake()
		pending(f, "c3", "57")
		text, _, err := decideLogin(ctx, f, "uz", "lc:c3", from)
		if err != nil || text != T("uz", msgLoginRejected) || !f.rejected["c3"] {
			t.Fatalf("%q %v", text, err)
		}
	})

	t.Run("expired or unknown", func(t *testing.T) {
		f := newFake() // nothing pending: what the service reports after expiry
		for _, data := range []string{"lp:gone:57", "lc:gone"} {
			if text, ok, err := decideLogin(ctx, f, "uz", data, from); err != nil || !ok || text != T("uz", msgLoginNotPending) {
				t.Fatalf("%s: %q %v %v", data, text, ok, err)
			}
		}
		if r, _ := startLogin(ctx, f, "uz", "gone", mrand.IntN); r.Markup != nil || r.Text != T("uz", msgLoginNotPending) {
			t.Fatalf("prompt for expired code: %+v", r)
		}
	})

	t.Run("blocked", func(t *testing.T) {
		f := newFake()
		pending(f, "c4", "57")
		f.blocked = true
		if text, _, _ := decideLogin(ctx, f, "uz", "lp:c4:57", from); text != T("uz", msgUserBlocked) {
			t.Fatalf("blocked: %q", text)
		}
	})

	t.Run("foreign or malformed data", func(t *testing.T) {
		for _, data := range []string{"other", "lp:", "lp:c1", "lp::57", "lc:", "login:a:c1"} {
			if _, ok, _ := decideLogin(ctx, newFake(), "uz", data, from); ok {
				t.Fatalf("%q must be ignored", data)
			}
		}
	})

	t.Run("oversized code gets no buttons", func(t *testing.T) {
		long := strings.Repeat("a", 60)
		f := newFake()
		pending(f, long, "57")
		if r, _ := startLogin(ctx, f, "uz", long, mrand.IntN); r.Markup != nil {
			t.Fatal("callback data would exceed 64 bytes")
		}
	})
}

func TestDecideLoginInternalError(t *testing.T) {
	text, ok, err := decideLogin(context.Background(), &errLogins{newFake()}, "uz", "lc:x", auth.TelegramUser{})
	if err == nil || !ok || text != T("uz", msgInternalError) {
		t.Fatalf("got %q %v %v", text, ok, err)
	}
}

type errLogins struct{ *fakeLogins }

func (*errLogins) Reject(context.Context, string) error { return errors.New("db down") }
