package i18n

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"
)

// Uzbek Latin → Cyrillic (the official correspondence): oʻ→ў, gʻ→ғ, sh→ш,
// ch→ч, yo→ё, yu→ю, ya→я, ye→е, e→э at the start of a word (е elsewhere),
// ʼ→ъ, q→қ, h→ҳ, x→х, the rest letter by letter; ng is н+г. Digraphs take
// the case of their first letter (Sh, SH → Ш).
//
// Never changed: placeholders ({name}, {name|dat}, {{1:…}}), fmt verbs
// (%s, %[2]d, %%), HTML tags and entities, URLs and domains (anything with
// a dot inside a word), /commands, @usernames, code-like tokens (with _),
// words with letters Uzbek Latin does not use (c without h, w: Excel), and
// everything that is not a Latin letter (digits, emoji, Cyrillic).
// Exceptions (translit.json) fix loanwords the letter rules get wrong
// (sentabr → сентябрь, obyekt → объект) and keep acronyms (QR, SMS). Two
// loanword rules live only there, never in the letter rules: "ts" is "тс"
// (Internetsiz, tuzatsa) and becomes "ц" only for a listed stem (litsenziya
// → лицензия); a soft sign is written only in a listed word's own form
// (sentabr → сентябрь, parol → пароль), a word with a suffix has none
// (parolni → паролни, ноябргача).
//
// rozgor-web/src/i18n/translit.ts is the same algorithm; translit.json's
// vectors are checked against both.

//go:embed translit.json
var translitJSON []byte

type exceptionTable struct {
	words map[string]string // lowercase word → replacement (case adapted)
	exact map[string]string // word with capitals → replacement, case-sensitive
	stems []stem            // longest first
}

type stem struct{ from, to string }

var exceptions = loadExceptions()

func loadExceptions() exceptionTable {
	var file struct {
		Exceptions map[string]string `json:"exceptions"`
	}
	if err := json.Unmarshal(translitJSON, &file); err != nil {
		panic("i18n: translit.json: " + err.Error())
	}
	t := exceptionTable{words: map[string]string{}, exact: map[string]string{}}
	for k, v := range file.Exceptions {
		switch {
		case strings.HasSuffix(k, "*"):
			t.stems = append(t.stems, stem{strings.TrimSuffix(k, "*"), v})
		case k != strings.ToLower(k):
			t.exact[k] = v
		default:
			t.words[k] = v
		}
	}
	sort.Slice(t.stems, func(i, j int) bool { return len(t.stems[i].from) > len(t.stems[j].from) })
	return t
}

const (
	okina  = 'ʻ' // U+02BB, in oʻ and gʻ
	tutuq  = 'ʼ' // U+02BC, the tutuq belgisi
	hardSg = 'ъ'
)

var single = map[rune]rune{
	'a': 'а', 'b': 'б', 'd': 'д', 'e': 'е', 'f': 'ф', 'g': 'г', 'h': 'ҳ', 'i': 'и', 'j': 'ж',
	'k': 'к', 'l': 'л', 'm': 'м', 'n': 'н', 'o': 'о', 'p': 'п', 'q': 'қ', 'r': 'р', 's': 'с',
	't': 'т', 'u': 'у', 'v': 'в', 'x': 'х', 'y': 'й', 'z': 'з',
}

var yVowel = map[rune]rune{'a': 'я', 'o': 'ё', 'u': 'ю', 'e': 'е'}

// Translit converts Uzbek Latin text to Uzbek Cyrillic.
func Translit(s string) string {
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s) + len(s)/2)
	for i := 0; i < len(rs); {
		if n := protected(rs, i); n > 0 {
			b.WriteString(string(rs[i : i+n]))
			i += n
			continue
		}
		if isWordRune(rs[i]) {
			j := wordEnd(rs, i)
			b.WriteString(word(rs[i:j]))
			i = j
			continue
		}
		b.WriteRune(rs[i])
		i++
	}
	return b.String()
}

func isASCIILetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }
func isASCIIAlnum(r rune) bool  { return isASCIILetter(r) || r >= '0' && r <= '9' }
func isUpper(r rune) bool       { return r >= 'A' && r <= 'Z' }
func lower(r rune) rune {
	if isUpper(r) {
		return r + 'a' - 'A'
	}
	return r
}

func isWordRune(r rune) bool { return isASCIIAlnum(r) || r == '_' || r == okina || r == tutuq }

func at(rs []rune, i int) rune {
	if i >= 0 && i < len(rs) {
		return rs[i]
	}
	return 0
}

func hasPrefix(rs []rune, i int, p string) bool {
	for _, r := range p {
		if at(rs, i) != r {
			return false
		}
		i++
	}
	return true
}

