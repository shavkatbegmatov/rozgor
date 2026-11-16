package planning_test

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// ── A small xlsx reader: what a spreadsheet would see ──────────────────────

type xlsxCell struct {
	Ref     string    `xml:"r,attr"`
	Type    string    `xml:"t,attr"`
	Style   int       `xml:"s,attr"`
	Value   string    `xml:"v"`
	Text    string    `xml:"is>t"`
	Formula *struct{} `xml:"f"`
}

type xlsxBook struct {
	parts   map[string]string
	rows    [][]xlsxCell
	formats []string // number format code of each cell style
	quoted  []bool   // quotePrefix of each cell style
	bold    []bool
}

var builtinFormats = map[int]string{0: "General", 1: "0", 4: "#,##0.00"}

// openXLSX reads the package the way a spreadsheet application does: the
// content types, the relationships, the workbook, the styles and the sheet.
func openXLSX(t *testing.T, data []byte) xlsxBook {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	b := xlsxBook{parts: map[string]string{}}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc) // checks the CRC as well
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		b.parts[f.Name] = string(body)
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml"} {
		body, ok := b.parts[name]
		if !ok {
			t.Fatalf("no %s in %v", name, zr.File)
		}
		if err := xml.Unmarshal([]byte(body), new(struct{})); err != nil {
			t.Fatalf("%s is not XML: %v", name, err)
		}
	}
	if len(b.parts) != 6 {
		t.Fatalf("parts: %d", len(b.parts))
	}
	var types struct {
		Overrides []struct {
			Part string `xml:"PartName,attr"`
			Type string `xml:"ContentType,attr"`
		} `xml:"Override"`
	}
	mustXML(t, b.parts["[Content_Types].xml"], &types)
	want := map[string]string{
		"/xl/workbook.xml":          "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml",
		"/xl/worksheets/sheet1.xml": "application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml",
		"/xl/styles.xml":            "application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml",
	}
	for _, o := range types.Overrides {
		if want[o.Part] == o.Type {
			delete(want, o.Part)
		}
	}
	if len(want) != 0 {
		t.Fatalf("content types lack %v", want)
	}
	type rels struct {
		Rels []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	var root, wbRels rels
	mustXML(t, b.parts["_rels/.rels"], &root)
	mustXML(t, b.parts["xl/_rels/workbook.xml.rels"], &wbRels)
	if len(root.Rels) != 1 || root.Rels[0].Target != "xl/workbook.xml" {
		t.Fatalf("root rels: %+v", root)
	}
	var wb struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	mustXML(t, b.parts["xl/workbook.xml"], &wb)
	if len(wb.Sheets) != 1 || wb.Sheets[0].Name != "Amallar" {
		t.Fatalf("sheets: %+v", wb)
	}
	targets := map[string]string{}
	for _, r := range wbRels.Rels {
		targets[r.ID] = "xl/" + r.Target
		if _, ok := b.parts["xl/"+r.Target]; !ok {
			t.Fatalf("workbook relationship to a missing part: %+v", r)
		}
	}
	if targets[wb.Sheets[0].RID] != "xl/worksheets/sheet1.xml" {
		t.Fatalf("sheet relationship: %v %+v", targets, wb)
	}

	var styles struct {
		NumFmts []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Fonts []struct {
			Bold *struct{} `xml:"b"`
		} `xml:"fonts>font"`
		Xfs []struct {
			NumFmt int  `xml:"numFmtId,attr"`
			Font   int  `xml:"fontId,attr"`
			Quote  bool `xml:"quotePrefix,attr"`
		} `xml:"cellXfs>xf"`
	}
	mustXML(t, b.parts["xl/styles.xml"], &styles)
	codes := map[int]string{}
	for id, c := range builtinFormats {
		codes[id] = c
	}
	for _, f := range styles.NumFmts {
		codes[f.ID] = f.Code
	}
	for _, x := range styles.Xfs {
		code, ok := codes[x.NumFmt]
		if !ok || x.Font >= len(styles.Fonts) {
			t.Fatalf("style %+v: unknown format or font", x)
		}
		b.formats = append(b.formats, code)
		b.quoted = append(b.quoted, x.Quote)
		b.bold = append(b.bold, styles.Fonts[x.Font].Bold != nil)
	}

	var sheet struct {
		Rows []struct {
			R     int        `xml:"r,attr"`
			Cells []xlsxCell `xml:"c"`
		} `xml:"sheetData>row"`
	}
	mustXML(t, b.parts["xl/worksheets/sheet1.xml"], &sheet)
	for i, r := range sheet.Rows {
		if r.R != i+1 {
			t.Fatalf("row %d numbered %d", i+1, r.R)
		}
		for _, c := range r.Cells {
			if c.Style >= len(b.formats) {
				t.Fatalf("cell %s: style %d of %d", c.Ref, c.Style, len(b.formats))
			}
			if c.Formula != nil {
				t.Fatalf("cell %s is a formula", c.Ref)
			}
			if !strings.HasSuffix(c.Ref, strconv.Itoa(r.R)) {
				t.Fatalf("cell %s in row %d", c.Ref, r.R)
			}
		}
		b.rows = append(b.rows, r.Cells)
	}
	return b
}

