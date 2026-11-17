package ledger

// Test hooks for the external ledger_test package.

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

// SetRevealHook sets the hook run before a due secret is opened.
func SetRevealHook(f func(transactionID int64) error) { revealHook = f }
