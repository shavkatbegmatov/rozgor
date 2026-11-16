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
// per transaction, oldest first. Columns (csvColumns):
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
var csvColumns = []string{
	"csv.date", "csv.time", "csv.type", "csv.amount", "csv.currency", "csv.account", "csv.toAccount",
	"csv.toAmount", "csv.toCurrency", "csv.category", "csv.member", "csv.counterparty", "csv.service",
	"csv.note", "csv.createdBy", "csv.id",
}

// Flusher is a writer that can push what it buffered to the client (the
// HTTP handler's writer); the exports flush after every page.
type Flusher interface {
	Flush() error
}

// utf8BOM makes Excel read the file as UTF-8.
const utf8BOM = "\xef\xbb\xbf"

// cell neutralises spreadsheet formulas in a text cell.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// Major renders minor units as major units with a decimal comma and two
// decimals ("150000,00", "-0,05"). Every currency here has two decimals.
func Major(minor int64) string {
	neg := minor < 0
	u := uint64(minor)
	if neg {
		u = -u
	}
	s := strconv.FormatUint(u/100, 10) + "," + strconv.FormatUint(u%100/10, 10) + strconv.FormatUint(u%10, 10)
	if neg {
		return "-" + s
	}
	return s
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func csvRecord(r db.ExportTransactionsPageRow, loc *time.Location, locale string) []string {
	t := r.OccurredAt.In(loc)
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
	toAmount := ""
	if r.ToAmountMinor != nil {
		toAmount = Major(*r.ToAmountMinor)
	}
	return []string{
		t.Format(time.DateOnly), t.Format("15:04"), text(locale, "type."+r.Type), Major(r.AmountMinor), r.Currency,
		cell(str(r.AccountName)), cell(str(r.ToAccountName)), toAmount, str(r.ToCurrency), cell(category),
		cell(r.MemberName), cell(party), cell(service), cell(r.Note), cell(r.CreatedByName), strconv.FormatInt(r.ID, 10),
	}
}

// ExportTransactionsCSV writes the household's transactions in [from, to)
// (at most MaxRangeDays) to w as CSV (any role that reads the ledger).
//
// It streams: rows are read in pages of Service.Page, each page in its own
// short database transaction (the role is re-checked, no connection is held
// while the client reads), written and flushed before the next page is
// read, so memory stays bounded by one page whatever the export's size.
// Nothing is written before the first page was read: an error returned
// while nothing was written can still become an ordinary error response.
func (s *Service) ExportTransactionsCSV(ctx context.Context, userID, householdID int64, from, to time.Time, w io.Writer) error {
	if err := CheckRange(from, to); err != nil {
		return err
	}
	var (
		cursorAt *time.Time
		cursorID int64
		loc      *time.Location
		locale   string // the exporting user's: headers and types in their language
		started  bool
	)
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	cw.UseCRLF = true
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
		if !started {
			if _, err := io.WriteString(w, utf8BOM); err != nil {
				return err
			}
			header := make([]string, len(csvColumns))
			for i, k := range csvColumns {
				header[i] = text(locale, k)
			}
			if err := cw.Write(header); err != nil {
				return err
			}
			started = true
		}
		for _, r := range rows {
			if err := cw.Write(csvRecord(r, loc, locale)); err != nil {
				return err
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return err
		}
		if f, ok := w.(Flusher); ok {
			if err := f.Flush(); err != nil {
				return err
			}
		}
		if len(rows) < page {
			return nil
		}
		last := rows[len(rows)-1]
		at := last.OccurredAt
		cursorAt, cursorID = &at, last.ID
	}
}

// CSVFileName is the download name of a CSV export of [from, to) in loc.
func CSVFileName(from, to time.Time, tz string) string {
	loc := location(tz)
	last := to.Add(-time.Nanosecond)
	return fileTransactions + "-" + from.In(loc).Format("20060102") + "-" + last.In(loc).Format("20060102") + ".csv"
}
