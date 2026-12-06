package circle

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// Handlers serves /api/v1/circles/….
type Handlers struct {
	Service *Service
	Bot     auth.BotInfo // its username builds invite links; nil or "": 503
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const c = "/api/v1/circles/{circleId}"
	const p = c + "/pots/{potId}"
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET /api/v1/circles", h.list)
	route("POST /api/v1/circles", h.create)
	route("GET /api/v1/circles/overview", h.overview)
	route("GET "+c, h.get)
	route("PATCH "+c, h.update)
	route("PATCH "+c+"/households/{householdId}", h.updateHousehold)
	route("DELETE "+c+"/households/{householdId}", h.leave)
	route("GET "+c+"/invites", h.listInvites)
	route("POST "+c+"/invites", h.createInvite)
	route("DELETE "+c+"/invites/{inviteId}", h.revokeInvite)
	route("GET "+c+"/pots", h.listPots)
	route("POST "+c+"/pots", h.createPot)
	route("GET "+p, h.getPot)
	route("PATCH "+p, h.updatePot)
	route("GET "+p+"/entries", h.listEntries)
	route("POST "+p+"/entries", h.createEntry)
	route("GET "+p+"/entries/{entryId}", h.getEntry)
	route("PATCH "+p+"/entries/{entryId}", h.updateEntry)
	route("DELETE "+p+"/entries/{entryId}", h.deleteEntry)
	route("POST "+p+"/entries/{entryId}/confirm", h.confirmEntry)
	h.registerGaps(route)
	h.registerUtilities(route)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrBotNotConfigured) {
		httpx.WriteError(w, r, httpx.TelegramNotConfigured())
		return
	}
	httpx.WriteError(w, r, access.HTTP(err))
}

func userOf(r *http.Request) int64 { return auth.PrincipalFrom(r.Context()).User.ID }

// pathIDs parses the named path ids (any invalid one is 404).
func pathIDs(r *http.Request, names ...string) ([]int64, error) {
	out := make([]int64, len(names))
	for i, n := range names {
		id, err := access.PathID(r, n)
		if err != nil {
			return nil, err
		}
		out[i] = id
	}
	return out, nil
}

// decodeOptional decodes a body that may be absent (empty).
func decodeOptional(r *http.Request, dst any) error {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return httpx.BadRequest()
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	return httpx.DecodeJSON(r, dst)
}

func emptyBody() error { return access.Invalid("body", httpx.ReasonRequired) }

type items[T any] struct {
	Items []T `json:"items"`
}

// ── Circles ─────────────────────────────────────────────────────────────────

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	out, err := h.Service.List(r.Context(), userOf(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Circle]{out})
}

