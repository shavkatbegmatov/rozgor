package ledger

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// ── Telefon bildirishnomalari (ingest tokens) ───────────────────────────────
//
// Personal bearer tokens let a phone automation app (MacroDroid, Tasker, iOS
// Shortcuts) forward incoming bank notifications to POST /api/v1/ingest/bank.
// Nothing is ever written to the ledger automatically and raw notification text
// is never stored or logged: the server parses a draft and pushes an
// interactive confirmation message to the user's Telegram bot chat.

const (
	// MaxIngestTokens is the active-token cap per user per household.
	MaxIngestTokens = 5
	// maxIngestLabelRunes bounds IngestToken.Label.
	maxIngestLabelRunes = 60
	ingestTokenPrefix   = "rzi_"
)

// IngestToken is one active personal notification-ingest token (never carries
// the raw secret or its hash).
type IngestToken struct {
	ID          int64      `json:"id"`
	Label       string     `json:"label"`
	TokenPrefix string     `json:"tokenPrefix"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
}

// IngestTokenCreated is returned once on creation, carrying the raw secret.
type IngestTokenCreated struct {
	IngestToken
	Secret string `json:"secret"`
}

// IngestTarget is the verified caller resolved from a personal ingest token.
type IngestTarget struct {
	TokenID     int64
	UserID      int64
	TelegramID  int64
	Locale      string
	HouseholdID int64
	Role        string
}

// DraftDeliverer pushes a parsed BankDraft into the user's Telegram chat so
// they can review and tap Saqlash / Toifa / Hisob / Bekor qilish.
type DraftDeliverer interface {
	DeliverBankDraft(ctx context.Context, telegramID, userID, householdID int64, locale string, draft BankDraft) (delivered bool, err error)
}

// BankIngestResult is the contract's BankIngestResult schema.
type BankIngestResult struct {
	Status string    `json:"status"` // draft_sent | parsed | duplicate
	Draft  BankDraft `json:"draft"`
}

func newIngestSecret() (secret, prefix string, hash []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	secret = ingestTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	prefix = secret[:10]
	sum := sha256.Sum256([]byte(secret))
	return secret, prefix, sum[:]
}

// ListIngestTokens returns the caller's active ingest tokens in householdID.
func (s *Service) ListIngestTokens(ctx context.Context, userID, householdID int64) ([]IngestToken, error) {
	out := []IngestToken{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions); err != nil {
			return err
		}
		rows, err := tx.Raw.Query(ctx, `
			SELECT id, label, token_prefix, created_at, last_used_at
			FROM ingest_tokens
			WHERE household_id = $1 AND user_id = $2 AND revoked_at IS NULL
			ORDER BY created_at DESC, id DESC`, householdID, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t IngestToken
			if err := rows.Scan(&t.ID, &t.Label, &t.TokenPrefix, &t.CreatedAt, &t.LastUsedAt); err != nil {
				return err
			}
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

// CreateIngestToken issues a personal ingest token for userID in householdID;
// only sha256(secret) is persisted.
func (s *Service) CreateIngestToken(ctx context.Context, userID, householdID int64, label string) (IngestTokenCreated, error) {
	var out IngestTokenCreated
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions); err != nil {
			return err
		}
		clean, reason := CleanText(label, maxIngestLabelRunes)
		if reason != "" {
			return access.Invalid("label", reason)
		}
		if err := access.XactLock(ctx, tx, access.LockClassIngestTokens, userID^householdID); err != nil {
			return err
		}
		var n int64
		if err := tx.Raw.QueryRow(ctx, `
			SELECT count(*) FROM ingest_tokens
			WHERE household_id = $1 AND user_id = $2 AND revoked_at IS NULL`, householdID, userID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxIngestTokens {
			return &access.LimitError{Kind: "ingest_tokens", Max: MaxIngestTokens}
		}
		secret, prefix, hash := newIngestSecret()
		var id int64
		var createdAt time.Time
		if err := tx.Raw.QueryRow(ctx, `
			INSERT INTO ingest_tokens (household_id, user_id, label, token_hash, token_prefix)
			VALUES ($1, $2, $3, $4, $5)
			RETURNING id, created_at`, householdID, userID, clean, hash, prefix).Scan(&id, &createdAt); err != nil {
			return err
		}
		out = IngestTokenCreated{
			IngestToken: IngestToken{ID: id, Label: clean, TokenPrefix: prefix, CreatedAt: createdAt},
			Secret:      secret,
		}
		return nil
	})
	return out, err
}

// RevokeIngestToken revokes the caller's own ingest token in householdID.
func (s *Service) RevokeIngestToken(ctx context.Context, userID, householdID, tokenID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions); err != nil {
			return err
		}
		tag, err := tx.Raw.Exec(ctx, `
			UPDATE ingest_tokens SET revoked_at = now()
			WHERE id = $1 AND household_id = $2 AND user_id = $3 AND revoked_at IS NULL`,
			tokenID, householdID, userID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return access.ErrNotFound
		}
		return nil
	})
}

// AuthenticateIngestToken resolves a raw Bearer secret via sha256 on the system
// path, checks that the user is not blocked and still holds WriteTransactions
// in the token's household, and records last_used_at.
func (s *Service) AuthenticateIngestToken(ctx context.Context, secret string) (IngestTarget, error) {
	if !strings.HasPrefix(secret, ingestTokenPrefix) || len(secret) < 20 || len(secret) > 128 {
		return IngestTarget{}, access.ErrNotFound
	}
	sum := sha256.Sum256([]byte(secret))
	var out IngestTarget
	err := s.Store.WithSystem(ctx, func(tx *store.Tx) error {
		var blockedAt *time.Time
		var tgID *int64
		err := tx.Raw.QueryRow(ctx, `
			SELECT t.id, t.user_id, u.telegram_id, u.locale, u.blocked_at, t.household_id, m.role
			FROM ingest_tokens t
			JOIN users u ON u.id = t.user_id
			JOIN households h ON h.id = t.household_id
			JOIN memberships m ON m.household_id = t.household_id AND m.user_id = t.user_id AND m.left_at IS NULL
			WHERE t.token_hash = $1 AND t.revoked_at IS NULL AND h.archived_at IS NULL`, sum[:]).
			Scan(&out.TokenID, &out.UserID, &tgID, &out.Locale, &blockedAt, &out.HouseholdID, &out.Role)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if blockedAt != nil || !(access.Membership{Role: out.Role}).Can(access.WriteTransactions) {
			return access.ErrNotFound
		}
		if tgID != nil {
			out.TelegramID = *tgID
		}
		_, err = tx.Raw.Exec(ctx, `UPDATE ingest_tokens SET last_used_at = now() WHERE id = $1`, out.TokenID)
		return err
	})
	return out, err
}

// RegisterIngest mounts the personal bearer-token phone ingest endpoint
// outside cookie-session auth (it validates its own ingest bearer token).
func (h *Handlers) RegisterIngest(mux *http.ServeMux, limit func(http.Handler) http.Handler) {
	var fn http.Handler = http.HandlerFunc(h.ingestBank)
	if limit != nil {
		fn = limit(fn)
	}
	mux.Handle("POST /api/v1/ingest/bank", fn)
}

func bearerSecret(r *http.Request) (string, bool) {
	scheme, tok, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "", false
	}
	return tok, true
}

func (h *Handlers) listIngestTokens(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.ListIngestTokens(r.Context(), uid, hid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []IngestToken `json:"items"`
	}{items})
}

func (h *Handlers) createIngestToken(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Label *string `json:"label"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Label == nil {
		fail(w, r, access.Invalid("label", httpx.ReasonRequired))
		return
	}
	tok, err := h.Service.CreateIngestToken(r.Context(), uid, hid, *in.Label)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, tok)
}

