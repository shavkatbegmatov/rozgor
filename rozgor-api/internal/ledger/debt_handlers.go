package ledger

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// jsonDate is a contract `format: date` (YYYY-MM-DD); anything else is a
// malformed request (400), like any other type mismatch.
type jsonDate struct{ time.Time }

func (d *jsonDate) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

func (d *jsonDate) ptr() *time.Time {
	if d == nil {
		return nil
	}
	return &d.Time
}

func (h *Handlers) confirmTransaction(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "transactionId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Accept *bool `json:"accept"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Accept == nil {
		fail(w, r, access.Invalid("accept", httpx.ReasonRequired))
		return
	}
	t, err := h.Service.ConfirmTransaction(r.Context(), uid, hid, id, *in.Accept)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// counterpartyBody is CounterpartyInput (+ archived on PATCH) on the wire.
type counterpartyBody struct {
	Name     *string                `json:"name"`
	Kind     *string                `json:"kind"`
	Phone    httpx.Optional[string] `json:"phone"`
	Note     *string                `json:"note"`
	Archived *bool                  `json:"archived"`
}

func (b counterpartyBody) input() CounterpartyInput {
	return CounterpartyInput{Name: b.Name, Kind: b.Kind, Phone: b.Phone, Note: b.Note, Archived: b.Archived}
}

func (b counterpartyBody) empty() bool {
	return b.Name == nil && b.Kind == nil && !b.Phone.Set && b.Note == nil && b.Archived == nil
}

func (h *Handlers) listCounterparties(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	f := access.Fields{}
	inc := queryBool(r.URL.Query(), "includeArchived", f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.ListCounterparties(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Counterparty `json:"items"`
	}{items})
}

func (h *Handlers) createCounterparty(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Name  *string                `json:"name"`
		Kind  *string                `json:"kind"`
		Phone httpx.Optional[string] `json:"phone"`
		Note  *string                `json:"note"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.Service.CreateCounterparty(r.Context(), uid, hid, CounterpartyInput{Name: in.Name, Kind: in.Kind, Phone: in.Phone, Note: in.Note})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (h *Handlers) updateCounterparty(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "counterpartyId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in counterpartyBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.empty() {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	c, err := h.Service.UpdateCounterparty(r.Context(), uid, hid, id, in.input())
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handlers) listDebts(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.ListDebts(r.Context(), uid, hid, r.URL.Query().Get("state"))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Debt `json:"items"`
	}{items})
}

func (h *Handlers) createDebt(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Direction      *string `json:"direction"`
		CounterpartyID int64   `json:"counterpartyId"`
		Counterparty   *struct {
			Name  *string                `json:"name"`
			Kind  *string                `json:"kind"`
			Phone httpx.Optional[string] `json:"phone"`
			Note  *string                `json:"note"`
		} `json:"counterparty"`
		MemberID        *int64    `json:"memberId"`
		Currency        *string   `json:"currency"`
		Title           string    `json:"title"`
		OpenedOn        *jsonDate `json:"openedOn"`
		DueOn           *jsonDate `json:"dueOn"`
		PlanAmountMinor *int64    `json:"planAmountMinor"`
		PlanDay         *int64    `json:"planDay"`
		ClientID        string    `json:"clientId"`
		Initial         *struct {
			AmountMinor *int64     `json:"amountMinor"`
			AccountID   *int64     `json:"accountId"`
			OccurredAt  *time.Time `json:"occurredAt"`
			Note        string     `json:"note"`
		} `json:"initial"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	if in.Direction == nil {
		f.Set("direction", httpx.ReasonRequired)
	}
	if in.Currency != nil && *in.Currency == "" {
		f.Set("currency", httpx.ReasonInvalid)
	}
	if in.Initial != nil {
		if in.Initial.AmountMinor == nil {
			f.Set("initial.amountMinor", httpx.ReasonRequired)
		}
		if in.Initial.AccountID != nil && *in.Initial.AccountID <= 0 {
			f.Set("initial.accountId", httpx.ReasonInvalid)
		}
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	dc := DebtCreate{
		Direction: *in.Direction, CounterpartyID: in.CounterpartyID, MemberID: in.MemberID, Title: in.Title,
		OpenedOn: in.OpenedOn.ptr(), DueOn: in.DueOn.ptr(), PlanAmountMinor: in.PlanAmountMinor, PlanDay: in.PlanDay,
		ClientID: in.ClientID,
	}
	if in.Currency != nil {
		dc.Currency = *in.Currency
	}
	if c := in.Counterparty; c != nil {
		dc.Counterparty = &CounterpartyInput{Name: c.Name, Kind: c.Kind, Phone: c.Phone, Note: c.Note}
	}
	if ini := in.Initial; ini != nil {
		dc.Initial = &DebtInitial{AmountMinor: *ini.AmountMinor, OccurredAt: ini.OccurredAt, Note: ini.Note}
		if ini.AccountID != nil {
			dc.Initial.AccountID = *ini.AccountID
		}
	}
	d, created, err := h.Service.CreateDebtKeyed(r.Context(), uid, hid, dc)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK // the author's clientId was already used: that debt
	}
	httpx.WriteJSON(w, status, d)
}

func (h *Handlers) getDebt(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "debtId")
	if err != nil {
		fail(w, r, err)
		return
	}
	d, err := h.Service.GetDebt(r.Context(), uid, hid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *Handlers) updateDebt(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "debtId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Title           *string                  `json:"title"`
		MemberID        *int64                   `json:"memberId"`
		DueOn           httpx.Optional[jsonDate] `json:"dueOn"`
		PlanAmountMinor httpx.Optional[int64]    `json:"planAmountMinor"`
		PlanDay         httpx.Optional[int64]    `json:"planDay"`
		Closed          *bool                    `json:"closed"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Title == nil && in.MemberID == nil && !in.DueOn.Set && !in.PlanAmountMinor.Set && !in.PlanDay.Set && in.Closed == nil {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	p := DebtPatch{
		Title: in.Title, MemberID: in.MemberID, PlanAmountMinor: in.PlanAmountMinor, PlanDay: in.PlanDay, Closed: in.Closed,
		DueOn: httpx.Optional[time.Time]{Set: in.DueOn.Set, Null: in.DueOn.Null, Value: in.DueOn.Value.Time},
	}
	d, err := h.Service.UpdateDebt(r.Context(), uid, hid, id, p)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}
