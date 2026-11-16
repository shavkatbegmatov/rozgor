package planning_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

func TestCSVExactBytes(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	note := func(tr ledger.Transaction, s string) ledger.Transaction {
		exec(t, f.st, "UPDATE transactions SET note = $1 WHERE id = $2", s, tr.ID)
		return tr
	}
	t1 := note(f.expense(15000000, f.cash, f.food, at(2026, 11, 1, 9, 5, 0)), `=HYPERLINK("x";"y")`)
	t2 := note(f.transfer(5000, f.cash, f.cash2, at(2026, 11, 2, 10, 0, 0)), "line1\nline2")
	t3 := note(f.expense(250, f.cash, f.bread, at(2026, 11, 3, 12, 0, 0)), `say "hi"; ok`)
	debt := f.shopDebt()
	t4 := f.tx(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 1500, CategoryID: f.food, DebtID: debt}, at(2026, 11, 4, 18, 0, 0))
	t5 := note(f.income(50000, f.cash, f.salary, at(2026, 11, 5, 8, 0, 0)), "-minus")
	f.expense(1, f.cash, f.food, at(2026, 12, 1, 0, 0, 0)) // outside the range
	exec(t, f.st, "UPDATE accounts SET name = '@kassa' WHERE id = $1", f.cash2)

	var buf bytes.Buffer
	if err := f.svc.ExportTransactionsCSV(ctx, f.viewerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &buf); err != nil {
		t.Fatal(err)
	}
	id := func(tr ledger.Transaction) string { return strconv.FormatInt(tr.ID, 10) }
	want := "\xef\xbb\xbf" +
		"Sana;Vaqt;Turi;Summa;Valyuta;Hisob;Qabul qiluvchi hisob;Tushgan summa;Tushgan valyuta;Toifa;Aʼzo;Kontragent yoki qarz;Kommunal xizmat;Izoh;Kiritgan;ID\r\n" +
		`2026-11-01;09:05;Xarajat;150000,00;UZS;Naqd pul;;;;Oziq-ovqat;Ota;;;"'=HYPERLINK(""x"";""y"")";Ota;` + id(t1) + "\r\n" +
		`2026-11-02;10:00;Oʻtkazma;50,00;UZS;Naqd pul;'@kassa;50,00;UZS;;Ota;;;"line1` + "\r\n" + `line2";Ota;` + id(t2) + "\r\n" +
		`2026-11-03;12:00;Xarajat;2,50;UZS;Naqd pul;;;;Oziq-ovqat / Non;Ota;;;"say ""hi""; ok";Ota;` + id(t3) + "\r\n" +
		`2026-11-04;18:00;Qarz: hisobsiz;15,00;UZS;;;;;Oziq-ovqat;Ota;Doʻkon — Nasiya;;;Ota;` + id(t4) + "\r\n" +
		`2026-11-05;08:00;Daromad;500,00;UZS;Naqd pul;;;;Maosh;Ota;;;'-minus;Ota;` + id(t5) + "\r\n"
	if got := buf.String(); got != want {
		t.Fatalf("CSV:\n got %q\nwant %q", got, want)
	}

	// Empty range: BOM and header only. A child cannot export; another
	// household is not found; the range is bounded.
	buf.Reset()
	if err := f.svc.ExportTransactionsCSV(ctx, f.ownerUser, f.hh, at(2020, 1, 1, 0, 0, 0), at(2020, 2, 1, 0, 0, 0), &buf); err != nil || strings.Count(buf.String(), "\r\n") != 1 {
		t.Fatalf("empty export: %q %v", buf.String(), err)
	}
	other := newFx(t)
	buf.Reset()
	if err := f.svc.ExportTransactionsCSV(ctx, other.ownerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &buf); !errors.Is(err, access.ErrNotFound) || buf.Len() != 0 {
		t.Fatalf("foreign household: %v, %d bytes", err, buf.Len())
	}
	var ve *access.ValidationError
	if err := f.svc.ExportTransactionsCSV(ctx, f.ownerUser, f.hh, at(2025, 1, 1, 0, 0, 0), at(2026, 3, 1, 0, 0, 0), &buf); !errors.As(err, &ve) {
		t.Fatalf("over 400 days: %v", err)
	}

	// Headers and types are in the exporting user's language (users.locale);
	// the data itself is never translated.
	for locale, want := range map[string]string{
		"ru":      "\xef\xbb\xbfДата;Время;Тип;Сумма;Валюта;Счёт;",
		"uz-Cyrl": "\xef\xbb\xbfСана;Вақт;Тури;Сумма;Валюта;Ҳисоб;",
	} {
		exec(t, f.st, "UPDATE users SET locale = $1 WHERE id = $2", locale, f.viewerUser)
		buf.Reset()
		if err := f.svc.ExportTransactionsCSV(ctx, f.viewerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 11, 2, 0, 0, 0), &buf); err != nil {
			t.Fatal(err)
		}
		row := map[string]string{"ru": ";Расход;150000,00;UZS;Naqd pul;", "uz-Cyrl": ";Харажат;150000,00;UZS;Naqd pul;"}[locale]
		if got := buf.String(); !strings.HasPrefix(got, want) || !strings.Contains(got, row) {
			t.Fatalf("%s CSV:\n%q", locale, got)
		}
	}
}

func TestMajor(t *testing.T) {
	for in, want := range map[int64]string{0: "0,00", 5: "0,05", 150: "1,50", -5: "-0,05", 15000000: "150000,00", -123456: "-1234,56"} {
		if got := planning.Major(in); got != want {
			t.Fatalf("%d: %s, want %s", in, got, want)
		}
	}
}

