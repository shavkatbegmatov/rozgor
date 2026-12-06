package circle

import (
	"net/http"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// registerGaps mounts /api/v1/circles/{circleId}/gaps/… (called by Register).
func (h *Handlers) registerGaps(route func(pattern string, fn http.HandlerFunc)) {
	const g = "/api/v1/circles/{circleId}/gaps"
	route("GET "+g, h.listGaps)
	route("POST "+g, h.createGap)
	route("GET "+g+"/{gapId}", h.getGap)
	route("PATCH "+g+"/{gapId}", h.updateGap)
	route("POST "+g+"/{gapId}/payments", h.createGapPayment)
}

func (h *Handlers) listGaps(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListGaps(r.Context(), userOf(r), ids[0], r.URL.Query().Get("state"))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Gap]{out})
}

func (h *Handlers) createGap(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Title             *string  `json:"title"`
		HouseholdID       *int64   `json:"householdId"`
		Currency          *string  `json:"currency"`
		Note              string   `json:"note"`
		ContributionMinor *int64   `json:"contributionMinor"`
		Period            string   `json:"period"`
		StartsOn          *Date    `json:"startsOn"`
		RemindDaysBefore  *int     `json:"remindDaysBefore"`
		Queue             *[]int64 `json:"queue"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	gc := GapCreate{Note: in.Note, Period: in.Period, RemindDaysBefore: in.RemindDaysBefore}
	if in.Title == nil {
		f.Set("title", httpx.ReasonRequired)
	} else {
		gc.Title = *in.Title
	}
	if in.HouseholdID == nil {
		f.Set("householdId", httpx.ReasonRequired)
	} else {
		gc.HouseholdID = *in.HouseholdID
	}
	if in.Currency != nil {
		if *in.Currency == "" {
			f.Set("currency", httpx.ReasonInvalid)
		}
		gc.Currency = *in.Currency
	}
	if in.ContributionMinor == nil {
		f.Set("contributionMinor", httpx.ReasonRequired)
	} else {
		gc.ContributionMinor = *in.ContributionMinor
	}
	if in.StartsOn == nil {
		f.Set("startsOn", httpx.ReasonRequired)
	} else {
		gc.StartsOn = in.StartsOn.Time
	}
	if in.Queue == nil {
		f.Set("queue", httpx.ReasonRequired)
	} else {
		gc.Queue = *in.Queue
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.CreateGap(r.Context(), userOf(r), ids[0], gc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) getGap(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "gapId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.GetGap(r.Context(), userOf(r), ids[0], ids[1])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) updateGap(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "gapId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Title            *string  `json:"title"`
		Note             *string  `json:"note"`
		RemindDaysBefore *int     `json:"remindDaysBefore"`
		Queue            *[]int64 `json:"queue"`
		Closed           *bool    `json:"closed"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := GapPatch{Title: in.Title, Note: in.Note, RemindDaysBefore: in.RemindDaysBefore, Queue: in.Queue, Closed: in.Closed}
	if p.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateGap(r.Context(), userOf(r), ids[0], ids[1], p)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) createGapPayment(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "gapId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Round           *int           `json:"round"`
		FromHouseholdID *int64         `json:"fromHouseholdId"`
		ToHouseholdID   *int64         `json:"toHouseholdId"`
		OccurredOn      *Date          `json:"occurredOn"`
		Note            string         `json:"note"`
		ClientID        string         `json:"clientId"`
		Record          *gapRecordBody `json:"record"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	gp := GapPay{Note: in.Note, ClientID: in.ClientID, Record: gapRecordOf(f, "record", in.Record)}
	if in.Round == nil {
		f.Set("round", httpx.ReasonRequired)
	} else {
		gp.Round = *in.Round
	}
	if in.FromHouseholdID == nil {
		f.Set("fromHouseholdId", httpx.ReasonRequired)
	} else {
		gp.FromHouseholdID = *in.FromHouseholdID
	}
	if in.ToHouseholdID == nil {
		f.Set("toHouseholdId", httpx.ReasonRequired)
	} else {
		gp.ToHouseholdID = *in.ToHouseholdID
	}
	if in.OccurredOn != nil {
		gp.OccurredOn = &in.OccurredOn.Time
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, created, err := h.Service.PayRound(r.Context(), userOf(r), ids[0], ids[1], gp)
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

type gapRecordBody struct {
	AccountID *int64 `json:"accountId"`
}

func gapRecordOf(f access.Fields, field string, b *gapRecordBody) *GapRecord {
	if b == nil {
		return nil
	}
	if b.AccountID == nil {
		f.Set(field+".accountId", httpx.ReasonRequired)
		return nil
	}
	return &GapRecord{AccountID: *b.AccountID}
}
