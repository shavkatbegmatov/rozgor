package household_test

import (
	"context"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func setLocale(t *testing.T, st *store.Store, u *db.User, locale string) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), "UPDATE users SET locale = $2 WHERE id = $1", u.ID, locale); err != nil {
		t.Fatal(err)
	}
	u.Locale = locale
}

// categoryNames is system_key → name of the household's seeded categories.
func categoryNames(t *testing.T, st *store.Store, householdID int64) map[string]string {
	t.Helper()
	rows, err := st.Pool.Query(context.Background(),
		"SELECT system_key, name FROM categories WHERE household_id = $1 AND system_key IS NOT NULL", householdID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, n string
		if err := rows.Scan(&k, &n); err != nil {
			t.Fatal(err)
		}
		out[k] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func walletName(t *testing.T, st *store.Store, memberID int64) string {
	t.Helper()
	return scalarText(t, st, "SELECT name FROM accounts WHERE owner_member_id = $1 AND type = 'cash'", memberID)
}

// Every system_key the migrations seed has a default name, with the same
// Uzbek text — otherwise a new language would leave it in Uzbek.
func TestDefaultNamesCoverSeeds(t *testing.T) {
	h := newHome(t)
	names := categoryNames(t, h.st, h.id)
	if len(names) != 26 {
		t.Fatalf("seeded %d categories", len(names))
	}
	for k, n := range names {
		if uz, ok := i18n.DefaultUZ(k); !ok || uz != n {
			t.Errorf("%s: seeded %q, i18n default %q (%v)", k, n, uz, ok)
		}
	}
	if uz, _ := i18n.DefaultUZ(i18n.CashWallet); scalarText(t, h.st,
		"SELECT name FROM accounts WHERE household_id = $1 AND type = 'cash'", h.id) != uz {
		t.Error("the seeded wallet is not the i18n default")
	}
}

func TestDefaultsInCreatorLanguage(t *testing.T) {
	ctx := context.Background()
	st := testdb.Store(t)
	svc := &household.Service{Store: st}
	for _, l := range []string{i18n.RU, i18n.UZCyrl} {
		u := newUser(t, st, "Ota")
		setLocale(t, st, &u, l)
		d, err := svc.Create(ctx, u, household.CreateInput{Name: "Uy", DisplayName: "Ota", BaseCurrency: "UZS", Timezone: "Asia/Tashkent"})
		if err != nil {
			t.Fatal(err)
		}
		names := categoryNames(t, st, d.ID)
		if len(names) != 26 {
			t.Fatalf("%s: %d categories", l, len(names))
		}
		for k, n := range names {
			if want, _ := i18n.DefaultName(l, k); n != want {
				t.Errorf("%s: %s = %q, want %q", l, k, n, want)
			}
		}
		owner := scalar(t, st, "SELECT id FROM memberships WHERE household_id = $1 AND user_id = $2", d.ID, u.ID)
		if want, _ := i18n.DefaultName(l, i18n.CashWallet); walletName(t, st, owner) != want {
			t.Errorf("%s: wallet %q, want %q", l, walletName(t, st, owner), want)
		}
	}
}

func TestMemberWalletInTheirLanguage(t *testing.T) {
	ctx := context.Background()
	h := newHome(t) // an Uzbek household

	// A Russian-speaking member joins: their wallet is in Russian, the
	// household's categories stay as they are.
	guest := newUser(t, h.st, "Gost")
	setLocale(t, h.st, &guest, i18n.RU)
	p, err := h.svc.AcceptInvite(ctx, h.invite(t, household.InviteInput{Role: "adult"}), tgUser(guest))
	if err != nil {
		t.Fatal(err)
	}
	if got := walletName(t, h.st, p.MemberID); got != "Наличные" {
		t.Fatalf("joined wallet %q", got)
	}
	if got := categoryNames(t, h.st, h.id)["food"]; got != "Oziq-ovqat" {
		t.Fatalf("household category renamed: %q", got)
	}

	// A virtual member is named in the language of whoever adds them.
	setLocale(t, h.st, &h.owner, i18n.UZCyrl)
	grandma, err := h.svc.AddVirtualMember(ctx, h.owner.ID, h.id, "Buvi", "adult")
	if err != nil {
		t.Fatal(err)
	}
	if got := walletName(t, h.st, grandma.ID); got != "Нақд пул" {
		t.Fatalf("virtual wallet %q", got)
	}

	// Taking over the virtual member keeps the wallet as it is.
	heir := newUser(t, h.st, "Buvijon") // Uzbek
	if _, err := h.svc.AcceptInvite(ctx, h.invite(t, household.InviteInput{Role: "adult", MemberID: &grandma.ID}), tgUser(heir)); err != nil {
		t.Fatal(err)
	}
	if got := walletName(t, h.st, grandma.ID); got != "Нақд пул" {
		t.Fatalf("taken-over wallet renamed: %q", got)
	}

	// An Uzbek member: unchanged behaviour.
	uzbek := newUser(t, h.st, "Ali")
	p, err = h.svc.AcceptInvite(ctx, h.invite(t, household.InviteInput{Role: "viewer"}), tgUser(uzbek))
	if err != nil {
		t.Fatal(err)
	}
	if got := walletName(t, h.st, p.MemberID); got != "Naqd pul" {
		t.Fatalf("uzbek wallet %q", got)
	}
}
