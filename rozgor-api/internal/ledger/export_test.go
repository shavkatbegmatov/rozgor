package ledger

// Test hooks for the external ledger_test package.

// SetAfterSmartParse sets the hook run right after a draft's text is parsed.
func SetAfterSmartParse(f func()) { afterSmartParse = f }

// SetRaceHook sets the hook run before a transaction's header is written.
func SetRaceHook(f func(stage string)) { raceHook = f }
