package utility

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// Handlers serves properties, utility services, meter readings and
// recurring rules.
type Handlers struct {
	Service *Service
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const base = "/api/v1/households/{householdId}"
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET "+base+"/properties", h.listProperties)
	route("POST "+base+"/properties", h.createProperty)
	route("PATCH "+base+"/properties/{propertyId}", h.updateProperty)
	route("GET "+base+"/utility-services", h.listServices)
	route("POST "+base+"/utility-services", h.createService)
	route("GET "+base+"/utility-services/{serviceId}", h.getService)
	route("PATCH "+base+"/utility-services/{serviceId}", h.updateService)
	route("GET "+base+"/utility-services/{serviceId}/readings", h.listReadings)
	route("POST "+base+"/utility-services/{serviceId}/readings", h.createReading)
	route("PATCH "+base+"/utility-services/{serviceId}/readings/{readingId}", h.updateReading)
	route("DELETE "+base+"/utility-services/{serviceId}/readings/{readingId}", h.deleteReading)
	route("POST "+base+"/utility-services/{serviceId}/readings/{readingId}/send-photo", h.sendPhoto)
	route("GET "+base+"/recurring", h.listRules)
	route("POST "+base+"/recurring", h.createRule)
	route("PATCH "+base+"/recurring/{ruleId}", h.updateRule)
	route("POST "+base+"/recurring/{ruleId}/skip", h.skipRule)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrBotUnavailable) {
		httpx.WriteError(w, r, httpx.TelegramNotConfigured())
		return
	}
	httpx.WriteError(w, r, access.HTTP(err))
}

// pathIDs parses the household id and the named further path ids (in order).
func pathIDs(r *http.Request, names ...string) (userID, householdID int64, ids []int64, err error) {
	userID = auth.PrincipalFrom(r.Context()).User.ID
	if householdID, err = access.PathID(r, "householdId"); err != nil {
		return
	}
	for _, n := range names {
		var id int64
		if id, err = access.PathID(r, n); err != nil {
			return
		}
		ids = append(ids, id)
	}
	return
}

func includeArchived(q url.Values) (bool, error) {
	switch q.Get("includeArchived") {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	return false, access.Invalid("includeArchived", httpx.ReasonInvalid)
}

type items[T any] struct {
	Items []T `json:"items"`
}

func emptyBody() error { return access.Invalid("body", httpx.ReasonRequired) }

// ── Properties ──────────────────────────────────────────────────────────────

func (h *Handlers) listProperties(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	inc, err := includeArchived(r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListProperties(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Property]{out})
}

func (h *Handlers) createProperty(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Name *string `json:"name"`
		Kind *string `json:"kind"`
		Note *string `json:"note"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.Service.CreateProperty(r.Context(), uid, hid, PropertyInput{Name: in.Name, Kind: in.Kind, Note: in.Note})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) updateProperty(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "propertyId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in PropertyInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateProperty(r.Context(), uid, hid, ids[0], in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── Utility services ────────────────────────────────────────────────────────

func (h *Handlers) listServices(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	inc, err := includeArchived(r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListServices(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[UtilityService]{out})
}

func (h *Handlers) createService(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in ServiceInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Archived != nil {
		httpx.WriteError(w, r, httpx.BadRequest()) // not part of the create schema
		return
	}
	out, err := h.Service.CreateService(r.Context(), uid, hid, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) getService(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "serviceId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.GetService(r.Context(), uid, hid, ids[0])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) updateService(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "serviceId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in ServiceInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateService(r.Context(), uid, hid, ids[0], in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── Meter readings ──────────────────────────────────────────────────────────

func (h *Handlers) listReadings(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "serviceId")
	if err != nil {
		fail(w, r, err)
		return
	}
	limit := 0
	if s := r.URL.Query().Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > MaxReadingsLimit {
			fail(w, r, access.Invalid("limit", access.ReasonOutOfRange))
			return
		}
		limit = n
	}
	out, err := h.Service.ListReadings(r.Context(), uid, hid, ids[0], limit)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[MeterReading]{out})
}

func (h *Handlers) createReading(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "serviceId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in ReadingInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.Service.CreateReading(r.Context(), uid, hid, ids[0], in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) updateReading(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "serviceId", "readingId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in ReadingInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateReading(r.Context(), uid, hid, ids[0], ids[1], in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) deleteReading(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "serviceId", "readingId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.DeleteReading(r.Context(), uid, hid, ids[0], ids[1]); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) sendPhoto(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "serviceId", "readingId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.SendReadingPhoto(r.Context(), uid, hid, ids[0], ids[1]); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// ── Recurring rules ─────────────────────────────────────────────────────────

func (h *Handlers) listRules(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	inc, err := includeArchived(r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListRules(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[RecurringRule]{out})
}

func (h *Handlers) createRule(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in RuleInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Paused != nil || in.Archived != nil {
		httpx.WriteError(w, r, httpx.BadRequest()) // not part of the create schema
		return
	}
	out, err := h.Service.CreateRule(r.Context(), uid, hid, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) updateRule(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "ruleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in RuleInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateRule(r.Context(), uid, hid, ids[0], in)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// maxSkipBody bounds the optional body of skipRule.
const maxSkipBody = 4096

func (h *Handlers) skipRule(w http.ResponseWriter, r *http.Request) {
	uid, hid, ids, err := pathIDs(r, "ruleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	// The body is optional: {"dueOn": "YYYY-MM-DD"}, the due date the client
	// showed (a repeated tap then skips nothing more).
	var in struct {
		DueOn *Date `json:"dueOn"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSkipBody+1))
	if err != nil || len(body) > maxSkipBody {
		httpx.WriteError(w, r, httpx.BadRequest())
		return
	}
	if len(bytes.TrimSpace(body)) > 0 {
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := httpx.DecodeJSON(r, &in); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	out, err := h.Service.SkipRule(r.Context(), uid, hid, ids[0], in.DueOn.Ptr())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