func (h *Handlers) overview(w http.ResponseWriter, r *http.Request) {
	out, err := h.Service.Overview(r.Context(), userOf(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        *string `json:"name"`
		HouseholdID *int64  `json:"householdId"`
		Label       *string `json:"label"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	if in.Name == nil {
		f.Set("name", httpx.ReasonRequired)
	}
	if in.HouseholdID == nil {
		f.Set("householdId", httpx.ReasonRequired)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.Create(r.Context(), userOf(r), CreateInput{Name: *in.Name, HouseholdID: *in.HouseholdID, Label: in.Label})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.Get(r.Context(), userOf(r), ids[0])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Name     *string `json:"name"`
		Archived *bool   `json:"archived"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Name == nil && in.Archived == nil {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.Update(r.Context(), userOf(r), ids[0], CirclePatch{Name: in.Name, Archived: in.Archived})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) updateHousehold(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "householdId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Label   *string `json:"label"`
		IsAdmin *bool   `json:"isAdmin"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Label == nil && in.IsAdmin == nil {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateHousehold(r.Context(), userOf(r), ids[0], ids[1], HouseholdPatch{Label: in.Label, IsAdmin: in.IsAdmin})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) leave(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "householdId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.Leave(r.Context(), userOf(r), ids[0], ids[1]); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Invites ─────────────────────────────────────────────────────────────────

func (h *Handlers) listInvites(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListInvites(r.Context(), userOf(r), ids[0])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Invite]{out})
}

func (h *Handlers) createInvite(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		ExpiresInHours *int `json:"expiresInHours"`
		MaxUses        *int `json:"maxUses"`
	}
	if err := decodeOptional(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	ii := InviteInput{}
	if in.ExpiresInHours != nil {
		if *in.ExpiresInHours == 0 {
			f.Set("expiresInHours", access.ReasonOutOfRange)
		}
		ii.ExpiresInHours = *in.ExpiresInHours
	}
	if in.MaxUses != nil {
		if *in.MaxUses == 0 {
			f.Set("maxUses", access.ReasonOutOfRange)
		}
		ii.MaxUses = *in.MaxUses
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	if h.Bot != nil {
		ii.BotUsername = h.Bot.Username()
	}
	out, err := h.Service.CreateInvite(r.Context(), userOf(r), ids[0], ii)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) revokeInvite(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "inviteId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.RevokeInvite(r.Context(), userOf(r), ids[0], ids[1]); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Pots ────────────────────────────────────────────────────────────────────

type memberBody struct {
	HouseholdID *int64 `json:"householdId"`
	Weight      *int64 `json:"weight"`
}

func membersOf(f access.Fields, in []memberBody) []Member {
	out := make([]Member, len(in))
	for i, m := range in {
		field := "members[" + strconv.Itoa(i) + "]"
		if m.HouseholdID == nil {
			f.Set(field+".householdId", httpx.ReasonRequired)
		} else {
			out[i].HouseholdID = *m.HouseholdID
		}
		switch {
		case m.Weight == nil:
			f.Set(field+".weight", httpx.ReasonRequired)
		case *m.Weight < 0 || *m.Weight > MaxWeight:
			f.Set(field+".weight", access.ReasonOutOfRange)
		default:
			out[i].Weight = int32(*m.Weight)
		}
	}
	return out
}

func (h *Handlers) listPots(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListPots(r.Context(), userOf(r), ids[0], r.URL.Query().Get("state"))
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, items[Pot]{out})
}

func (h *Handlers) createPot(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Kind                 *string      `json:"kind"`
		Title                *string      `json:"title"`
		HouseholdID          *int64       `json:"householdId"`
		Currency             *string      `json:"currency"`
		Note                 string       `json:"note"`
		CustodianHouseholdID *int64       `json:"custodianHouseholdId"`
		MonthlyMinor         *int64       `json:"monthlyMinor"`
		StartsOn             *Date        `json:"startsOn"`
		Members              []memberBody `json:"members"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	pc := PotCreate{Note: in.Note, CustodianHouseholdID: in.CustodianHouseholdID, MonthlyMinor: in.MonthlyMinor}
	if in.Kind == nil {
		f.Set("kind", httpx.ReasonRequired)
	} else {
		pc.Kind = *in.Kind
	}
	if in.Title == nil {
		f.Set("title", httpx.ReasonRequired)
	} else {
		pc.Title = *in.Title
	}
	if in.HouseholdID == nil {
		f.Set("householdId", httpx.ReasonRequired)
	} else {
		pc.HouseholdID = *in.HouseholdID
	}
	if in.Currency != nil {
		if *in.Currency == "" {
			f.Set("currency", httpx.ReasonInvalid)
		}
		pc.Currency = *in.Currency
	}
	if in.Members == nil {
		f.Set("members", httpx.ReasonRequired)
	}
	pc.Members = membersOf(f, in.Members)
	if in.StartsOn != nil {
		pc.StartsOn = &in.StartsOn.Time
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.CreatePot(r.Context(), userOf(r), ids[0], pc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) getPot(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.GetPot(r.Context(), userOf(r), ids[0], ids[1])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) updatePot(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Title                *string               `json:"title"`
		Note                 *string               `json:"note"`
		CustodianHouseholdID httpx.Optional[int64] `json:"custodianHouseholdId"`
		MonthlyMinor         httpx.Optional[int64] `json:"monthlyMinor"`
		Closed               *bool                 `json:"closed"`
		Members              *[]memberBody         `json:"members"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := PotPatch{Title: in.Title, Note: in.Note, CustodianHouseholdID: in.CustodianHouseholdID,
		MonthlyMinor: in.MonthlyMinor, Closed: in.Closed}
	f := access.Fields{}
	if in.Members != nil {
		ms := membersOf(f, *in.Members)
		p.Members = &ms
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	if p.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdatePot(r.Context(), userOf(r), ids[0], ids[1], p)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ── Entries ─────────────────────────────────────────────────────────────────

type recordBody struct {
	AccountID  *int64 `json:"accountId"`
	CategoryID *int64 `json:"categoryId"`
}

func recordOf(f access.Fields, b *recordBody) *Record {
	if b == nil {
		return nil
	}
	rec := &Record{}
	if b.AccountID == nil {
		f.Set("record.accountId", httpx.ReasonRequired)
	} else {
		rec.AccountID = *b.AccountID
	}
	if b.CategoryID == nil {
		f.Set("record.categoryId", httpx.ReasonRequired)
	} else {
		rec.CategoryID = *b.CategoryID
	}
	return rec
}

func (h *Handlers) listEntries(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId")
	if err != nil {
		fail(w, r, err)
		return
	}
	q := r.URL.Query()
	limit := 0
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n == 0 {
			fail(w, r, access.Invalid("limit", access.ReasonOutOfRange))
			return
		}
		limit = n
	}
	cursor := q.Get("cursor")
	if len(cursor) > 200 {
		fail(w, r, access.Invalid("cursor", httpx.ReasonInvalid))
		return
	}
	out, err := h.Service.ListEntries(r.Context(), userOf(r), ids[0], ids[1], limit, cursor)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) createEntry(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Kind            *string     `json:"kind"`
		FromHouseholdID *int64      `json:"fromHouseholdId"`
		ToHouseholdID   *int64      `json:"toHouseholdId"`
		AmountMinor     *int64      `json:"amountMinor"`
		OccurredOn      *Date       `json:"occurredOn"`
		Note            string      `json:"note"`
		ClientID        string      `json:"clientId"`
		Record          *recordBody `json:"record"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	ec := EntryCreate{ToHouseholdID: in.ToHouseholdID, Note: in.Note, ClientID: in.ClientID, Record: recordOf(f, in.Record)}
	if in.Kind == nil {
		f.Set("kind", httpx.ReasonRequired)
	} else {
		ec.Kind = *in.Kind
	}
	if in.FromHouseholdID == nil {
		f.Set("fromHouseholdId", httpx.ReasonRequired)
	} else {
		ec.FromHouseholdID = *in.FromHouseholdID
	}
	if in.AmountMinor == nil {
		f.Set("amountMinor", httpx.ReasonRequired)
	} else {
		ec.AmountMinor = *in.AmountMinor
	}
	if in.OccurredOn != nil {
		ec.OccurredOn = &in.OccurredOn.Time
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, created, err := h.Service.CreateEntry(r.Context(), userOf(r), ids[0], ids[1], ec)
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

func (h *Handlers) getEntry(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId", "entryId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.GetEntry(r.Context(), userOf(r), ids[0], ids[1], ids[2])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) updateEntry(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId", "entryId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		AmountMinor   *int64  `json:"amountMinor"`
		ToHouseholdID *int64  `json:"toHouseholdId"`
		OccurredOn    *Date   `json:"occurredOn"`
		Note          *string `json:"note"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := EntryPatch{AmountMinor: in.AmountMinor, ToHouseholdID: in.ToHouseholdID, Note: in.Note}
	if in.OccurredOn != nil {
		p.OccurredOn = &in.OccurredOn.Time
	}
	if p.Empty() {
		fail(w, r, emptyBody())
		return
	}
	out, err := h.Service.UpdateEntry(r.Context(), userOf(r), ids[0], ids[1], ids[2], p)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) deleteEntry(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId", "entryId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.DeleteEntry(r.Context(), userOf(r), ids[0], ids[1], ids[2]); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) confirmEntry(w http.ResponseWriter, r *http.Request) {
	ids, err := pathIDs(r, "circleId", "potId", "entryId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Accept    *bool          `json:"accept"`
		Record    *recordBody    `json:"record"`
		GapRecord *gapRecordBody `json:"gapRecord"`
		UpdatedAt *time.Time     `json:"updatedAt"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	if in.Accept == nil {
		f.Set("accept", httpx.ReasonRequired)
	}
	rec := recordOf(f, in.Record)
	gapRec := gapRecordOf(f, "gapRecord", in.GapRecord)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ConfirmEntry(r.Context(), userOf(r), ids[0], ids[1], ids[2],
		Decision{Accept: *in.Accept, Version: in.UpdatedAt, Record: rec, GapRecord: gapRec})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
