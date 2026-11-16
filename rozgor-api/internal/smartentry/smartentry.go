// Package smartentry reads transaction drafts from text the user pastes or
// scans (6-bosqich, "aqlli kiritish"):
//
//   - ParseBank: a bank card notification, as an SMS or a bank bot's message
//     forwarded to us (Uzcard, Humo and similar);
//   - ParseReceipt: the QR code of a fiscal receipt (an ofd.soliq.uz link);
//   - ParseReceiptPayment: the tax system's answer about that receipt (its
//     total and lines), fetched by internal/receiptfetch on the user's request.
//
// Everything here is a pure function: no database, no network, no logging,
// and the input is never stored. A draft is only a suggestion the user
// reviews before anything is recorded.
//
// UNVERIFIED FORMATS. Uzbek banks do not publish the format of their
// notifications, and neither this package nor its tests have been checked
// against real messages or real receipts: the table tests use realistic but
// invented samples. The parser is therefore data-driven and deliberately
// tolerant in what it recognises (bank_tables.go), but strict about
// ambiguity: when the amount or the direction is not clear it reports the
// message as unrecognised instead of guessing, and the user enters the
// transaction by hand. Supporting a new real sample should be one row in a
// table of bank_tables.go plus one case in bank_test.go.
//
// The receipt link (https://ofd.soliq.uz/check or /epi with t, r, c, s) was
// first assumed to carry the sum in s; the vendor's integration
// documentation shows s is the FISCAL SIGN, so the QR code has no amount at
// all and the user enters it. This reading follows that documentation and
// its example links; it has still not been checked against a physical
// receipt.
//
// Money is int64 minor units (tiyin, cents) throughout; no floats.
package smartentry

// MaxAmountMinor bounds every amount a draft may carry: 10^13 minor units,
// the ledger's bound for one transaction (100 billion soʻm).
const MaxAmountMinor int64 = 10_000_000_000_000

// MaxBalanceMinor bounds a balance read from a message (the ledger's bound
// for an account balance); a larger one is ignored.
const MaxBalanceMinor int64 = 9_000_000_000_000_000

// Directions of a bank draft (the ledger's transaction types).
const (
	Expense = "expense"
	Income  = "income"
)

// MaxMerchantRunes bounds the merchant (or counterpart) name of a draft.
const MaxMerchantRunes = 80
