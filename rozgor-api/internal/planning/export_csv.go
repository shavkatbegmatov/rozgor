package planning

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// The CSV export (Excel opens it directly): UTF-8 with a BOM, ';' between
// fields, CRLF line ends, one header row of Uzbek column names, then one row
// per transaction, oldest first. Columns (exportColumns; the xlsx export has
// the same ones, typed):
//
//	Sana                  date, YYYY-MM-DD in the household's time zone
//	Vaqt                  time, HH:MM in the household's time zone
//	Turi                  type (Xarajat, Daromad, Oʻtkazma, …)
//	Summa                 amount in major units, decimal comma ("150000,00";
//	                      signed for opening and adjustment)
//	Valyuta               currency
//	Hisob                 account (empty for a debt_charge / debt_opening)
//	Qabul qiluvchi hisob  transfer: destination account
//	Tushgan summa         transfer: amount that arrived (major units)
//	Tushgan valyuta       transfer: its currency
//	Toifa                 category ("Parent / Child" for a child category)
//	Aʼzo                  the member it belongs to
//	Kontragent yoki qarz  external debt: counterparty (— title); internal: "A ↔ B"
//	Kommunal xizmat       linked utility service ("Service (Property)")
//	Izoh                  note (may span lines)
//	Kiritgan              who entered it
//	ID                    transaction id
//
// Formula injection: a text cell starting with '=', '+', '-', '@', a tab or
// a carriage return gets a leading "'" (numbers and dates are ours and never
// do). Quoting of ';', '"' and line breaks is encoding/csv's.
var exportColumns = []string{
	"csv.date", "csv.time", "csv.type", "csv.amount", "csv.currency", "csv.account", "csv.toAccount",
	"csv.toAmount", "csv.toCurrency", "csv.category", "csv.member", "csv.counterparty", "csv.service",
	"csv.note", "csv.createdBy", "csv.id",
}

// Export formats of the transactions (the "send it through the bot" request
// and the bot's export_csv payload name them; empty means CSV).
const (
	FormatCSV  = "csv"
	FormatXLSX = "xlsx"
)

// Flusher is a writer that can push what it buffered to the client (the
// HTTP handler's writer); the exports flush after every page.
type Flusher interface {
	Flush() error
}

func flushOut(w io.Writer) error {
	if f, ok := w.(Flusher); ok {
		return f.Flush()
	}
	return nil
}

// utf8BOM makes Excel read the file as UTF-8.
const utf8BOM = "\xef\xbb\xbf"

// formulaStart reports a text that a spreadsheet would read as a formula
// when it is typed (or imported from CSV).
func formulaStart(s string) bool {
	return s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0]))
}

// cell neutralises spreadsheet formulas in a CSV text cell.
func cell(s string) string {
	if formulaStart(s) {
		return "'" + s
	}
	return s
}

// Major renders minor units as major units with a decimal comma and two
// decimals ("150000,00", "-0,05"). Every currency here has two decimals.
func Major(minor int64) string {
	return string(appendMajor(nil, minor, ','))
}

