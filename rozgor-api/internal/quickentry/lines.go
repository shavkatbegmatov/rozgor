package quickentry

import (
	"errors"
	"strings"
	"unicode"
)

// MaxLines is the most lines of one message Lines reads as entries; the
// lines after them are only counted.
const MaxLines = 25

// Line is one line of a message that carries several entries.
type Line struct {
	// No is the line's number in the message (1-based, blank lines counted):
	// it names the line for good, whatever the other lines turn out to be.
	No int
	// Text is the line without its surrounding spaces (and '\r').
	Text string
	// Draft and Err are Parse(Text): Err != nil means the line is not an entry.
	Draft Draft
	Err   error
}

// Lines reads a message of several entries, one per line:
//
//	non 5000
//	sut 12000
//	kecha taksi 20000
//
// Blank lines and lines with neither a word nor a number ("—", "•••") are
// skipped. The first MaxLines other lines are parsed, each on its own (so
// each is held to MaxInputLen, not the message as a whole); the rest are
// only counted in dropped. ok reports that the message is such a list: at
// least two of the parsed lines have an amount. Otherwise the message is one
// entry whose lines belong together ("150 ming bozor\nnaqd") — for Parse to
// read as a whole, as before.
func Lines(text string) (lines []Line, dropped int, ok bool) {
	amounts := 0
	for i, raw := range strings.Split(text, "\n") {
		t := strings.TrimSpace(raw)
		if !hasLetterOrDigit(t) {
			continue
		}
		if len(lines) == MaxLines {
			dropped++
			continue
		}
		d, err := Parse(t)
		if errors.Is(err, ErrEmpty) {
			continue // no word or number Parse would read: nothing to show
		}
		if err == nil {
			amounts++
		}
		lines = append(lines, Line{No: i + 1, Text: t, Draft: d, Err: err})
	}
	return lines, dropped, amounts >= 2
}

func hasLetterOrDigit(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}
