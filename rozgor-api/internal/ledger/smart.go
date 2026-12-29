package ledger

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Aqlli kiritish (6-bosqich) ──────────────────────────────────────────────
//
// Drafts from a bank notification and from a fiscal receipt's QR code. They
// write nothing and call nothing outside the database; the text itself is
// neither stored nor logged (it is never part of an error either).

// BankDraft is the contract's BankDraft schema.
type BankDraft struct {
	Type                  string     `json:"type"`
	AmountMinor           int64      `json:"amountMinor"`
	Currency              string     `json:"currency"`
	OccurredAt            *time.Time `json:"occurredAt"`
	CardLast4             *string    `json:"cardLast4"`
	AccountID             *int64     `json:"accountId"`
	Merchant              *string    `json:"merchant"`
	CategoryID            *int64     `json:"categoryId"`
	CategorySource        *string    `json:"categorySource"`        // bankcategory.go
	RuleTransferAccountID *int64     `json:"ruleTransferAccountId"` // bankcategory.go
	BalanceAfterMinor     *int64     `json:"balanceAfterMinor"`
	BalanceDiffMinor      *int64     `json:"balanceDiffMinor"`
	CashbackMinor         *int64     `json:"cashbackMinor"`
	FeeMinor              *int64     `json:"feeMinor"`
	ClientID              string     `json:"clientId"`
	ExistingTransactionID *int64     `json:"existingTransactionId"`
	PossibleDuplicateID   *int64     `json:"possibleDuplicateId"`
	SuggestedTransfer     bool       `json:"suggestedTransfer"`
	DirectionAssumed      bool       `json:"directionAssumed"`
}

// BankDraftBatch is the contract's BankDraftBatch schema.
type BankDraftBatch struct {
	Items        []BankDraft `json:"items"`
	Unrecognized int         `json:"unrecognized"`
}

// CardBalanceDraft is one card entry from a bank bot's balance summary,
// matched against the caller-visible active accounts.
type CardBalanceDraft struct {
	CardName            *string `json:"cardName"`
	CardLast4           string  `json:"cardLast4"`
	BalanceMinor        int64   `json:"balanceMinor"`
	Currency            string  `json:"currency"`
	AccountID           *int64  `json:"accountId"`
	AccountName         *string `json:"accountName"`
	CurrentBalanceMinor *int64  `json:"currentBalanceMinor"`
	DiffMinor           *int64  `json:"diffMinor"`
}

// BankBalanceSyncDraft is the contract's BankBalanceSyncDraft schema.
type BankBalanceSyncDraft struct {
	Cards []CardBalanceDraft `json:"cards"`
}

// ReceiptDraft is the contract's ReceiptDraft schema.
type ReceiptDraft struct {
	ReceiptRef            string    `json:"receiptRef"`
	AmountMinor           *int64    `json:"amountMinor"` // always nil: the QR code has no amount
	Currency              string    `json:"currency"`
	OccurredAt            time.Time `json:"occurredAt"`
	URL                   string    `json:"url"`
	Duplicate             bool      `json:"duplicate"`
	ExistingTransactionID *int64    `json:"existingTransactionId"`
	FetchAvailable        bool      `json:"fetchAvailable"` // FetchReceipt is configured
}

// errUnrecognized: the text is not a notification or receipt we can read
// (422 text: unrecognized).
var errUnrecognized = access.Invalid("text", access.ReasonUnrecognized)

const ReasonTooLarge = "too_large"

// MaxPDFBodyBytes caps JSON request bodies for POST .../bank-messages/parse-pdf (2 MiB PDF as base64 ≈ 2.67 MiB).
const MaxPDFBodyBytes = 3 << 20

const maxPDFBase64Bytes = 3 << 20

