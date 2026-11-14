package quickentry

import (
	"strings"
	"unicode"
)

// cyrToLat maps lowercase Cyrillic letters (Russian and Uzbek) to the Uzbek
// Latin alphabet with apostrophes dropped. Cyrillic 'е' is handled separately
// because it becomes "ye" at the start of a word and after a vowel.
var cyrToLat = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "yo",
	'ж': "j", 'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m",
	'н': "n", 'о': "o", 'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u",
	'ф': "f", 'х': "x", 'ц': "ts", 'ч': "ch", 'ш': "sh", 'щ': "sh", 'ъ': "",
	'ы': "i", 'ь': "", 'э': "e", 'ю': "yu", 'я': "ya",
	'ў': "o", 'қ': "q", 'ғ': "g", 'ҳ': "h",
}

// latFold folds Latin letters with diacritics that people use instead of the
// Uzbek apostrophe letters (ŏ, ğ, ş, ç from Turkish keyboards and similar).
var latFold = map[rune]string{
	'ō': "o", 'ŏ': "o", 'ö': "o", 'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o",
	'ğ': "g", 'ǧ': "g", 'ĝ': "g", 'ġ': "g",
	'ş': "sh", 'ș': "sh", 'ç': "ch", 'ı': "i",
	'ü': "u", 'ú': "u", 'ù': "u", 'û': "u",
	'é': "e", 'è': "e", 'ê': "e", 'ë': "e",
	'á': "a", 'à': "a", 'â': "a", 'ä': "a",
	'í': "i", 'ì': "i", 'î': "i", 'ï': "i", 'ñ': "n",
}

func isCyrVowel(r rune) bool {
	switch r {
	case 'а', 'е', 'ё', 'и', 'о', 'у', 'ы', 'э', 'ю', 'я', 'ў':
		return true
	}
	return false
}

// isApostrophe reports whether r is one of the many characters people type for
// the Uzbek oʻ/gʻ modifier or the tutuq belgisi.
func isApostrophe(r rune) bool {
	switch r {
	case '\'', '`', 'ʻ', 'ʼ', '’', '‘', '´', '′', 'ʹ', 'ʽ':
		return true
	}
	return false
}

// Normalize returns the canonical comparable form of a word or phrase:
//
//   - lower-cased;
//   - every apostrophe variant (', `, ʻ, ʼ, ’, ‘ …) removed, so "go'sht",
//     "goʻsht", "go`sht" and "gosht" are equal;
//   - Cyrillic (Uzbek and Russian) transliterated to Uzbek Latin without
//     apostrophes, so "гўшт" equals "go'sht" and "такси" equals "taksi"
//     (ў→o, ғ→g, қ→q, ҳ→h, х→x, ц→ts, щ→sh, ы→i, ъ/ь dropped, е→ye at the
//     start of a word or after a vowel);
//   - Latin diacritics used as substitutes (ŏ, ğ, ş, ç …) folded;
//   - combining marks dropped, anything that is not a letter or digit turned
//     into a separator, separators collapsed to single spaces, trimmed.
//
// Normalize is total, deterministic and idempotent:
// Normalize(Normalize(s)) == Normalize(s). The bot stores taught phrases in
// this form, so changing it requires a data migration.
func Normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	pendingSpace := false
	prevLetter := false // previous source rune that produced output was a letter
	prevVowel := false  // ... and was a Cyrillic vowel or a hard/soft sign
	for _, r := range s {
		r = unicode.ToLower(r)
		if isApostrophe(r) {
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		var out string
		if t, ok := cyrToLat[r]; ok {
			out = t
			if r == 'е' && (!prevLetter || prevVowel) {
				out = "ye"
			}
			prevLetter = true
			prevVowel = isCyrVowel(r) || r == 'ъ' || r == 'ь'
			if out == "" {
				continue
			}
		} else if t, ok := latFold[r]; ok {
			out = t
			prevLetter, prevVowel = true, false
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = string(r)
			prevLetter, prevVowel = unicode.IsLetter(r), false
		} else {
			pendingSpace = true
			prevLetter, prevVowel = false, false
			continue
		}
		if pendingSpace && b.Len() > 0 {
			b.WriteByte(' ')
		}
		pendingSpace = false
		b.WriteString(out)
	}
	return b.String()
}

// wordKey is the lookup key of a single lexed word: its normalized form with
// any internal separators removed ("у.е." -> "ue").
func wordKey(raw string) string {
	return strings.ReplaceAll(Normalize(raw), " ", "")
}
