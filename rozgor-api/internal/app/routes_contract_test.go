package app

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	goConstRe = regexp.MustCompile(`(?m)^\s*const\s+(\w+)\s*=\s*(.+)$`)
	goRouteRe = regexp.MustCompile(`\b(?:route|Handle|HandleFunc)\(\s*("(?:GET|POST|PATCH|PUT|DELETE) [^"]*"(?:\s*\+\s*(?:"[^"]*"|\w+))*)\s*,`)
	yPathRe   = regexp.MustCompile(`^  (/\S*):\s*$`)
	yMethodRe = regexp.MustCompile(`^    (get|post|patch|put|delete):\s*$`)
)

// notInContract are routes that are deliberately not API operations.
var notInContract = map[string]bool{"POST /tg/webhook": true} // Telegram's webhook

// concat evaluates `"a" + name + "b"` with the file's string constants.
func concat(expr string, consts map[string]string) (string, bool) {
	var b strings.Builder
	for _, part := range strings.Split(expr, "+") {
		part = strings.TrimSpace(part)
		switch {
		case len(part) >= 2 && strings.HasPrefix(part, `"`) && strings.HasSuffix(part, `"`):
			b.WriteString(part[1 : len(part)-1])
		case consts[part] != "":
			b.WriteString(consts[part])
		default:
			return "", false
		}
	}
	return b.String(), true
}

// goRoutes reads every "METHOD /path" registered in the non-test Go files of
// internal/*. A route expression it cannot read fails the test (routes are
// string constants joined with +).
func goRoutes(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("../*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		consts := map[string]string{}
		for _, m := range goConstRe.FindAllStringSubmatch(string(src), -1) {
			if v, ok := concat(m[2], consts); ok {
				consts[m[1]] = v
			}
		}
		for _, m := range goRouteRe.FindAllStringSubmatch(string(src), -1) {
			r, ok := concat(m[1], consts)
			if !ok {
				t.Fatalf("%s: cannot read the route expression %q", f, m[1])
			}
			out[r] = f
		}
	}
	if len(out) < 90 {
		t.Fatalf("only %d Go routes found", len(out))
	}
	return out
}
func contractRoutes(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile("../../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	path := ""
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if m := yPathRe.FindStringSubmatch(line); m != nil {
			path = m[1]
			continue
		}
		if m := yMethodRe.FindStringSubmatch(line); m != nil && path != "" {
			out[strings.ToUpper(m[1])+" "+path] = true
		}
		if strings.HasPrefix(line, "components:") {
			path = ""
		}
	}
	return out
}

// TestRoutesMatchContract: every route registered in Go is an operation of
// the contract (so it cannot escape the role matrices, which are driven by
// the contract), and every operation of the contract is registered.
func TestRoutesMatchContract(t *testing.T) {
	inGo, inContract := goRoutes(t), contractRoutes(t)
	var missing, extra []string
	for r, f := range inGo {
		if !inContract[r] && !notInContract[r] {
			extra = append(extra, r+" ("+f+")")
		}
	}
	for r := range inContract {
		if _, ok := inGo[r]; !ok {
			missing = append(missing, r)
		}
	}
	sort.Strings(extra)
	sort.Strings(missing)
	if len(extra) > 0 || len(missing) > 0 {
		t.Fatalf("registered in Go but not in the contract: %v\nin the contract but not registered: %v", extra, missing)
	}
}