// BankClientID is the idempotency key of a bank message: a UUID (version 5
// layout) of the household and the message's normalised text, so the same
// message sent twice records one transaction. The direction is part of the
// key because normalisation drops the ➖ / ➕ marks.
func BankClientID(householdID int64, direction, text string) string {
	h := sha256.Sum256([]byte("rozgor/bank-message/v1\x00" + strconv.FormatInt(householdID, 10) + "\x00" +
		direction + "\x00" + quickentry.Normalize(text)))
	b := h[:16]
	b[6] = b[6]&0x0f | 0x50 // version 5 (name-based)
	b[8] = b[8]&0x3f | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func location(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// randomClientID is a fresh idempotency key (UUID version 4), for a bank
// message that cannot be told from an identical second purchase.
func randomClientID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // crypto/rand.Read never fails (Go 1.24+)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// afterSmartParse, when set (tests), runs right after a draft's text was
// parsed: no database transaction is open then.
var afterSmartParse func()

func parsed() {
	if afterSmartParse != nil {
		afterSmartParse()
	}
}

// DraftBankMessage reads a bank notification into a draft for userID in
// householdID: the account by card and currency among the accounts the
// caller sees, the category learned for the merchant, the clientId and the
// transaction already recorded with it, and the balance difference. Owner,
// adult, proxy and child (own wallet) may call it.
//
// The text is parsed before any database transaction is opened (no pool
// connection is held while parsing); the role is still checked before the
// text's validity is reported. The clientId is derived from the household
// and the message — unless the message has neither a date nor a balance:
// then it cannot be told from an identical second purchase, so the key is
// random and existingTransactionId is null.
func (s *Service) DraftBankMessage(ctx context.Context, userID, householdID int64, text string) (BankDraft, error) {
	b, ok := smartentry.ParseBank(text, nil)
	parsed()
	clientID, distinct := "", b.Reference != "" || b.When != nil || b.BalanceAfterMinor != nil
	if ok {
		clientID = bankClientKey(householdID, b, text, distinct)
	}
	var out BankDraft
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		if err := checkText(text, smartentry.MaxBankText); err != nil {
			return err
		}
		if !ok {
			return errUnrecognized
		}
		b.OccurredAt = b.OccurredIn(location(m.Timezone))
		out, err = s.bankDraft(ctx, tx, m, b, clientID, distinct, &noteRules{})
		return err
	})
	return out, err
}

// shortReference: a reference below this many characters is a bank's own
// operation counter ("Operatsiya ID 7001234"), not a UUID or an RRN.
const shortReference = 12

func bankClientKey(householdID int64, b smartentry.Bank, text string, distinct bool) string {
	if !distinct {
		return randomClientID()
	}
	switch {
	case b.Reference == "":
		return BankClientID(householdID, b.Direction, text)
	case len(b.Reference) < shortReference:
		// Another bank may have the same number: the sum and the time tell
		// the two operations apart, or the second one would be refused as
		// already recorded.
		return BankClientID(householdID, b.Direction, fmt.Sprintf("ref:%s:%d:%s:%v", b.Reference, b.AmountMinor, b.Currency, b.When))
	}
	return BankClientID(householdID, b.Direction, "ref:"+b.Reference)
}

// DraftBankPDF extracts text from raw PDF bytes and returns a BankDraft.
func (s *Service) DraftBankPDF(ctx context.Context, userID, householdID int64, raw []byte) (BankDraft, error) {
	return s.draftBankPDF(ctx, userID, householdID, raw, nil)
}

func (s *Service) draftBankPDF(ctx context.Context, userID, householdID int64, raw []byte, preErr error) (BankDraft, error) {
	var (
		b  smartentry.Bank
		ok bool
	)
	if preErr == nil && len(raw) > 0 && len(raw) <= smartentry.MaxPDFBytes {
		var perr error
		b, ok, perr = smartentry.ParseBankPDF(raw, nil)
		parsed()
		if perr != nil {
			preErr = access.Invalid("file", access.ReasonUnrecognized)
		} else if !ok {
			preErr = access.Invalid("file", access.ReasonUnrecognized)
		}
	} else if preErr == nil {
		if len(raw) == 0 {
			preErr = access.Invalid("file", httpx.ReasonRequired)
		} else {
			preErr = access.Invalid("file", ReasonTooLarge)
		}
	}
	var out BankDraft
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		if preErr != nil {
			return preErr
		}
		distinct := b.Reference != "" || b.When != nil || b.BalanceAfterMinor != nil
		clientID := bankClientKey(householdID, b, fmt.Sprintf("%s:%d:%s:%s:%v", b.Direction, b.AmountMinor, b.Currency, b.CardLast4, b.When), distinct)
		b.OccurredAt = b.OccurredIn(location(m.Timezone))
		out, err = s.bankDraft(ctx, tx, m, b, clientID, distinct, &noteRules{})
		return err
	})
	return out, err
}

