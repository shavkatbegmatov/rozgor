package gift

import (
	"net/http"
	"strconv"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// Handlers serves /api/v1/households/{householdId}/gifts.
type Handlers struct {
	Service *Service
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const base = "/api/v1/households/{householdId}/gifts"
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET "+base, h.list)
	route("POST "+base, h.create)
	route("GET "+base+"/{giftId}", h.get)
	route("PATCH "+base+"/{giftId}", h.update)
	route("DELETE "+base+"/{giftId}", h.delete)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.WriteError(w, r, access.HTTP(err))
}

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

// body is GiftInput on the wire.
type body struct {
	Direction      *string      `json:"direction"`
	CounterpartyID *int64       `json:"counterpartyId"`
	Counterparty   *cpBody      `json:"counterparty"`
	Occasion       *string      `json:"occasion"`
	OccurredOn     *circle.Date `json:"occurredOn"`
	AmountMinor    *int64       `json:"amountMinor"`
	Currency       *string      `json:"currency"`
	Note           *string      `json:"note"`
	ClientID       string       `json:"clientId"`
	Record         *struct {
		AccountID  *int64 `json:"accountId"`
		CategoryID *int64 `json:"categoryId"`
	} `json:"record"`
}

type cpBody struct {
	Name  *string                `json:"name"`
	Kind  *string                `json:"kind"`
	Phone httpx.Optional[string] `json:"phone"`
	Note  *string                `json:"note"`
}

func (b body) input(f access.Fields) Input {
	in := Input{
		Direction: b.Direction, CounterpartyID: b.CounterpartyID, Occasion: b.Occasion, AmountMinor: b.AmountMinor,
		Currency: b.Currency, Note: b.Note, ClientID: b.ClientID,
	}
	if c := b.Counterparty; c != nil {
		in.Counterparty = &ledger.CounterpartyInput{Name: c.Name, Kind: c.Kind, Phone: c.Phone, Note: c.Note}
	}
	if b.OccurredOn != nil {
		in.OccurredOn = &b.OccurredOn.Time
	}
	if rb := b.Record; rb != nil {
		in.Record = &Record{}
		if rb.AccountID == nil {
			f.Set("record.accountId", httpx.ReasonRequired)
		} else {
			in.Record.AccountID = *rb.AccountID
		}
		if rb.CategoryID == nil {
			f.Set("record.categoryId", httpx.ReasonRequired)
		} else {
			in.Record.CategoryID = *rb.CategoryID
		}
	}
	return in
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	q := r.URL.Query()
	fl := Filter{Direction: q.Get("direction"), Cursor: q.Get("cursor"), Q: q.Get("q")}
	f := access.Fields{}
	if s := q.Get("counterpartyId"); s != "" {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id <= 0 {
			fail(w, r, access.ErrNotFound)
			return
		}
		fl.CounterpartyID = &id
	}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n == 0 {
			f.Set("limit", access.ReasonOutOfRange)
		}
		fl.Limit = n
	}
	if len(fl.Cursor) > 200 {
		f.Set("cursor", httpx.ReasonInvalid)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.List(r.Context(), uid, hid, fl)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var b body
	if err := httpx.DecodeJSON(r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	in := b.input(f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, created, err := h.Service.Create(r.Context(), uid, hid, in)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, out)
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "giftId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.Get(r.Context(), uid, hid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "giftId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var b body
	if err := httpx.DecodeJSON(r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	in := b.input(f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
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

func (h *Handlers) delete(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "giftId")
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
