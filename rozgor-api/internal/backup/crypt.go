package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
)

// The encrypted file is in the format of OpenSSL's `enc` command, so that it
// opens with stock tools:
//
//	openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 -in FILE -out rozgor.sql.gz
//
// "Salted__", 8 random salt bytes, then AES-256-CBC with PKCS#7 padding; the
// key (32 bytes) and the IV (16 bytes) are PBKDF2-HMAC-SHA256(passphrase,
// salt, 600000 iterations, 48 bytes).
const (
	// Iterations is the PBKDF2 iteration count (OWASP 2023 for SHA-256).
	Iterations = 600_000
	saltMagic  = "Salted__"
	saltLen    = 8
	keyLen     = 32
)

// chunk bounds the encryption buffer: memory stays constant whatever the
// size of a single Write.
const chunk = 32 << 10

type encrypter struct {
	w      io.Writer
	mode   cipher.BlockMode
	buf    []byte // pending plaintext, less than one block between writes
	out    []byte
	err    error
	closed bool
}

// NewEncrypter writes the OpenSSL header to w and returns a writer that
// encrypts everything written to it. Close writes the final padded block; it
// does not close w.
func NewEncrypter(w io.Writer, passphrase string) (io.WriteCloser, error) {
	if passphrase == "" {
		return nil, errors.New("backup: empty passphrase")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	km, err := pbkdf2.Key(sha256.New, passphrase, salt, Iterations, keyLen+aes.BlockSize)
	if err != nil {
		return nil, fmt.Errorf("backup: derive key: %w", err)
	}
	block, err := aes.NewCipher(km[:keyLen])
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(w, saltMagic); err != nil {
		return nil, err
	}
	if _, err := w.Write(salt); err != nil {
		return nil, err
	}
	return &encrypter{
		w:    w,
		mode: cipher.NewCBCEncrypter(block, km[keyLen:]),
		buf:  make([]byte, 0, chunk+aes.BlockSize),
		out:  make([]byte, chunk+aes.BlockSize),
	}, nil
}

func (e *encrypter) Write(p []byte) (int, error) {
	if e.err != nil {
		return 0, e.err
	}
	if e.closed {
		return 0, errors.New("backup: write after close")
	}
	n := 0
	for len(p) > 0 {
		take := min(len(p), chunk+aes.BlockSize-len(e.buf))
		e.buf = append(e.buf, p[:take]...)
		p = p[take:]
		n += take
		full := len(e.buf) - len(e.buf)%aes.BlockSize
		if full == 0 {
			continue
		}
		e.mode.CryptBlocks(e.out[:full], e.buf[:full])
		if _, err := e.w.Write(e.out[:full]); err != nil {
			e.err = err
			return n, err
		}
		e.buf = append(e.buf[:0], e.buf[full:]...)
	}
	return n, nil
}

// Close pads the remaining plaintext (PKCS#7) and writes the last block.
func (e *encrypter) Close() error {
	if e.err != nil || e.closed {
		return e.err
	}
	e.closed = true
	pad := aes.BlockSize - len(e.buf)%aes.BlockSize
	for range pad {
		e.buf = append(e.buf, byte(pad))
	}
	e.mode.CryptBlocks(e.out[:len(e.buf)], e.buf)
	_, e.err = e.w.Write(e.out[:len(e.buf)])
	return e.err
}
