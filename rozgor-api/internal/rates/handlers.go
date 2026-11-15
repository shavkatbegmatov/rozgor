package rates

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Rates is the contract's Rates schema.
type Rates struct {
	Date  *string           `json:"date"` // YYYY-MM-DD; nil when no rates are stored at all
	Base  string            `json:"base"`
	Rates map[string]string `json:"rates"`
}

// Service reads stored rates for any signed-in user.
type Service struct {
	Store *store.Store
}

// Latest returns the rates of the latest day on or before on (nil: the
// latest day there is). The table is public data: the query runs on the user
// path (the application role may read it), there is no household.
//
// Only the standard currencies (BaseCurrencies) and those of accounts in the
// caller's own households are returned: the stored set also holds every
// other household's currencies (the job fetches them all), which would tell
// a caller what other families hold.
func (s *Service) Latest(ctx context.Context, userID int64, on *time.Time) (Rates, error) {
	out := Rates{Base: "UZS", Rates: map[string]string{}}
	err := s.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		show := map[string]bool{}
		for _, c := range BaseCurrencies {
			show[c] = true
		}
		uid := userID
		mine, err := tx.ListMyAccountCurrencies(ctx, &uid)
		if err != nil {
			return err
		}
		for _, c := range mine {
			show[c] = true
		}
		day, err := tx.LatestRateDate(ctx, on)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		rows, err := tx.ListRatesOn(ctx, day)
		if err != nil {
			return err
		}
		d := day.Format(time.DateOnly)
		out.Date = &d
		for _, r := range rows {
			if show[r.Currency] {
				out.Rates[r.Currency] = r.UzsPerUnit
			}
		}
		return nil
	})
	return out, err
}

// Lookup is Latest as exact decimals, for the bot's "≈ soʻmda" lines.
func (s *Service) Lookup(ctx context.Context, userID int64, on *time.Time) (Snapshot, bool, error) {
	r, err := s.Latest(ctx, userID, on)
	if err != nil || r.Date == nil {
		return Snapshot{}, false, err
	}
	d, _ := time.Parse(time.DateOnly, *r.Date)
	out := Snapshot{Date: d, Rates: map[string]Decimal{}}
	for c, v := range r.Rates {
		dec, err := ParseDecimal(v)
		if err != nil {
			return Snapshot{}, false, err
		}
		out.Rates[c] = dec
	}
	return out, true, nil
}

// Handlers serves GET /api/v1/rates.
type Handlers struct {
	Service *Service
}

// Register mounts the route; it requires a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	mux.Handle("GET /api/v1/rates", require(http.HandlerFunc(h.get)))
}

func (h *Handlers) get(w http.ResponseWriter, r *http.Request) {
	uid := auth.PrincipalFrom(r.Context()).User.ID
	var on *time.Time
	if s := r.URL.Query().Get("date"); s != "" {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil || d.Year() < 1900 || d.Year() > 2200 {
			httpx.WriteError(w, r, access.HTTP(access.Invalid("date", httpx.ReasonInvalid)))
			return
		}
		on = &d
	}
	out, err := h.Service.Latest(r.Context(), uid, on)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
