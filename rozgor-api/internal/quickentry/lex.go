package quickentry

import (
	"unicode"
	"unicode/utf8"
)

type tokKind uint8

const (
	tNum  tokKind = iota + 1 // run of ASCII digits with internal . , : / separators
	tWord                    // run of letters (and apostrophes inside a word)
	tSym                     // one of + - $ € ₽ % # №
)

// Gap kinds: what separates a token from the previous one.
const (
	gapNone  byte = 0   // attached: "150ming", "100$"
	gapSpace byte = ' ' // whitespace only
	gapPunct byte = '.' // some other punctuation (possibly plus whitespace)
)

type token struct {
	kind       tokKind
	raw        string // original text
	start, end int    // byte offsets in the original text
	key        string // tWord: wordKey(raw); tNum: raw; tSym: the symbol
	gap        byte
	hasColon   bool // tNum containing ':' or '/' (time, date, fraction)
	leadSep    bool // tNum directly preceded by '.' or ',' (".5")
	cyr        bool // tWord containing Cyrillic letters
}

func isSym(r rune) bool {
	switch r {
	case '+', '-', '$', '€', '₽', '%', '#', '№':
		return true
	}
	return false
}

func isASCIIDigit(c byte) bool { return c >= '0' && c <= '9' }

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.Is(unicode.Mn, r) }

// lex splits text into number, word and symbol tokens, remembering offsets so
// the note can be rebuilt from the original text.
func lex(s string) []token {
	var toks []token
	gap := gapSpace
	i := 0
	for i < len(s) {
		r, w := utf8.DecodeRuneInString(s[i:])
		switch {
		case unicode.IsSpace(r):
			if gap == gapNone {
				gap = gapSpace
			}
			i += w

		case isASCIIDigit(s[i]):
			lead := i > 0 && (s[i-1] == '.' || s[i-1] == ',')
			j := i
			colon := false
			for j < len(s) {
				c := s[j]
				if isASCIIDigit(c) {
					j++
					continue
				}
				if (c == '.' || c == ',' || c == ':' || c == '/') && j+1 < len(s) && isASCIIDigit(s[j+1]) {
					if c == ':' || c == '/' {
						colon = true
					}
					j++
					continue
				}
				break
			}
			toks = append(toks, token{kind: tNum, raw: s[i:j], start: i, end: j, key: s[i:j], gap: gap, hasColon: colon, leadSep: lead})
			gap = gapNone
			i = j

		case isWordRune(r):
			j := i
			for j < len(s) {
				c, cw := utf8.DecodeRuneInString(s[j:])
				if isWordRune(c) || (isApostrophe(c) && j > i) {
					j += cw
					continue
				}
				break
			}
			// Dotted one-letter abbreviations such as "у.е." / "y.e.".
			if utf8.RuneCountInString(s[i:j]) == 1 && j+1 < len(s) && s[j] == '.' {
				c2, w2 := utf8.DecodeRuneInString(s[j+1:])
				if unicode.IsLetter(c2) {
					k := j + 1 + w2
					c3, _ := utf8.DecodeRuneInString(s[k:])
					if k >= len(s) || !unicode.IsLetter(c3) {
						j = k
						if j < len(s) && s[j] == '.' {
							j++
						}
					}
				}
			}
			raw := s[i:j]
			cyr := false
			for _, c := range raw {
				if unicode.Is(unicode.Cyrillic, c) {
					cyr = true
					break
				}
			}
			toks = append(toks, token{kind: tWord, raw: raw, start: i, end: j, key: wordKey(raw), gap: gap, cyr: cyr})
			gap = gapNone
			i = j

		case isSym(r):
			toks = append(toks, token{kind: tSym, raw: s[i : i+w], start: i, end: i + w, key: string(r), gap: gap})
			gap = gapNone
			i += w

		default:
			gap = gapPunct
			i += w
		}
	}
	return toks
}
