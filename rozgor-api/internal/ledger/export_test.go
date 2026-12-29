package ledger

import (
	"context"
	"time"
)

// Test hooks for the external ledger_test package.

// SetBatchTimeouts sets a batch's deadline and lock timeout (0: the default,
// BatchTimeout and BatchLockTimeout).
func SetBatchTimeouts(total, lock time.Duration) {
	if total <= 0 {
		total = BatchTimeout
	}
	if lock <= 0 {
		lock = BatchLockTimeout
	}
	batchTimeout, batchLockTimeout = total, lock
}

// SetBatchHook sets the hook run with a batch's context right before the
// check that keeps a batch past its deadline from committing (nil: none).
func SetBatchHook(f func(ctx context.Context)) { batchHook = f }

// SetAfterSmartParse sets the hook run right after a draft's text is parsed.
func SetAfterSmartParse(f func()) { afterSmartParse = f }

// SetRaceHook sets the hook run before a transaction's header is written.
func SetRaceHook(f func(stage string)) { raceHook = f }

// SetRevealBatch sets how many due secrets one RevealSecrets run takes (0: the default).
func SetRevealBatch(n int) {
	if n <= 0 {
		n = 200
	}
	revealBatch = n
}

// SetReconcileCap sets how many transactions one reconciliation marks at
// most (0: the default, MaxReconcileTransactions).
func SetReconcileCap(n int) {
	if n <= 0 {
		n = MaxReconcileTransactions
	}
	reconcileCap = n
}

// SetRevealHook sets the hook run before a due secret is opened.
func SetRevealHook(f func(transactionID int64) error) { revealHook = f }

// NoteKey is the key of a bank message's merchant and of a rule's text.
var NoteKey = noteKey