func mustXML(t *testing.T, s string, v any) {
	t.Helper()
	if err := xml.Unmarshal([]byte(s), v); err != nil {
		t.Fatalf("%v in %.200s", err, s)
	}
}

// cell is the cell at ref ("D2"), or nil when the cell is empty.
func (b xlsxBook) cell(ref string) *xlsxCell {
	n, _ := strconv.Atoi(strings.TrimLeft(ref, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
	if n < 1 || n > len(b.rows) {
		return nil
	}
	for i, c := range b.rows[n-1] {
		if c.Ref == ref {
			return &b.rows[n-1][i]
		}
	}
	return nil
}

var excelEscape = regexp.MustCompile(`_x([0-9A-Fa-f]{4})_`)

// shown is the text a spreadsheet shows for an inline string: Excel
// decodes "_xHHHH_" in strings.
func shown(s string) string {
	return excelEscape.ReplaceAllStringFunc(s, func(m string) string {
		v, _ := strconv.ParseUint(m[2:6], 16, 32)
		return string(rune(v))
	})
}

// text checks a text cell: inline, shown as want, quoted (kept text when
// edited) or not.
func (b xlsxBook) text(t *testing.T, ref, want string, quoted bool) {
	t.Helper()
	c := b.cell(ref)
	if c == nil || c.Type != "inlineStr" || shown(c.Text) != want || b.quoted[c.Style] != quoted {
		t.Fatalf("%s: %+v, want text %q (quoted %v)", ref, c, want, quoted)
	}
}

// number checks a number cell: its value and its number format.
func (b xlsxBook) number(t *testing.T, ref, value, format string) {
	t.Helper()
	c := b.cell(ref)
	if c == nil || c.Type != "" || c.Value != value || b.formats[c.Style] != format {
		t.Fatalf("%s: %+v (format %q), want %s as %q", ref, c, b.formats[c.Style], value, format)
	}
}

func (b xlsxBook) empty(t *testing.T, refs ...string) {
	t.Helper()
	for _, ref := range refs {
		if c := b.cell(ref); c != nil {
			t.Fatalf("%s: %+v, want empty", ref, c)
		}
	}
}

// serial is the Excel serial day of a date after 1900-02-28.
func serial(y int, m time.Month, d int) string {
	days := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24
	return strconv.Itoa(int(days))
}

// minutes reads a time-of-day cell back as minutes after midnight.
func (b xlsxBook) minutes(t *testing.T, ref string) int {
	t.Helper()
	c := b.cell(ref)
	if c == nil || c.Type != "" || b.formats[c.Style] != "hh:mm" {
		t.Fatalf("%s: %+v, want a time", ref, c)
	}
	v, err := strconv.ParseFloat(c.Value, 64)
	if err != nil {
		t.Fatalf("%s: %v", ref, err)
	}
	return int(math.Round(v * 24 * 60))
}

// ── The export ─────────────────────────────────────────────────────────────

const dateFormat = `yyyy\-mm\-dd`

func TestXLSXExport(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	note := func(tr ledger.Transaction, s string) ledger.Transaction {
		exec(t, f.st, "UPDATE transactions SET note = $1 WHERE id = $2", s, tr.ID)
		return tr
	}
	t1 := note(f.expense(15000000, f.cash, f.food, at(2026, 11, 1, 9, 5, 0)), `=HYPERLINK("x";"y")`)
	t2 := note(f.transfer(5000, f.cash, f.cash2, at(2026, 11, 2, 10, 0, 0)), "line1\r\nline2\rline3")
	t3 := note(f.expense(250, f.cash, f.bread, at(2026, 11, 3, 12, 0, 0)), " \x01 a<b & \"c\" _x0041_ \x0b")
	debt := f.shopDebt()
	t4 := f.tx(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 1500, CategoryID: f.food, DebtID: debt}, at(2026, 11, 4, 18, 0, 0))
	t5 := note(f.income(50000, f.cash, f.salary, at(2026, 11, 5, 8, 0, 0)), "-minus")
	t6 := f.tx(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1270000, AccountID: f.cash, ToAccountID: f.card, ToAmountMinor: ptr(int64(100))},
		at(2026, 11, 6, 23, 59, 0))
	f.expense(1, f.cash, f.food, at(2026, 12, 1, 0, 0, 0)) // outside the range
	exec(t, f.st, "UPDATE accounts SET name = '@kassa' WHERE id = $1", f.cash2)

	var buf bytes.Buffer
	if err := f.svc.ExportTransactionsXLSX(ctx, f.viewerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &buf); err != nil {
		t.Fatal(err)
	}
	b := openXLSX(t, buf.Bytes())
	if len(b.rows) != 7 {
		t.Fatalf("%d rows", len(b.rows))
	}
	id := func(tr ledger.Transaction) string { return strconv.FormatInt(tr.ID, 10) }

	// The header: the CSV's column names, bold.
	header := "Sana;Vaqt;Turi;Summa;Valyuta;Hisob;Qabul qiluvchi hisob;Tushgan summa;Tushgan valyuta;Toifa;Aʼzo;Kontragent yoki qarz;Kommunal xizmat;Izoh;Kiritgan;ID"
	var got []string
	for _, c := range b.rows[0] {
		if c.Type != "inlineStr" || !b.bold[c.Style] {
			t.Fatalf("header cell %+v", c)
		}
		got = append(got, c.Text)
	}
	if strings.Join(got, ";") != header {
		t.Fatalf("header %q", got)
	}

	// An expense: real date and time, a numeric amount with its currency
	// beside it, text that looks like a formula stays text.
	b.number(t, "A2", serial(2026, 11, 1), dateFormat)
	if m := b.minutes(t, "B2"); m != 9*60+5 {
		t.Fatalf("B2: %d minutes", m)
	}
	b.text(t, "C2", "Xarajat", false)
	b.number(t, "D2", "150000.00", "#,##0.00")
	b.text(t, "E2", "UZS", false)
	b.text(t, "F2", "Naqd pul", false)
	b.empty(t, "G2", "H2", "I2", "L2", "M2")
	b.text(t, "J2", "Oziq-ovqat", false)
	b.text(t, "K2", "Ota", false)
	b.text(t, "N2", `=HYPERLINK("x";"y")`, true)
	b.text(t, "O2", "Ota", false)
	b.number(t, "P2", id(t1), "0")

	// A transfer: the destination, the amount that arrived; line breaks.
	b.number(t, "A3", serial(2026, 11, 2), dateFormat)
	b.text(t, "C3", "Oʻtkazma", false)
	b.text(t, "G3", "@kassa", true)
	b.number(t, "H3", "50.00", "#,##0.00")
	b.text(t, "I3", "UZS", false)
	b.text(t, "N3", "line1\nline2\nline3", false)
	b.number(t, "P3", id(t2), "0")

	// A child category; control characters dropped, spaces kept, markup
	// and Excel's own escape shown as typed.
	b.number(t, "D4", "2.50", "#,##0.00")
	b.text(t, "J4", "Oziq-ovqat / Non", false)
	b.text(t, "N4", "  a<b & \"c\" _x0041_ ", false)
	b.number(t, "P4", id(t3), "0")

	// A debt charge: no account, the counterparty.
	b.text(t, "C5", "Qarz: hisobsiz", false)
	b.empty(t, "F5")
	b.number(t, "D5", "15.00", "#,##0.00")
	b.text(t, "L5", "Doʻkon — Nasiya", false)
	b.number(t, "P5", id(t4), "0")

	b.text(t, "C6", "Daromad", false)
	b.number(t, "D6", "500.00", "#,##0.00")
	b.text(t, "J6", "Maosh", false)
	b.text(t, "N6", "-minus", true)
	b.number(t, "P6", id(t5), "0")

	// Across currencies: each amount with its own currency.
	b.number(t, "A7", serial(2026, 11, 6), dateFormat)
	if m := b.minutes(t, "B7"); m != 23*60+59 {
		t.Fatalf("B7: %d minutes", m)
	}
	b.number(t, "D7", "12700.00", "#,##0.00")
	b.text(t, "E7", "UZS", false)
	b.text(t, "G7", "Dollar karta", false)
	b.number(t, "H7", "1.00", "#,##0.00")
	b.text(t, "I7", "USD", false)
	b.number(t, "P7", id(t6), "0")

	// The raw sheet: no formula element anywhere, leading spaces preserved.
	sheet := b.parts["xl/worksheets/sheet1.xml"]
	if strings.Contains(sheet, "<f>") || strings.Contains(sheet, "<f ") || strings.ContainsRune(sheet, '\x01') || strings.ContainsRune(sheet, '\x0b') {
		t.Fatalf("sheet: %s", sheet)
	}
	if !strings.Contains(sheet, `<t xml:space="preserve">  a&lt;b &amp; &quot;c&quot; _x005F_x0041_ </t>`) {
		t.Fatalf("escaping: %s", sheet)
	}

	// Empty range: the header only. Another household is not found and
	// nothing is written; the range is bounded.
	buf.Reset()
	if err := f.svc.ExportTransactionsXLSX(ctx, f.ownerUser, f.hh, at(2020, 1, 1, 0, 0, 0), at(2020, 2, 1, 0, 0, 0), &buf); err != nil {
		t.Fatal(err)
	}
	if b := openXLSX(t, buf.Bytes()); len(b.rows) != 1 {
		t.Fatalf("empty export: %d rows", len(b.rows))
	}
	other := newFx(t)
	buf.Reset()
	if err := f.svc.ExportTransactionsXLSX(ctx, other.ownerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &buf); !errors.Is(err, access.ErrNotFound) || buf.Len() != 0 {
		t.Fatalf("foreign household: %v, %d bytes", err, buf.Len())
	}
	var ve *access.ValidationError
	if err := f.svc.ExportTransactionsXLSX(ctx, f.ownerUser, f.hh, at(2025, 1, 1, 0, 0, 0), at(2026, 3, 1, 0, 0, 0), &buf); !errors.As(err, &ve) || buf.Len() != 0 {
		t.Fatalf("over 400 days: %v", err)
	}

	if n := planning.XLSXFileName(at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), "Asia/Tashkent"); n != "rozgor-amallar-20261101-20261130.xlsx" {
		t.Fatalf("name %q", n)
	}
}

