package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Stored drafts ───────────────────────────────────────────────────────────
//
// The draft of a bank message, and a list of them, outlives the process: a
// phone or the bridge sends messages while nobody looks, and "Saqlash" is
// pressed hours or days later, after any number of deploys. Such drafts are
// rows of bot_drafts (migration 0026: only their own user sees them); every
// other kind stays in memory (Drafts) — a secret expense's real category and
// a receipt's parameters are never stored outside their own place.
//
// Money reaches a draft that may be of either sort through openDraftOf,
// getDraft, putDraft and closeDraft; code about a kind that is only ever in
// memory (secret.go, shopping.go, entry_lists.go) uses Drafts itself. The
// token tells the two apart: stored ones start at storedTokenMin.

// Limits of the stored drafts: how long one waits to be saved, and how many
// a user keeps (the oldest go first). 500 is the most the bridge sends in one
// catch-up (TG_BACKFILL_LIMIT); a list holds up to maxBurstItems messages.
const (
	storedDraftTTL      = 14 * 24 * time.Hour
	storedDraftsPerUser = 500
	storedListsPerUser  = 20
	storedTokenMin      = 500_000_000 // memory tokens are below it
	storedDraftVersion  = 1
	// purgeBatch bounds one PurgeDrafts (the next run takes the rest).
	purgeBatch = 1000
)

// DraftRow is one stored draft: its body is the bot's own (encodeDraft) and
// holds what was read from the message, never its text.
type DraftRow struct {
	HouseholdID, Token int64
	Kind               string
	Body               []byte
}

// DraftStore keeps the drafts that outlive the process, as their user (RLS).
// Its clock is the caller's, never the database's.
type DraftStore interface {
	// AddDraft stores a new draft and drops the user's oldest beyond keep of
	// its kind; false: the user has a draft with this token already.
	AddDraft(ctx context.Context, userID int64, r DraftRow, now, expires time.Time, keep int) (bool, error)
	Draft(ctx context.Context, userID, householdID, token int64, now time.Time) (DraftRow, bool, error)
	// SaveDraft replaces the body of an open draft; false: it is gone.
	SaveDraft(ctx context.Context, userID int64, r DraftRow, now time.Time) (bool, error)
	DropDraft(ctx context.Context, userID, token int64) error
	// HalfDrafts are the open drafts of bank messages in the household with
	// b's sum and currency, the other way (bank_moves.go), at most halfRows.
	HalfDrafts(ctx context.Context, userID, householdID int64, b storedBank, now time.Time) ([]DraftRow, error)
}

// halfRows bounds HalfDrafts: more messages of one sum tell nothing.
const halfRows = 50

var _ DraftStore = (*DBData)(nil)

func (d *DBData) AddDraft(ctx context.Context, userID int64, r DraftRow, now, expires time.Time, keep int) (bool, error) {
	added := false
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		n, err := tx.InsertBotDraft(ctx, db.InsertBotDraftParams{
			UserID: userID, Token: r.Token, HouseholdID: r.HouseholdID, Kind: r.Kind, Body: r.Body,
			CreatedAt: now, ExpiresAt: expires,
		})
		if err != nil || n == 0 {
			return err
		}
		added = true
		return tx.TrimBotDrafts(ctx, db.TrimBotDraftsParams{UserID: userID, Kind: r.Kind, Keep: int32(keep)})
	})
	return added && err == nil, err
}

func (d *DBData) Draft(ctx context.Context, userID, householdID, token int64, now time.Time) (DraftRow, bool, error) {
	r := DraftRow{HouseholdID: householdID, Token: token}
	found := false
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		row, err := tx.GetBotDraft(ctx, db.GetBotDraftParams{UserID: userID, Token: token, HouseholdID: householdID, Now: now})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		r.Kind, r.Body, found = row.Kind, row.Body, err == nil
		return err
	})
	return r, found && err == nil, err
}

func (d *DBData) SaveDraft(ctx context.Context, userID int64, r DraftRow, now time.Time) (bool, error) {
	var n int64
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		var err error
		n, err = tx.UpdateBotDraft(ctx, db.UpdateBotDraftParams{
			Body: r.Body, UserID: userID, Token: r.Token, HouseholdID: r.HouseholdID, Now: now,
		})
		return err
	})
	return n > 0 && err == nil, err
}

func (d *DBData) DropDraft(ctx context.Context, userID, token int64) error {
	return d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		return tx.DeleteBotDraft(ctx, db.DeleteBotDraftParams{UserID: userID, Token: token})
	})
}

