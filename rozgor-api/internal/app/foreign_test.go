package app

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var pathParamRe = regexp.MustCompile(`\{(\w+)\}`)

// TestForeignHouseholdIsAlways404: a caller who is not a member of a household gets 404 on every
// route of that household, whatever the request looks like. The other answers — 403 (role),
// 400 (malformed body), 422 (validation) — are for members only: a foreign resource is 404
// (CLAUDE.md, rule 7). The routes are read from the Go source, so a new one is covered too.
func TestForeignHouseholdIsAlways404(t *testing.T) {
	w := newWorld(t)
	foreign := strconv.FormatInt(w.b, 10) // the owner of A is not a member of B
	routes := goRoutes(t)
	keys := make([]string, 0, len(routes))
	for r := range routes {
		keys = append(keys, r)
	}
	sort.Strings(keys)
	n := 0
	for _, route := range keys {
		method, pattern, _ := strings.Cut(route, " ")
		if !strings.HasPrefix(pattern, "/api/v1/households/{householdId}") {
			continue
		}
		n++
		path := pathParamRe.ReplaceAllStringFunc(pattern, func(p string) string {
			if p == "{householdId}" {
				return foreign
			}
			return "1"
		})
		type try struct {
			what string
			path string
			body any
		}
		tries := []try{{"plain", path, nil}}
		switch method {
		case "POST", "PATCH", "PUT":
			tries = []try{
				{"malformed body", path, "{"},
				{"empty object", path, map[string]any{}},
				{"unknown field", path, map[string]any{"zzUnknown": 1}},
			}
		case "GET":
			tries = append(tries, try{"bad query", path + "?from=x&to=y&limit=-1&type=zz&format=zz&by=zz", nil})
		}
		for _, tr := range tries {
			r := w.owner.do(method, tr.path, tr.body, nil)
			if r.status != 404 || r.errCode() != "not_found" {
				t.Errorf("%s (%s): got %d %s, want 404 not_found", route, tr.what, r.status, r.raw)
			}
		}
	}
	if n < 60 {
		t.Fatalf("only %d household routes found", n)
	}
}

// TestForeignCircleIsAlways404: the same for the circle routes — a caller none of whose
// households is in the circle gets 404, whatever the request looks like.
func TestForeignCircleIsAlways404(t *testing.T) {
	w := newCircleWorld(t)
	foreign := strconv.FormatInt(w.x, 10) // C is in Y, not in X
	routes := goRoutes(t)
	keys := make([]string, 0, len(routes))
	for r := range routes {
		keys = append(keys, r)
	}
	sort.Strings(keys)
	n := 0
	for _, route := range keys {
		method, pattern, _ := strings.Cut(route, " ")
		if !strings.HasPrefix(pattern, "/api/v1/circles/{circleId}") {
			continue
		}
		n++
		path := pathParamRe.ReplaceAllStringFunc(pattern, func(p string) string {
			switch p {
			case "{circleId}":
				return foreign
			case "{householdId}":
				return strconv.FormatInt(w.ha, 10)
			}
			return "1"
		})
		bodies := []any{nil}
		if method == "POST" || method == "PATCH" || method == "PUT" {
			bodies = []any{"{", map[string]any{}, map[string]any{"zzUnknown": 1}}
		}
		for _, b := range bodies {
			r := w.c.do(method, path, b, nil)
			if r.status != 404 || r.errCode() != "not_found" {
				t.Errorf("%s (body %v): got %d %s, want 404 not_found", route, b, r.status, r.raw)
			}
		}
	}
	if n < 15 {
		t.Fatalf("only %d circle routes found", n)
	}
}