func decodePDFBase64(encoded string) ([]byte, error) {
	if encoded == "" {
		return nil, access.Invalid("pdfBase64", httpx.ReasonRequired)
	}
	if len(encoded) > maxPDFBase64Bytes {
		return nil, access.Invalid("pdfBase64", httpx.ReasonTooLong)
	}
	if _, rest, ok := strings.Cut(encoded, ";base64,"); ok && strings.HasPrefix(encoded, "data:") {
		encoded = rest
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(encoded)
	}
	if err != nil {
		return nil, access.Invalid("file", httpx.ReasonInvalid)
	}
	if len(raw) == 0 {
		return nil, access.Invalid("file", httpx.ReasonRequired)
	}
	if len(raw) > smartentry.MaxPDFBytes {
		return nil, access.Invalid("file", ReasonTooLarge)
	}
	return raw, nil
}

// bankDraft makes the draft of one parsed message; rules is shared by the
// messages of a request.
func (s *Service) bankDraft(ctx context.Context, tx *store.Tx, m access.Membership, b smartentry.Bank, clientID string, lookup bool, rules *noteRules) (BankDraft, error) {
	// The account: exactly one active account the caller sees with this card
	// and currency (a child: one of its own).
	var accounts []db.ListAccountsRow
	if b.CardLast4 != "" {
		var err error
		if accounts, err = tx.ListAccounts(ctx, db.ListAccountsParams{HouseholdID: m.HouseholdID}); err != nil {
			return BankDraft{}, err
		}
	}
	accountID, balance, n := cardAccount(accounts, m, b.CardLast4, b.Currency)
	// A transfer receipt names two cards. When only the receiving one is an
	// account here, the money came in. clientID stays the receipt's own: it
	// must not change when the sender's card is added as an account later.
	if n == 0 && b.Transfer != nil {
		if id, bal, k := cardAccount(accounts, m, b.Transfer.ToCardLast4, b.Currency); k == 1 {
			b, accountID, balance = b.Received(), id, bal
		}
	}
	out := BankDraft{Type: b.Direction, AmountMinor: b.AmountMinor, Currency: b.Currency, OccurredAt: b.OccurredAt,
		BalanceAfterMinor: b.BalanceAfterMinor, FeeMinor: b.FeeMinor, ClientID: clientID, SuggestedTransfer: b.SuggestedTransfer,
		DirectionAssumed: b.DirectionAssumed, AccountID: accountID}
	if !m.IsChild() {
		out.CashbackMinor = b.CashbackMinor
	}
	if b.CardLast4 != "" {
		out.CardLast4 = &b.CardLast4
	}
	if b.Merchant != "" {
		out.Merchant = &b.Merchant
	}
	if err := s.suggestCategory(ctx, tx, m, &out, rules); err != nil {
		return out, err
	}
	if u, ok := parseUUID(clientID); ok && lookup {
		row, err := tx.GetTransactionByClientID(ctx, db.GetTransactionByClientIDParams{HouseholdID: m.HouseholdID, CreatedBy: m.ID, ClientID: u})
		switch {
		case err == nil:
			out.ExistingTransactionID = &row.ID
		case !errors.Is(err, pgx.ErrNoRows):
			return out, err
		}
	}
	if out.ExistingTransactionID == nil {
		q := DuplicateQuery{Type: b.Direction, AmountMinor: b.AmountMinor, Currency: b.Currency, At: s.now(),
			AccountID: out.AccountID, BalanceAfterMinor: b.BalanceAfterMinor}
		if b.OccurredAt != nil {
			q.At = *b.OccurredAt
		}
		id, err := possibleDuplicate(ctx, tx, m, q)
		if err != nil {
			return out, err
		}
		if id != 0 {
			out.PossibleDuplicateID = &id
		}
	}
	if out.AccountID != nil && b.BalanceAfterMinor != nil && out.ExistingTransactionID == nil {
		after := balance - b.AmountMinor
		if b.Direction == TypeIncome {
			after = balance + b.AmountMinor
		}
		diff := *b.BalanceAfterMinor - after
		out.BalanceDiffMinor = &diff
	}
	return out, nil
}

