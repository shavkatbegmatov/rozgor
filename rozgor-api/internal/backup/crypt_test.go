package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const testPassphrase = "test-only passphrase, 2026!"

// decrypt is the test-only reader of the OpenSSL enc format.
func decrypt(data []byte, passphrase string) ([]byte, error) {
	if len(data) < 16 || string(data[:8]) != saltMagic {
		return nil, errors.New("no Salted__ header")
	}
	salt, ct := data[8:16], data[16:]
	if len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, errors.New("bad ciphertext length")
	}
	km, err := pbkdf2.Key(sha256.New, passphrase, salt, Iterations, keyLen+aes.BlockSize)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(km[:keyLen])
	if err != nil {
		return nil, err
	}
	pt := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, km[keyLen:]).CryptBlocks(pt, ct)
	pad := int(pt[len(pt)-1])
	if pad < 1 || pad > aes.BlockSize {
		return nil, errors.New("bad padding")
	}
	for _, b := range pt[len(pt)-pad:] {
		if int(b) != pad {
			return nil, errors.New("bad padding")
		}
	}
	return pt[:len(pt)-pad], nil
}

func encrypt(t *testing.T, plain []byte, writeSize int) []byte {
	t.Helper()
	var out bytes.Buffer
	enc, err := NewEncrypter(&out, testPassphrase)
	if err != nil {
		t.Fatal(err)
	}
	for p := plain; len(p) > 0; {
		n := min(writeSize, len(p))
		if k, err := enc.Write(p[:n]); err != nil || k != n {
			t.Fatalf("write: %d %v", k, err)
		}
		p = p[n:]
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestEncryptRoundTrip(t *testing.T) {
	big := make([]byte, 3*chunk+77)
	_, _ = rand.Read(big)
	cases := []struct {
		name      string
		plain     []byte
		writeSize int
	}{
		{"empty", nil, 1},
		{"one block minus one", bytes.Repeat([]byte("a"), 15), 4},
		{"one block", bytes.Repeat([]byte("b"), 16), 16},
		{"big, odd writes", big, 1000},
		{"big, one write", big, len(big)},
	}
	for _, c := range cases {
		ct := encrypt(t, c.plain, c.writeSize)
		if want := 16 + (len(c.plain)/16+1)*16; len(ct) != want {
			t.Fatalf("%s: ciphertext %d bytes, want %d", c.name, len(ct), want)
		}
		got, err := decrypt(ct, testPassphrase)
		if err != nil || !bytes.Equal(got, c.plain) {
			t.Fatalf("%s: round trip failed: %v", c.name, err)
		}
		// A wrong key may pass the padding check by chance: the text differs.
		if got, err := decrypt(ct, testPassphrase+"x"); err == nil && len(c.plain) > 0 && bytes.Equal(got, c.plain) {
			t.Fatalf("%s: wrong passphrase decrypted", c.name)
		}
	}
	// Two encryptions of the same text differ (random salt).
	a, b := encrypt(t, []byte("same"), 4), encrypt(t, []byte("same"), 4)
	if bytes.Equal(a, b) {
		t.Fatal("salt is not random")
	}
	if _, err := NewEncrypter(&bytes.Buffer{}, ""); err == nil {
		t.Fatal("empty passphrase accepted")
	}
}

// requireTool returns the tool's path; a missing tool skips the test, but
// fails it when CI=true.
func requireTool(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("%s not found (required when CI=true): %v", name, err)
		}
		t.Skipf("%s not found: %v", name, err)
	}
	return p
}

// The stock openssl command decrypts our output.
func TestOpenSSLDecrypts(t *testing.T) {
	openssl := requireTool(t, "openssl")
	plain := make([]byte, 100_003)
	_, _ = rand.Read(plain)
	file := filepath.Join(t.TempDir(), "x.enc")
	if err := os.WriteFile(file, encrypt(t, plain, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "x.bin")
	cmd := exec.Command(openssl, "enc", "-d", "-aes-256-cbc", "-pbkdf2", "-iter", "600000", "-md", "sha256",
		"-pass", "env:ROZGOR_TEST_PASS", "-in", file, "-out", out)
	cmd.Env = append(os.Environ(), "ROZGOR_TEST_PASS="+testPassphrase)
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("openssl: %v\n%s", err, msg)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("openssl output differs (%d vs %d bytes)", len(got), len(plain))
	}
}
