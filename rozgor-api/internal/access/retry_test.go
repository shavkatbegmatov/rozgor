package access

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// A deadlock or serialization failure, however wrapped, is the retryable 409;
// every other error passes unchanged.
func TestRetryIfAborted(t *testing.T) {
	ctx := context.Background()
	for _, code := range []string{"40P01", "40001"} {
		for _, err := range []error{&pgconn.PgError{Code: code}, fmt.Errorf("remove: %w", &pgconn.PgError{Code: code})} {
			got := RetryIfAborted(ctx, err, "test")
			var ce *ConflictError
			if !Aborted(err) || !errors.As(got, &ce) || ce.Reason != ReasonRetry {
				t.Fatalf("%v: %v", err, got)
			}
			var he *httpx.Error
			if !errors.As(HTTP(got), &he) || he.Status != http.StatusConflict || he.Code != httpx.CodeConflict || he.Details["reason"] != ReasonRetry {
				t.Fatalf("%v: HTTP %+v", err, he)
			}
		}
	}
	for _, err := range []error{nil, ErrNotFound, &pgconn.PgError{Code: "55P03"}, &pgconn.PgError{Code: "23505"}} {
		if Aborted(err) || RetryIfAborted(ctx, err, "test") != err {
			t.Fatalf("%v changed", err)
		}
	}
}
