package app

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/receiptfetch"
)

// ── Chekdagi mahsulotlar ────────────────────────────────────────────────────

// testReceipts is the receipt source newServer gives the application (nil:
// RECEIPT_FETCH_URL empty). Set it with useReceipts before building a world.
var testReceipts ledger.ReceiptSource

func useReceipts(t *testing.T, src ledger.ReceiptSource) {
	t.Helper()
	testReceipts = src
	t.Cleanup(func() { testReceipts = nil })
}

// fakeTaxSystem answers like the tax system's receipt endpoint (SYNTHETIC
// answers, see smartentry/receiptpage.go), keyed by the terminal: ZZ...01 a
// three-line receipt, ZZ...02 a one-line one, ZZDOWN a 500, ZZNONE "not
// found", ZZREFUND a refund. It never leaves the test process.
func fakeTaxSystem(t *testing.T) *httptest.Server {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		if r.Method != "POST" || r.URL.Path != "/api/payment" || json.NewDecoder(r.Body).Decode(&in) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		head := `{"data":{"terminalId":"` + in["terminalId"] + `","paymentNo":"` + in["paymentNo"] + `","paymentDate":"14.11.2026 12:15:40",`
		switch in["terminalId"] {
		case "ZZ000000000001":
			_, _ = io.WriteString(w, head+`"cashTotal":0.0,"cardTotal":216067.0,"vatTotal":23149.57,"isRefund":0,"paymentDetails":[`+
				`{"name":"Ichimlik SINOV","barcode":"4780000000001","productCode":"02202002001010003","vatPercent":12,"packageName":"dona",`+
				`"price":5990,"vat":641.79,"amount":1,"discount":0,"other":0},`+
				`{"name":"Pishloq SINOV 45%","productCode":"04060001001000000","vatPercent":12,"packageName":"килограмм",`+
				`"price":23487.1,"vat":2516.47,"amount":0.29,"discount":0,"other":0.01},`+
				`{"name":"Tagliklar SINOV","productCode":"09619002001000000","vatPercent":12,"price":219390.0,"vat":19991.31,`+
				`"amount":1.0,"discount":32800,"other":0.09}],"extraInfo":{"companyName":"SINOV SAVDO MCHJ"}},"success":true}`)
		case "ZZ000000000002":
			_, _ = io.WriteString(w, head+`"cashTotal":5000.0,"cardTotal":0.0,"isRefund":0,"paymentDetails":[`+
				`{"name":"Muzqaymoq SINOV","price":5000,"amount":1}],"extraInfo":{"companyName":"SINOV DOʻKON"}},"success":true}`)
		case "ZZREFUND":
			_, _ = io.WriteString(w, head+`"cashTotal":5000.0,"cardTotal":0.0,"isRefund":true,"paymentDetails":[]},"success":true}`)
		case "ZZADVANCE":
			_, _ = io.WriteString(w, head+`"cashTotal":5000.0,"cardTotal":0.0,"isRefund":0,"receiptType":1,"paymentDetails":[]},"success":true}`)
		case "ZZNONE":
			_, _ = io.WriteString(w, `{"data":null,"message":"Chek topilmadi","success":false}`)
		default:
			http.Error(w, "internal", 500)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func newTestFetcher(t *testing.T, tax *httptest.Server, o receiptfetch.Options) (*receiptfetch.Fetcher, *syncBuf) {
	t.Helper()
	logs := &syncBuf{}
	o.Client = tax.Client()
	o.Log = slog.New(slog.NewTextHandler(logs, nil))
	o.AllBurst, o.AllPerMinute = 1000, 1000 // the process-wide bucket is tested in receiptfetch
	f, err := receiptfetch.New(tax.URL+"/api/payment", o)
	if err != nil {
		t.Fatal(err)
	}
	return f, logs
}

const (
	apiRef     = "ZZ000000000001:123:20261114121540:100200300400"
	apiLink    = "https://ofd.soliq.uz/check?t=ZZ000000000001&r=123&c=20261114121540&s=100200300400"
	kidRef     = "ZZ000000000002:7:20261114121540:100200300401"
	itemFields = "position name quantity unit unitPriceMinor totalMinor discountMinor vatMinor vatPercent productCode barcode"
)

// inputs turns a fetched receipt's items into createTransaction's
// receiptItems (without position and unitPriceMinor, which the server owns).
func inputs(r resp) []map[string]any {
	items, _ := r.body["items"].([]any)
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		m := map[string]any{}
		for k, v := range it.(map[string]any) {
			if k != "position" && k != "unitPriceMinor" {
				m[k] = v
			}
		}
		out = append(out, m)
	}
	return out
}

func TestReceiptFetchAPI(t *testing.T) {
	tax := fakeTaxSystem(t)
	fetcher, logs := newTestFetcher(t, tax, receiptfetch.Options{Burst: 100, PerMinute: 100})
	useReceipts(t, fetcher)
	w := newKidsWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }

	// The draft says fetching is possible; parsing alone calls nothing.
	r := o.do("POST", w.pa+"/receipts/parse", map[string]any{"text": apiLink}, nil)
	expect(t, "parse", r, 200, "")
	if r.body["fetchAvailable"] != true || r.body["amountMinor"] != nil {
		t.Fatalf("draft: %s", r.raw)
	}

	r = o.do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil)
	expect(t, "fetch", r, 200, "")
	if r.body["receiptRef"] != apiRef || num(r, "totalMinor") != 21_606_700 || r.body["currency"] != "UZS" ||
		r.body["occurredAt"] != "2026-11-14T07:15:40Z" || r.body["merchant"] != "SINOV SAVDO MCHJ" || num(r, "vatMinor") != 2_314_957 ||
		num(r, "itemsTotalMinor") != 21_606_700 {
		t.Fatalf("content: %s", r.raw)
	}
	items := r.body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("items: %s", r.raw)
	}
	for _, it := range items {
		for _, k := range strings.Fields(itemFields) {
			if _, ok := it.(map[string]any)[k]; !ok {
				t.Fatalf("ReceiptItem lacks %s: %s", k, r.raw)
			}
		}
	}
	weighed := items[1].(map[string]any)
	if weighed["quantity"] != 0.29 || weighed["unitPriceMinor"] != float64(8_098_997) || weighed["unit"] != "килограмм" || weighed["barcode"] != nil {
		t.Fatalf("weighed line: %v", weighed)
	}
	fetched := r

	// Saving the draft stores what the user saw.
	body := map[string]any{"type": "expense", "amountMinor": num(fetched, "totalMinor"), "accountId": w.parentCard, "categoryId": w.foodA,
		"receiptRef": apiRef, "note": "SINOV SAVDO MCHJ", "receiptItems": inputs(fetched)}
	created := o.do("POST", w.pa+"/transactions", body, nil)
	expect(t, "save", created, 201, "")
	tx := num(created, "id")
	if created.body["hasReceiptItems"] != true {
		t.Fatalf("created: %s", created.raw)
	}
	if r = o.do("GET", w.pa+"/transactions/"+s(tx), nil, nil); r.body["hasReceiptItems"] != true {
		t.Fatalf("get: %s", r.raw)
	}
	// Lines that do not explain the amount are refused.
	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 1_000_000, "accountId": w.parentCard,
		"categoryId": w.foodA, "receiptRef": "ZZ000000000001:125:20261114121540:100200300400", "receiptItems": inputs(fetched)}, nil)
	if r.status != 422 || fieldReason(r, "receiptItems") != "lines_total" {
		t.Fatalf("lines over the amount: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/transactions/"+s(tx)+"/receipt-items", nil, nil)
	expect(t, "list", r, 200, "")
	if num(r, "transactionId") != tx || r.body["currency"] != "UZS" || len(r.body["items"].([]any)) != 3 {
		t.Fatalf("list: %s", r.raw)
	}
	if got := r.body["items"].([]any)[1].(map[string]any); got["quantity"] != 0.29 || got["unitPriceMinor"] != float64(8_098_997) ||
		got["position"] != float64(2) {
		t.Fatalf("stored line: %v", got)
	}
	// The server owns position and unitPriceMinor: sending them is a 400.
	bad := map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.parentCard, "categoryId": w.foodA,
		"receiptRef": "ZZ000000000001:124:20261114121540:100200300400", "receiptItems": []any{items[0]}}
	expect(t, "position in input", o.do("POST", w.pa+"/transactions", bad, nil), 400, httpx.CodeBadRequest)
	bad["receiptItems"] = []any{map[string]any{"name": "x", "quantity": 1.2345, "totalMinor": 1}}
	expect(t, "four decimals", o.do("POST", w.pa+"/transactions", bad, nil), 400, httpx.CodeBadRequest)
	bad["receiptItems"] = []any{map[string]any{"name": "", "quantity": 1, "totalMinor": 1}}
	if r = o.do("POST", w.pa+"/transactions", bad, nil); r.status != 422 || fieldReason(r, "receiptItems.0.name") != "required" {
		t.Fatalf("empty name: %s", r.raw)
	}
	delete(bad, "receiptRef")
	if r = o.do("POST", w.pa+"/transactions", bad, nil); r.status != 422 || fieldReason(r, "receiptItems") != "not_allowed" {
		t.Fatalf("items without a receipt: %s", r.raw)
	}

	// Roles: the viewer reads lines but cannot fetch; the proxy fetches.
	expect(t, "viewer fetch", w.roles["viewer"].do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 403, httpx.CodeForbidden)
	expect(t, "viewer list", w.roles["viewer"].do("GET", w.pa+"/transactions/"+s(tx)+"/receipt-items", nil, nil), 200, "")
	expect(t, "proxy fetch", w.roles["proxy"].do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 200, "")

	// Another household: 404 everywhere, also with A's transaction id under its own household.
	expect(t, "outsider fetch on A", w.outsider.do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 404, httpx.CodeNotFound)
	expect(t, "outsider list on A", w.outsider.do("GET", w.pa+"/transactions/"+s(tx)+"/receipt-items", nil, nil), 404, httpx.CodeNotFound)
	expect(t, "outsider list via B", w.outsider.do("GET", w.pb+"/transactions/"+s(tx)+"/receipt-items", nil, nil), 404, httpx.CodeNotFound)
	expect(t, "unknown household", o.do("POST", "/api/v1/households/999999/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 404, httpx.CodeNotFound)

	// The kid: fetches for its own wallet, never sees the parent's lines.
	k := w.kid
	expect(t, "kid on the parent's lines", k.do("GET", w.pa+"/transactions/"+s(tx)+"/receipt-items", nil, nil), 404, httpx.CodeNotFound)
	r = k.do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": kidRef}, nil)
	expect(t, "kid fetch", r, 200, "")
	noLeak(t, "kid fetch", r)
	kc := k.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": num(r, "totalMinor"), "accountId": w.kidCash,
		"categoryId": w.foodA, "receiptRef": kidRef, "receiptItems": inputs(r)}, nil)
	expect(t, "kid save", kc, 201, "")
	r = k.do("GET", w.pa+"/transactions/"+s(num(kc, "id"))+"/receipt-items", nil, nil)
	expect(t, "kid list", r, 200, "")
	noLeak(t, "kid list", r)
	if items := r.body["items"].([]any); len(items) != 1 || items[0].(map[string]any)["name"] != "Muzqaymoq SINOV" {
		t.Fatalf("kid's lines: %s", r.raw)
	}
	expect(t, "parent on the kid's lines", o.do("GET", w.pa+"/transactions/"+s(num(kc, "id"))+"/receipt-items", nil, nil), 200, "")
	expect(t, "kid on the sibling's tx", k.do("GET", w.pa+"/transactions/"+s(w.txSib)+"/receipt-items", nil, nil), 404, httpx.CodeNotFound)

	// Failures: always a clean error the client falls back from.
	reason := func(r resp) string {
		e, _ := r.body["error"].(map[string]any)
		d, _ := e["details"].(map[string]any)
		s, _ := d["reason"].(string)
		return s
	}
	for ref, want := range map[string]string{
		"ZZDOWN:1:20261114121540:1":    "unavailable",
		"ZZNONE:1:20261114121540:1":    "unreadable",
		"ZZREFUND:1:20261114121540:1":  "refund",
		"ZZADVANCE:1:20261114121540:1": "not_sale",
	} {
		r = o.do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": ref}, nil)
		if r.status != 502 || r.errCode() != httpx.CodeReceiptFetchFailed || reason(r) != want {
			t.Fatalf("%s: %s", ref, r.raw)
		}
	}
	if r = o.do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": "ZZ1:1:2026:1"}, nil); r.status != 422 || fieldReason(r, "receiptRef") != "invalid" {
		t.Fatalf("bad ref: %s", r.raw)
	}
	expect(t, "unknown field", o.do("POST", w.pa+"/receipts/fetch", `{"receiptRef": "`+apiRef+`", "url": "https://evil.example"}`, nil), 400, httpx.CodeBadRequest)
	// Nothing of the receipts reached the log.
	for _, secret := range []string{"ZZ0000", "100200300400", "ZZDOWN", "SINOV", "api/payment"} {
		if strings.Contains(logs.String(), secret) {
			t.Fatalf("log leaks %q: %s", secret, logs)
		}
	}
}