// TestXLSXCleanedText: what a text cell becomes is decided on the text as
// written — white space next to a dropped character is still preserved, a
// formula-like start behind one is still quoted, and a text of nothing but
// such characters is no cell at all.
func TestXLSXCleanedText(t *testing.T) {
	f := newFx(t)
	notes := []string{"\x01 lead", "trail \x02", "\x01\x02\x0b", "\x01=1+1", "\x01plain\x02"}
	for i, n := range notes {
		tr := f.expense(100, f.cash, f.food, at(2026, 11, 1, 9, i, 0))
		exec(t, f.st, "UPDATE transactions SET note = $1 WHERE id = $2", n, tr.ID)
	}
	var buf bytes.Buffer
	if err := f.svc.ExportTransactionsXLSX(context.Background(), f.ownerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &buf); err != nil {
		t.Fatal(err)
	}
	b := openXLSX(t, buf.Bytes())
	b.text(t, "N2", " lead", false)
	b.text(t, "N3", "trail ", false)
	b.empty(t, "N4")
	b.text(t, "N5", "=1+1", true)
	b.text(t, "N6", "plain", false)
	sheet := b.parts["xl/worksheets/sheet1.xml"]
	for _, want := range []string{`<t xml:space="preserve"> lead</t>`, `<t xml:space="preserve">trail </t>`, `<t>plain</t>`} {
		if !strings.Contains(sheet, want) {
			t.Fatalf("no %s in %s", want, sheet)
		}
	}
	if strings.Contains(sheet, "<t></t>") || strings.Contains(sheet, `"N4"`) {
		t.Fatalf("an empty text cell: %s", sheet)
	}
}

