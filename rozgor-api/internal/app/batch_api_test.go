package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// Ekspert rejim: applyTransactionBatch and getAccountStatement over HTTP —
// the wire shapes; the semantics are tested in internal/ledger.

func batchOf(ops ...any) map[string]any { return map[string]any{"operations": ops} }

func opCreate(tx map[string]any) map[string]any {
	return map[string]any{"op": "create", "transaction": tx}
}

func opUpdate(id int64, patch map[string]any) map[string]any {
	return map[string]any{"op": "update", "id": id, "patch": patch}
}

func opDelete(id int64) map[string]any { return map[string]any{"op": "delete", "id": id} }

// errDetails is error.details of an error answer.
func errDetails(r resp) map[string]any {
	e, _ := r.body["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	return d
}

// expectOp: the failing operation's own answer, with details.index and
// (update, delete) details.transactionId.
func expectOp(t *testing.T, what string, r resp, status int, code string, index int, txID int64) {
	t.Helper()
	expect(t, what, r, status, code)
	d := errDetails(r)
	if d["index"] != float64(index) {
		t.Fatalf("%s: details %s, want index %d", what, r.raw, index)
	}
	if got, ok := d["transactionId"]; (txID == 0 && ok) || (txID != 0 && got != float64(txID)) {
		t.Fatalf("%s: details %s, want transactionId %d", what, r.raw, txID)
	}
}

func TestBatchAPI(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	path := w.pa + "/transactions/batch"
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	get := func(id int64) resp {
		r := o.do("GET", w.pa+"/transactions/"+s(id), nil, nil)
		expect(t, "get "+s(id), r, 200, "")
		return r
	}
	edited, gone := w.freshTx(), w.freshTx()
	version := get(edited).body["updatedAt"].(string)

	// Results in operation order: the transaction as the single endpoint
	// shows it, null for a delete.
	r := o.do("POST", path, batchOf(
		opCreate(map[string]any{"type": "income", "amountMinor": 70, "accountId": w.cashA, "categoryId": w.salaryA, "note": "yangi"}),
		map[string]any{"op": "update", "id": edited, "expectedUpdatedAt": version, "patch": map[string]any{"amountMinor": 250, "note": nil}},
		opDelete(gone),
	), nil)
	expect(t, "batch", r, 200, "")
	res, _ := r.body["results"].([]any)
	if len(res) != 3 {
		t.Fatalf("results: %s", r.raw)
	}
	created := res[0].(map[string]any)
	if tx := created["transaction"].(map[string]any); created["id"] != tx["id"] || tx["type"] != "income" || tx["note"] != "yangi" {
		t.Fatalf("create result: %s", r.raw)
	}
	if tx := res[1].(map[string]any)["transaction"].(map[string]any); tx["id"] != float64(edited) || tx["amountMinor"] != float64(250) {
		t.Fatalf("update result: %s", r.raw)
	}
	if !strings.Contains(r.raw, `{"id":`+s(gone)+`,"transaction":null}`) {
		t.Fatalf("delete result: %s", r.raw)
	}
	expect(t, "deleted", o.do("GET", w.pa+"/transactions/"+s(gone), nil, nil), 404, httpx.CodeNotFound)
	if get(edited).body["updatedAt"] == version {
		t.Fatal("updatedAt not bumped")
	}

	// 409: the version read before the batch is stale now.
	r = o.do("POST", path, batchOf(map[string]any{"op": "delete", "id": edited, "expectedUpdatedAt": version}), nil)
	expectOp(t, "stale", r, 409, httpx.CodeTransactionChanged, 0, edited)

	// 404 for the second operation; the first is not applied either.
	before := get(edited).raw
	r = o.do("POST", path, batchOf(opUpdate(edited, map[string]any{"amountMinor": 1}), opDelete(999_999_999)), nil)
	expectOp(t, "missing", r, 404, httpx.CodeNotFound, 1, 999_999_999)
	if get(edited).raw != before {
		t.Fatal("a failed batch changed a transaction")
	}

	// 422: the service's refusal and the create body's own, with fields.
	r = o.do("POST", path, batchOf(opCreate(map[string]any{"type": "expense", "amountMinor": 5, "accountId": w.cashA, "categoryId": w.salaryA})), nil)
	expectOp(t, "kind mismatch", r, 422, httpx.CodeValidationFailed, 0, 0)
	expectField(t, "kind mismatch", r, "categoryId", ledger.ReasonKindMismatch)
	r = o.do("POST", path, batchOf(opUpdate(edited, map[string]any{"note": "x"}), opCreate(map[string]any{"amountMinor": 5, "accountId": w.cashA})), nil)
	expectOp(t, "no type", r, 422, httpx.CodeValidationFailed, 1, 0)
	expectField(t, "no type", r, "type", httpx.ReasonRequired)
	r = o.do("POST", path, batchOf(opUpdate(edited, map[string]any{"amountMinor": -5})), nil)
	expectOp(t, "update refused", r, 422, httpx.CodeValidationFailed, 0, edited)

	// 403: another author's sealed secret expense; its author edits it.
	adult := w.roles["adult"]
	until := time.Now().AddDate(0, 0, 30).Format(time.DateOnly)
	r = adult.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 900, "accountId": w.cashA,
		"categoryId": w.foodA, "secretUntil": until, "note": "sovgʻa"}, nil)
	expect(t, "secret", r, 201, "")
	secret := num(r, "id")
	r = o.do("POST", path, batchOf(opUpdate(edited, map[string]any{"note": "a"}), opUpdate(secret, map[string]any{"amountMinor": 1})), nil)
	expectOp(t, "another author's secret", r, 403, httpx.CodeForbidden, 1, secret)
	r = adult.do("POST", path, batchOf(opUpdate(secret, map[string]any{"amountMinor": 950})), nil)
	expect(t, "own secret", r, 200, "")
	if tx := r.body["results"].([]any)[0].(map[string]any)["transaction"].(map[string]any); tx["note"] != "sovgʻa" || tx["amountMinor"] != float64(950) {
		t.Fatalf("own secret, shown to its author: %s", r.raw)
	}

	// A repeated clientId answers the transaction it made; other content
	// under the same key is 409.
	key := map[string]any{"type": "expense", "amountMinor": 33, "accountId": w.cashA, "categoryId": w.foodA, "clientId": "6f1c2d3e-0b1a-4c5d-8e9f-0a1b2c3d4e5f"}
	first := o.do("POST", path, batchOf(opCreate(key)), nil)
	again := o.do("POST", path, batchOf(opCreate(key)), nil)
	expect(t, "first", first, 200, "")
	expect(t, "replay", again, 200, "")
	if first.raw != again.raw {
		t.Fatalf("replay: %s, then %s", first.raw, again.raw)
	}
	key["amountMinor"] = 34
	expectOp(t, "same key, other content", o.do("POST", path, batchOf(opCreate(key)), nil), 409, httpx.CodeConflict, 0, 0)
}