func (d *DBData) HalfDrafts(ctx context.Context, userID, householdID int64, b storedBank, now time.Time) ([]DraftRow, error) {
	other := ledger.TypeIncome
	if b.Type == ledger.TypeIncome {
		other = ledger.TypeExpense
	}
	var out []DraftRow
	err := d.Store.WithUser(ctx, userID, func(tx *store.Tx) error {
		rows, err := tx.FindBotDraftHalves(ctx, db.FindBotDraftHalvesParams{
			UserID: userID, HouseholdID: householdID, Now: now, Type: other, AmountMinor: b.Amount, Currency: b.Currency, MaxRows: halfRows,
		})
		for _, r := range rows {
			out = append(out, DraftRow{HouseholdID: householdID, Token: r.Token, Kind: storedKinds[draftBank], Body: r.Body})
		}
		return err
	})
	return out, err
}

// PurgeDrafts deletes the drafts expired at now, at most purgeBatch of them,
// on the system path (the scheduler); it returns how many.
func PurgeDrafts(ctx context.Context, st *store.Store, now time.Time) (int64, error) {
	var n int64
	err := st.WithSystem(ctx, func(tx *store.Tx) error {
		var err error
		n, err = tx.PurgeBotDrafts(ctx, db.PurgeBotDraftsParams{Now: now, MaxRows: purgeBatch})
		return err
	})
	return n, err
}

// ── What is stored ──────────────────────────────────────────────────────────

// storedKinds are the kinds kept in bot_drafts, as its kind column names them.
var storedKinds = map[draftKind]string{draftBank: "bank", draftBatch: "bank_list"}

// storedBody is bot_drafts.body. Fields are only ever added (a row written
// before a deploy is read after it, and after a rollback); a change of
// meaning takes a new storedDraftVersion, and other versions are not read.
type storedBody struct {
	V int `json:"v"`
	storedBank
	Items   []storedItem `json:"items,omitempty"`
	Dropped int          `json:"dropped,omitempty"`
}

// storedBank is a bank message's draft (smartDraft's fields of draftBank).
type storedBank struct {
	Type              string     `json:"type,omitempty"`
	Amount            int64      `json:"amount,omitempty"`
	Currency          string     `json:"currency,omitempty"`
	OccurredAt        *time.Time `json:"occurredAt,omitempty"`
	Arrived           *time.Time `json:"arrived,omitempty"`
	Card              string     `json:"card,omitempty"`
	Merchant          string     `json:"merchant,omitempty"`
	AccountID         int64      `json:"accountId,omitempty"`
	CategoryID        int64      `json:"categoryId,omitempty"`
	Learned           bool       `json:"learned,omitempty"`
	CatFrom           string     `json:"catFrom,omitempty"`
	RuleTransfer      int64      `json:"ruleTransfer,omitempty"`
	Picked            bool       `json:"picked,omitempty"`
	BalanceAfter      *int64     `json:"balanceAfter,omitempty"`
	SuggestedTransfer bool       `json:"suggestedTransfer,omitempty"`
	Assumed           bool       `json:"assumed,omitempty"`
	Cashback          int64      `json:"cashback,omitempty"`
	CashbackAccountID int64      `json:"cashbackAccountId,omitempty"`
	PossibleDupID     int64      `json:"possibleDupId,omitempty"`
	ClientID          string     `json:"clientId,omitempty"`
	Other             int64      `json:"other,omitempty"`
	OtherBalance      *int64     `json:"otherBalance,omitempty"`
	MoveBy            string     `json:"moveBy,omitempty"`
}

// storedItem is one message of a list and what became of it.
type storedItem struct {
	storedBank
	Tx    int64 `json:"tx,omitempty"`
	Done  bool  `json:"done,omitempty"`
	MsgID int   `json:"msgId,omitempty"`
}

func bankBody(d smartDraft) storedBank {
	return storedBank{
		Type: d.typ, Amount: d.amount, Currency: d.currency, OccurredAt: d.occurredAt, Arrived: d.arrived,
		Card: d.card, Merchant: d.merchant, AccountID: d.accountID, CategoryID: d.categoryID,
		Learned: d.learned, CatFrom: d.catFrom, RuleTransfer: d.ruleTransfer, Picked: d.picked, BalanceAfter: d.balanceAfter, SuggestedTransfer: d.suggestedTransfer, Assumed: d.assumed,
		Cashback: d.cashback, CashbackAccountID: d.cashbackAccountID, PossibleDupID: d.possibleDupID, ClientID: d.clientID,
		Other: d.other, OtherBalance: d.otherBalance, MoveBy: d.moveBy,
	}
}

// draft is the bankBody's draft in household hh (no token: a list's item has none).
func (b storedBank) draft(hh int64) smartDraft {
	return smartDraft{
		kind: draftBank, hh: hh, typ: b.Type, amount: b.Amount, currency: b.Currency, occurredAt: b.OccurredAt, arrived: b.Arrived,
		card: b.Card, merchant: b.Merchant, accountID: b.AccountID, categoryID: b.CategoryID,
		learned: b.Learned, catFrom: b.CatFrom, ruleTransfer: b.RuleTransfer, picked: b.Picked, balanceAfter: b.BalanceAfter, suggestedTransfer: b.SuggestedTransfer, assumed: b.Assumed,
		cashback: b.Cashback, cashbackAccountID: b.CashbackAccountID, possibleDupID: b.PossibleDupID, clientID: b.ClientID,
		other: b.Other, otherBalance: b.OtherBalance, moveBy: b.MoveBy,
	}
}

