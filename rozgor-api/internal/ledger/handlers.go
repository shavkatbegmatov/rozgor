package ledger

import (
	"errors"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// Handlers serves accounts, categories, transactions and the summary.
type Handlers struct {
	Service   *Service
	Deliverer DraftDeliverer
}

// Register mounts the routes; all of them require a session.
func (h *Handlers) Register(mux *http.ServeMux, require func(http.Handler) http.Handler) {
	const base = "/api/v1/households/{householdId}"
	route := func(pattern string, fn http.HandlerFunc) { mux.Handle(pattern, require(fn)) }
	route("GET "+base+"/accounts", h.listAccounts)
	route("POST "+base+"/accounts", h.createAccount)
	route("PATCH "+base+"/accounts/{accountId}", h.updateAccount)
	route("POST "+base+"/accounts/{accountId}/adjust", h.adjustAccount)
	route("GET "+base+"/categories", h.listCategories)
	route("POST "+base+"/categories", h.createCategory)
	route("PATCH "+base+"/categories/{categoryId}", h.updateCategory)
	route("GET "+base+"/transactions", h.listTransactions)
	route("POST "+base+"/transactions", h.createTransaction)
	route("GET "+base+"/transactions/{transactionId}", h.getTransaction)
	route("PATCH "+base+"/transactions/{transactionId}", h.updateTransaction)
	route("DELETE "+base+"/transactions/{transactionId}", h.deleteTransaction)
	route("PUT "+base+"/transactions/{transactionId}/balances/{accountId}", h.setTransactionBalance)
	route("GET "+base+"/summary", h.summary)
	// Tez yozish
	route("GET "+base+"/frequent-expenses", h.listFrequentExpenses)
	// 2-bosqich
	route("POST "+base+"/transactions/{transactionId}/confirm", h.confirmTransaction)
	route("GET "+base+"/counterparties", h.listCounterparties)
	route("POST "+base+"/counterparties", h.createCounterparty)
	route("PATCH "+base+"/counterparties/{counterpartyId}", h.updateCounterparty)
	route("GET "+base+"/debts", h.listDebts)
	route("POST "+base+"/debts", h.createDebt)
	route("GET "+base+"/debts/{debtId}", h.getDebt)
	route("PATCH "+base+"/debts/{debtId}", h.updateDebt)
	// 6-bosqich
	route("POST "+base+"/bank-messages/parse", h.parseBankMessage)
	route("POST "+base+"/bank-messages/parse-batch", h.parseBankMessagesBatch)
	route("POST "+base+"/bank-messages/parse-pdf", httpx.LargeBody(MaxPDFBodyBytes, h.parseBankPdf))
	route("POST "+base+"/bank-balances/parse", h.parseBankBalances)
	route("GET "+base+"/ingest-tokens", h.listIngestTokens)
	route("POST "+base+"/ingest-tokens", h.createIngestToken)
	route("DELETE "+base+"/ingest-tokens/{tokenId}", h.revokeIngestToken)
	route("POST "+base+"/receipts/parse", h.parseReceipt)
	// Chekdagi mahsulotlar
	route("POST "+base+"/receipts/fetch", h.fetchReceipt)
	route("GET "+base+"/transactions/{transactionId}/receipt-items", h.listReceiptItems)
	// Ekspert rejim
	route("POST "+base+"/transactions/batch", httpx.LargeBody(MaxBatchBodyBytes, h.applyTransactionBatch))
	route("GET "+base+"/accounts/{accountId}/statement", h.getAccountStatement)
	route("GET "+base+"/accounts/{accountId}/checkpoints", h.listAccountCheckpoints)
	route("POST "+base+"/accounts/{accountId}/checkpoints", h.createAccountCheckpoint)
	route("GET "+base+"/accounts/{accountId}/checkpoints/{checkpointId}", h.getAccountCheckpoint)
	route("PATCH "+base+"/accounts/{accountId}/checkpoints/{checkpointId}", h.updateAccountCheckpoint)
	route("DELETE "+base+"/accounts/{accountId}/checkpoints/{checkpointId}", h.deleteAccountCheckpoint)
	route("POST "+base+"/accounts/{accountId}/checkpoints/{checkpointId}/reconcile", h.reconcileAccountCheckpoint)
	route("DELETE "+base+"/accounts/{accountId}/checkpoints/{checkpointId}/reconcile", h.unreconcileAccountCheckpoint)
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	httpx.WriteError(w, r, access.HTTP(err))
}

// ids parses the household id and, optionally, a second path id.
func ids(r *http.Request, second string) (userID, householdID, id int64, err error) {
	userID = auth.PrincipalFrom(r.Context()).User.ID
	if householdID, err = access.PathID(r, "householdId"); err != nil {
		return
	}
	if second != "" {
		id, err = access.PathID(r, second)
	}
	return
}

func queryBool(q url.Values, name string, f access.Fields) bool {
	switch q.Get(name) {
	case "", "false":
		return false
	case "true":
		return true
	}
	f.Set(name, httpx.ReasonInvalid)
	return false
}

func queryTime(q url.Values, name string, f access.Fields) *time.Time {
	s := q.Get(name)
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		f.Set(name, httpx.ReasonInvalid)
		return nil
	}
	return &t
}