func TestBatchAPIEnvelope(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	path := w.pa + "/transactions/batch"
	tx := w.freshTx()

	// The envelope's own checks: 422 with fields.
	tooMany := make([]any, ledger.MaxBatchOperations+1)
	for i := range tooMany {
		tooMany[i] = opDelete(int64(i + 1))
	}
	receipt := func(extra map[string]any) map[string]any {
		tx := map[string]any{"type": "expense", "amountMinor": 5, "accountId": w.cashA, "categoryId": w.foodA}
		maps.Copy(tx, extra)
		return opCreate(tx)
	}
	ref := "t=EP000000000001&r=1&c=20261201120000&s=1"
	for _, c := range []struct {
		name          string
		body          any
		field, reason string
	}{
		{"absent", map[string]any{}, "operations", httpx.ReasonRequired},
		{"null", map[string]any{"operations": nil}, "operations", httpx.ReasonRequired},
		{"empty", map[string]any{"operations": []any{}}, "operations", "out_of_range"},
		{"over the cap", batchOf(tooMany...), "operations", "out_of_range"},
		// Receipts are recorded one by one (createTransaction), also when the
		// create body is refused otherwise.
		{"a receipt", batchOf(opDelete(tx), receipt(map[string]any{"receiptRef": ref})), "operations.1.transaction.receiptRef", "not_allowed"},
		{"receipt lines", batchOf(receipt(map[string]any{"receiptItems": []any{}})), "operations.0.transaction.receiptItems", "not_allowed"},
		{"a receipt, otherwise refused", batchOf(receipt(map[string]any{"type": nil, "receiptRef": ref})), "operations.0.transaction.receiptRef", "not_allowed"},
		{"duplicate", batchOf(opUpdate(tx, map[string]any{"note": "a"}), opDelete(tx)), "operations.1.id", ledger.ReasonDuplicate},
		{"unknown op", batchOf(map[string]any{"op": "upsert", "id": tx}), "operations.0.op", httpx.ReasonInvalid},
		{"no op", batchOf(map[string]any{"id": tx}), "operations.0.op", httpx.ReasonRequired},
		{"no id", batchOf(map[string]any{"op": "delete"}), "operations.0.id", httpx.ReasonRequired},
		{"empty patch", batchOf(opUpdate(tx, map[string]any{})), "operations.0.patch", httpx.ReasonRequired},
		{"create with id", batchOf(map[string]any{"op": "create", "id": tx, "transaction": map[string]any{"type": "expense"}}), "operations.0.id", "not_allowed"},
		{"delete with patch", batchOf(map[string]any{"op": "delete", "id": tx, "patch": map[string]any{"note": "a"}}), "operations.0.patch", "not_allowed"},
	} {
		r := o.do("POST", path, c.body, nil)
		expectField(t, c.name, r, c.field, c.reason)
		if _, ok := errDetails(r)["index"]; ok {
			t.Fatalf("%s: the batch's own error carries an index: %s", c.name, r.raw)
		}
	}
	// Malformed JSON and unknown fields (also inside an operation): 400.
	for name, body := range map[string]string{
		"malformed":        `{"operations": [`,
		"unknown field":    `{"operations": [], "dryRun": true}`,
		"unknown op field": `{"operations": [{"op": "delete", "id": 1, "force": true}]}`,
		"unknown tx field": `{"operations": [{"op": "create", "transaction": {"type": "expense", "amount": 1}}]}`,
	} {
		expect(t, name, o.do("POST", path, body, nil), 400, httpx.CodeBadRequest)
	}
	// The role comes first: an invalid batch is 403 for proxy, viewer and
	// child, 404 for another household's member.
	for _, role := range []string{"proxy", "viewer", "child"} {
		expect(t, role, w.roles[role].do("POST", path, batchOf(), nil), 403, httpx.CodeForbidden)
	}
	expect(t, "outsider", w.outsider.do("POST", path, batchOf(), nil), 404, httpx.CodeNotFound)
	expect(t, "outsider, malformed", w.outsider.do("POST", path, `{"operations": [`, nil), 404, httpx.CodeNotFound)

	// Another batch of the household running: 409 conflict, reason retry,
	// no operation named.
	ctx := context.Background()
	holder, err := w.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassBatch, int32(w.a)); err != nil {
		t.Fatal(err)
	}
	r := o.do("POST", path, batchOf(opUpdate(tx, map[string]any{"note": "a"})), nil)
	expect(t, "busy", r, 409, httpx.CodeConflict)
	if d := errDetails(r); d["reason"] != "retry" || d["index"] != nil {
		t.Fatalf("busy: %s", r.raw)
	}
	_ = holder.Rollback(ctx)
	expect(t, "after the other batch", o.do("POST", path, batchOf(opUpdate(tx, map[string]any{"note": "a"})), nil), 200, "")
}

