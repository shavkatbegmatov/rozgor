package store

import (
	"strings"
	"testing"
)

func TestScramVerifier(t *testing.T) {
	salt := []byte("0123456789abcdef")
	v, err := scramVerifier("s3cret pass", salt, 4096)
	if err != nil {
		t.Fatal(err)
	}
	// SCRAM-SHA-256$<iterations>:<salt>$<StoredKey>:<ServerKey>, 32-byte keys.
	parts := strings.FieldsFunc(v, func(r rune) bool { return r == '$' || r == ':' })
	if len(parts) != 5 || parts[0] != "SCRAM-SHA-256" || parts[1] != "4096" ||
		parts[2] != "MDEyMzQ1Njc4OWFiY2RlZg==" || len(parts[3]) != 44 || len(parts[4]) != 44 || parts[3] == parts[4] {
		t.Fatalf("verifier: %q", v)
	}
	if strings.ContainsAny(v, `'"\ `) {
		t.Fatalf("verifier needs quoting: %q", v)
	}
	again, _ := scramVerifier("s3cret pass", salt, 4096)
	if again != v {
		t.Fatal("not deterministic for a fixed salt")
	}
	if !scramMatches(v, "s3cret pass") {
		t.Fatal("own verifier not recognised")
	}
	fresh, err := newScramVerifier("s3cret pass")
	if err != nil || fresh == v || !scramMatches(fresh, "s3cret pass") {
		t.Fatalf("fresh salt: %q %v", fresh, err)
	}
	for name, c := range map[string]struct{ verifier, password string }{
		"wrong password":  {v, "s3cret pasS"},
		"empty password":  {v, ""},
		"md5":             {"md5a3556571e93b0d20722ba62be61e8c2d", "s3cret pass"},
		"empty":           {"", "s3cret pass"},
		"no keys":         {"SCRAM-SHA-256$4096:MDEyMzQ1Njc4OWFiY2RlZg==", "s3cret pass"},
		"bad iterations":  {strings.Replace(v, "$4096:", "$x:", 1), "s3cret pass"},
		"huge iterations": {strings.Replace(v, "$4096:", "$2000000000:", 1), "s3cret pass"},
		"bad salt":        {strings.Replace(v, "MDEy", "!!!!", 1), "s3cret pass"},
		"other iteration": {strings.Replace(v, "$4096:", "$4097:", 1), "s3cret pass"},
		"truncated":       {v[:len(v)-2], "s3cret pass"},
	} {
		if scramMatches(c.verifier, c.password) {
			t.Errorf("%s: matched", name)
		}
	}
}

func TestPrintableASCII(t *testing.T) {
	for s, want := range map[string]bool{
		"abc XYZ 019 ~!@#$%^&*()'\"\\": true,
		"":                             false,
		"tab\there":                    false,
		"oʻzbek":                       false,
		"del\x7f":                      false,
	} {
		if printableASCII(s) != want {
			t.Errorf("%q: want %v", s, want)
		}
	}
}
