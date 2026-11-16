package httpx

import (
	"errors"
	"log/slog"
	"net/http"
)

// Error codes of the API contract (components.schemas.Error.code).
const (
	CodeBadRequest            = "bad_request"
	CodeUnauthorized          = "unauthorized"
	CodeForbidden             = "forbidden"
	CodeUserBlocked           = "user_blocked"
	CodeNotFound              = "not_found"
	CodeConflict              = "conflict"
	CodeHouseholdLimit        = "household_limit"
	CodeValidationFailed      = "validation_failed"
	CodeRateLimited           = "rate_limited"
	CodeInvalidInitData       = "invalid_init_data"
	CodeTelegramNotConfigured = "telegram_not_configured"
	CodeInternal              = "internal"
	CodeLastOwner             = "last_owner"
	CodeCurrencyMismatch      = "currency_mismatch"
	CodeArchived              = "archived"
	CodeLimitReached          = "limit_reached"
	CodeDuplicateReceipt      = "duplicate_receipt" // 6-bosqich
	// Chekdagi mahsulotlar: fetchReceipt is off (503) or got no usable answer (502).
	CodeReceiptFetchDisabled = "receipt_fetch_disabled"
	CodeReceiptFetchFailed   = "receipt_fetch_failed"
)

// Error is an API error that maps directly onto the contract's error body.
type Error struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
	Err     error // optional cause, logged but never sent
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Err.Error()
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

// E builds an Error with the default (Uzbek) message for code.
func E(status int, code string) *Error {
	return &Error{Status: status, Code: code, Message: Message(code)}
}

// Common errors.
func BadRequest() *Error      { return E(http.StatusBadRequest, CodeBadRequest) }
func Unauthorized() *Error    { return E(http.StatusUnauthorized, CodeUnauthorized) }
func Forbidden() *Error       { return E(http.StatusForbidden, CodeForbidden) }
func NotFound() *Error        { return E(http.StatusNotFound, CodeNotFound) }
func UserBlocked() *Error     { return E(http.StatusForbidden, CodeUserBlocked) }
func TooManyRequests() *Error { return E(http.StatusTooManyRequests, CodeRateLimited) }
func TelegramNotConfigured() *Error {
	return E(http.StatusServiceUnavailable, CodeTelegramNotConfigured)
}

// Validation builds a 422 validation_failed error with per-field reasons.
func Validation(fields map[string]string) *Error {
	e := E(http.StatusUnprocessableEntity, CodeValidationFailed)
	f := make(map[string]any, len(fields))
	for k, v := range fields {
		f[k] = v
	}
	e.Details = map[string]any{"fields": f}
	return e
}

type errorBody struct {
	Error errorPayload `json:"error"`
}

type errorPayload struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// WriteError writes err in the contract format. Anything that is not an
// *Error is logged and reported as 500 internal.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var ae *Error
	if !errors.As(err, &ae) {
		slog.ErrorContext(r.Context(), "request failed", "error", err, "request_id", RequestID(r.Context()))
		ae = E(http.StatusInternalServerError, CodeInternal)
	} else if ae.Status >= 500 && ae.Err != nil {
		slog.ErrorContext(r.Context(), "request failed", "error", ae.Err, "request_id", RequestID(r.Context()))
	}
	msg := ae.Message
	if msg == "" {
		msg = Message(ae.Code)
	}
	WriteJSON(w, ae.Status, errorBody{Error: errorPayload{Code: ae.Code, Message: msg, Details: ae.Details}})
}
