package circle

import (
	"net/http"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// registerUtilities mounts the shared utility routes (xonadonlararo kommunal):
// the service household's sharing settings under the household's service, the
// circle's list, payments and decisions under the circle.
func (h *Handlers) registerUtilities(route func(pattern string, fn http.HandlerFunc)) {
	const svc = "/api/v1/households/{householdId}/utility-services/{serviceId}/circle-shares"
	const c = "/api/v1/circles/{circleId}"
	route("GET "+svc, h.listServiceShares)
	route("PUT "+svc+"/{circleId}", h.shareService)
	route("DELETE "+svc+"/{circleId}", h.unshareService)
	route("GET "+c+"/shared-utilities", h.listSharedUtilities)
	route("POST "+c+"/shared-utilities/{shareId}/payments", h.paySharedUtility)
	route("POST "+c+"/utility-payments/{paymentId}/confirm", h.confirmUtilityPayment)
	route("DELETE "+c+"/utility-payments/{paymentId}", h.withdrawUtilityPayment)
}

func (h *Handlers) listServiceShares(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "householdId", "serviceId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListServiceShares(r.Context(), userOf(r), ids[0], ids[1])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[ServiceShare]{out})
}

func (h *Handlers) shareService(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "householdId", "serviceId", "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		ShowAmount *bool `json:"showAmount"`
	}
	if err := decodeOptional(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out, err := h.Service.ShareService(r.Context(), userOf(r), ids[0], ids[1], ids[2], in.ShowAmount)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) unshareService(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "householdId", "serviceId", "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.UnshareService(r.Context(), userOf(r), ids[0], ids[1], ids[2]); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) listSharedUtilities(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListSharedUtilities(r.Context(), userOf(r), ids[0])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) withdrawUtilityPayment(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "paymentId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.WithdrawUtilityPayment(r.Context(), userOf(r), ids[0], ids[1]); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) paySharedUtility(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "shareId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		FromHouseholdID *int64  `json:"fromHouseholdId"`
		AmountMinor     *int64  `json:"amountMinor"`
		AccountID       *int64  `json:"accountId"`
		CategoryID      *int64  `json:"categoryId"`
		Period          *string `json:"period"`
		PaidOn          *Date   `json:"paidOn"`
		Note            string  `json:"note"`
		ClientID        string  `json:"clientId"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	pc := UtilityPaymentCreate{CategoryID: in.CategoryID, Note: in.Note, ClientID: in.ClientID}
	if in.FromHouseholdID == nil {
		f.Set("fromHouseholdId", httpx.ReasonRequired)
	} else {
		pc.FromHouseholdID = *in.FromHouseholdID
	}
	if in.AmountMinor == nil {
		f.Set("amountMinor", httpx.ReasonRequired)
	} else {
		pc.AmountMinor = *in.AmountMinor
	}
	if in.AccountID == nil {
		f.Set("accountId", httpx.ReasonRequired)
	} else {
		pc.AccountID = *in.AccountID
	}
	if in.Period != nil {
		p, ok := ledger.ParsePeriod(*in.Period)
		if !ok {
			f.Set("period", httpx.ReasonInvalid)
		}
		pc.Period = &p
	}
	if in.PaidOn != nil {
		pc.PaidOn = &in.PaidOn.Time
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, created, err := h.Service.PaySharedUtility(r.Context(), userOf(r), ids[0], ids[1], pc)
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

func (h *Handlers) confirmUtilityPayment(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "paymentId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Accept    *bool      `json:"accept"`
		UpdatedAt *time.Time `json:"updatedAt"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Accept == nil {
		fail(w, r, access.Invalid("accept", httpx.ReasonRequired))
		return
	}
	out, err := h.Service.ConfirmUtilityPayment(r.Context(), userOf(r), ids[0], ids[1],
		UtilityDecision{Accept: *in.Accept, Version: in.UpdatedAt})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
