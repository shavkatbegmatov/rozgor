package httpx

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// HasControl reports whether s contains a control character (NUL, other C0/C1
// controls, DEL) or invalid UTF-8. Such input is rejected with 422 rather than
// reaching PostgreSQL, which refuses NUL in text with an error (a 500).
func HasControl(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// StripControl removes control characters and invalid UTF-8; used for
// identity data that comes signed from Telegram, which we store rather than reject.
func StripControl(s string) string {
	if !HasControl(s) {
		return s
	}
	s = strings.ToValidUTF8(s, "")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
