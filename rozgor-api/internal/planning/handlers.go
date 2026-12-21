package planning

import (
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// exportDeadline bounds one export download (the server's WriteTimeout is
// shorter; a stalled client is cut off after this).
const exportDeadline = 5 * time.Minute

// Handlers serves budgets, goals, analytics, exports and the group chat.
type Handlers struct {
	Service *Service
	// BotEnabled reports whether the Telegram bot is configured (the CSV can
	// be sent through it); nil: never.
	BotEnabled func() bool
	// SendLimit bounds POST …/export/transactions/send per user; nil: the
	// contract's default (NewSendLimiter).
	SendLimit *httpx.RateLimiter
}

// NewSendLimiter is the per-user limiter of the CSV-by-bot endpoint.
func NewSendLimiter() *httpx.RateLimiter {
	return httpx.NewRateLimiter(SendCSVPerMinute, SendCSVBurst)
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const base = "/api/v1/households/{householdId}"
	if h.SendLimit == nil {
		h.SendLimit = NewSendLimiter()
	}
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET "+base+"/budgets", h.listBudgets)
	route("POST "+base+"/budgets", h.createBudget)
	route("PATCH "+base+"/budgets/{budgetId}", h.updateBudget)
	route("GET "+base+"/budgets/suggestions", h.budgetSuggestions)
	route("GET "+base+"/budgets/forecast", h.forecast)
	route("GET "+base+"/goals", h.listGoals)
	route("POST "+base+"/goals", h.createGoal)
	route("PATCH "+base+"/goals/{goalId}", h.updateGoal)
	route("GET "+base+"/analytics/monthly", h.monthly)
	route("GET "+base+"/analytics/breakdown", h.breakdown)
	route("GET "+base+"/analytics/unusual", h.unusual)
	route("GET "+base+"/analytics/year", h.year)
	route("GET "+base+"/analytics/net-worth", h.netWorth)
	route("GET "+base+"/upcoming", h.upcoming)
	route("GET "+base+"/export/transactions.csv", h.exportCSV)
	route("GET "+base+"/export/transactions.xlsx", h.exportXLSX)
	route("POST "+base+"/export/transactions/send", h.sendCSV)
	route("GET "+base+"/export/household.json", h.exportJSON)
	route("GET "+base+"/chat", h.getChat)
	route("PATCH "+base+"/chat", h.updateChat)
	route("DELETE "+base+"/chat", h.unlinkChat)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.WriteError(w, r, access.HTTP(err))
}

// ids parses the household id and, optionally, a second path id.
func ids(r *http.Request, second string) (userID, householdID, id int64, err error) {
	userID = auth.PrincipalFrom(r.Context()).User.ID
	if householdID, err = access.PathID(r, "householdId"); err != nil {
		return
	}
	if second != "" {
		id, err = access.PathID(r, second)
	}
	return
}

type items[T any] struct {
	Items []T `json:"items"`
}

func emptyBody() error { return access.Invalid("body", httpx.ReasonRequired) }

func queryTime(q url.Values, name string, f access.Fields) time.Time {
	s := q.Get(name)
	if s == "" {
		f.Set(name, httpx.ReasonRequired)
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		f.Set(name, httpx.ReasonInvalid)
	}
	return t
}

func queryPeriod(q url.Values, name string, required bool, f access.Fields) *time.Time {
	s := q.Get(name)
	if s == "" {
		if required {
			f.Set(name, httpx.ReasonRequired)
		}
		return nil
	}
	p, ok := ledger.ParsePeriod(s)
	if !ok {
		f.Set(name, httpx.ReasonInvalid)
		return nil
	}
	return &p
}

// queryBool reads an optional boolean query parameter ("true" / "false").
func queryBool(q url.Values, name string, f access.Fields) bool {
	switch q.Get(name) {
	case "", "false":
		return false
	case "true":
		return true
	}
	f.Set(name, httpx.ReasonInvalid)
	return false
}

// ── Budgets ─────────────────────────────────────────────────────────────────

func (h *Handlers) listBudgets(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	f := access.Fields{}
	month := queryPeriod(r.URL.Query(), "month", false, f)
	includeArchived := queryBool(r.URL.Query(), "includeArchived", f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	label, out, err := h.Service.ListAllBudgets(r.Context(), uid, hid, month, includeArchived)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Month string   `json:"month"`
		Items []Budget `json:"items"`
	}{label, out})
}

