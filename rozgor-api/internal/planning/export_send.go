package planning

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Limits of "send me the CSV through the bot" (contract: 3 a minute a user).
const (
	SendCSVPerMinute = 3
	SendCSVBurst     = 3
)

// SendTransactionsCSV queues the CSV export of [from, to) for the caller
// (SendTransactions with FormatCSV).
func (s *Service) SendTransactionsCSV(ctx context.Context, userID, householdID int64, from, to time.Time) error {
	return s.SendTransactions(ctx, userID, householdID, from, to, FormatCSV)
}

// SendTransactions queues the transactions export of [from, to) in format
// (FormatCSV or FormatXLSX) for the caller, to be sent to them by the bot
// as a document (export_csv; the payload names the format). The range rules
// and the role are those of the downloads (any role that reads the ledger);
// both are checked now and again when the bot renders the file.
//
// At most one export of a format waits per user and household: while one is
// pending a repeat queues nothing (and still succeeds — the file is on its
// way); the key is freed once that row is sent, dropped or given up
// (notify.PendingSuffix). The CSV keeps the key it always had.
func (s *Service) SendTransactions(ctx context.Context, userID, householdID int64, from, to time.Time, format string) error {
	key := PendingKey(notify.KindExportCSV, householdID)
	switch format {
	case FormatCSV:
		format = "" // the payload of a CSV stays as it was
	case FormatXLSX:
		key = PendingKey(notify.KindExportCSV+":"+FormatXLSX, householdID)
	default:
		return access.Invalid("format", httpx.ReasonInvalid)
	}
	if err := CheckRange(from, to); err != nil {
		return err
	}
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permRead); err != nil {
			return err
		}
		p := notify.ExportCSVPayload{HouseholdID: householdID, From: from.UTC(), To: to.UTC(), Format: format}
		_, err := notify.Enqueue(ctx, tx, householdID, userID, notify.KindExportCSV, p, key, s.now())
		return err
	})
}

// RequestBackup queues the household's JSON copy for the caller (an owner)
// as a document from the bot (household_backup; /nusxa): the export can take
// longer than a bot update may, so the outbox's document lane sends it. At
// most one waits per owner and household (queued false: one is pending
// already). The recipient is checked to be an owner again at delivery.
func (s *Service) RequestBackup(ctx context.Context, userID, householdID int64) (queued bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permOwner)
		if err != nil {
			return err
		}
		now := s.now()
		p := notify.HouseholdBackupPayload{
			HouseholdID: householdID, On: now.In(location(m.Timezone)).Format(time.DateOnly), Requested: true,
		}
		queued, err = notify.Enqueue(ctx, tx, householdID, userID, notify.KindHouseholdBackup, p, PendingKey(notify.KindHouseholdBackup, householdID), now)
		return err
	})
	return queued, err
}

// PendingKey is the dedupe key of an on-demand document of kind for a
// household (per recipient: the key is unique per user).
func PendingKey(kind string, householdID int64) string {
	return kind + ":" + strconv.FormatInt(householdID, 10) + notify.PendingSuffix
}

// userKey maps a user id onto a rate-limiter key: httpx.RateLimiter buckets
// IPv6 addresses by /64, so the id goes into the first eight bytes.
func userKey(userID int64) netip.Addr {
	var b [16]byte
	u := uint64(userID)
	for i := range 8 {
		b[7-i] = byte(u >> (8 * i))
	}
	return netip.AddrFrom16(b)
}

func (h *Handlers) sendCSV(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		From   *string `json:"from"`
		To     *string `json:"to"`
		Format *string `json:"format"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	parse := func(name string, v *string) time.Time {
		if v == nil || *v == "" {
			f.Set(name, httpx.ReasonRequired)
			return time.Time{}
		}
		t, err := time.Parse(time.RFC3339Nano, *v)
		if err != nil {
			f.Set(name, httpx.ReasonInvalid)
		}
		return t
	}
	from, to := parse("from", in.From), parse("to", in.To)
	format := FormatCSV
	if in.Format != nil {
		format = *in.Format
		if format != FormatCSV && format != FormatXLSX {
			f.Set("format", httpx.ReasonInvalid)
		}
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	if err := CheckRange(from, to); err != nil {
		fail(w, r, err)
		return
	}
	if h.BotEnabled == nil || !h.BotEnabled() {
		httpx.WriteError(w, r, httpx.TelegramNotConfigured())
		return
	}
	if h.SendLimit != nil {
		if ok, wait := h.SendLimit.Allow(userKey(uid)); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(wait/time.Second)+1)))
			httpx.WriteError(w, r, httpx.TooManyRequests())
			return
		}
	}
	if err := h.Service.SendTransactions(r.Context(), uid, hid, from, to, format); err != nil {
		fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(struct{}{})
}
