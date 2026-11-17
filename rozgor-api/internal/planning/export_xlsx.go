package planning

import (
	"archive/zip"
	"compress/flate"
	"context"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The xlsx export: the CSV export's rows and columns (exportColumns) as an
// Excel workbook (Office Open XML SpreadsheetML), written with the standard
// library only. The package is the minimal valid one:
//
//	[Content_Types].xml, _rels/.rels, xl/workbook.xml,
//	xl/_rels/workbook.xml.rels, xl/styles.xml, xl/worksheets/sheet1.xml
//
// One sheet: a bold, frozen header row, then one row per transaction,
// oldest first. Cells are typed:
//
//	Sana               number: the Excel serial day (1900 date system) of the
//	                   date in the household's time zone, shown yyyy-mm-dd
//	Vaqt               number: the time of day as a fraction of a day (whole
//	                   minutes, like the CSV), shown hh:mm
//	Summa, Tushgan     number: major units with two decimals ("150000.00"),
//	summa              shown #,##0.00; the currency is in its own column.
//	                   Every currency here has two decimals; amounts are at
//	                   most 10^13 minor units, exact in a spreadsheet's double
//	ID                 number
//	everything else    inline string
//
// Streaming: the static parts are tiny; the sheet is the last zip entry and
// its rows are deflated as they come, page by page. Text is written as
// inline strings (t="inlineStr") so that no shared-string table has to be
// collected first, and each page ends with a deflate sync flush, so a page's
// rows reach the client before the next page is read. Memory stays one page
// of rows, one row's XML and one deflate state (BestSpeed: the export is
// for people, the CPU matters more than the last few percent of size),
// whatever the export's size.
//
// Formula injection: a cell is a formula only when it has an <f> element,
// which this writer never writes; an inline string is always shown as the
// text it is, so text is not prefixed with "'" as in the CSV. Text that a
// spreadsheet would take for a formula when typed ('=', '+', '-', '@', …)
// additionally gets the quotePrefix style, so that editing the cell in Excel
// keeps it text. Characters that XML 1.0 does not allow (control characters
// other than tab and line feed) are dropped, a carriage return becomes a line
// feed, and Excel's own escape "_xHHHH_" is escaped, so the cell shows the
// text exactly as it was entered. Whether a text is a cell at all, keeps its
// outer white space (xml:space) or is quoted is decided on that cleaned text.

// XLSXContentType is the media type of the xlsx export.
const XLSXContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// XLSXFileName is the download name of an xlsx export of [from, to) in tz.
func XLSXFileName(from, to time.Time, tz string) string {
	return exportFileName(from, to, tz, ".xlsx")
}

// ExportTransactionsXLSX writes the household's transactions in [from, to)
// (at most MaxRangeDays) to w as an Excel workbook: the rows, columns, range
// rules and roles of ExportTransactionsCSV, streamed page by page the same
// way (exportTransactions).
//
// More than MaxSheetRows transactions (Service.SheetRows in tests) are a
// validation error ("to": out_of_range), found before the page that would
// cross the limit is rendered: before anything is written when the first
// page crosses it, otherwise the stream ends unfinished (the HTTP handler
// cuts the connection) — never a complete file with rows missing.
func (s *Service) ExportTransactionsXLSX(ctx context.Context, userID, householdID int64, from, to time.Time, w io.Writer) error {
	limit := MaxSheetRows
	if s.SheetRows > 0 {
		limit = s.SheetRows
	}
	return s.exportTransactions(ctx, userID, householdID, from, to, &xlsxRows{w: w, max: limit})
}

// xlsxWidths are the columns' widths in characters (exportColumns order).
var xlsxWidths = []int{11, 6, 20, 15, 8, 18, 18, 15, 8, 24, 16, 26, 24, 40, 16, 10}

// Cell styles: indexes into cellXfs of xlsxStyles.
const (
	styleHeader = 1 // bold
	styleDate   = 2 // yyyy-mm-dd
	styleTime   = 3 // hh:mm
	styleAmount = 4 // #,##0.00
	styleQuoted = 5 // text that must stay text when edited (quotePrefix)
	styleInt    = 6 // 0
)

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

const xlsxContentTypes = xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
	`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
	`<Default Extension="xml" ContentType="application/xml"/>` +
	`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
	`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
	`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` +
	`</Types>`

const xlsxRootRels = xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>` +
	`</Relationships>`

const xlsxWorkbookRels = xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
	`</Relationships>`

// xlsxStyles: fills 0 and 1 are the two Excel requires; cellXfs follow the
// style* constants.
const xlsxStyles = xmlHead + `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
	`<numFmts count="2"><numFmt numFmtId="164" formatCode="yyyy\-mm\-dd"/><numFmt numFmtId="165" formatCode="hh:mm"/></numFmts>` +
	`<fonts count="2"><font><sz val="11"/><name val="Calibri"/><family val="2"/></font>` +
	`<font><b/><sz val="11"/><name val="Calibri"/><family val="2"/></font></fonts>` +
	`<fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>` +
	`<borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders>` +
	`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
	`<cellXfs count="7">` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
	`<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
	`<xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="165" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="4" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0" quotePrefix="1"/>` +
	`<xf numFmtId="1" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/>` +
	`</cellXfs>` +
	`<cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>` +
	`</styleSheet>`

func xlsxWorkbook(locale string) string {
	name := string(appendXMLText(nil, text(locale, "xlsx.sheet")))
	return xmlHead + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" ` +
		`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<bookViews><workbookView/></bookViews>` +
		`<sheets><sheet name="` + name + `" sheetId="1" r:id="rId1"/></sheets></workbook>`
}

// zipTime is the parts' modification time: the zip format's first day (as
// Excel writes it); the file's contents do not depend on when it was made.
var zipTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// xlsxRows is the xlsx rowWriter.
type xlsxRows struct {
	w     io.Writer
	zw    *zip.Writer
	fz    *flate.Writer // the one deflater, reset for every part
	sheet io.Writer     // xl/worksheets/sheet1.xml
	buf   []byte        // the row being rendered
	tbuf  []byte        // the text cell being escaped
	n     int           // rows written, the header included
	max   int           // transactions the sheet can hold (maxRows)
}

// MaxSheetRows is how many transactions one xlsx export can hold: Excel's
// 1,048,576 rows less the header. (The 400-day range keeps a household far
// below it; a bigger export is refused rather than written as a sheet that
// Excel would cut or reject.)
const MaxSheetRows = 1<<20 - 1

func (x *xlsxRows) maxRows() int { return x.max }

func (x *xlsxRows) create(name string) (io.Writer, error) {
	return x.zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: zipTime})
}

