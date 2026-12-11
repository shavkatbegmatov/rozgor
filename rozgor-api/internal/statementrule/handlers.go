package statementrule

import (
	"net/http"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// Handlers serves the statement note rules.
type Handlers struct {
	Service *Service
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const base = "/api/v1/households/{householdId}/statement-rules"
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET "+base, h.list)
	route("POST "+base, h.save)
	route("PATCH "+base+"/{ruleId}", h.update)
	route("DELETE "+base+"/{ruleId}", h.remove)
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
	out, err := h.Service.List(r.Context(), uid, hid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Rule]{out})
}

// save answers 201 with a new rule and 200 with an existing one whose target
// it replaced.
func (h *Handlers) save(w http.ResponseWriter, r *http.Request) {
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
	out, created, err := h.Service.Save(r.Context(), uid, hid, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, out)
}

// update: the kind is not part of the schema, so a body naming it is a
// 400 like any other unknown field.
func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in Patch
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

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, true)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.Delete(r.Context(), uid, hid, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
