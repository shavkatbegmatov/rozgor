// Package i18n holds what the bot and the exports share about languages:
// the locales, the Uzbek Latin → Cyrillic transliteration that generates
// "uz-Cyrl" from "uz", Russian plural forms and locale-aware date pieces.
//
// Texts are written in "uz" (Latin) and "ru"; "uz-Cyrl" is never stored: it
// is generated from "uz" (Translit) the first time a text is needed. The web
// app (rozgor-web/src/i18n) implements the same rules; both test suites read
// translit.json, so the two implementations cannot drift.
package i18n

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// Locales. users.locale allows exactly these (0001_init.sql).
const (
	UZ      = "uz"
	UZCyrl  = "uz-Cyrl"
	RU      = "ru"
	Default = UZ
)

// Locales lists the supported locales in display order.
var Locales = []string{UZ, UZCyrl, RU}

// Valid reports whether l is a supported locale.
func Valid(l string) bool { return l == UZ || l == UZCyrl || l == RU }

// Normalize returns l when it is supported, else Default.
func Normalize(l string) string {
	if Valid(l) {
		return l
	}
	return Default
}

// FromTelegram maps a Telegram language_code ("ru", "ru-RU", "uz", "en") to
// a locale: Russian for Russian, Uzbek (Latin) for everything else.
func FromTelegram(code string) string {
	if code == "ru" || strings.HasPrefix(code, "ru-") {
		return RU
	}
	return UZ
}

var cyrlCache sync.Map // uz source text → its uz-Cyrl transliteration

// Cyrl is Translit with a cache: catalog texts are few and repeat.
func Cyrl(s string) string {
	if v, ok := cyrlCache.Load(s); ok {
		return v.(string)
	}
	out := Translit(s)
	cyrlCache.Store(s, out)
	return out
}

// Lookup finds key in a catalog keyed by locale then key: the locale's own
// text, else for uz-Cyrl the transliterated uz text, else the uz text.
// ok is false when not even uz has the key.
func Lookup(catalog map[string]map[string]string, locale, key string) (string, bool) {
	if s, ok := catalog[locale][key]; ok {
		return s, true
	}
	s, ok := catalog[UZ][key]
	if ok && locale == UZCyrl {
		s = Cyrl(s)
	}
	return s, ok
}

// PluralRu is the index of the Russian plural form of n: 0 (one: 1, 21,
// 101), 1 (few: 2–4, 22–24) or 2 (many: 0, 5–20, 25–30, 111).
func PluralRu(n int64) int {
	if n < 0 {
		n = -n
	}
	switch d, h := n%10, n%100; {
	case d == 1 && h != 11:
		return 0
	case d >= 2 && d <= 4 && (h < 12 || h > 14):
		return 1
	}
	return 2
}

// Plurals resolves the plural markers of a catalog text before it is
// formatted: "{{n:one|few|many}}" becomes the form for the n-th (1-based)
// argument — an integer, or a string holding a formatted number ("1 250";
// a fraction such as "1,5" takes the "few" form, as in Russian). A marker
// whose argument is missing or not a number takes the last form.
func Plurals(s string, args []any) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	var b strings.Builder
	for {
		start := strings.Index(s, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(s[start:], "}}")
		if end < 0 {
			break
		}
		end += start
		idx, forms, ok := strings.Cut(s[start+2:end], ":")
		n, err := strconv.Atoi(idx)
		if !ok || err != nil {
			b.WriteString(s[:end+2])
			s = s[end+2:]
			continue
		}
		list := strings.Split(forms, "|")
		pick := len(list) - 1
		if form, ok := pluralArg(args, n); ok {
			pick = min(form, len(list)-1)
		}
		b.WriteString(s[:start])
		b.WriteString(list[pick])
		s = s[end+2:]
	}
	b.WriteString(s)
	return b.String()
}

// pluralArg is the plural form index of the n-th argument.
func pluralArg(args []any, n int) (int, bool) {
	if n < 1 || n > len(args) {
		return 0, false
	}
	switch v := args[n-1].(type) {
	case int:
		return PluralRu(int64(v)), true
	case int32:
		return PluralRu(int64(v)), true
	case int64:
		return PluralRu(v), true
	case string:
		fraction := false
		digits := strings.Map(func(r rune) rune {
			switch {
			case r >= '0' && r <= '9':
				return r
			case r == ',' || r == '.':
				fraction = true
			}
			return -1
		}, v)
		if digits == "" {
			return 0, false
		}
		if fraction {
			return 1, true
		}
		if len(digits) > 18 {
			digits = digits[len(digits)-18:]
		}
		i, err := strconv.ParseInt(digits, 10, 64)
		return PluralRu(i), err == nil
	}
	return 0, false
}

// GenitiveRu puts a Russian month name in the genitive ("ноябрь" →
// "ноября", "май" → "мая", "март" → "марта"): the form after a day number.
func GenitiveRu(month string) string {
	r, size := utf8.DecodeLastRuneInString(month)
	switch r {
	case 'ь', 'й':
		return month[:len(month)-size] + "я"
	case 'а', 'я', utf8.RuneError:
		return month
	}
	return month + "а"
}

// DayMonth is a day of the month with a month name (nominative, as the
// catalog has it): "15-noyabr", "15-ноябрь", "15 ноября".
func DayMonth(locale string, day int, month string) string {
	if locale == RU {
		return strconv.Itoa(day) + " " + GenitiveRu(month)
	}
	return strconv.Itoa(day) + "-" + month
}