func (x *xlsxRows) begin(locale string) error {
	x.zw = zip.NewWriter(x.w)
	x.zw.RegisterCompressor(zip.Deflate, func(dst io.Writer) (io.WriteCloser, error) {
		if x.fz == nil {
			fz, err := flate.NewWriter(dst, flate.BestSpeed)
			x.fz = fz
			return fz, err
		}
		x.fz.Reset(dst)
		return x.fz, nil
	})
	for _, p := range [...]struct{ name, body string }{
		{"[Content_Types].xml", xlsxContentTypes},
		{"_rels/.rels", xlsxRootRels},
		{"xl/workbook.xml", xlsxWorkbook(locale)},
		{"xl/_rels/workbook.xml.rels", xlsxWorkbookRels},
		{"xl/styles.xml", xlsxStyles},
	} {
		f, err := x.create(p.name)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(f, p.body); err != nil {
			return err
		}
	}
	sheet, err := x.create("xl/worksheets/sheet1.xml")
	if err != nil {
		return err
	}
	x.sheet = sheet
	b := append(x.buf[:0], xmlHead+`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`+
		`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/>`+
		`<selection pane="bottomLeft"/></sheetView></sheetViews><cols>`...)
	for i, wd := range xlsxWidths {
		b = append(b, `<col min="`...)
		b = strconv.AppendInt(b, int64(i+1), 10)
		b = append(b, `" max="`...)
		b = strconv.AppendInt(b, int64(i+1), 10)
		b = append(b, `" width="`...)
		b = strconv.AppendInt(b, int64(wd), 10)
		b = append(b, `" customWidth="1"/>`...)
	}
	x.buf = append(b, `</cols><sheetData>`...)
	x.n = 1
	x.buf = append(x.buf, `<row r="1">`...)
	for i, k := range exportColumns {
		x.text(i, styleHeader, text(locale, k))
	}
	x.buf = append(x.buf, `</row>`...)
	_, err = x.sheet.Write(x.buf)
	return err
}

func (x *xlsxRows) row(e exportRow) error {
	x.n++
	x.buf = append(x.buf[:0], `<row r="`...)
	x.buf = strconv.AppendInt(x.buf, int64(x.n), 10)
	x.buf = append(x.buf, `">`...)
	x.numStart(0, styleDate)
	x.buf = strconv.AppendInt(x.buf, excelDay(e.At), 10)
	x.numEnd()
	x.numStart(1, styleTime)
	x.buf = strconv.AppendFloat(x.buf, float64(e.At.Hour()*60+e.At.Minute())/(24*60), 'f', -1, 64)
	x.numEnd()
	x.text(2, 0, e.Type)
	x.numStart(3, styleAmount)
	x.buf = appendMajor(x.buf, e.AmountMinor, '.')
	x.numEnd()
	x.text(4, 0, e.Currency)
	x.text(5, 0, e.Account)
	x.text(6, 0, e.ToAccount)
	if e.ToAmountMinor != nil {
		x.numStart(7, styleAmount)
		x.buf = appendMajor(x.buf, *e.ToAmountMinor, '.')
		x.numEnd()
	}
	x.text(8, 0, e.ToCurrency)
	x.text(9, 0, e.Category)
	x.text(10, 0, e.Member)
	x.text(11, 0, e.Party)
	x.text(12, 0, e.Service)
	x.text(13, 0, e.Note)
	x.text(14, 0, e.Creator)
	x.numStart(15, styleInt)
	x.buf = strconv.AppendInt(x.buf, e.ID, 10)
	x.numEnd()
	x.buf = append(x.buf, `</row>`...)
	_, err := x.sheet.Write(x.buf)
	return err
}

