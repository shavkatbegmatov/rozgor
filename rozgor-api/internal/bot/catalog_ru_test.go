package bot

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Russian is translated by hand: every key of every area's Uzbek catalog has
// a Russian text with the same arguments (the same fmt verbs for the same
// argument positions, in any order), the same HTML tags and the same
// /commands. Plural markers {{n:one|few|many}} refer to an existing integer
// or string argument.
func TestRuCatalog(t *testing.T) {
	others := []map[string]string{planningCatalog["uz"], circleCatalog["uz"], smartCatalog["uz"], backupCatalog["uz"],
		gapCatalog["uz"], pocketCatalog["uz"], sharedUtilityCatalog["uz"], secretCatalog["uz"], bankListCatalog["uz"],
		entryListCatalog["uz"], eveningCatalog["uz"], yearCatalog["uz"], shoppingCatalog["uz"], moveCatalog["uz"]}
	main := map[string]string{}
	for k, v := range catalog["uz"] {
		if !slices.ContainsFunc(others, func(m map[string]string) bool { _, ok := m[k]; return ok }) {
			main[k] = v
		}
	}
	areas := []struct {
		name   string
		uz, ru map[string]string
	}{
		{"messages", main, ruMessages},
		{"planning", planningCatalog["uz"], ruPlanningMessages},
		{"circle", circleCatalog["uz"], ruCircleMessages},
		{"smart", smartCatalog["uz"], ruSmartMessages},
		{"backup", backupCatalog["uz"], ruBackupMessages},
		{"gap", gapCatalog["uz"], ruGapMessages},
		{"pocket", pocketCatalog["uz"], ruPocketMessages},
		{"shared utility", sharedUtilityCatalog["uz"], ruSharedUtilityMessages},
		{"secret", secretCatalog["uz"], ruSecretMessages},
		{"bank lists", bankListCatalog["uz"], ruBankListMessages},
		{"entry lists", entryListCatalog["uz"], ruEntryListMessages},
		{"evening", eveningCatalog["uz"], ruEveningMessages},
		{"year", yearCatalog["uz"], ruYearMessages},
		{"shopping", shoppingCatalog["uz"], ruShoppingMessages},
		{"moves", moveCatalog["uz"], ruMoveMessages},
	}
	for _, a := range areas {
		t.Run(a.name, func(t *testing.T) {
			for _, problem := range ruParity(a.uz, a.ru) {
				t.Error(problem)
			}
		})
	}
}

var (
	fmtVerb      = regexp.MustCompile(`%(?:\[(\d+)\])?[-+# 0]*(?:\d+)?(?:\.\d+)?([a-zA-Z%])`)
	pluralMarker = regexp.MustCompile(`\{\{(\d+):([^{}]*)\}\}`)
	htmlTag      = regexp.MustCompile(`</?(?:b|i|code|u|s)>`)
	command      = regexp.MustCompile(`(?:^|[\s«(])(/[a-z_]+)`)
)

// fmtArgs lists "index:verb" for every argument a format string consumes.
func fmtArgs(s string) []string {
	var out []string
	n := 1
	for _, m := range fmtVerb.FindAllStringSubmatch(s, -1) {
		if m[2] == "%" {
			continue
		}
		if m[1] != "" {
			n, _ = strconv.Atoi(m[1])
		}
		out = append(out, fmt.Sprintf("%d:%s", n, m[2]))
		n++
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func sortedAll(re *regexp.Regexp, s string, group int) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, m[group])
	}
	slices.Sort(out)
	return out
}

func ruParity(uz, ru map[string]string) []string {
	var problems []string
	add := func(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
	for k := range uz {
		if _, ok := ru[k]; !ok {
			add("missing key %q", k)
		}
	}
	for k, v := range ru {
		u, ok := uz[k]
		if !ok {
			add("extra key %q", k)
			continue
		}
		if strings.TrimSpace(v) == "" {
			add("%s: empty", k)
		}
		if a, b := fmtArgs(u), fmtArgs(v); !slices.Equal(a, b) {
			add("%s: arguments differ: uz %v, ru %v (%q)", k, a, b, v)
		}
		args := fmtArgs(u)
		for _, m := range pluralMarker.FindAllStringSubmatch(v, -1) {
			if len(strings.Split(m[2], "|")) != 3 {
				add("%s: plural marker needs 3 forms: %s", k, m[0])
			}
			if !slices.ContainsFunc(args, func(a string) bool {
				idx, verb, _ := strings.Cut(a, ":")
				return idx == m[1] && (verb == "d" || verb == "s")
			}) {
				add("%s: plural marker %s refers to no integer argument", k, m[0])
			}
		}
		if strings.Contains(pluralMarker.ReplaceAllString(v, ""), "{{") {
			add("%s: malformed plural marker: %q", k, v)
		}
		if a, b := sortedAll(htmlTag, u, 0), sortedAll(htmlTag, v, 0); !slices.Equal(a, b) {
			add("%s: HTML tags differ: uz %v, ru %v", k, a, b)
		}
		rest := htmlTag.ReplaceAllString(v, "")
		if strings.ContainsAny(rest, "<>") && !strings.ContainsAny(htmlTag.ReplaceAllString(u, ""), "<>") {
			add("%s: stray < or > (HTML parse mode): %q", k, v)
		}
		if strings.Contains(v, "&") && !strings.Contains(u, "&") {
			add("%s: stray & (HTML parse mode): %q", k, v)
		}
		if a, b := sortedAll(command, u, 1), sortedAll(command, v, 1); !slices.Equal(a, b) {
			add("%s: /commands differ: uz %v, ru %v", k, a, b)
		}
		if strings.ContainsAny(strings.ReplaceAll(v, "Roʻzgʻor", ""), "ʻʼ") {
			add("%s: Uzbek letters left (untranslated?): %q", k, v)
		}
	}
	slices.Sort(problems)
	return problems
}