// The batch takes up to ledger.MaxBatchBodyBytes, which MaxBatchOperations
// creates with full notes fit in; every other route keeps httpx.MaxBodyBytes.
func TestBatchAPIBodyLimit(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	path := w.pa + "/transactions/batch"
	// encoding/json writes '<' as six bytes: a note of MaxNoteRunes is 3 KB,
	// as from a client that escapes non-ASCII text (Cyrillic, ʻ) to \uXXXX.
	note := strings.Repeat("<", ledger.MaxNoteRunes)
	at := time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	ops := make([]any, ledger.MaxBatchOperations)
	for i := range ops {
		ops[i] = opCreate(map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.foodA,
			"occurredAt": at, "note": note, "clientId": fmt.Sprintf("00000000-0000-4000-8000-%012d", i)})
	}
	body, _ := json.Marshal(batchOf(ops...))
	if len(body) <= 3*httpx.MaxBodyBytes/2 || len(body) >= ledger.MaxBatchBodyBytes {
		t.Fatalf("body of %d bytes", len(body))
	}
	r := o.do("POST", path, string(body), nil)
	expect(t, "500 full operations", r, 200, "")
	if n := len(r.body["results"].([]any)); n != len(ops) {
		t.Fatalf("%d results", n)
	}
	// Bodies valid but for a too long note: read in full they would be 422.
	tx := func(pad int) string {
		return `{"type": "expense", "amountMinor": 1, "accountId": ` + strconv.FormatInt(w.cashA, 10) + `, "categoryId": ` +
			strconv.FormatInt(w.foodA, 10) + `, "note": "` + strings.Repeat("x", pad) + `"}`
	}
	expect(t, "over the batch limit", o.do("POST", path, `{"operations": [{"op": "create", "transaction": `+tx(ledger.MaxBatchBodyBytes)+`}]}`, nil),
		400, httpx.CodeBadRequest)
	expect(t, "other routes keep theirs", o.do("POST", w.pa+"/transactions", tx(httpx.MaxBodyBytes), nil), 400, httpx.CodeBadRequest)
	expectField(t, "under it", o.do("POST", w.pa+"/transactions", tx(httpx.MaxBodyBytes/2), nil), "note", httpx.ReasonTooLong)
}