func (h *Handlers) createBudget(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		CategoryID   httpx.Optional[int64] `json:"categoryId"`
		Currency     *string               `json:"currency"`
		AmountMinor  *int64                `json:"amountMinor"`
		AlertPercent *int                  `json:"alertPercent"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	bc := BudgetCreate{CategoryID: in.CategoryID.Ptr(), AmountMinor: in.AmountMinor, AlertPercent: in.AlertPercent}
	if in.Currency != nil {
		if *in.Currency == "" {
			fail(w, r, access.Invalid("currency", httpx.ReasonInvalid))
			return
		}
		bc.Currency = *in.Currency
	}
	out, err := h.Service.CreateBudget(r.Context(), uid, hid, bc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) updateBudget(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "budgetId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in BudgetPatch
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateBudget(r.Context(), uid, hid, id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) budgetSuggestions(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.BudgetSuggestions(r.Context(), uid, hid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) forecast(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.Forecast(r.Context(), uid, hid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── Goals ───────────────────────────────────────────────────────────────────

func (h *Handlers) listGoals(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var inc bool
	switch r.URL.Query().Get("includeArchived") {
	case "", "false":
	case "true":
		inc = true
	default:
		fail(w, r, access.Invalid("includeArchived", httpx.ReasonInvalid))
		return
	}
	out, err := h.Service.ListGoals(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Goal]{out})
}

func (h *Handlers) createGoal(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in GoalCreate
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.Service.CreateGoal(r.Context(), uid, hid, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) updateGoal(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "goalId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in GoalUpdate
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateGoal(r.Context(), uid, hid, id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── Analytics ───────────────────────────────────────────────────────────────

func (h *Handlers) monthly(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	q, f := r.URL.Query(), access.Fields{}
	from, to := queryPeriod(q, "from", true, f), queryPeriod(q, "to", true, f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.Monthly(r.Context(), uid, hid, *from, *to)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[MonthlyItem]{out})
}

func (h *Handlers) breakdown(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	q, f := r.URL.Query(), access.Fields{}
	by := q.Get("by")
	if by == "" {
		f.Set("by", httpx.ReasonRequired)
	} else if !breakdowns[by] {
		f.Set("by", httpx.ReasonInvalid)
	}
	from, to := queryTime(q, "from", f), queryTime(q, "to", f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.Breakdown(r.Context(), uid, hid, by, from, to)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[BreakdownItem]{out})
}

func (h *Handlers) unusual(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	f := access.Fields{}
	month := queryPeriod(r.URL.Query(), "month", true, f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.Unusual(r.Context(), uid, hid, *month)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// year: a missing or non-integer year is 422 year: invalid (contract); the
// range (2000 … the current year, household time) is the service's.
func (h *Handlers) year(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	year, err := strconv.Atoi(r.URL.Query().Get("year"))
	if err != nil {
		fail(w, r, access.Invalid("year", httpx.ReasonInvalid))
		return
	}
	out, err := h.Service.Year(r.Context(), uid, hid, year)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// netWorth: months is optional (NetWorthDefaultMonths); one given that is not
// an integer — empty too — is 422 months: invalid (contract); the range is the
// service's.
func (h *Handlers) netWorth(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	months := NetWorthDefaultMonths
	if q := r.URL.Query(); q.Has("months") {
		if months, err = strconv.Atoi(q.Get("months")); err != nil {
			fail(w, r, access.Invalid("months", httpx.ReasonInvalid))
			return
		}
	}
	out, err := h.Service.NetWorth(r.Context(), uid, hid, months)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// upcoming: days is optional (UpcomingDefaultDays); one given that is not an
// integer — empty too — is 422 days: invalid (contract); the range is the
// service's.
func (h *Handlers) upcoming(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	days := UpcomingDefaultDays
	if q := r.URL.Query(); q.Has("days") {
		if days, err = strconv.Atoi(q.Get("days")); err != nil {
			fail(w, r, access.Invalid("days", httpx.ReasonInvalid))
			return
		}
	}
	out, err := h.Service.Upcoming(r.Context(), uid, hid, days)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── Exports ─────────────────────────────────────────────────────────────────

// streamWriter sends the response headers on the first write, so an export
// that fails before writing anything can still answer with a JSON error.
type streamWriter struct {
	w           http.ResponseWriter
	rc          *http.ResponseController
	contentType string
	filename    string
	started     bool
}

func newStreamWriter(w http.ResponseWriter, contentType, filename string) *streamWriter {
	return &streamWriter{w: w, rc: http.NewResponseController(w), contentType: contentType, filename: filename}
}

func (s *streamWriter) Write(p []byte) (int, error) {
	if !s.started {
		s.started = true
		hd := s.w.Header()
		hd.Set("Content-Type", s.contentType)
		hd.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": s.filename}))
		_ = s.rc.SetWriteDeadline(time.Now().Add(exportDeadline))
		s.w.WriteHeader(http.StatusOK)
	}
	return s.w.Write(p)
}

// Flush implements Flusher.
func (s *streamWriter) Flush() error {
	if !s.started {
		return nil
	}
	if err := s.rc.Flush(); err != nil && err != http.ErrNotSupported {
		return err
	}
	return nil
}

// finish reports err: as an error response when nothing was sent yet,
// otherwise by aborting the connection (the client must not mistake a
// truncated file for a complete one).
func (s *streamWriter) finish(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	if !s.started {
		fail(w, r, err)
		return
	}
	slog.ErrorContext(r.Context(), "export aborted", "error", err, "request_id", httpx.RequestID(r.Context()))
	panic(http.ErrAbortHandler)
}

func (h *Handlers) exportCSV(w http.ResponseWriter, r *http.Request) {
	h.exportTransactions(w, r, FormatCSV)
}

func (h *Handlers) exportXLSX(w http.ResponseWriter, r *http.Request) {
	h.exportTransactions(w, r, FormatXLSX)
}

// exportTransactions serves the transactions export of ?from&to as format.
func (h *Handlers) exportTransactions(w http.ResponseWriter, r *http.Request, format string) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	q, f := r.URL.Query(), access.Fields{}
	from, to := queryTime(q, "from", f), queryTime(q, "to", f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	if format == FormatXLSX {
		sw := newStreamWriter(w, XLSXContentType, XLSXFileName(from, to, ""))
		sw.finish(w, r, h.Service.ExportTransactionsXLSX(r.Context(), uid, hid, from, to, sw))
		return
	}
	sw := newStreamWriter(w, "text/csv; charset=utf-8", CSVFileName(from, to, ""))
	sw.finish(w, r, h.Service.ExportTransactionsCSV(r.Context(), uid, hid, from, to, sw))
}

func (h *Handlers) exportJSON(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	sw := newStreamWriter(w, "application/json; charset=utf-8", JSONFileName(hid, h.Service.now(), ""))
	sw.finish(w, r, h.Service.ExportHouseholdJSON(r.Context(), uid, hid, sw))
}

// ── Group chat ──────────────────────────────────────────────────────────────

func (h *Handlers) getChat(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.GetChat(r.Context(), uid, hid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Chat *HouseholdChat `json:"chat"`
	}{out})
}

func (h *Handlers) updateChat(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in ChatPatch
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateChat(r.Context(), uid, hid, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) unlinkChat(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.UnlinkChat(r.Context(), uid, hid); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