// encodeDraft is d's row; d's kind is one of storedKinds.
func encodeDraft(d smartDraft) (DraftRow, error) {
	r := DraftRow{HouseholdID: d.hh, Token: d.token, Kind: storedKinds[d.kind]}
	b := storedBody{V: storedDraftVersion}
	switch d.kind {
	case draftBank:
		b.storedBank = bankBody(d)
	case draftBatch:
		b.Dropped = d.dropped
		b.Items = make([]storedItem, len(d.batch))
		for i, it := range d.batch {
			b.Items[i] = storedItem{storedBank: bankBody(it.draft), Tx: it.tx, Done: it.done, MsgID: it.msgID}
		}
	default:
		return r, fmt.Errorf("bot: a draft of kind %d is not stored", d.kind)
	}
	var err error
	r.Body, err = json.Marshal(b)
	return r, err
}

// decodeDraft reads a row back; false: another version wrote it (its buttons
// then say the draft is gone, as for an expired one).
func decodeDraft(r DraftRow) (smartDraft, bool, error) {
	var b storedBody
	if err := json.Unmarshal(r.Body, &b); err != nil {
		return smartDraft{}, false, errors.New("bot: unreadable stored draft") // never the body itself
	}
	if b.V != storedDraftVersion {
		return smartDraft{}, false, nil
	}
	var d smartDraft
	switch r.Kind {
	case storedKinds[draftBank]:
		d = b.storedBank.draft(r.HouseholdID)
	case storedKinds[draftBatch]:
		d = smartDraft{kind: draftBatch, hh: r.HouseholdID, dropped: b.Dropped, batch: make([]batchItem, len(b.Items))}
		for i, it := range b.Items {
			d.batch[i] = batchItem{draft: it.draft(r.HouseholdID), tx: it.Tx, done: it.Done, msgID: it.MsgID}
		}
	default:
		return smartDraft{}, false, nil
	}
	d.token = r.Token
	return d, true, nil
}

// ── Either sort ─────────────────────────────────────────────────────────────

// stores reports whether drafts of kind k go to bot_drafts.
func (c *Money) stores(k draftKind) bool { return c.Stored != nil && storedKinds[k] != "" }

// openDraftOf keeps d for the user (tg: their Telegram id) under a new token
// and returns it with the token; false when the memory store is full.
func (c *Money) openDraftOf(ctx context.Context, u BotUser, tg int64, d smartDraft) (smartDraft, bool, error) {
	if !c.stores(d.kind) {
		d, ok := c.Drafts.Open(tg, d)
		return d, ok, nil
	}
	keep := storedDraftsPerUser
	if isList(d.kind) {
		keep = storedListsPerUser
	}
	now := c.now()
	for range 10 { // a taken token: one in a million at worst
		d.token = storedTokenMin + mrand.Int64N(maxDraftToken-storedTokenMin)
		r, err := encodeDraft(d)
		if err != nil {
			return d, false, err
		}
		if ok, err := c.Stored.AddDraft(ctx, u.ID, r, now, now.Add(storedDraftTTL), keep); err != nil || ok {
			return d, ok, err
		}
	}
	return d, false, errors.New("bot: no free draft token")
}

// getDraft returns the user's open draft with this token in household hh.
func (c *Money) getDraft(ctx context.Context, u BotUser, tg, hh, token int64) (smartDraft, bool, error) {
	if c.Stored == nil || token < storedTokenMin {
		d, ok := c.Drafts.Get(tg, hh, token)
		return d, ok, nil
	}
	r, ok, err := c.Stored.Draft(ctx, u.ID, hh, token, c.now())
	if err != nil || !ok {
		return smartDraft{}, false, err
	}
	return decodeDraft(r)
}

// putDraft replaces the user's open draft with d's token (a correction);
// false when it is gone.
func (c *Money) putDraft(ctx context.Context, u BotUser, tg int64, d smartDraft) (bool, error) {
	if !c.stores(d.kind) {
		return c.Drafts.Put(tg, d), nil
	}
	r, err := encodeDraft(d)
	if err != nil {
		return false, err
	}
	return c.Stored.SaveDraft(ctx, u.ID, r, c.now())
}

// closeDraft forgets the user's draft.
func (c *Money) closeDraft(ctx context.Context, u BotUser, tg int64, d smartDraft) error {
	if !c.stores(d.kind) {
		c.Drafts.Close(tg, d.token)
		return nil
	}
	return c.Stored.DropDraft(ctx, u.ID, d.token)
}