// cardAccount is the active account the caller sees with this card and
// currency (a child: one of its own) and its balance. n is how many there are:
// the account is given only when it is the only one.
func cardAccount(rows []db.ListAccountsRow, m access.Membership, last4, currency string) (id *int64, balance int64, n int) {
	if last4 == "" {
		return nil, 0, 0
	}
	for _, a := range rows {
		if m.IsChild() && (a.OwnerMemberID == nil || *a.OwnerMemberID != m.ID) {
			continue
		}
		if a.ArchivedAt == nil && a.CardLast4 != nil && *a.CardLast4 == last4 && a.Currency == currency {
			n++
			found := a.ID
			id, balance = &found, a.BalanceMinor
		}
	}
	if n != 1 {
		return nil, 0, n
	}
	return id, balance, n
}

// DraftReceipt reads a fiscal receipt's QR link into an expense draft. The
// QR code carries no amount (AmountMinor is always nil): the user enters it.
// Duplicate is true when the receipt is recorded in the household at all,
// also by a transaction the caller cannot see (ReceiptRecorded);
// ExistingTransactionID only when the caller can see it. The link is parsed
// before any database transaction is opened.
func (s *Service) DraftReceipt(ctx context.Context, userID, householdID int64, text string) (ReceiptDraft, error) {
	r, ok := smartentry.ParseReceipt(text)
	parsed()
	var out ReceiptDraft
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		if err := checkText(text, smartentry.MaxReceiptText); err != nil {
			return err
		}
		if !ok {
			return errUnrecognized
		}
		out = ReceiptDraft{ReceiptRef: r.Ref(), Currency: r.Currency, OccurredAt: r.OccurredAt, URL: r.URL, FetchAvailable: s.ReceiptFetchEnabled()}
		out.Duplicate, out.ExistingTransactionID, err = ReceiptRecorded(ctx, tx, m, out.ReceiptRef)
		return err
	})
	return out, err
}

// checkText applies the contract's length bounds (characters).
func checkText(text string, max int) error {
	switch n := utf8.RuneCountInString(text); {
	case n == 0:
		return access.Invalid("text", httpx.ReasonRequired)
	case n > max:
		return access.Invalid("text", httpx.ReasonTooLong)
	}
	return nil
}

// ── Handlers ────────────────────────────────────────────────────────────────

