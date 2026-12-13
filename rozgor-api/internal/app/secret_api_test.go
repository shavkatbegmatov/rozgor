package app

import (
	"archive/zip"
	"context"
	"encoding/json"
	"io"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

var tashkentZone = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Tashkent")
	if err != nil {
		panic(err)
	}
	return loc
}()

// secretWorld: in household A the adult records a secret gift; everyone else
// (the owner role included) must not learn what it was until the reveal.
type secretWorld struct {
	*world
	author             actor
	gifts, secretCat   int64
	tx                 int64
	until              time.Time
	giftBudget, budget int64
	from, to           string // a range around now (RFC 3339, query-escaped)
	month              string // the current month in Asia/Tashkent
}

const secretNote = "Velosiped Aliga tugʻilgan kuniga"

func newSecretWorld(t *testing.T) *secretWorld {
	w := &secretWorld{world: newWorld(t)}
	w.author = w.roles["adult"]
	w.gifts = sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'gifts'", w.a)
	now := time.Now()
	w.from = url.QueryEscape(now.Add(-72 * time.Hour).UTC().Format(time.RFC3339))
	w.to = url.QueryEscape(now.Add(72 * time.Hour).UTC().Format(time.RFC3339))
	w.month = now.In(tashkentZone).Format("2006-01")
	y, m, d := now.In(tashkentZone).Date()
	w.until = time.Date(y, m, d, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 5)

	o := w.owner
	expect(t, "income", o.do("POST", w.pa+"/transactions", map[string]any{"type": "income", "amountMinor": 10_000_000, "accountId": w.cashA, "categoryId": w.salaryA}, nil), 201, "")
	r := o.do("POST", w.pa+"/budgets", map[string]any{"categoryId": w.gifts, "amountMinor": 1_000_000}, nil)
	expect(t, "gift budget", r, 201, "")
	w.giftBudget = num(r, "id")
	r = o.do("POST", w.pa+"/budgets", map[string]any{"amountMinor": 100_000_000}, nil)
	expect(t, "general budget", r, 201, "")
	w.budget = num(r, "id")

	r = w.author.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 2_500_000, "accountId": w.cashA, "categoryId": w.gifts,
		"note": secretNote, "secretUntil": w.until.Format(time.DateOnly),
	}, nil)
	expect(t, "secret expense", r, 201, "")
	w.tx = num(r, "id")
	if r.body["secret"] != true || num(r, "categoryId") != w.gifts || r.body["note"] != secretNote ||
		r.body["secretUntil"] != w.until.Format(time.DateOnly) {
		t.Fatalf("author's create response: %s", r.raw)
	}
	w.secretCat = sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'secret'", w.a)
	return w
}

func (w *secretWorld) txPath() string { return w.pa + "/transactions/" + strconv.FormatInt(w.tx, 10) }

// noLeakOf fails when a response carries the hidden note or the real
// category of the secret expense.
func (w *secretWorld) noLeakOf(what string, r resp) {
	w.t.Helper()
	if strings.Contains(r.raw, "Velosiped") || strings.Contains(r.raw, "Sovgʻalar") {
		w.t.Fatalf("%s: hidden data in the response: %s", what, r.raw)
	}
}