func queryInt(q url.Values, name string, f access.Fields) int64 {
	s := q.Get(name)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil || v <= 0 {
		f.Set(name, httpx.ReasonInvalid)
		return 0
	}
	return v
}

// ── Accounts ────────────────────────────────────────────────────────────────

func (h *Handlers) listAccounts(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	f := access.Fields{}
	inc := queryBool(r.URL.Query(), "includeArchived", f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.ListAccounts(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Account `json:"items"`
	}{items})
}

func (h *Handlers) createAccount(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Name                *string `json:"name"`
		Type                *string `json:"type"`
		Currency            *string `json:"currency"`
		OwnerMemberID       *int64  `json:"ownerMemberId"`
		CardLast4           *string `json:"cardLast4"`
		OpeningBalanceMinor int64   `json:"openingBalanceMinor"`
		AllowNegative       bool    `json:"allowNegative"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	if in.Name == nil {
		f.Set("name", httpx.ReasonRequired)
	}
	if in.Type == nil {
		f.Set("type", httpx.ReasonRequired)
	}
	if in.Currency != nil && *in.Currency == "" {
		f.Set("currency", httpx.ReasonInvalid)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	ac := AccountCreate{Name: *in.Name, Type: *in.Type, OwnerMemberID: in.OwnerMemberID, CardLast4: in.CardLast4, OpeningBalanceMinor: in.OpeningBalanceMinor, AllowNegative: in.AllowNegative}
	if in.Currency != nil {
		ac.Currency = *in.Currency
	}
	a, err := h.Service.CreateAccount(r.Context(), uid, hid, ac)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, a)
}

func (h *Handlers) updateAccount(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "accountId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Name          *string                `json:"name"`
		OwnerMemberID httpx.Optional[int64]  `json:"ownerMemberId"`
		CardLast4     httpx.Optional[string] `json:"cardLast4"`
		SortOrder     *int64                 `json:"sortOrder"`
		AllowNegative *bool                  `json:"allowNegative"`
		Archived      *bool                  `json:"archived"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Name == nil && !in.OwnerMemberID.Set && !in.CardLast4.Set && in.SortOrder == nil && in.AllowNegative == nil && in.Archived == nil {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	a, err := h.Service.UpdateAccount(r.Context(), uid, hid, id, AccountPatch{
		Name: in.Name, OwnerMemberID: in.OwnerMemberID, CardLast4: in.CardLast4, SortOrder: in.SortOrder, AllowNegative: in.AllowNegative, Archived: in.Archived,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (h *Handlers) adjustAccount(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "accountId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		ActualBalanceMinor *int64 `json:"actualBalanceMinor"`
		// The balance the client computed the difference from (nil: absent,
		// no check; 0 is a balance).
		ExpectedBalanceMinor *int64 `json:"expectedBalanceMinor"`
		Note                 string `json:"note"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.ActualBalanceMinor == nil {
		fail(w, r, access.Invalid("actualBalanceMinor", httpx.ReasonRequired))
		return
	}
	a, t, err := h.Service.AdjustAccountWith(r.Context(), uid, hid, id, *in.ActualBalanceMinor, in.Note,
		AdjustOptions{Expected: in.ExpectedBalanceMinor})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Account     Account      `json:"account"`
		Transaction *Transaction `json:"transaction"`
	}{a, t})
}

// ── Categories ──────────────────────────────────────────────────────────────

func (h *Handlers) listCategories(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	f := access.Fields{}
	inc := queryBool(r.URL.Query(), "includeArchived", f)
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.ListCategories(r.Context(), uid, hid, inc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Category `json:"items"`
	}{items})
}

func (h *Handlers) createCategory(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Kind     *string `json:"kind"`
		Name     *string `json:"name"`
		Icon     *string `json:"icon"`
		ParentID *int64  `json:"parentId"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	if in.Kind == nil {
		f.Set("kind", httpx.ReasonRequired)
	}
	if in.Name == nil {
		f.Set("name", httpx.ReasonRequired)
	}
	if in.Icon != nil && *in.Icon == "" {
		f.Set("icon", httpx.ReasonInvalid)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	cc := CategoryCreate{Kind: *in.Kind, Name: *in.Name, ParentID: in.ParentID}
	if in.Icon != nil {
		cc.Icon = *in.Icon
	}
	c, err := h.Service.CreateCategory(r.Context(), uid, hid, cc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (h *Handlers) updateCategory(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "categoryId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Name      *string               `json:"name"`
		Icon      *string               `json:"icon"`
		ParentID  httpx.Optional[int64] `json:"parentId"`
		SortOrder *int64                `json:"sortOrder"`
		Archived  *bool                 `json:"archived"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.Name == nil && in.Icon == nil && !in.ParentID.Set && in.SortOrder == nil && in.Archived == nil {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	c, err := h.Service.UpdateCategory(r.Context(), uid, hid, id, CategoryPatch{
		Name: in.Name, Icon: in.Icon, ParentID: in.ParentID, SortOrder: in.SortOrder, Archived: in.Archived,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// ── Transactions ────────────────────────────────────────────────────────────

func (h *Handlers) listTransactions(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	q := r.URL.Query()
	f := access.Fields{}
	flt := Filter{
		From: queryTime(q, "from", f), To: queryTime(q, "to", f), Type: q.Get("type"),
		AccountID: queryInt(q, "accountId", f), CategoryID: queryInt(q, "categoryId", f),
		MemberID: queryInt(q, "memberId", f), DebtID: queryInt(q, "debtId", f),
		AwaitingMe: queryBool(q, "awaitingMe", f), RejectedMine: queryBool(q, "rejectedMine", f),
		RelatedID: queryInt(q, "relatedId", f), Q: q.Get("q"), Cursor: q.Get("cursor"),
		UtilityServiceID: queryInt(q, "utilityServiceId", f), RecurringRuleID: queryInt(q, "recurringRuleId", f),
	}
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > MaxPageSize {
			f.Set("limit", access.ReasonOutOfRange)
		}
		flt.Limit = n
	}
	if len(flt.Cursor) > 200 {
		f.Set("cursor", httpx.ReasonInvalid)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	page, err := h.Service.ListTransactions(ShowOwnSecrets(r.Context()), uid, hid, flt)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// createBody is createTransaction's body, also a batch create's "transaction".
type createBody struct {
	Type              *string    `json:"type"`
	AmountMinor       *int64     `json:"amountMinor"`
	AccountID         *int64     `json:"accountId"`
	CategoryID        int64      `json:"categoryId"`
	ToAccountID       int64      `json:"toAccountId"`
	ToAmountMinor     *int64     `json:"toAmountMinor"`
	DebtID            int64      `json:"debtId"`
	InternalDebt      string     `json:"internalDebt"`
	FeeMinor          int64      `json:"feeMinor"`
	CashbackMinor     int64      `json:"cashbackMinor"`
	CashbackAccountID int64      `json:"cashbackAccountId"`
	Purpose           string     `json:"purpose"`
	OccurredAt        *time.Time `json:"occurredAt"`
	MemberID          *int64     `json:"memberId"`
	Note              string     `json:"note"`
	ClientID          string     `json:"clientId"`
	// 3-bosqich
	UtilityServiceID int64     `json:"utilityServiceId"`
	UtilityPeriod    *Period   `json:"utilityPeriod"`
	RecurringRuleID  int64     `json:"recurringRuleId"`
	RecurringDueOn   *jsonDate `json:"recurringDueOn"`
	// 6-bosqich
	ReceiptRef     string             `json:"receiptRef"`
	ReceiptItems   []ReceiptItemInput `json:"receiptItems"`
	RememberPhrase string             `json:"rememberPhrase"`
	// Sirli xarajat
	SecretUntil *jsonDate `json:"secretUntil"`
	// Qoldiq nazorati
	StatedBalanceMinor   *int64 `json:"statedBalanceMinor"`
	ToStatedBalanceMinor *int64 `json:"toStatedBalanceMinor"`
	StatedBalanceSource  string `json:"statedBalanceSource"`
	VerifyBalance        bool   `json:"verifyBalance"`
	ToVerifyBalance      bool   `json:"toVerifyBalance"`
}

// toNew checks what the body itself decides (the fields its type requires
// or refuses) and builds the service's input. An opening balance is taken
// only where opening says so (a batch create); an adjustment never.
func (in createBody) toNew(opening bool) (NewTransaction, error) {
	f := access.Fields{}
	if in.Type == nil {
		f.Set("type", httpx.ReasonRequired)
	} else if *in.Type == TypeAdjustment || (*in.Type == TypeOpening && !opening) {
		f.Set("type", access.ReasonNotAllowed)
	}
	if in.AmountMinor == nil {
		f.Set("amountMinor", httpx.ReasonRequired)
	}
	if in.AccountID == nil && (in.Type == nil || hasAccount(*in.Type)) {
		f.Set("accountId", httpx.ReasonRequired)
	}
	if in.AccountID != nil && in.Type != nil && !hasAccount(*in.Type) {
		f.Set("accountId", access.ReasonNotAllowed)
	}
	if err := f.Err(); err != nil {
		return NewTransaction{}, err
	}
	return NewTransaction{
		Type: *in.Type, AmountMinor: *in.AmountMinor, AccountID: deref(in.AccountID), CategoryID: in.CategoryID,
		ToAccountID: in.ToAccountID, ToAmountMinor: in.ToAmountMinor, DebtID: in.DebtID,
		InternalDebt: in.InternalDebt, FeeMinor: in.FeeMinor,
		CashbackMinor: in.CashbackMinor, CashbackAccountID: in.CashbackAccountID,
		Purpose: in.Purpose, OccurredAt: in.OccurredAt,
		MemberID: in.MemberID, Note: in.Note, ClientID: in.ClientID, Source: SourceApp,
		UtilityServiceID: in.UtilityServiceID, UtilityPeriod: in.UtilityPeriod.Ptr(),
		RecurringRuleID: in.RecurringRuleID, RecurringDueOn: in.RecurringDueOn.ptr(),
		ReceiptRef: in.ReceiptRef, ReceiptItems: in.ReceiptItems, RememberPhrase: in.RememberPhrase,
		SecretUntil:        in.SecretUntil.ptr(),
		StatedBalanceMinor: in.StatedBalanceMinor, ToStatedBalanceMinor: in.ToStatedBalanceMinor,
		StatedBalanceSource: in.StatedBalanceSource, VerifyBalance: in.VerifyBalance, ToVerifyBalance: in.ToVerifyBalance,
	}, nil
}

func (h *Handlers) createTransaction(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in createBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	nt, err := in.toNew(false)
	if err != nil {
		fail(w, r, err)
		return
	}
	t, created, err := h.Service.CreateTransaction(ShowOwnSecrets(r.Context()), uid, hid, nt)
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, t)
}

func (h *Handlers) getTransaction(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "transactionId")
	if err != nil {
		fail(w, r, err)
		return
	}
	t, err := h.Service.GetTransaction(ShowOwnSecrets(r.Context()), uid, hid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// patchBody is updateTransaction's body, also a batch update's "patch".
type patchBody struct {
	AmountMinor   *int64                 `json:"amountMinor"`
	AccountID     *int64                 `json:"accountId"`
	CategoryID    *int64                 `json:"categoryId"`
	ToAccountID   *int64                 `json:"toAccountId"`
	ToAmountMinor *int64                 `json:"toAmountMinor"`
	OccurredAt    *time.Time             `json:"occurredAt"`
	MemberID      *int64                 `json:"memberId"`
	Note          *string                `json:"note"`
	DebtID        *int64                 `json:"debtId"`
	InternalDebt  httpx.Optional[string] `json:"internalDebt"`
	Purpose       httpx.Optional[string] `json:"purpose"`
	// 3-bosqich
	UtilityServiceID httpx.Optional[int64] `json:"utilityServiceId"`
	UtilityPeriod    *Period               `json:"utilityPeriod"`
	// Sirli xarajat
	SecretUntil httpx.Optional[jsonDate] `json:"secretUntil"`
	// Qoldiq nazorati
	StatedBalanceMinor   httpx.Optional[int64] `json:"statedBalanceMinor"`
	ToStatedBalanceMinor httpx.Optional[int64] `json:"toStatedBalanceMinor"`
	StatedBalanceSource  string                `json:"statedBalanceSource"`
	BalanceVerified      *bool                 `json:"balanceVerified"`
	ToBalanceVerified    *bool                 `json:"toBalanceVerified"`
}

func (in patchBody) toPatch() TransactionPatch {
	return TransactionPatch{
		AmountMinor: in.AmountMinor, AccountID: in.AccountID, CategoryID: in.CategoryID,
		ToAccountID: in.ToAccountID, ToAmountMinor: in.ToAmountMinor, OccurredAt: in.OccurredAt,
		MemberID: in.MemberID, Note: in.Note, DebtID: in.DebtID, InternalDebt: in.InternalDebt, Purpose: in.Purpose,
		UtilityServiceID: in.UtilityServiceID, UtilityPeriod: in.UtilityPeriod.Ptr(),
		SecretUntil:        httpx.Optional[time.Time]{Set: in.SecretUntil.Set, Null: in.SecretUntil.Null, Value: in.SecretUntil.Value.Time},
		StatedBalanceMinor: in.StatedBalanceMinor, ToStatedBalanceMinor: in.ToStatedBalanceMinor,
		StatedBalanceSource: in.StatedBalanceSource, BalanceVerified: in.BalanceVerified, ToBalanceVerified: in.ToBalanceVerified,
	}
}

func (h *Handlers) updateTransaction(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "transactionId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in patchBody
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := in.toPatch()
	if p.Empty() {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	t, err := h.Service.UpdateTransaction(ShowOwnSecrets(r.Context()), uid, hid, id, p)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handlers) deleteTransaction(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "transactionId")
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.DeleteTransaction(r.Context(), uid, hid, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) setTransactionBalance(w http.ResponseWriter, r *http.Request) {
	uid, hid, txID, err := ids(r, "transactionId")
	if err != nil {
		fail(w, r, err)
		return
	}
	accountID, err := access.PathID(r, "accountId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		StatedBalanceMinor httpx.Optional[int64] `json:"statedBalanceMinor"`
		Source             string                `json:"source"`
		Verified           *bool                 `json:"verified"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if !in.StatedBalanceMinor.Set && in.Verified == nil {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	out, err := h.Service.SetTransactionBalance(ShowOwnSecrets(r.Context()), uid, hid, txID, accountID, BalanceSetInput{
		StatedBalanceMinor: in.StatedBalanceMinor,
		Source:             in.Source,
		Verified:           in.Verified,
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) listFrequentExpenses(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.FrequentExpenses(r.Context(), uid, hid)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []FrequentExpense `json:"items"`
	}{items})
}

// queryRange reads the required from and to query parameters.
func queryRange(q url.Values) (from, to time.Time, err error) {
	f := access.Fields{}
	fp, tp := queryTime(q, "from", f), queryTime(q, "to", f)
	if q.Get("from") == "" {
		f.Set("from", httpx.ReasonRequired)
	}
	if q.Get("to") == "" {
		f.Set("to", httpx.ReasonRequired)
	}
	if err := f.Err(); err != nil {
		return from, to, err
	}
	return *fp, *tp, nil
}

func (h *Handlers) summary(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	from, to, err := queryRange(r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	s, err := h.Service.Summary(r.Context(), uid, hid, from, to)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

// ── Ekspert rejim ───────────────────────────────────────────────────────────

// MaxBatchBodyBytes caps applyTransactionBatch's body instead of
// httpx.MaxBodyBytes. A create with every field at its longest, a note of
// MaxNoteRunes and a phrase of MaxPhraseRunes 4-byte characters is about
// 2.9 KB as UTF-8 JSON (what JSON.stringify writes): MaxBatchOperations of
// them are 1.4 MiB. A client that \u-escapes all non-ASCII text still fits
// with such notes in the Basic Multilingual Plane (1.9 MiB), not with notes
// full of emoji; receipt lines are not allowed in a batch.
const MaxBatchBodyBytes = 2 << 20

func (h *Handlers) getAccountStatement(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "accountId")
	if err != nil {
		fail(w, r, err)
		return
	}
	from, to, err := queryRange(r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	s, err := h.Service.Statement(r.Context(), uid, hid, id, from, to)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, s)
}

// checkpointIDs parses the path of one checkpoint.
func checkpointIDs(r *http.Request) (userID, householdID, accountID, id int64, err error) {
	if userID, householdID, accountID, err = ids(r, "accountId"); err != nil {
		return
	}
	id, err = access.PathID(r, "checkpointId")
	return
}

func (h *Handlers) listAccountCheckpoints(w http.ResponseWriter, r *http.Request) {
	uid, hid, acc, err := ids(r, "accountId")
	if err != nil {
		fail(w, r, err)
		return
	}
	items, err := h.Service.ListCheckpoints(r.Context(), uid, hid, acc)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Items []Checkpoint `json:"items"`
	}{items})
}

func (h *Handlers) createAccountCheckpoint(w http.ResponseWriter, r *http.Request) {
	uid, hid, acc, err := ids(r, "accountId")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		At           *time.Time `json:"at"`
		BalanceMinor *int64     `json:"balanceMinor"`
		Note         string     `json:"note"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	f := access.Fields{}
	if in.At == nil {
		f.Set("at", httpx.ReasonRequired)
	}
	if in.BalanceMinor == nil {
		f.Set("balanceMinor", httpx.ReasonRequired)
	}
	if err := f.Err(); err != nil {
		fail(w, r, err)
		return
	}
	c, err := h.Service.CreateCheckpoint(r.Context(), uid, hid, acc, CheckpointInput{At: *in.At, BalanceMinor: *in.BalanceMinor, Note: in.Note})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (h *Handlers) getAccountCheckpoint(w http.ResponseWriter, r *http.Request) {
	uid, hid, acc, id, err := checkpointIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	c, err := h.Service.GetCheckpoint(r.Context(), uid, hid, acc, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handlers) updateAccountCheckpoint(w http.ResponseWriter, r *http.Request) {
	uid, hid, acc, id, err := checkpointIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		At           *time.Time `json:"at"`
		BalanceMinor *int64     `json:"balanceMinor"`
		Note         *string    `json:"note"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.At == nil && in.BalanceMinor == nil && in.Note == nil {
		fail(w, r, access.Invalid("body", httpx.ReasonRequired))
		return
	}
	c, err := h.Service.UpdateCheckpoint(r.Context(), uid, hid, acc, id, CheckpointPatch{At: in.At, BalanceMinor: in.BalanceMinor, Note: in.Note})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handlers) deleteAccountCheckpoint(w http.ResponseWriter, r *http.Request) {
	uid, hid, acc, id, err := checkpointIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	if err := h.Service.DeleteCheckpoint(r.Context(), uid, hid, acc, id); err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) reconcileAccountCheckpoint(w http.ResponseWriter, r *http.Request) {
	uid, hid, acc, id, err := checkpointIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	c, err := h.Service.ReconcileCheckpoint(r.Context(), uid, hid, acc, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handlers) unreconcileAccountCheckpoint(w http.ResponseWriter, r *http.Request) {
	uid, hid, acc, id, err := checkpointIDs(r)
	if err != nil {
		fail(w, r, err)
		return
	}
	c, err := h.Service.UnreconcileCheckpoint(r.Context(), uid, hid, acc, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// batchOpBody is one element of applyTransactionBatch's operations.
type batchOpBody struct {
	Op                string      `json:"op"`
	ID                *int64      `json:"id"`
	ExpectedUpdatedAt *time.Time  `json:"expectedUpdatedAt"`
	Transaction       *createBody `json:"transaction"`
	Patch             *patchBody  `json:"patch"`
}

// op builds the service's operation. A create body that its own endpoint
// would refuse travels as the operation's Invalid error: the service checks
// the caller's role first and reports operations in list order.
func (b batchOpBody) op() BatchOp {
	op := BatchOp{Op: b.Op, ID: b.ID, ExpectedUpdatedAt: b.ExpectedUpdatedAt}
	if b.Transaction != nil {
		in, err := b.Transaction.toNew(true)
		if err != nil {
			// Kept for the batch's own check, which comes first.
			in.ReceiptRef, in.ReceiptItems = b.Transaction.ReceiptRef, b.Transaction.ReceiptItems
		}
		op.Create, op.Invalid = &in, err
	}
	if b.Patch != nil {
		p := b.Patch.toPatch()
		op.Patch = &p
	}
	return op
}

func (h *Handlers) applyTransactionBatch(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		Operations []batchOpBody `json:"operations"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var ops []BatchOp // nil when operations is absent: "required"
	if in.Operations != nil {
		ops = make([]BatchOp, len(in.Operations))
		for i, b := range in.Operations {
			ops[i] = b.op()
		}
	}
	results, err := h.Service.ApplyBatch(ShowOwnSecrets(r.Context()), uid, hid, ops)
	if err != nil {
		batchFail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, struct {
		Results []BatchResult `json:"results"`
	}{results})
}

// batchFail answers a failed batch. A failing operation gets the answer its
// own endpoint would give, with details.index (its position) and, for an
// update or delete, details.transactionId added.
func batchFail(w http.ResponseWriter, r *http.Request, err error) {
	var e *httpx.Error
	switch {
	case errors.Is(err, ErrTransactionChanged):
		e = httpx.E(http.StatusConflict, httpx.CodeTransactionChanged)
	case !errors.As(access.HTTP(err), &e) || e.Status >= http.StatusInternalServerError:
		fail(w, r, err)
		return
	}
	var oe *OpError
	if errors.As(err, &oe) {
		// A copy: the error found may be a value other code shares.
		c := *e
		c.Details = maps.Clone(e.Details)
		if c.Details == nil {
			c.Details = map[string]any{}
		}
		c.Details["index"] = oe.Index
		if oe.TransactionID != 0 {
			c.Details["transactionId"] = oe.TransactionID
		}
		e = &c
	}
	httpx.WriteError(w, r, e)
}
