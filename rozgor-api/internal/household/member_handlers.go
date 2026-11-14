package household

import (
	"errors"
	"net/http"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

func fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		err = httpx.NotFound()
	case errors.Is(err, ErrBotNotConfigured):
		err = httpx.TelegramNotConfigured()
	default:
		err = access.HTTP(err)
	}
	httpx.WriteError(w, r, err)
}

func pathIDs(r *http.Request, second string) (userID, householdID, id int64, err error) {
	userID = auth.PrincipalFrom(r.Context()).User.ID
	if householdID, err = access.PathID(r, "householdId"); err != nil || second == "" {
		return
	}
	id, err = access.PathID(r, second)
	return
}

func (h *Handlers) update(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Name     *string `json:"name"`
		Timezone *string `json:"timezone"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Name == nil && in.Timezone == nil {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	d, err := h.Service.Update(r.Context(), uid, hid, UpdateInput{Name: in.Name, Timezone: in.Timezone})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *Handlers) addMember(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		DisplayName *string `json:"displayName"`
		Role        string  `json:"role"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.DisplayName == nil {
		fail(w, r, access.Invalid("displayName", httpx.ReasonRequired))
		return
	}
	m, err := h.Service.AddVirtualMember(r.Context(), uid, hid, *in.DisplayName, in.Role)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

func (h *Handlers) updateMember(w http.ResponseWriter, r *http.Request) {
	uid, hid, mid, err := pathIDs(r, "memberId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		DisplayName *string `json:"displayName"`
		Role        *string `json:"role"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.DisplayName == nil && in.Role == nil {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	m, err := h.Service.UpdateMember(r.Context(), uid, hid, mid, MemberPatch{DisplayName: in.DisplayName, Role: in.Role})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handlers) removeMember(w http.ResponseWriter, r *http.Request) {
	uid, hid, mid, err := pathIDs(r, "memberId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.RemoveMember(r.Context(), uid, hid, mid); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) listInvites(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.ListInvites(r.Context(), uid, hid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Invite `json:"items"`
	}{items})
}

func (h *Handlers) createInvite(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := pathIDs(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Role           *string `json:"role"`
		MemberID       *int64  `json:"memberId"`
		ExpiresInHours *int    `json:"expiresInHours"`
		MaxUses        *int    `json:"maxUses"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	if in.Role == nil {
		f.Set("role", httpx.ReasonRequired)
	}
	if in.ExpiresInHours != nil && *in.ExpiresInHours == 0 {
		f.Set("expiresInHours", access.ReasonOutOfRange)
	}
	if in.MaxUses != nil && *in.MaxUses == 0 {
		f.Set("maxUses", access.ReasonOutOfRange)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	ii := InviteInput{Role: *in.Role, MemberID: in.MemberID}
	if in.ExpiresInHours != nil {
		ii.ExpiresInHours = *in.ExpiresInHours
	}
	if in.MaxUses != nil {
		ii.MaxUses = *in.MaxUses
	}
	if h.Bot != nil {
		ii.BotUsername = h.Bot.Username()
	}
	out, err := h.Service.CreateInvite(r.Context(), uid, hid, ii)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handlers) revokeInvite(w http.ResponseWriter, r *http.Request) {
	uid, hid, iid, err := pathIDs(r, "inviteId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.RevokeInvite(r.Context(), uid, hid, iid); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