// numStart opens a number cell: its value is appended next, then numEnd.
func (x *xlsxRows) numStart(col, style int) {
	x.buf = x.ref(col)
	x.buf = append(x.buf, `" s="`...)
	x.buf = strconv.AppendInt(x.buf, int64(style), 10)
	x.buf = append(x.buf, `"><v>`...)
}

func (x *xlsxRows) numEnd() { x.buf = append(x.buf, `</v></c>`...) }

// ref appends a cell's start up to its reference ("<c r=\"B7").
func (x *xlsxRows) ref(col int) []byte {
	b := append(x.buf, `<c r="`...)
	if col >= 26 {
		b = append(b, byte('A'+col/26-1))
	}
	b = append(b, byte('A'+col%26))
	return strconv.AppendInt(b, int64(x.n), 10)
}

// text writes a text cell. Every decision is made on the text as it will be
// written (cleaned and escaped): an empty text, or one of nothing but
// characters XML cannot carry, is no cell at all; leading or trailing white
// space asks to be preserved; a formula-like start gets styleQuoted.
func (x *xlsxRows) text(col, style int, s string) {
	t := appendXMLText(x.tbuf[:0], s)
	x.tbuf = t
	if len(t) == 0 {
		return
	}
	if style == 0 && strings.IndexByte("=+-@\t", t[0]) >= 0 {
		style = styleQuoted
	}
	x.buf = x.ref(col)
	if style != 0 {
		x.buf = append(x.buf, `" s="`...)
		x.buf = strconv.AppendInt(x.buf, int64(style), 10)
	}
	x.buf = append(x.buf, `" t="inlineStr"><is><t`...)
	if isSpace(t[0]) || isSpace(t[len(t)-1]) {
		x.buf = append(x.buf, ` xml:space="preserve"`...)
	}
	x.buf = append(x.buf, '>')
	x.buf = append(x.buf, t...)
	x.buf = append(x.buf, `</t></is></c>`...)
}

// isSpace: the white space XML keeps in appendXMLText's output (a carriage
// return has become a line feed there).
func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' }

func (x *xlsxRows) flush() error {
	// The page's rows leave the deflater (a sync flush) and the zip
	// writer's buffer, then the client's writer.
	if err := x.fz.Flush(); err != nil {
		return err
	}
	if err := x.zw.Flush(); err != nil {
		return err
	}
	return flushOut(x.w)
}

func (x *xlsxRows) end() error {
	if _, err := io.WriteString(x.sheet, `</sheetData></worksheet>`); err != nil {
		return err
	}
	if err := x.zw.Close(); err != nil {
		return err
	}
	return flushOut(x.w)
}

// excelDay is t's calendar date as an Excel serial day in the 1900 date
// system (1 is 1900-01-01; the system counts a 1900-02-29 that never was,
// so from 1900-03-01 on the serial is the days since 1899-12-30).
func excelDay(t time.Time) int64 {
	y, m, d := t.Date()
	days := (time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() - time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).Unix()) / 86400
	if days < 61 {
		days--
	}
	return days
}

// appendXMLText appends s as XML character data (also fit for a quoted
// attribute value) that a spreadsheet shows exactly as s: markup characters
// are escaped; characters XML 1.0 does not allow are dropped and invalid
// UTF-8 becomes U+FFFD; a carriage return (alone or before a line feed)
// becomes a line feed, which a parser would make of it anyway; and an "_"
// that starts "_xHHHH_" — the escape Excel decodes in strings — is itself
// escaped as "_x005F_".
func appendXMLText(dst []byte, s string) []byte {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			dst = utf8.AppendRune(dst, utf8.RuneError)
		case r == '&':
			dst = append(dst, "&amp;"...)
		case r == '<':
			dst = append(dst, "&lt;"...)
		case r == '>':
			dst = append(dst, "&gt;"...)
		case r == '"':
			dst = append(dst, "&quot;"...)
		case r == '\r':
			if i+1 >= len(s) || s[i+1] != '\n' {
				dst = append(dst, '\n')
			}
		case r == '_' && excelEscapeAt(s[i:]):
			dst = append(dst, "_x005F_"...)
		case !xmlChar(r):
			// dropped
		default:
			dst = append(dst, s[i:i+size]...)
		}
		i += size
	}
	return dst
}

// excelEscapeAt reports whether s starts with "_xHHHH_".
func excelEscapeAt(s string) bool {
	if len(s) < 7 || (s[1] != 'x' && s[1] != 'X') || s[6] != '_' {
		return false
	}
	for _, c := range []byte(s[2:6]) {
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}

// xmlChar reports the characters XML 1.0 allows.
func xmlChar(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' ||
		0x20 <= r && r <= 0xD7FF || 0xE000 <= r && r <= 0xFFFD || 0x10000 <= r && r <= 0x10FFFF
}