// TestXLSXRowLimit: more transactions than a sheet holds are a validation
// error, never a file with rows missing — before anything is written when
// the first page crosses the limit, otherwise an unfinished stream.
func TestXLSXRowLimit(t *testing.T) {
	f := newFx(t)
	for i := range 5 {
		f.expense(100, f.cash, f.food, at(2026, 11, 1, 9, i, 0))
	}
	f.svc.Page = 2
	export := func(limit int) (*bytes.Buffer, error) {
		f.svc.SheetRows = limit
		var buf bytes.Buffer
		return &buf, f.svc.ExportTransactionsXLSX(context.Background(), f.ownerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &buf)
	}
	var ve *access.ValidationError
	if buf, err := export(1); !errors.As(err, &ve) || buf.Len() != 0 {
		t.Fatalf("limit 1: %v, %d bytes", err, buf.Len())
	}
	buf, err := export(3)
	if !errors.As(err, &ve) || buf.Len() == 0 {
		t.Fatalf("limit 3: %v, %d bytes (the first page goes out before the second crosses)", err, buf.Len())
	}
	if _, zerr := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len())); zerr == nil {
		t.Fatal("limit 3: the unfinished stream is a readable zip")
	}
	buf, err = export(5)
	if err != nil {
		t.Fatalf("limit 5: %v", err)
	}
	if b := openXLSX(t, buf.Bytes()); len(b.rows) != 6 {
		t.Fatalf("limit 5: %d rows", len(b.rows))
	}
	if planning.MaxSheetRows != 1_048_575 {
		t.Fatalf("MaxSheetRows %d", planning.MaxSheetRows)
	}
}