func TestReceiptFetchLimitAndDisabled(t *testing.T) {
	tax := fakeTaxSystem(t)
	fetcher, _ := newTestFetcher(t, tax, receiptfetch.Options{Burst: 1, PerMinute: 1})
	useReceipts(t, fetcher)
	w := newWorld(t)
	o := w.owner
	expect(t, "first", o.do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 200, "")
	r := o.do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil)
	expect(t, "second", r, 429, httpx.CodeRateLimited)
	if secs, err := strconv.Atoi(r.header.Get("Retry-After")); err != nil || secs < 1 || secs > 60 {
		t.Fatalf("Retry-After %q", r.header.Get("Retry-After"))
	}
	// The limit is per user: the adult still may.
	expect(t, "adult", w.roles["adult"].do("POST", w.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 200, "")

	// Without RECEIPT_FETCH_URL: the draft says so and fetching is a 503.
	testReceipts = nil
	w2 := newWorld(t)
	r = w2.owner.do("POST", w2.pa+"/receipts/parse", map[string]any{"text": apiLink}, nil)
	if r.status != 200 || r.body["fetchAvailable"] != false {
		t.Fatalf("draft without fetching: %s", r.raw)
	}
	expect(t, "disabled", w2.owner.do("POST", w2.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 503, httpx.CodeReceiptFetchDisabled)
	expect(t, "disabled viewer", w2.roles["viewer"].do("POST", w2.pa+"/receipts/fetch", map[string]any{"receiptRef": apiRef}, nil), 403, httpx.CodeForbidden)
}