func itemsOf(r resp) []map[string]any {
	raw, _ := r.body["items"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, it := range raw {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func numOf(m map[string]any, key string) int64 {
	v, _ := m[key].(float64)
	return int64(v)
}

// sealedTx checks one Transaction object as everyone but the author sees it.
func (w *secretWorld) sealedTx(what string, m map[string]any) {
	w.t.Helper()
	if m["secret"] != true || numOf(m, "categoryId") != w.secretCat || m["note"] != "" || m["secretUntil"] != nil ||
		numOf(m, "amountMinor") != 2_500_000 || numOf(m, "accountId") != w.cashA {
		w.t.Fatalf("%s: %v", what, m)
	}
}

func (w *secretWorld) categoryAmount(r resp, list string, cat int64) int64 {
	var n int64
	raw, _ := r.body[list].([]any)
	for _, it := range raw {
		m, _ := it.(map[string]any)
		if numOf(m, "categoryId") == cat {
			n += numOf(m, "amountMinor")
		}
	}
	return n
}

func (w *secretWorld) budgetSpent(r resp, id int64) int64 {
	for _, b := range itemsOf(r) {
		if numOf(b, "id") == id {
			return numOf(b, "spentMinor")
		}
	}
	w.t.Fatalf("budget %d missing: %s", id, r.raw)
	return 0
}

func (w *secretWorld) breakdownExpense(r resp, key string) int64 {
	var n int64
	for _, it := range itemsOf(r) {
		if it["key"] == key {
			n += numOf(it, "expenseMinor")
		}
	}
	return n
}

// Every read path of the API before the reveal: the author sees the real
// data only in the transaction endpoints; everyone else — owner, proxy,
// viewer — sees "Sirli xarajat", an empty note and no date, everywhere.
// Aggregates are the same for all, the author included.
func TestSecretExpenseReadPathsAPI(t *testing.T) {
	w := newSecretWorld(t)
	others := map[string]actor{"owner": w.owner, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"]}

	// The author's own transaction views.
	r := w.author.do("GET", w.txPath(), nil, nil)
	expect(t, "author detail", r, 200, "")
	if r.body["secret"] != true || num(r, "categoryId") != w.gifts || r.body["note"] != secretNote || r.body["secretUntil"] != w.until.Format(time.DateOnly) {
		t.Fatalf("author detail: %s", r.raw)
	}
	r = w.author.do("GET", w.pa+"/transactions?type=expense", nil, nil)
	expect(t, "author history", r, 200, "")
	if !strings.Contains(r.raw, "Velosiped") {
		t.Fatalf("author history misses the real note: %s", r.raw)
	}

	for name, a := range others {
		r := a.do("GET", w.txPath(), nil, nil)
		expect(t, name+" detail", r, 200, "")
		w.noLeakOf(name+" detail", r)
		w.sealedTx(name+" detail", r.body)

		r = a.do("GET", w.pa+"/transactions", nil, nil)
		expect(t, name+" history", r, 200, "")
		w.noLeakOf(name+" history", r)
		found := false
		for _, it := range itemsOf(r) {
			if numOf(it, "id") == w.tx {
				w.sealedTx(name+" history row", it)
				found = true
			}
		}
		if !found {
			t.Fatalf("%s history misses the secret expense", name)
		}
		for _, q := range []string{"categoryId=" + strconv.FormatInt(w.gifts, 10), "q=Velosiped"} {
			r = a.do("GET", w.pa+"/transactions?"+q, nil, nil)
			expect(t, name+" filtered history", r, 200, "")
			if len(itemsOf(r)) != 0 {
				t.Fatalf("%s: history filtered by %s finds it: %s", name, q, r.raw)
			}
		}
	}

	// Aggregates: the same for everyone, the author included.
	all := map[string]actor{"author": w.author, "owner": w.owner, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"]}
	for name, a := range all {
		r := a.do("GET", w.pa+"/summary?from="+w.from+"&to="+w.to, nil, nil)
		expect(t, name+" summary", r, 200, "")
		w.noLeakOf(name+" summary", r)
		if w.categoryAmount(r, "byCategory", w.secretCat) != 2_500_000 || w.categoryAmount(r, "byCategory", w.gifts) != 0 {
			t.Fatalf("%s summary: %s", name, r.raw)
		}

		r = a.do("GET", w.pa+"/analytics/breakdown?by=category&from="+w.from+"&to="+w.to, nil, nil)
		expect(t, name+" breakdown", r, 200, "")
		if w.breakdownExpense(r, strconv.FormatInt(w.secretCat, 10)) != 2_500_000 || w.breakdownExpense(r, strconv.FormatInt(w.gifts, 10)) != 0 {
			t.Fatalf("%s breakdown: %s", name, r.raw)
		}
		r = a.do("GET", w.pa+"/analytics/monthly?from="+w.month+"&to="+w.month, nil, nil)
		expect(t, name+" monthly", r, 200, "")
		if items := itemsOf(r); len(items) != 1 || numOf(items[0], "expenseMinor") != 2_500_000 {
			t.Fatalf("%s monthly (the amount counts as spending): %s", name, r.raw)
		}

		r = a.do("GET", w.pa+"/budgets", nil, nil)
		expect(t, name+" budgets", r, 200, "")
		if w.budgetSpent(r, w.giftBudget) != 0 || w.budgetSpent(r, w.budget) != 2_500_000 {
			t.Fatalf("%s budgets: the category budget must not count it, the general one must: %s", name, r.raw)
		}

		r = a.do("GET", w.pa+"/export/transactions.csv?from="+w.from+"&to="+w.to, nil, nil)
		expect(t, name+" csv", r, 200, "")
		w.noLeakOf(name+" csv", r)
		if !strings.Contains(r.raw, "Sirli xarajat") {
			t.Fatalf("%s csv lacks the bucket: %s", name, r.raw)
		}

		// The Excel export (#19) reads the same sealed rows.
		r = a.do("GET", w.pa+"/export/transactions.xlsx?from="+w.from+"&to="+w.to, nil, nil)
		expect(t, name+" xlsx", r, 200, "")
		sheet := xlsxSheet(t, r.raw)
		if strings.Contains(sheet, "Velosiped") || strings.Contains(sheet, "Sovgʻalar") {
			t.Fatalf("%s xlsx: hidden data in the sheet: %s", name, sheet)
		}
		if !strings.Contains(sheet, "Sirli xarajat") {
			t.Fatalf("%s xlsx lacks the bucket: %s", name, sheet)
		}
	}

	// The household copy (owner only): the transaction in the bucket, no note.
	r = w.owner.do("GET", w.pa+"/export/household.json", nil, nil)
	expect(t, "household json", r, 200, "")
	if strings.Contains(r.raw, "Velosiped") { // (its category list names every category)
		t.Fatalf("household json carries the hidden note: %s", r.raw)
	}
	var doc struct {
		Transactions []map[string]any `json:"transactions"`
	}
	if err := json.Unmarshal([]byte(r.raw), &doc); err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, tx := range doc.Transactions {
		if numOf(tx, "id") == w.tx {
			seen = true
			if numOf(tx, "categoryId") != w.secretCat || tx["note"] != "" {
				t.Fatalf("household json transaction: %v", tx)
			}
		}
	}
	if !seen {
		t.Fatal("household json misses the secret expense")
	}

	// Balances are the same for the author and the others.
	ra := w.author.do("GET", w.pa+"/accounts", nil, nil)
	ro := w.owner.do("GET", w.pa+"/accounts", nil, nil)
	if ra.raw != ro.raw {
		t.Fatalf("accounts differ:\nauthor %s\nowner  %s", ra.raw, ro.raw)
	}
}

// Odatdagidan koʻp (analytics/unusual) never names the "Sirli xarajat"
// category, for its author neither: sealed gifts far above their usual are
// no item, while open transport with the very same history is one.
func TestSecretExpenseUnusualAPI(t *testing.T) {
	w := newSecretWorld(t)
	transport := sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'transport'", w.a)
	// 100 000 on the 1st of each of the three previous months (compared
	// whatever today's day is); 2 500 000 this month, like the secret gift.
	now := time.Now().In(tashkentZone)
	for i := 1; i <= 3; i++ {
		on := time.Date(now.Year(), now.Month()-time.Month(i), 1, 12, 0, 0, 0, tashkentZone).Format(time.RFC3339)
		expect(t, "secret history", w.author.do("POST", w.pa+"/transactions", map[string]any{
			"type": "expense", "amountMinor": 100_000, "accountId": w.cashA, "categoryId": w.gifts,
			"secretUntil": w.until.Format(time.DateOnly), "occurredAt": on,
		}, nil), 201, "")
		expect(t, "transport history", w.owner.do("POST", w.pa+"/transactions", map[string]any{
			"type": "expense", "amountMinor": 100_000, "accountId": w.cashA, "categoryId": transport, "occurredAt": on,
		}, nil), 201, "")
	}
	expect(t, "transport now", w.owner.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 2_500_000, "accountId": w.cashA, "categoryId": transport,
	}, nil), 201, "")

	for name, a := range map[string]actor{"author": w.author, "owner": w.owner, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"]} {
		r := a.do("GET", w.pa+"/analytics/unusual?month="+w.month, nil, nil)
		expect(t, name+" unusual", r, 200, "")
		w.noLeakOf(name+" unusual", r)
		items := itemsOf(r)
		if len(items) != 1 || numOf(items[0], "categoryId") != transport || numOf(items[0], "amountMinor") != 2_500_000 ||
			numOf(items[0], "usualMinor") != 100_000 {
			t.Fatalf("%s: only transport, never the secret category %d: %s", name, w.secretCat, r.raw)
		}
	}
}

// Byudjet takliflari (budgets/suggestions) never name the "Sirli xarajat"
// category, for its author neither: sealed gifts in each of the three whole
// months before this one count in the general limit only, while open
// transport with the very same history is a category limit. (Proxy and
// viewer may not ask: TestPlanningRolesAndIsolation.)
func TestSecretExpenseBudgetSuggestionsAPI(t *testing.T) {
	w := newSecretWorld(t)
	transport := sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'transport'", w.a)
	now := time.Now().In(tashkentZone)
	for i := 1; i <= 3; i++ {
		on := time.Date(now.Year(), now.Month()-time.Month(i), 1, 12, 0, 0, 0, tashkentZone).Format(time.RFC3339)
		expect(t, "secret history", w.author.do("POST", w.pa+"/transactions", map[string]any{
			"type": "expense", "amountMinor": 100_000, "accountId": w.cashA, "categoryId": w.gifts,
			"note": secretNote, "secretUntil": w.until.Format(time.DateOnly), "occurredAt": on,
		}, nil), 201, "")
		expect(t, "transport history", w.owner.do("POST", w.pa+"/transactions", map[string]any{
			"type": "expense", "amountMinor": 100_000, "accountId": w.cashA, "categoryId": transport, "occurredAt": on,
		}, nil), 201, "")
	}

	for name, a := range map[string]actor{"author": w.author, "owner": w.owner} {
		r := a.do("GET", w.pa+"/budgets/suggestions", nil, nil)
		expect(t, name+" suggestions", r, 200, "")
		w.noLeakOf(name+" suggestions", r)
		items := itemsOf(r)
		months := func(it map[string]any) []int64 {
			raw, _ := it["monthsMinor"].([]any)
			out := make([]int64, 0, len(raw))
			for _, v := range raw {
				f, _ := v.(float64)
				out = append(out, int64(f))
			}
			return out
		}
		if len(items) != 2 ||
			items[0]["categoryId"] != nil || items[0]["currency"] != "UZS" || numOf(items[0], "usualMinor") != 200_000 ||
			numOf(items[0], "suggestedMinor") != 200_000 || !slices.Equal(months(items[0]), []int64{200_000, 200_000, 200_000}) ||
			numOf(items[1], "categoryId") != transport || items[1]["currency"] != "UZS" || numOf(items[1], "usualMinor") != 100_000 ||
			numOf(items[1], "suggestedMinor") != 100_000 || !slices.Equal(months(items[1]), []int64{100_000, 100_000, 100_000}) {
			t.Fatalf("%s: the general limit and transport, never the secret category %d nor gifts %d: %s", name, w.secretCat, w.gifts, r.raw)
		}
	}
}

// Tez yozish (frequent-expenses) never offers a sealed expense, its author's
// neither: not as "Sirli xarajat" nor as its real category. Once opened, the
// same expenses are an ordinary habit.
func TestSecretExpenseFrequentAPI(t *testing.T) {
	w := newSecretWorld(t)
	transport := sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'transport'", w.a)
	r := w.author.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 300_000, "accountId": w.cashA, "categoryId": w.gifts,
		"note": secretNote, "secretUntil": w.until.Format(time.DateOnly),
	}, nil)
	expect(t, "second secret", r, 201, "")
	second := num(r, "id")
	for range 2 {
		expect(t, "transport", w.author.do("POST", w.pa+"/transactions", map[string]any{
			"type": "expense", "amountMinor": 5_000, "accountId": w.cashA, "categoryId": transport,
		}, nil), 201, "")
	}

	pairs := func(a actor, what string) []map[string]any {
		t.Helper()
		r := a.do("GET", w.pa+"/frequent-expenses", nil, nil)
		expect(t, what, r, 200, "")
		w.noLeakOf(what, r)
		return itemsOf(r)
	}
	items := pairs(w.author, "author")
	if len(items) != 1 || numOf(items[0], "categoryId") != transport || numOf(items[0], "accountId") != w.cashA || numOf(items[0], "count") != 2 {
		t.Fatalf("author: only transport, neither the secret category %d nor gifts %d: %v", w.secretCat, w.gifts, items)
	}
	if items := pairs(w.owner, "owner"); len(items) != 0 {
		t.Fatalf("owner records none of these: %v", items)
	}

	for _, id := range []int64{w.tx, second} {
		expect(t, "open", w.author.do("PATCH", w.pa+"/transactions/"+strconv.FormatInt(id, 10), map[string]any{"secretUntil": nil}, nil), 200, "")
	}
	r = w.author.do("GET", w.pa+"/frequent-expenses", nil, nil)
	expect(t, "author after opening", r, 200, "")
	found := false
	for _, it := range itemsOf(r) {
		if numOf(it, "categoryId") == w.secretCat {
			t.Fatalf("the secret category after opening: %s", r.raw)
		}
		found = found || (numOf(it, "categoryId") == w.gifts && numOf(it, "accountId") == w.cashA && numOf(it, "count") == 2)
	}
	if !found || len(itemsOf(r)) != 2 {
		t.Fatalf("opened gifts are an ordinary habit: %s", r.raw)
	}
}

// Changes before the reveal: only the author; another household and the
// child (whose wallet it does not touch) do not see it at all.
func TestSecretExpenseChangesAndIsolationAPI(t *testing.T) {
	w := newSecretWorld(t)
	for _, name := range []string{"proxy", "viewer"} {
		a := w.roles[name]
		expect(t, name+" patch", a.do("PATCH", w.txPath(), map[string]any{"note": "x"}, nil), 403, httpx.CodeForbidden)
		expect(t, name+" delete", a.do("DELETE", w.txPath(), nil, nil), 403, httpx.CodeForbidden)
	}
	expect(t, "owner patch", w.owner.do("PATCH", w.txPath(), map[string]any{"note": "x"}, nil), 403, httpx.CodeForbidden)
	expect(t, "owner opens it", w.owner.do("PATCH", w.txPath(), map[string]any{"secretUntil": nil}, nil), 403, httpx.CodeForbidden)
	expect(t, "owner delete", w.owner.do("DELETE", w.txPath(), nil, nil), 403, httpx.CodeForbidden)
	expect(t, "child detail", w.roles["child"].do("GET", w.txPath(), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "outsider detail", w.outsider.do("GET", w.txPath(), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "outsider via B", w.outsider.do("GET", w.pb+"/transactions/"+strconv.FormatInt(w.tx, 10), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "outsider patch", w.outsider.do("PATCH", w.txPath(), map[string]any{"secretUntil": nil}, nil), 404, httpx.CodeNotFound)
	expect(t, "child secret", w.roles["child"].do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.gifts, "secretUntil": w.until.Format(time.DateOnly),
	}, nil), 403, httpx.CodeForbidden)
	expect(t, "secret income", w.author.do("POST", w.pa+"/transactions", map[string]any{
		"type": "income", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.salaryA, "secretUntil": w.until.Format(time.DateOnly),
	}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad date", w.author.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.gifts, "secretUntil": "25-12-2026",
	}, nil), 400, httpx.CodeBadRequest)
	expect(t, "the bucket by hand", w.owner.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.secretCat,
	}, nil), 422, httpx.CodeArchived)
	expect(t, "bucket patch", w.owner.do("PATCH", w.pa+"/categories/"+strconv.FormatInt(w.secretCat, 10), map[string]any{"archived": false}, nil), 403, httpx.CodeForbidden)
	// Only on creation: an expense everybody has seen is not sealed later, not even by its author.
	r0 := w.author.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.gifts}, nil)
	expect(t, "plain expense", r0, 201, "")
	expect(t, "seal it later", w.author.do("PATCH", w.pa+"/transactions/"+strconv.FormatInt(num(r0, "id"), 10),
		map[string]any{"secretUntil": w.until.Format(time.DateOnly)}, nil), 422, httpx.CodeValidationFailed)
	// The database closes the hidden fields to the owner and the others, as the API does.
	for name, a := range map[string]actor{"owner": w.owner, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"], "author": w.author} {
		var n int64
		err := w.st.WithUser(context.Background(), a.userID, func(tx *store.Tx) error {
			return tx.Raw.QueryRow(context.Background(), "SELECT count(*) FROM secret_expenses WHERE household_id = $1", w.a).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int64{true: 1, false: 0}[name == "author"]; n != want {
			t.Fatalf("%s reads %d secret_expenses rows, want %d", name, n, want)
		}
	}

	// The author edits and moves the date; the others still see the sealed form.
	r := w.author.do("PATCH", w.txPath(), map[string]any{"note": "Soat", "secretUntil": w.until.AddDate(0, 0, 1).Format(time.DateOnly)}, nil)
	expect(t, "author patch", r, 200, "")
	if r.body["note"] != "Soat" || r.body["secretUntil"] != w.until.AddDate(0, 0, 1).Format(time.DateOnly) {
		t.Fatalf("author patch: %s", r.raw)
	}
	r = w.owner.do("GET", w.txPath(), nil, nil)
	if strings.Contains(r.raw, "Soat") || r.body["secret"] != true {
		t.Fatalf("owner after the author's edit: %s", r.raw)
	}
}

// The reveal (scheduler, injected clock): from the household-local date on,
// everything shows the real category and note to everyone.
func TestSecretExpenseRevealAPI(t *testing.T) {
	w := newSecretWorld(t)
	ctx := context.Background()
	open := time.Date(w.until.Year(), w.until.Month(), w.until.Day(), 0, 1, 0, 0, tashkentZone)
	if _, err := ledger.RevealSecrets(ctx, w.st, open.Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	r := w.owner.do("GET", w.txPath(), nil, nil)
	w.noLeakOf("the evening before", r)
	if n, err := ledger.RevealSecrets(ctx, w.st, open); err != nil || n < 1 {
		t.Fatalf("reveal: %d %v", n, err)
	}
	for name, a := range map[string]actor{"author": w.author, "owner": w.owner, "viewer": w.roles["viewer"]} {
		r := a.do("GET", w.txPath(), nil, nil)
		expect(t, name+" detail", r, 200, "")
		if r.body["secret"] != false || num(r, "categoryId") != w.gifts || r.body["note"] != secretNote || r.body["secretUntil"] != nil {
			t.Fatalf("%s after the reveal: %s", name, r.raw)
		}
		r = a.do("GET", w.pa+"/summary?from="+w.from+"&to="+w.to, nil, nil)
		if w.categoryAmount(r, "byCategory", w.gifts) != 2_500_000 || w.categoryAmount(r, "byCategory", w.secretCat) != 0 {
			t.Fatalf("%s summary after the reveal: %s", name, r.raw)
		}
		r = a.do("GET", w.pa+"/budgets", nil, nil)
		if w.budgetSpent(r, w.giftBudget) != 2_500_000 {
			t.Fatalf("%s budgets after the reveal: %s", name, r.raw)
		}
		r = a.do("GET", w.pa+"/export/transactions.csv?from="+w.from+"&to="+w.to, nil, nil)
		if !strings.Contains(r.raw, "Velosiped") {
			t.Fatalf("%s csv after the reveal: %s", name, r.raw)
		}
		r = a.do("GET", w.pa+"/export/transactions.xlsx?from="+w.from+"&to="+w.to, nil, nil)
		if sheet := xlsxSheet(t, r.raw); !strings.Contains(sheet, "Velosiped") {
			t.Fatalf("%s xlsx after the reveal: %s", name, sheet)
		}
	}
	expect(t, "owner edits after the reveal", w.owner.do("PATCH", w.txPath(), map[string]any{"note": "Ochildi"}, nil), 200, "")
}

// xlsxSheet returns the worksheet XML of an xlsx export (its text cells are
// inline strings, so the sheet holds every value).
func xlsxSheet(t *testing.T, raw string) string {
	t.Helper()
	zr, err := zip.NewReader(strings.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("xlsx is not a zip: %v", err)
	}
	f, err := zr.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