// recorder keeps what the export wrote and where every flush happened.
type recorder struct {
	bytes.Buffer
	maxWrite int
	flushes  []int // length of the output at each flush
}

func (r *recorder) Write(p []byte) (int, error) {
	r.maxWrite = max(r.maxWrite, len(p))
	return r.Buffer.Write(p)
}

func (r *recorder) Flush() error { r.flushes = append(r.flushes, r.Len()); return nil }

// sheetRowsIn inflates the sheet part from a prefix of the file (what the
// client had received at some moment) and counts the complete rows in it.
func sheetRowsIn(t *testing.T, prefix []byte) int {
	t.Helper()
	// The sheet's local file header: signature, …, its name at offset 30.
	header := []byte("xl/worksheets/sheet1.xml")
	i := -1
	for from := 0; ; {
		j := bytes.Index(prefix[from:], header)
		if j < 0 {
			return 0 // the sheet has not started
		}
		j += from
		if j >= 30 && bytes.Equal(prefix[j-30:j-26], []byte("PK\x03\x04")) {
			i = j
			break
		}
		from = j + 1
	}
	h := prefix[i-30:]
	start := 30 + int(binary.LittleEndian.Uint16(h[26:])) + int(binary.LittleEndian.Uint16(h[28:]))
	out, err := io.ReadAll(flate.NewReader(bytes.NewReader(h[start:])))
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("inflate: %v", err)
	}
	return bytes.Count(out, []byte("</row>"))
}

// TestXLSXStreams: a large export reaches the client page by page — at the
// k-th flush the client can already read the header and exactly k pages of
// rows, so the server never holds more than a page — and the whole file is
// still one valid workbook.
func TestXLSXStreams(t *testing.T) {
	f := newFx(t)
	const n, page = 3000, 100
	// Notes of 288 pseudo-random hex characters, so the file does not
	// deflate to nothing.
	exec(t, f.st, `WITH t AS (
		INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, category_id, member_id, note, created_by)
		SELECT $1, 'expense', $2::timestamptz + i * interval '1 minute', 100, 'UZS', $3, $4, $5,
			(SELECT string_agg(md5(i::text || '-' || j::text), '') FROM generate_series(1, 9) j), $5
		FROM generate_series(1, $6::int) i RETURNING id)
	INSERT INTO postings (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency)
	SELECT $1, id, 'account', $3, NULL, -100, 'UZS' FROM t
	UNION ALL SELECT $1, id, 'category', NULL, $4, 100, 'UZS' FROM t`,
		f.hh, at(2026, 11, 1, 0, 0, 0), f.cash, f.food, f.owner, n)
	f.svc.Page = page
	var r recorder
	if err := f.svc.ExportTransactionsXLSX(context.Background(), f.ownerUser, f.hh, at(2026, 11, 1, 0, 0, 0), at(2026, 12, 1, 0, 0, 0), &r); err != nil {
		t.Fatal(err)
	}
	// One flush per page (the last, short page included) and one at the end.
	if len(r.flushes) != n/page+2 {
		t.Fatalf("%d flushes", len(r.flushes))
	}
	for k, at := range r.flushes[:n/page] {
		if got := sheetRowsIn(t, r.Bytes()[:at]); got != 1+(k+1)*page {
			t.Fatalf("at flush %d the client could read %d rows, want %d", k+1, got, 1+(k+1)*page)
		}
	}
	// Written in small pieces (the zip writer's 4 KiB buffer), never a
	// whole sheet at once; ~0.5 MB in total.
	if r.Len() < n*100 || r.maxWrite > 8192 {
		t.Fatalf("total %d, largest write %d", r.Len(), r.maxWrite)
	}
	b := openXLSX(t, r.Bytes())
	if len(b.rows) != n+1 {
		t.Fatalf("%d rows", len(b.rows))
	}
	if c := b.cell("N3001"); c == nil || len(c.Text) != 9*32 {
		t.Fatalf("last note: %+v", c)
	}
	b.number(t, "D3001", "1.00", "#,##0.00")
}
