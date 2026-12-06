package pocket

import (
	"net/http"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Handlers serves the pocket money rules.
type Handlers struct {
	Service *Service
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const base = "/api/v1/households/{householdId}/pocket-money"
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET "+base, h.list)
	route("POST "+base, h.create)
	route("PATCH "+base+"/{ruleId}", h.update)
	route("POST "+base+"/{ruleId}/pay", h.pay)
	route("POST "+base+"/{ruleId}/skip", h.skip)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.WriteError(w, r, access.HTTP(err))
}

// ids parses the household id and, when withRule, the rule id.
func ids(r *http.Request, withRule bool) (userID, householdID, ruleID int64, err error) {
	userID = auth.PrincipalFrom(r.Context()).User.ID
	if householdID, err = access.PathID(r, "householdId"); err != nil || !withRule {
		return
	}
	ruleID, err = access.PathID(r, "ruleId")
	return
}

type items[T any] struct {
	Items []T `json:"items"`
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	inc := false
	switch r.URL.Query().Get("includeArchived") {
	case "", "false":
	case "true":
		inc = true
	default:
		fail(w, r, access.Invalid("includeArchived", httpx.ReasonInvalid))
		return
	}
	out, err := h.Service.List(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Rule]{out})
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in Input
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Paused != nil || in.Archived != nil {
		httpx.WriteError(w, r, httpx.BadRequest()) // not part of the create schema
		return
	}
	out, err := h.Service.Create(r.Context(), uid, hid, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in Input
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	out, err := h.Service.Update(r.Context(), uid, hid, id, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// dueBody is the body of skip: the due date the client showed.
type dueBody struct {
	DueOn *utility.Date `json:"dueOn"`
}

// payBody is the body of pay: the due date the client showed and whether the
// earlier ones are skipped («Faqat oxirgisini oʻtkazish»).
type payBody struct {
	DueOn       *utility.Date `json:"dueOn"`
	SkipEarlier bool          `json:"skipEarlier"`
}

// readDue decodes the body into in (a dueBody or a payBody) and requires its
// due date (*due, a field of in).
func readDue(w http.ResponseWriter, r *http.Request, in any, due **utility.Date) bool {
	if err := httpx.DecodeJSON(r, in); err != nil {
		httpx.WriteError(w, r, err)
		return false
	}
	if *due == nil {
		fail(w, r, access.Invalid("dueOn", httpx.ReasonRequired))
		return false
	}
	return true
}

func (h *Handlers) pay(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in payBody
	if !readDue(w, r, &in, &in.DueOn) {
		return
	}
	pay := h.Service.Pay
	if in.SkipEarlier {
		pay = h.Service.PayLatest
	}
	out, err := pay(r.Context(), uid, hid, id, in.DueOn.Time, ledger.SourceApp)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusOK
	if out.Created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
}

func (h *Handlers) skip(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in dueBody
	if !readDue(w, r, &in, &in.DueOn) {
		return
	}
	out, err := h.Service.Skip(r.Context(), uid, hid, id, in.DueOn.Time)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