// probe records how the export writes: the largest single write, the total
// and the number of flushes.
type probe struct {
	max, total, writes, flushes int
}

func (p *probe) Write(b []byte) (int, error) {
	p.writes++
	p.total += len(b)
	p.max = max(p.max, len(b))
	return len(b), nil
}

func (p *probe) Flush() error { p.flushes++; return nil }

func TestCSVStreams(t *testing.T) {
	f := newFx(t)
	const n = 3000
	exec(t, f.st, `WITH t AS (
		INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, category_id, member_id, note, created_by)
		SELECT $1, 'expense', $2::timestamptz + i * interval '1 minute', 100, 'UZS', $3, $4, $5, repeat('x', 300), $5
		FROM generate_series(1, $6::int) i RETURNING id)
	INSERT INTO postings (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency)
	SELECT $1, id, 'account', $3, NULL, -100, 'UZS' FROM t
	UNION ALL SELECT $1, id, 'category', NULL, $4, 100, 'UZS' FROM t`,
		f.hh, at(2026, 11, 1, 0, 0, 0), f.cash, f.food, f.owner, n)
	f.svc.Page = 100
	var p probe
	if err := f.svc.ExportTransactionsCSV(context.Background(), f.ownerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &p); err != nil {
		t.Fatal(err)
	}
	// ~1.1 MB in total, never more than the csv writer's 4 KiB buffer (plus
	// one record) at once, flushed after every page of 100 rows.
	if p.total < n*300 || p.max > 8192 || p.flushes < n/100 || p.writes < p.total/8192 {
		t.Fatalf("not streamed: %+v", p)
	}
}

func TestHouseholdJSON(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	budgetData(f)
	f.budget(nil, "", 100000)
	f.goal(f.cash2, 1000, date(2027, 1, 1))
	exec(t, f.st, `INSERT INTO household_invites (household_id, token_hash, role, created_by, expires_at)
		VALUES ($1, decode('aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899', 'hex'), 'adult', $2, now() + interval '1 day')`, f.hh, f.owner)
	exec(t, f.st, `INSERT INTO sessions (user_id, token_hash, kind, expires_at)
		VALUES ($1, decode('1122334455667788990011223344556677889900112233445566778899001122', 'hex'), 'dev', now() + interval '1 day')`, f.ownerUser)
	prop := scalar(t, f.st, "INSERT INTO properties (household_id, name) VALUES ($1, 'Uy') RETURNING id", f.hh)
	svc := scalar(t, f.st, "INSERT INTO utility_services (household_id, property_id, kind, name, unit, has_meter, currency) VALUES ($1, $2, 'gas', 'Gaz', 'm3', true, 'UZS') RETURNING id", f.hh, prop)
	exec(t, f.st, "INSERT INTO meter_readings (household_id, service_id, reading_on, value, photo_file_id, created_by) VALUES ($1, $2, '2026-11-01', 123.456, 'AgACAgIAAxkSECRETFILE', $3)", f.hh, svc, f.owner)
	chat := int64(-1009876543210)
	if _, err := f.svc.LinkChat(ctx, f.ownerUser, f.hh, chat, "Oila"); err != nil {
		t.Fatal(err)
	}

	f.svc.Page = 2 // exercise the paging
	var buf bytes.Buffer
	if err := f.svc.ExportHouseholdJSON(ctx, f.ownerUser, f.hh, &buf); err != nil {
		t.Fatal(err)
	}
	raw := buf.String()
	var doc map[string]any
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, raw)
	}
	if doc["format"] != planning.ExportFormat || doc["version"] != float64(1) {
		t.Fatalf("header: %v %v", doc["format"], doc["version"])
	}
	count := func(k string) int { l, _ := doc[k].([]any); return len(l) }
	txs := int(scalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh))
	if count("transactions") != txs || count("members") != 2 || count("accounts") != 3 || count("budgets") != 1 || count("goals") != 1 ||
		count("debts") != 1 || count("counterparties") != 1 || count("meterReadings") != 1 || count("utilityServices") != 1 || count("properties") != 1 {
		t.Fatalf("sections: %s", raw)
	}
	first := doc["transactions"].([]any)[0].(map[string]any)
	if ps, _ := first["postings"].([]any); len(ps) != 2 {
		t.Fatalf("postings: %v", first)
	}
	if h := doc["household"].(map[string]any); h["name"] != "Uy" || h["timezone"] != "Asia/Tashkent" {
		t.Fatalf("household: %v", h)
	}
	if r := doc["meterReadings"].([]any)[0].(map[string]any); r["value"] != 123.456 || r["hasPhoto"] != true {
		t.Fatalf("reading: %v", r)
	}
	for _, secret := range []string{
		"aabbccddeeff", "1122334455667788", strconv.FormatInt(f.ownerTg, 10),
		strconv.FormatInt(chat, 10), "AgACAgIAAxkSECRETFILE", "token", "telegram", "session", "invite", "username", "photo_file", "clientId", "+05:00",
	} {
		if strings.Contains(strings.ToLower(raw), strings.ToLower(secret)) {
			t.Fatalf("export contains %q", secret)
		}
	}

	if err := f.svc.ExportHouseholdJSON(ctx, f.viewerUser, f.hh, &buf); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	other := newFx(t)
	buf.Reset()
	if err := f.svc.ExportHouseholdJSON(ctx, other.ownerUser, f.hh, &buf); !errors.Is(err, access.ErrNotFound) || buf.Len() != 0 {
		t.Fatalf("foreign owner: %v", err)
	}
}