// appendMajor appends minor units as major units with two decimals and the
// decimal separator sep.
func appendMajor(dst []byte, minor int64, sep byte) []byte {
	u := uint64(minor)
	if minor < 0 {
		dst = append(dst, '-')
		u = -u
	}
	dst = strconv.AppendUint(dst, u/100, 10)
	return append(dst, sep, byte('0'+u%100/10), byte('0'+u%10))
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// exportRow is one transaction of the transactions export, resolved for
// people (names, labels, the household's time zone); each format renders it.
type exportRow struct {
	At                                              time.Time // in the household's time zone
	Type                                            string    // label (Xarajat, …)
	AmountMinor                                     int64
	Currency                                        string
	Account, ToAccount                              string
	ToAmountMinor                                   *int64
	ToCurrency                                      string
	Category, Member, Party, Service, Note, Creator string
	ID                                              int64
}

func newExportRow(r db.ExportTransactionsPageRow, loc *time.Location, locale string) exportRow {
	category := str(r.CategoryName)
	if r.ParentCategoryName != nil && category != "" {
		category = *r.ParentCategoryName + " / " + category
	}
	var party string
	switch str(r.DebtKind) {
	case "external":
		party = str(r.CounterpartyName)
		if title := str(r.DebtTitle); title != "" {
			party += " — " + title
		}
	case "internal":
		party = str(r.DebtMemberA) + " ↔ " + str(r.DebtMemberB)
	}
	service := str(r.ServiceName)
	if service != "" && r.PropertyName != nil {
		service += " (" + *r.PropertyName + ")"
	}
	return exportRow{
		At: r.OccurredAt.In(loc), Type: text(locale, "type."+r.Type), AmountMinor: r.AmountMinor, Currency: r.Currency,
		Account: str(r.AccountName), ToAccount: str(r.ToAccountName), ToAmountMinor: r.ToAmountMinor, ToCurrency: str(r.ToCurrency),
		Category: category, Member: r.MemberName, Party: party, Service: service, Note: r.Note, Creator: r.CreatedByName, ID: r.ID,
	}
}

func (e exportRow) csv() []string {
	toAmount := ""
	if e.ToAmountMinor != nil {
		toAmount = Major(*e.ToAmountMinor)
	}
	return []string{
		e.At.Format(time.DateOnly), e.At.Format("15:04"), e.Type, Major(e.AmountMinor), e.Currency,
		cell(e.Account), cell(e.ToAccount), toAmount, e.ToCurrency, cell(e.Category),
		cell(e.Member), cell(e.Party), cell(e.Service), cell(e.Note), cell(e.Creator), strconv.FormatInt(e.ID, 10),
	}
}

// rowWriter renders the transactions export in one format.
type rowWriter interface {
	// begin is called once, after the first page was read and before any
	// row: the file's head, in the exporting user's locale.
	begin(locale string) error
	row(exportRow) error
	// flush ends a page: what was rendered goes on to the client.
	flush() error
	// end follows the last page's flush: the file's tail.
	end() error
}

// rowLimit is a rowWriter that holds at most maxRows rows: a page that would
// cross it is refused (a validation error) before it is rendered.
type rowLimit interface {
	maxRows() int
}

// exportTransactions renders the household's transactions in [from, to)
// (at most MaxRangeDays; any role that reads the ledger) into out.
//
// It streams: rows are read in pages of Service.Page, each page in its own
// short database transaction (the role is re-checked, no connection is held
// while the client reads), rendered and flushed before the next page is
// read, so memory stays bounded by one page whatever the export's size.
// Nothing is written before the first page was read: an error returned
// while nothing was written can still become an ordinary error response.
func (s *Service) exportTransactions(ctx context.Context, userID, householdID int64, from, to time.Time, out rowWriter) error {
	if err := CheckRange(from, to); err != nil {
		return err
	}
	var (
		cursorAt *time.Time
		cursorID int64
		loc      *time.Location
		locale   string // the exporting user's: headers and types in their language
		started  bool
		total    int
	)
	page := s.page()
	for {
		var rows []db.ExportTransactionsPageRow
		err := s.withUser(ctx, userID, func(tx *store.Tx) error {
			m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
			if err != nil {
				return err
			}
			if loc == nil {
				loc = location(m.Timezone)
				if err := tx.Raw.QueryRow(ctx, "SELECT locale FROM users WHERE id = $1", userID).Scan(&locale); err != nil {
					return err
				}
			}
			rows, err = tx.ExportTransactionsPage(ctx, db.ExportTransactionsPageParams{
				HouseholdID: householdID, FromAt: from, ToAt: to, CursorAt: cursorAt, CursorID: cursorID, Lim: int32(page),
			})
			return err
		})
		if err != nil {
			return err
		}
		total += len(rows)
		if l, ok := out.(rowLimit); ok && total > l.maxRows() {
			return access.Invalid("to", access.ReasonOutOfRange)
		}
		if !started {
			if err := out.begin(locale); err != nil {
				return err
			}
			started = true
		}
		for _, r := range rows {
			if err := out.row(newExportRow(r, loc, locale)); err != nil {
				return err
			}
		}
		if err := out.flush(); err != nil {
			return err
		}
		if len(rows) < page {
			return out.end()
		}
		last := rows[len(rows)-1]
		at := last.OccurredAt
		cursorAt, cursorID = &at, last.ID
	}
}

// ExportTransactionsCSV writes the household's transactions in [from, to)
// (at most MaxRangeDays) to w as CSV (any role that reads the ledger),
// streamed page by page (exportTransactions).
func (s *Service) ExportTransactionsCSV(ctx context.Context, userID, householdID int64, from, to time.Time, w io.Writer) error {
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.UseCRLF = true
	return s.exportTransactions(ctx, userID, householdID, from, to, &csvRows{w: w, cw: cw})
}

type csvRows struct {
	w  io.Writer
	cw *csv.Writer
}

func (c *csvRows) begin(locale string) error {
	if _, err := io.WriteString(c.w, utf8BOM); err != nil {
		return err
	}
	header := make([]string, len(exportColumns))
	for i, k := range exportColumns {
		header[i] = text(locale, k)
	}
	return c.cw.Write(header)
}

func (c *csvRows) row(e exportRow) error { return c.cw.Write(e.csv()) }

func (c *csvRows) flush() error {
	c.cw.Flush()
	if err := c.cw.Error(); err != nil {
		return err
	}
	return flushOut(c.w)
}

func (c *csvRows) end() error { return nil }

// CSVFileName is the download name of a CSV export of [from, to) in tz.
func CSVFileName(from, to time.Time, tz string) string {
	return exportFileName(from, to, tz, ".csv")
}

func exportFileName(from, to time.Time, tz, ext string) string {
	loc := location(tz)
	last := to.Add(-time.Nanosecond)
	return fileTransactions + "-" + from.In(loc).Format("20060102") + "-" + last.In(loc).Format("20060102") + ext
}
