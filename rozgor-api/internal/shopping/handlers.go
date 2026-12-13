package shopping

import (
	"net/http"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// Handlers serves the shopping list.
type Handlers struct {
	Service *Service
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const base = "/api/v1/households/{householdId}/shopping"
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET "+base, h.list)
	route("POST "+base+"/items", h.add)
	route("PATCH "+base+"/items/{itemId}", h.update)
	route("DELETE "+base+"/items/{itemId}", h.remove)
	route("POST "+base+"/record", h.record)
	route("POST "+base+"/clear", h.clear)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.WriteError(w, r, access.HTTP(err))
}

// ids parses the household id and, when withItem, the item id.
func ids(r *http.Request, withItem bool) (userID, householdID, itemID int64, err error) {
	userID = auth.PrincipalFrom(r.Context()).User.ID
	if householdID, err = access.PathID(r, "householdId"); err != nil || !withItem {
		return
	}
	itemID, err = access.PathID(r, "itemId")
	return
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
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) add(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Titles []string `json:"titles"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.Service.Add(r.Context(), uid, hid, in.Titles)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Item `json:"items"`
	}{out})
}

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

// recordBody is ShoppingRecordInput; an absent required number is
// "required" (as createTransaction says it), not a zero for the ledger.
type recordBody struct {
	ItemIDs     []int64    `json:"itemIds"`
	AmountMinor *int64     `json:"amountMinor"`
	AccountID   *int64     `json:"accountId"`
	CategoryID  *int64     `json:"categoryId"`
	OccurredAt  *time.Time `json:"occurredAt"`
	Note        *string    `json:"note"`
	ClientID    string     `json:"clientId"`
}

// record answers 201 with the new expense and 200 with the one an earlier
// request with the same clientId recorded.
func (h *Handlers) record(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in recordBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	checkIDs(f, in.ItemIDs)
	for field, v := range map[string]*int64{"amountMinor": in.AmountMinor, "accountId": in.AccountID, "categoryId": in.CategoryID} {
		if v == nil {
			f.Set(field, httpx.ReasonRequired)
		}
	}
	if in.ClientID == "" {
		f.Set("clientId", httpx.ReasonRequired)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	t, created, err := h.Service.Record(r.Context(), uid, hid, RecordInput{
		ItemIDs: in.ItemIDs, AmountMinor: *in.AmountMinor, AccountID: *in.AccountID, CategoryID: *in.CategoryID,
		OccurredAt: in.OccurredAt, Note: in.Note, ClientID: in.ClientID, Source: ledger.SourceApp,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, t)
}

func (h *Handlers) clear(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, false)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		ItemIDs []int64 `json:"itemIds"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := h.Service.Clear(r.Context(), uid, hid, in.ItemIDs); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