func TestStatementAPI(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	r := o.do("POST", w.pa+"/transactions", map[string]any{"type": "income", "amountMinor": 500, "accountId": w.cashA,
		"categoryId": w.salaryA, "occurredAt": at.Format(time.RFC3339)}, nil)
	expect(t, "income", r, 201, "")
	income := num(r, "id")
	path := w.pa + "/accounts/" + strconv.FormatInt(w.cashA, 10) + "/statement"
	q := func(from, to time.Time) string {
		return "?" + url.Values{"from": {from.Format(time.RFC3339Nano)}, "to": {to.Format(time.RFC3339Nano)}}.Encode()
	}

	r = o.do("GET", path+q(at.Add(-time.Minute), at.Add(time.Minute)), nil, nil)
	expect(t, "statement", r, 200, "")
	want := `{"accountId":` + strconv.FormatInt(w.cashA, 10) + `,"currency":"UZS","from":"` + at.Add(-time.Minute).Format(time.RFC3339Nano) +
		`","to":"` + at.Add(time.Minute).Format(time.RFC3339Nano) + `","openingBalanceMinor":0,"closingBalanceMinor":500,"lines":[{"transactionId":` +
		strconv.FormatInt(income, 10) + `,"occurredAt":"` + at.Format(time.RFC3339Nano) + `","amountMinor":500,"balanceMinor":500}]}`
	if strings.TrimSpace(r.raw) != want {
		t.Fatalf("statement:\n got %s\nwant %s", r.raw, want)
	}
	// Times in another offset are answered in UTC; no lines is [].
	tz := time.FixedZone("+05", 5*3600)
	r = o.do("GET", path+q(at.Add(time.Minute).In(tz), at.Add(2*time.Minute).In(tz)), nil, nil)
	expect(t, "empty", r, 200, "")
	if !strings.Contains(r.raw, `"lines":[]`) || r.body["from"] != at.Add(time.Minute).Format(time.RFC3339Nano) || num(r, "openingBalanceMinor") != 500 {
		t.Fatalf("empty: %s", r.raw)
	}

	expectField(t, "no from", o.do("GET", path+"?to=2020-01-01T00:00:00Z", nil, nil), "from", httpx.ReasonRequired)
	expectField(t, "bad to", o.do("GET", path+"?from=2020-01-01T00:00:00Z&to=2020-02-01", nil, nil), "to", httpx.ReasonInvalid)
	expectField(t, "too long", o.do("GET", path+"?from=2020-01-01T00:00:00Z&to=2021-02-05T00:00:00Z", nil, nil), "to", "out_of_range")
	expect(t, "unknown account", o.do("GET", w.pa+"/accounts/999999999/statement"+q(at, at.Add(time.Hour)), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "not a number", o.do("GET", w.pa+"/accounts/abc/statement"+q(at, at.Add(time.Hour)), nil, nil), 404, httpx.CodeNotFound)
}

// adjustAccountBalance with expectedBalanceMinor (expert mode's difference
// fix): the adjustment is written only while the balance is still the one
// the client computed the difference from; 0 and negative values are
// balances, an omitted field is no check.
func TestAdjustAPIExpectedBalance(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	acc := w.freshAccount()
	path := w.pa + "/accounts/" + strconv.FormatInt(acc, 10) + "/adjust"
	footprint := func() [3]int64 {
		return [3]int64{
			sqlID(t, w.st, "SELECT count(*) FROM transactions WHERE household_id = $1", w.a),
			sqlID(t, w.st, "SELECT count(*) FROM postings WHERE household_id = $1", w.a),
			sqlID(t, w.st, "SELECT count(*) FROM audit_log WHERE household_id = $1", w.a),
		}
	}
	adjust := func(what string, body any, balance, amount int64) {
		t.Helper()
		before := footprint()
		r := o.do("POST", path, body, nil)
		expect(t, what, r, 200, "")
		if got := int64(r.body["account"].(map[string]any)["balanceMinor"].(float64)); got != balance {
			t.Fatalf("%s: balance %d, want %d", what, got, balance)
		}
		tx, _ := r.body["transaction"].(map[string]any)
		switch {
		case amount == 0 && (r.body["transaction"] != nil || footprint() != before):
			t.Fatalf("%s: no difference, yet %s", what, r.raw)
		case amount != 0 && (tx["type"] != "adjustment" || int64(tx["amountMinor"].(float64)) != amount):
			t.Fatalf("%s: %s", what, r.raw)
		}
	}
	changed := func(what string, body any, now int64) {
		t.Helper()
		before := footprint()
		r := o.do("POST", path, body, nil)
		expect(t, what, r, 409, httpx.CodeBalanceChanged)
		if d := errDetails(r); d["balanceMinor"] != float64(now) || len(d) != 1 {
			t.Fatalf("%s: details %s, want balanceMinor %d", what, r.raw, now)
		}
		if footprint() != before {
			t.Fatalf("%s: a refused adjustment wrote rows", what)
		}
	}

	adjust("matching", map[string]any{"actualBalanceMinor": 5_000, "expectedBalanceMinor": 0}, 5_000, 5_000)
	// Another member records an expense after the client read 5 000.
	expect(t, "expense in between", w.roles["adult"].do("POST", w.pa+"/transactions",
		map[string]any{"type": "expense", "amountMinor": 1_200, "accountId": acc, "categoryId": w.foodA}, nil), 201, "")
	changed("stale", map[string]any{"actualBalanceMinor": 7_000, "expectedBalanceMinor": 5_000}, 3_800)
	// No difference to adjust: 200 without a transaction if the balance is
	// the one expected, 409 otherwise.
	adjust("no difference", map[string]any{"actualBalanceMinor": 3_800, "expectedBalanceMinor": 3_800}, 3_800, 0)
	changed("no difference, stale", map[string]any{"actualBalanceMinor": 3_800, "expectedBalanceMinor": 3_700}, 3_800)
	// Zero and negative balances are compared like any other.
	adjust("to zero", map[string]any{"actualBalanceMinor": 0, "expectedBalanceMinor": 3_800, "note": "sanadim"}, 0, -3_800)
	adjust("below zero", map[string]any{"actualBalanceMinor": -500, "expectedBalanceMinor": 0}, -500, -500)
	changed("zero is not absent", map[string]any{"actualBalanceMinor": 10, "expectedBalanceMinor": 0}, -500)
	adjust("from below zero", map[string]any{"actualBalanceMinor": 10, "expectedBalanceMinor": -500}, 10, 510)
	// Omitted (or null): no check, as before.
	adjust("omitted", map[string]any{"actualBalanceMinor": 20}, 20, 10)
	adjust("null", map[string]any{"actualBalanceMinor": 20, "expectedBalanceMinor": nil}, 20, 0)
	// Strictly an integer.
	for _, body := range []string{`{"actualBalanceMinor": 20, "expectedBalanceMinor": "20"}`, `{"actualBalanceMinor": 20, "expectedBalanceMinor": 1.5}`} {
		expect(t, body, o.do("POST", path, body, nil), 400, httpx.CodeBadRequest)
	}
	// The role check and the account's own checks come first.
	expect(t, "viewer", w.roles["viewer"].do("POST", path, map[string]any{"actualBalanceMinor": 1, "expectedBalanceMinor": 7}, nil), 403, httpx.CodeForbidden)
	expect(t, "outsider", w.outsider.do("POST", path, map[string]any{"actualBalanceMinor": 1, "expectedBalanceMinor": 7}, nil), 404, httpx.CodeNotFound)
}

// A batch create of type opening: an account's opening balance entered
// later; createTransaction keeps refusing the type.
func TestBatchAPIOpening(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	path := w.pa + "/transactions/batch"
	acc := w.freshAccount()
	at := time.Now().UTC().AddDate(0, 0, -40).Truncate(time.Second)
	opening := map[string]any{"type": "opening", "amountMinor": -2_500, "accountId": acc, "occurredAt": at.Format(time.RFC3339), "note": "eski qarz"}
	r := o.do("POST", path, batchOf(opCreate(opening)), nil)
	expect(t, "opening", r, 200, "")
	tx := r.body["results"].([]any)[0].(map[string]any)["transaction"].(map[string]any)
	if tx["type"] != "opening" || tx["amountMinor"] != float64(-2_500) || tx["accountId"] != float64(acc) || tx["categoryId"] != nil ||
		tx["memberId"] != float64(o.memberID) || tx["occurredAt"] != at.Format(time.RFC3339Nano) || tx["note"] != "eski qarz" {
		t.Fatalf("opening: %s", r.raw)
	}
	if marks, ok := tx["reconciled"].([]any); !ok || len(marks) != 0 {
		t.Fatalf("opening's marks: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/accounts", nil, nil)
	for _, it := range r.body["items"].([]any) {
		if a := it.(map[string]any); a["id"] == float64(acc) && a["balanceMinor"] != float64(-2_500) {
			t.Fatalf("balance after the opening: %s", r.raw)
		}
	}

	// One per account: 422 accountId opening_exists, at the operation.
	r = o.do("POST", path, batchOf(opCreate(map[string]any{"type": "expense", "amountMinor": 5, "accountId": acc, "categoryId": w.foodA}), opCreate(opening)), nil)
	expectOp(t, "second opening", r, 422, httpx.CodeValidationFailed, 1, 0)
	expectField(t, "second opening", r, "accountId", ledger.ReasonOpeningExists)
	// Nothing but its own fields.
	r = o.do("POST", path, batchOf(opCreate(map[string]any{"type": "opening", "amountMinor": 1, "accountId": w.freshAccount(), "categoryId": w.foodA})), nil)
	expectOp(t, "with a category", r, 422, httpx.CodeValidationFailed, 0, 0)
	expectField(t, "with a category", r, "categoryId", "not_allowed")
	// The role: owner and adult, as the batch.
	expect(t, "proxy", w.roles["proxy"].do("POST", path, batchOf(opCreate(opening)), nil), 403, httpx.CodeForbidden)
	// The single endpoint refuses it.
	expectField(t, "createTransaction", o.do("POST", w.pa+"/transactions", map[string]any{"type": "opening", "amountMinor": 1, "accountId": w.freshAccount()}, nil),
		"type", "not_allowed")
}

// Checkpoints over HTTP: the wire shapes and the error answers; the
// semantics are tested in internal/ledger.
func TestCheckpointAPI(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	jsonOf := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	acc := w.freshAccount()
	cps := w.pa + "/accounts/" + s(acc) + "/checkpoints"
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	r := o.do("POST", w.pa+"/transactions", map[string]any{"type": "income", "amountMinor": 500, "accountId": acc,
		"categoryId": w.salaryA, "occurredAt": at.Add(-time.Hour).Format(time.RFC3339)}, nil)
	expect(t, "income", r, 201, "")
	income := num(r, "id")

	// Created in another offset, answered in UTC.
	r = o.do("POST", cps, map[string]any{"at": at.In(time.FixedZone("+05", 5*3600)).Format(time.RFC3339), "balanceMinor": 400, "note": "bank"}, nil)
	expect(t, "create", r, 201, "")
	cp := num(r, "id")
	keys := slices.Sorted(maps.Keys(r.body))
	if want := []string{"accountId", "at", "balanceMinor", "createdAt", "createdBy", "diffMinor", "id", "interval", "ledgerBalanceMinor",
		"note", "reconciledAt", "reconciledBy", "status"}; !slices.Equal(keys, want) {
		t.Fatalf("checkpoint keys %v: %s", keys, r.raw)
	}
	if r.body["at"] != at.Format(time.RFC3339Nano) || num(r, "accountId") != acc || num(r, "balanceMinor") != 400 || r.body["note"] != "bank" ||
		num(r, "createdBy") != o.memberID || r.body["reconciledAt"] != nil || r.body["reconciledBy"] != nil ||
		num(r, "ledgerBalanceMinor") != 500 || num(r, "diffMinor") != 100 || r.body["status"] != "open" {
		t.Fatalf("created: %s", r.raw)
	}
	if got := jsonOf(r.body["interval"]); got != `{"count":1,"diffMinor":100,"from":null,"inMinor":500,"ledgerDeltaMinor":500,`+
		`"marks":{"changed":0,"deleted":0,"moved":0,"ok":0,"unmarked":1},"outMinor":0,"statedDeltaMinor":400}` {
		t.Fatalf("interval: %s", got)
	}

	// Not adding up: 409 balance_mismatch with the numbers.
	r = o.do("POST", cps+"/"+s(cp)+"/reconcile", nil, nil)
	expect(t, "mismatch", r, 409, httpx.CodeBalanceMismatch)
	if got := jsonOf(errDetails(r)); got != `{"diffMinor":100,"ledgerDeltaMinor":500,"statedDeltaMinor":400}` {
		t.Fatalf("mismatch details: %s", got)
	}
	// One checkpoint per instant: 409 checkpoint_exists.
	expect(t, "same instant", o.do("POST", cps, map[string]any{"at": at, "balanceMinor": 1}, nil), 409, httpx.CodeCheckpointExists)

	r = o.do("PATCH", cps+"/"+s(cp), map[string]any{"balanceMinor": 500}, nil)
	expect(t, "restate", r, 200, "")
	if r.body["status"] != "balanced" || r.body["note"] != "bank" {
		t.Fatalf("restated: %s", r.raw)
	}
	r = o.do("POST", cps+"/"+s(cp)+"/reconcile", nil, nil)
	expect(t, "reconcile", r, 200, "")
	if r.body["status"] != "reconciled" || num(r, "reconciledBy") != o.memberID || r.body["reconciledAt"] == nil {
		t.Fatalf("reconciled: %s", r.raw)
	}

	// The marks on the transaction (single and listed), reconciledUntil on the account.
	mark := `[{"accountId":` + s(acc) + `,"amountMinor":500,"checkpointId":` + s(cp) + `,"occurredAt":"` + at.Add(-time.Hour).Format(time.RFC3339Nano) + `","state":"ok"}]`
	r = o.do("GET", w.pa+"/transactions/"+s(income), nil, nil)
	if got := jsonOf(r.body["reconciled"]); got != mark {
		t.Fatalf("marks: %s, want %s", got, mark)
	}
	r = o.do("GET", w.pa+"/transactions?accountId="+s(acc), nil, nil)
	if items := r.body["items"].([]any); len(items) != 1 || jsonOf(items[0].(map[string]any)["reconciled"]) != mark {
		t.Fatalf("listed marks: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/accounts", nil, nil)
	for _, it := range r.body["items"].([]any) {
		a := it.(map[string]any)
		var want any
		if a["id"] == float64(acc) {
			want = at.Format(time.RFC3339Nano)
		}
		if a["reconciledUntil"] != want {
			t.Fatalf("reconciledUntil of %v: %s", a["id"], r.raw)
		}
	}

	// A new transaction in the interval: broken, the detail names it.
	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 100, "accountId": acc,
		"categoryId": w.foodA, "occurredAt": at.Add(-time.Minute).Format(time.RFC3339)}, nil)
	expect(t, "expense", r, 201, "")
	expense := num(r, "id")
	r = o.do("GET", cps+"/"+s(cp), nil, nil)
	expect(t, "detail", r, 200, "")
	if r.body["status"] != "broken" || jsonOf(r.body["changes"]) != `[]` || r.body["changesTruncated"] != false ||
		jsonOf(r.body["unmarkedTransactionIds"]) != `[`+s(expense)+`]` || r.body["unmarkedTruncated"] != false {
		t.Fatalf("detail: %s", r.raw)
	}
	r = o.do("GET", cps, nil, nil)
	expect(t, "list", r, 200, "")
	items := r.body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["status"] != "broken" || items[0].(map[string]any)["changes"] != nil {
		t.Fatalf("list: %s", r.raw)
	}
	r = o.do("DELETE", cps+"/"+s(cp)+"/reconcile", nil, nil)
	expect(t, "unreconcile", r, 200, "")
	if r.body["status"] != "open" || r.body["reconciledAt"] != nil {
		t.Fatalf("unreconciled: %s", r.raw)
	}

	// The bodies: required fields 422, malformed values and unknown fields 400.
	expectField(t, "no at", o.do("POST", cps, map[string]any{"balanceMinor": 0}, nil), "at", httpx.ReasonRequired)
	expectField(t, "no balance", o.do("POST", cps, map[string]any{"at": at.Add(time.Minute)}, nil), "balanceMinor", httpx.ReasonRequired)
	expectField(t, "long note", o.do("POST", cps, map[string]any{"at": at.Add(time.Minute), "balanceMinor": 0, "note": strings.Repeat("x", 201)}, nil),
		"note", httpx.ReasonTooLong)
	expectField(t, "empty patch", o.do("PATCH", cps+"/"+s(cp), map[string]any{}, nil), "body", httpx.ReasonRequired)
	for name, body := range map[string]string{
		"a date":         `{"at": "2026-01-01", "balanceMinor": 0}`,
		"not an integer": `{"at": "2026-01-01T00:00:00Z", "balanceMinor": 1.5}`,
		"unknown field":  `{"at": "2026-01-01T00:00:00Z", "balanceMinor": 0, "reconciled": true}`,
	} {
		expect(t, name, o.do("POST", cps, body, nil), 400, httpx.CodeBadRequest)
	}
	expect(t, "patch a date", o.do("PATCH", cps+"/"+s(cp), `{"at": "2026-01-01"}`, nil), 400, httpx.CodeBadRequest)

	expect(t, "delete", o.do("DELETE", cps+"/"+s(cp), nil, nil), 204, "")
	expect(t, "deleted", o.do("GET", cps+"/"+s(cp), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "not a number", o.do("GET", cps+"/abc", nil, nil), 404, httpx.CodeNotFound)
	expect(t, "unknown account", o.do("GET", w.pa+"/accounts/999999999/checkpoints", nil, nil), 404, httpx.CodeNotFound)
}
