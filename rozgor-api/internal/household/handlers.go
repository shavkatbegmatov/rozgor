package household

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Handlers serves /api/v1/households* and /api/v1/me.
type Handlers struct {
	Service *Service
	Bot     auth.BotInfo // invite links need the bot's username; may be nil
}

// Register mounts the routes; every one of them requires a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/me", require(http.HandlerFunc(h.getMe)))
	mux.Handle("PATCH /api/v1/me", require(http.HandlerFunc(h.patchMe)))
	mux.Handle("GET /api/v1/households", require(http.HandlerFunc(h.list)))
	mux.Handle("POST /api/v1/households", require(http.HandlerFunc(h.create)))
	mux.Handle("GET /api/v1/households/{householdId}", require(http.HandlerFunc(h.get)))
	mux.Handle("PATCH /api/v1/households/{householdId}", require(http.HandlerFunc(h.update)))
	mux.Handle("POST /api/v1/households/{householdId}/members", require(http.HandlerFunc(h.addMember)))
	mux.Handle("PATCH /api/v1/households/{householdId}/members/{memberId}", require(http.HandlerFunc(h.updateMember)))
	mux.Handle("DELETE /api/v1/households/{householdId}/members/{memberId}", require(http.HandlerFunc(h.removeMember)))
	mux.Handle("GET /api/v1/households/{householdId}/invites", require(http.HandlerFunc(h.listInvites)))
	mux.Handle("POST /api/v1/households/{householdId}/invites", require(http.HandlerFunc(h.createInvite)))
	mux.Handle("DELETE /api/v1/households/{householdId}/invites/{inviteId}", require(http.HandlerFunc(h.revokeInvite)))
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// DefaultTimezone is the zone of a household whose creator has no usable one.
const DefaultTimezone = "Asia/Tashkent"