// protected returns the length of a token at i that is copied unchanged.
func protected(rs []rune, i int) int {
	r, prev := rs[i], at(rs, i-1)
	switch r {
	case '{':
		closing := "}"
		if at(rs, i+1) == '{' {
			closing = "}}"
		}
		for j := i + 1; j < len(rs); j++ {
			if rs[j] == '\n' {
				return 0
			}
			if hasPrefix(rs, j, closing) {
				return j + len(closing) - i
			}
		}
	case '%':
		j := i + 1
		if at(rs, j) == '[' {
			k := j + 1
			for at(rs, k) >= '0' && at(rs, k) <= '9' {
				k++
			}
			if k == j+1 || at(rs, k) != ']' {
				return 0
			}
			j = k + 1
		}
		for strings.ContainsRune("-+#0", at(rs, j)) && at(rs, j) != 0 {
			j++
		}
		for at(rs, j) >= '0' && at(rs, j) <= '9' {
			j++
		}
		if at(rs, j) == '.' {
			j++
			for at(rs, j) >= '0' && at(rs, j) <= '9' {
				j++
			}
		}
		if c := at(rs, j); isASCIILetter(c) || c == '%' {
			return j + 1 - i
		}
	case '<':
		if n := at(rs, i+1); n == '/' || isASCIILetter(n) {
			for j := i + 1; j < len(rs) && rs[j] != '\n' && rs[j] != '<'; j++ {
				if rs[j] == '>' {
					return j + 1 - i
				}
			}
		}
	case '&':
		j := i + 1
		if at(rs, j) == '#' {
			j++
		}
		k := j
		for isASCIIAlnum(at(rs, k)) {
			k++
		}
		if k > j && at(rs, k) == ';' {
			return k + 1 - i
		}
	case '/', '@':
		// "/command" after a space or an opening mark; "@username" anywhere.
		next := at(rs, i+1)
		if r == '/' && (isWordRune(prev) || prev == '/' || !isASCIILetter(next)) || r == '@' && !(isASCIIAlnum(next) || next == '_') {
			return 0
		}
		j := i + 1
		for isASCIIAlnum(at(rs, j)) || at(rs, j) == '_' {
			j++
		}
		return j - i
	case 'h', 'w':
		if !isWordRune(prev) && (hasPrefix(rs, i, "http://") || hasPrefix(rs, i, "https://") || hasPrefix(rs, i, "www.")) {
			j := i
			for j < len(rs) && rs[j] != ' ' && rs[j] != '\n' && rs[j] != '\t' {
				j++
			}
			return j - i
		}
	}
	return 0
}

// wordEnd is the end of the word starting at i: word runes, and dots between
// ASCII letters or digits (a domain, a file name).
func wordEnd(rs []rune, i int) int {
	j := i
	for j < len(rs) {
		switch {
		case isWordRune(rs[j]):
			j++
		case rs[j] == '.' && isASCIIAlnum(at(rs, j-1)) && isASCIIAlnum(at(rs, j+1)):
			j++
		default:
			return j
		}
	}
	return j
}

// foreign: a dot or underscore (domain, code), or a letter Uzbek Latin does
// not use (c not starting ch, w).
func foreign(w []rune) bool {
	for k, r := range w {
		switch lower(r) {
		case '.', '_', 'w':
			return true
		case 'c':
			if lower(at(w, k+1)) != 'h' {
				return true
			}
		}
	}
	return false
}

func word(w []rune) string {
	s := string(w)
	if v, ok := exceptions.exact[s]; ok {
		return v
	}
	low := strings.ToLower(s)
	if v, ok := exceptions.words[low]; ok {
		if v == low {
			return s
		}
		return withCase(w, v)
	}
	if foreign(w) {
		return s
	}
	for _, st := range exceptions.stems {
		if strings.HasPrefix(low, st.from) {
			n := utf8.RuneCountInString(st.from)
			return withCase(w[:n], st.to) + letters(w[n:], false, allUpper(w))
		}
	}
	return letters(w, true, false)
}

func allUpper(w []rune) bool {
	letters := 0
	for _, r := range w {
		if isASCIILetter(r) {
			if !isUpper(r) {
				return false
			}
			letters++
		}
	}
	return letters > 1
}

// withCase gives replacement the case of src: UPPER, Title or as written.
func withCase(src []rune, replacement string) string {
	switch {
	case allUpper(src):
		return strings.ToUpper(replacement)
	case len(src) > 0 && isUpper(src[0]):
		r, size := utf8.DecodeRuneInString(replacement)
		return strings.ToUpper(string(r)) + replacement[size:]
	}
	return replacement
}

// letters transliterates a word letter by letter; start says whether w
// begins the word (e → э), upper forces capitals (the tail of an UPPER word).
func letters(w []rune, start, upper bool) string {
	var b strings.Builder
	for k := 0; k < len(w); {
		r := w[k]
		l, next := lower(r), lower(at(w, k+1))
		up := isUpper(r) || upper && isASCIILetter(r)
		var out rune
		n := 1
		switch {
		case (l == 'o' || l == 'g') && at(w, k+1) == okina:
			out, n = map[rune]rune{'o': 'ў', 'g': 'ғ'}[l], 2
		case l == 's' && next == 'h':
			out, n = 'ш', 2
		case l == 'c' && next == 'h':
			out, n = 'ч', 2
		case l == 'y' && yVowel[next] != 0 && !(next == 'o' && at(w, k+2) == okina):
			out, n = yVowel[next], 2
		case r == tutuq:
			out = hardSg
		case l == 'e' && k == 0 && start:
			out = 'э'
		default:
			if c, ok := single[l]; ok {
				out = c
			} else {
				out = r // digits, a stray ʻ
			}
		}
		if up {
			out = toUpperCyr(out)
		}
		b.WriteRune(out)
		k += n
	}
	return b.String()
}

func toUpperCyr(r rune) rune {
	if u := []rune(strings.ToUpper(string(r))); len(u) == 1 {
		return u[0]
	}
	return r
}