func (h *Handlers) revokeIngestToken(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "tokenId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.RevokeIngestToken(r.Context(), uid, hid, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) ingestBank(w http.ResponseWriter, r *http.Request) {
	secret, ok := bearerSecret(r)
	if !ok {
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	target, err := h.Service.AuthenticateIngestToken(r.Context(), secret)
	if errors.Is(err, access.ErrNotFound) {
		httpx.WriteError(w, r, httpx.Unauthorized())
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	text, ok := smartText(w, r)
	if !ok {
		return
	}
	draft, err := h.Service.DraftBankMessage(r.Context(), target.UserID, target.HouseholdID, text)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := "parsed"
	if draft.ExistingTransactionID != nil {
		status = "duplicate"
	} else if h.Deliverer != nil && target.TelegramID != 0 {
		delivered, derr := h.Deliverer.DeliverBankDraft(r.Context(), target.TelegramID, target.UserID, target.HouseholdID, target.Locale, draft)
		if derr != nil {
			// Never log raw notification text or secrets.
			slog.WarnContext(r.Context(), "bank ingest draft delivery failed", "user_id", target.UserID, "household_id", target.HouseholdID, "error", derr)
		} else if delivered {
			status = "draft_sent"
		}
	}
	httpx.WriteJSON(w, http.StatusOK, BankIngestResult{Status: status, Draft: draft})
}