// ValidTimezone accepts IANA zone names only (Go's side; timezoneOK also asks
// PostgreSQL inside the writing transaction).
func ValidTimezone(tz string) bool {
	if tz == "" || tz == "Local" || len(tz) > 64 || httpx.HasControl(tz) {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

func (h *Handlers) getMe(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	var (
		user db.User
		list []Household
	)
	err := h.Service.Store.WithUser(r.Context(), p.User.ID, func(tx *store.Tx) error {
		var err error
		if user, err = tx.GetUser(r.Context(), p.User.ID); err != nil {
			return err
		}
		list, err = listTx(r.Context(), tx, p.User.ID)
		return err
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		User       auth.UserJSON `json:"user"`
		Households []Household   `json:"households"`
	}{auth.NewUserJSON(user), list})
}

func (h *Handlers) patchMe(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	var in struct {
		Locale             *string               `json:"locale"`
		Timezone           *string               `json:"timezone"`
		DefaultHouseholdID httpx.Optional[int64] `json:"defaultHouseholdId"`
		// A non-integer (a string, 21.5) is a malformed body (400), like
		// every typed field; an integer outside 0–23 is out_of_range (422).
		EveningReminderHour httpx.Optional[int] `json:"eveningReminderHour"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	fields := map[string]string{}
	if in.Locale == nil && in.Timezone == nil && !in.DefaultHouseholdID.Set && !in.EveningReminderHour.Set {
		fields["locale"] = httpx.ReasonRequired
		fields["timezone"] = httpx.ReasonRequired
	}
	if in.Locale != nil && !i18n.Valid(*in.Locale) {
		fields["locale"] = httpx.ReasonInvalid
	}
	if in.Timezone != nil && !ValidTimezone(*in.Timezone) {
		fields["timezone"] = httpx.ReasonInvalid
	}
	if in.DefaultHouseholdID.Set && !in.DefaultHouseholdID.Null && in.DefaultHouseholdID.Value <= 0 {
		fields["defaultHouseholdId"] = httpx.ReasonInvalid
	}
	if in.EveningReminderHour.Set && !in.EveningReminderHour.Null && !ValidReminderHour(in.EveningReminderHour.Value) {
		fields["eveningReminderHour"] = access.ReasonOutOfRange
	}
	if len(fields) > 0 {
		httpx.WriteError(w, r, httpx.Validation(fields))
		return
	}
	user, err := h.Service.SetPreferences(r.Context(), p.User.ID, Preferences{
		Locale: in.Locale, Timezone: in.Timezone,
		SetDefaultHousehold: in.DefaultHouseholdID.Set, DefaultHouseholdID: in.DefaultHouseholdID.Ptr(),
		SetEveningReminder: in.EveningReminderHour.Set, EveningReminderHour: in.EveningReminderHour.Ptr(),
	})
	if err != nil {
		httpx.WriteError(w, r, access.HTTP(err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, auth.NewUserJSON(user))
}

func (h *Handlers) list(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	items, err := h.Service.List(r.Context(), p.User.ID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Household `json:"items"`
	}{items})
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	id, err := strconv.ParseInt(r.PathValue("householdId"), 10, 64)
	if err != nil || id <= 0 {
		httpx.WriteError(w, r, httpx.NotFound())
		return
	}
	d, err := h.Service.Get(r.Context(), p.User.ID, id)
	if errors.Is(err, ErrNotFound) {
		httpx.WriteError(w, r, httpx.NotFound())
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	var in struct {
		Name         *string `json:"name"`
		DisplayName  *string `json:"displayName"`
		BaseCurrency *string `json:"baseCurrency"`
		Timezone     *string `json:"timezone"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ci, fields := validateCreate(p.User, in.Name, in.DisplayName, in.BaseCurrency, in.Timezone)
	if len(fields) > 0 {
		httpx.WriteError(w, r, httpx.Validation(fields))
		return
	}
	d, err := h.Service.Create(r.Context(), p.User, ci)
	var ve *access.ValidationError
	if errors.As(err, &ve) {
		httpx.WriteError(w, r, access.HTTP(err))
		return
	}
	if errors.Is(err, ErrLimit) {
		httpx.WriteError(w, r, httpx.E(http.StatusConflict, httpx.CodeHouseholdLimit))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, d)
}

func validateCreate(user db.User, name, displayName, currency, tz *string) (CreateInput, map[string]string) {
	fields := map[string]string{}
	ci := CreateInput{BaseCurrency: "UZS", Timezone: user.Timezone}

	if name == nil {
		fields["name"] = httpx.ReasonRequired
	} else {
		ci.Name = strings.TrimSpace(*name)
		switch n := utf8.RuneCountInString(ci.Name); {
		case httpx.HasControl(*name):
			fields["name"] = httpx.ReasonInvalid
		case n == 0:
			fields["name"] = httpx.ReasonRequired
		case n > 80:
			fields["name"] = httpx.ReasonTooLong
		}
	}

	if displayName != nil {
		ci.DisplayName = strings.TrimSpace(*displayName)
		switch n := utf8.RuneCountInString(ci.DisplayName); {
		case httpx.HasControl(*displayName):
			fields["displayName"] = httpx.ReasonInvalid
		case n == 0:
			fields["displayName"] = httpx.ReasonTooShort
		case n > 60:
			fields["displayName"] = httpx.ReasonTooLong
		}
	} else {
		ci.DisplayName = defaultDisplayName(user)
	}

	if currency != nil {
		if !currencyRe.MatchString(*currency) {
			fields["baseCurrency"] = httpx.ReasonInvalid
		}
		ci.BaseCurrency = *currency
	}

	if tz != nil {
		if !ValidTimezone(*tz) {
			fields["timezone"] = httpx.ReasonInvalid
		}
		ci.Timezone, ci.TimezoneGiven = *tz, true
	}
	return ci, fields
}

// defaultDisplayName derives a member name from the Telegram profile.
func defaultDisplayName(u db.User) string {
	name := strings.TrimSpace(u.FirstName)
	if name == "" && u.Username != nil {
		name = "@" + *u.Username
	}
	if name == "" {
		name = strconv.FormatInt(u.TelegramID, 10)
	}
	if utf8.RuneCountInString(name) > 60 {
		name = string([]rune(name)[:60])
	}
	return name
}

// timezoneOK: tz is a valid IANA name for Go and PostgreSQL knows it too. A
// zone stored in households.timezone is used by SQL ("AT TIME ZONE"), so one
// that only Go accepts would make those queries fail.
func timezoneOK(ctx context.Context, tx *store.Tx, tz string) (bool, error) {
	if !ValidTimezone(tz) {
		return false, nil
	}
	return store.TimezoneKnown(ctx, tx, tz)
}
