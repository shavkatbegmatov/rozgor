package ledger

import (
	"testing"
	"time"
)

func int64Ptr(v int64) *int64        { return &v }
func strPtr(v string) *string        { return &v }
func timePtr(v time.Time) *time.Time { return &v }

func TestDeriveAccountBalance(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	by := int64(42)

	tests := []struct {
		name      string
		ledgerBal int64
		stored    *storedTxBalance
		cpMark    *ReconciledMark
		wantStat  string
		wantDiff  *int64
		wantVia   *string
	}{
		{
			name:      "auto_only",
			ledgerBal: 500_000,
			wantStat:  BalanceStatusAuto,
			wantDiff:  nil,
			wantVia:   nil,
		},
		{
			name:      "matched_manual",
			ledgerBal: 500_000,
			stored: &storedTxBalance{
				StatedBalanceMinor: int64Ptr(500_000),
				StatedSource:       strPtr(BalanceSourceManual),
			},
			wantStat: BalanceStatusMatched,
			wantDiff: int64Ptr(0),
			wantVia:  nil,
		},
		{
			name:      "mismatch_bank",
			ledgerBal: 500_000,
			stored: &storedTxBalance{
				StatedBalanceMinor: int64Ptr(475_000),
				StatedSource:       strPtr(BalanceSourceBank),
			},
			wantStat: BalanceStatusMismatch,
			wantDiff: int64Ptr(-25_000),
			wantVia:  nil,
		},
		{
			name:      "verified_via_row_no_stated",
			ledgerBal: 500_000,
			stored: &storedTxBalance{
				VerifiedAt:           timePtr(now),
				VerifiedBy:           &by,
				VerifiedBalanceMinor: int64Ptr(500_000),
			},
			wantStat: BalanceStatusVerified,
			wantDiff: nil,
			wantVia:  strPtr(BalanceVerifiedViaRow),
		},
		{
			name:      "verified_via_row_with_matching_stated",
			ledgerBal: 500_000,
			stored: &storedTxBalance{
				StatedBalanceMinor:   int64Ptr(500_000),
				StatedSource:         strPtr(BalanceSourceBank),
				VerifiedAt:           timePtr(now),
				VerifiedBy:           &by,
				VerifiedBalanceMinor: int64Ptr(500_000),
			},
			wantStat: BalanceStatusVerified,
			wantDiff: int64Ptr(0),
			wantVia:  strPtr(BalanceVerifiedViaRow),
		},
		{
			name:      "verified_via_checkpoint_ok",
			ledgerBal: 500_000,
			cpMark:    &ReconciledMark{AccountID: 1, CheckpointID: 9, State: MarkOK},
			wantStat:  BalanceStatusVerified,
			wantDiff:  nil,
			wantVia:   strPtr(BalanceVerifiedViaCheckpoint),
		},
		{
			name:      "verified_via_both",
			ledgerBal: 500_000,
			stored: &storedTxBalance{
				StatedBalanceMinor:   int64Ptr(500_000),
				StatedSource:         strPtr(BalanceSourceManual),
				VerifiedAt:           timePtr(now),
				VerifiedBy:           &by,
				VerifiedBalanceMinor: int64Ptr(500_000),
			},
			cpMark:   &ReconciledMark{AccountID: 1, CheckpointID: 9, State: MarkOK},
			wantStat: BalanceStatusVerified,
			wantDiff: int64Ptr(0),
			wantVia:  strPtr(BalanceVerifiedViaBoth),
		},
		{
			name:      "mismatch_beats_checkpoint_ok",
			ledgerBal: 500_000,
			stored: &storedTxBalance{
				StatedBalanceMinor: int64Ptr(510_000),
				StatedSource:       strPtr(BalanceSourceManual),
			},
			cpMark:   &ReconciledMark{AccountID: 1, CheckpointID: 9, State: MarkOK},
			wantStat: BalanceStatusMismatch,
			wantDiff: int64Ptr(10_000),
			wantVia:  strPtr(BalanceVerifiedViaCheckpoint),
		},
		{
			name:      "broken_row_verified_earlier_shifted",
			ledgerBal: 480_000,
			stored: &storedTxBalance{
				VerifiedAt:           timePtr(now),
				VerifiedBy:           &by,
				VerifiedBalanceMinor: int64Ptr(500_000),
			},
			wantStat: BalanceStatusBroken,
			wantDiff: int64Ptr(20_000),
			wantVia:  strPtr(BalanceVerifiedViaRow),
		},
		{
			name:      "broken_beats_mismatch",
			ledgerBal: 480_000,
			stored: &storedTxBalance{
				StatedBalanceMinor:   int64Ptr(490_000),
				StatedSource:         strPtr(BalanceSourceBank),
				VerifiedAt:           timePtr(now),
				VerifiedBy:           &by,
				VerifiedBalanceMinor: int64Ptr(500_000),
			},
			wantStat: BalanceStatusBroken,
			wantDiff: int64Ptr(10_000), // stated - ledger when stated is present
			wantVia:  strPtr(BalanceVerifiedViaRow),
		},
		{
			name:      "broken_checkpoint_moved",
			ledgerBal: 500_000,
			cpMark:    &ReconciledMark{AccountID: 1, CheckpointID: 9, State: MarkMoved},
			wantStat:  BalanceStatusBroken,
			wantDiff:  nil,
			wantVia:   strPtr(BalanceVerifiedViaCheckpoint),
		},
		{
			name:      "broken_checkpoint_changed_both_via",
			ledgerBal: 500_000,
			stored: &storedTxBalance{
				VerifiedAt:           timePtr(now),
				VerifiedBy:           &by,
				VerifiedBalanceMinor: int64Ptr(500_000),
			},
			cpMark:   &ReconciledMark{AccountID: 1, CheckpointID: 9, State: MarkChanged},
			wantStat: BalanceStatusBroken,
			wantDiff: nil,
			wantVia:  strPtr(BalanceVerifiedViaBoth),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := deriveAccountBalance(7, "UZS", tc.ledgerBal, tc.stored, tc.cpMark)
			if got.AccountID != 7 || got.Currency != "UZS" || got.BalanceAfterMinor != tc.ledgerBal {
				t.Fatalf("basic fields mismatch: %+v", got)
			}
			if got.Status != tc.wantStat {
				t.Fatalf("status = %q, want %q", got.Status, tc.wantStat)
			}
			if (got.DiffMinor == nil) != (tc.wantDiff == nil) || (got.DiffMinor != nil && *got.DiffMinor != *tc.wantDiff) {
				t.Fatalf("diffMinor = %v, want %v", got.DiffMinor, tc.wantDiff)
			}
			if (got.VerifiedVia == nil) != (tc.wantVia == nil) || (got.VerifiedVia != nil && *got.VerifiedVia != *tc.wantVia) {
				t.Fatalf("verifiedVia = %v, want %v", got.VerifiedVia, tc.wantVia)
			}
		})
	}
}