// smartText decodes {"text": …}. The body never reaches a log or an error
// detail: a decoding failure is a plain 400 (its cause is not logged below
// status 500), and the handlers report only field reasons.
func smartText(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct {
		Text *string `json:"text"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, httpx.BadRequest()) // without the decoder's cause
		return "", false
	}
	if in.Text == nil {
		fail(w, r, access.Invalid("text", httpx.ReasonRequired))
		return "", false
	}
	return *in.Text, true
}

func (h *Handlers) parseBankMessage(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	text, ok := smartText(w, r)
	if !ok {
		return
	}
	d, err := h.Service.DraftBankMessage(r.Context(), uid, hid, text)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

// DraftBankBatch splits a pasted block of bank notifications (e.g., multiple
// copied HUMO Card bot alerts) and returns one BankDraft per recognised alert.
// Nothing is written and no raw text is stored or logged.
func (s *Service) DraftBankBatch(ctx context.Context, userID, householdID int64, text string) (BankDraftBatch, error) {
	type parsedItem struct {
		b        smartentry.Bank
		clientID string
		distinct bool
	}
	var items []parsedItem
	unrecognized := 0
	for _, chunk := range smartentry.SplitBankMessages(text) {
		b, ok := smartentry.ParseBank(chunk, nil)
		if !ok {
			unrecognized++
			continue
		}
		distinct := b.Reference != "" || b.When != nil || b.BalanceAfterMinor != nil
		cid := bankClientKey(householdID, b, chunk, distinct)
		items = append(items, parsedItem{b: b, clientID: cid, distinct: distinct})
	}
	parsed()
	var out BankDraftBatch
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		if err := checkText(text, smartentry.MaxBankBatchText); err != nil {
			return err
		}
		if len(items) == 0 {
			return errUnrecognized
		}
		loc := location(m.Timezone)
		out.Items = make([]BankDraft, 0, len(items))
		out.Unrecognized = unrecognized
		var rules noteRules
		for _, it := range items {
			it.b.OccurredAt = it.b.OccurredIn(loc)
			d, err := s.bankDraft(ctx, tx, m, it.b, it.clientID, it.distinct, &rules)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, d)
		}
		return nil
	})
	return out, err
}

// DraftBankBalances reads a bank bot's balance summary (such as HUMO Card's
// "💰 Balans" reply) and compares each card with the caller-visible active
// accounts. Nothing is written and no raw text is stored or logged.
func (s *Service) DraftBankBalances(ctx context.Context, userID, householdID int64, text string) (BankBalanceSyncDraft, error) {
	cards, ok := smartentry.ParseBankBalances(text)
	parsed()
	var out BankBalanceSyncDraft
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		if err := checkText(text, smartentry.MaxBalanceText); err != nil {
			return err
		}
		if !ok {
			return errUnrecognized
		}
		rows, err := tx.ListAccounts(ctx, db.ListAccountsParams{HouseholdID: m.HouseholdID})
		if err != nil {
			return err
		}
		out.Cards = make([]CardBalanceDraft, 0, len(cards))
		for _, c := range cards {
			item := CardBalanceDraft{
				CardLast4:    c.CardLast4,
				BalanceMinor: c.BalanceMinor,
				Currency:     c.Currency,
			}
			if c.CardName != "" {
				name := c.CardName
				item.CardName = &name
			}
			var matched *db.ListAccountsRow
			n := 0
			for i := range rows {
				a := &rows[i]
				if m.IsChild() && (a.OwnerMemberID == nil || *a.OwnerMemberID != m.ID) {
					continue
				}
				if a.ArchivedAt == nil && a.CardLast4 != nil && *a.CardLast4 == c.CardLast4 && a.Currency == c.Currency {
					n++
					matched = a
				}
			}
			if n == 1 && matched != nil {
				id := matched.ID
				aname := matched.Name
				cur := matched.BalanceMinor
				diff := c.BalanceMinor - cur
				item.AccountID = &id
				item.AccountName = &aname
				item.CurrentBalanceMinor = &cur
				item.DiffMinor = &diff
			}
			out.Cards = append(out.Cards, item)
		}
		return nil
	})
	return out, err
}

func (h *Handlers) parseBankMessagesBatch(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	text, ok := smartText(w, r)
	if !ok {
		return
	}
	d, err := h.Service.DraftBankBatch(r.Context(), uid, hid, text)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *Handlers) parseBankBalances(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	text, ok := smartText(w, r)
	if !ok {
		return
	}
	d, err := h.Service.DraftBankBalances(r.Context(), uid, hid, text)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *Handlers) parseBankPdf(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		PDFBase64 *string `json:"pdfBase64"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, httpx.BadRequest())
		return
	}
	var raw []byte
	var preErr error
	if in.PDFBase64 == nil {
		preErr = access.Invalid("pdfBase64", httpx.ReasonRequired)
	} else {
		raw, preErr = decodePDFBase64(*in.PDFBase64)
	}
	d, err := h.Service.draftBankPDF(r.Context(), uid, hid, raw, preErr)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *Handlers) parseReceipt(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	text, ok := smartText(w, r)
	if !ok {
		return
	}
	d, err := h.Service.DraftReceipt(r.Context(), uid, hid, text)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}
