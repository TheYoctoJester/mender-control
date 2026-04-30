// Package crypto implements the application-layer encryption format used for
// at-rest secrets in PostgreSQL (the Mender Server PAT and the webhook
// shared secret). The format is documented in
// docs/planning/06-database-schema.md §1.7:
//
//	[1-byte version][12-byte nonce][ciphertext + 16-byte tag]
//
// Version 1 is AES-256-GCM. Future versions may switch ciphers; the format
// permits in-place migration because the version byte is the first byte of
// every record.
//
// The master key is loaded from the MENDER_CONTROL_MASTER_KEY environment
// variable as a base64-encoded 32-byte (256-bit) value. It is never written
// to the database.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

const (
	// Version1 is the version byte for AES-256-GCM with a 12-byte nonce and
	// 16-byte tag.
	Version1 byte = 1

	NonceSize = 12
	TagSize   = 16
	KeySize   = 32
)

// Key is a 256-bit symmetric encryption key. Treat its byte representation
// as opaque; do not log or serialize it.
type Key [KeySize]byte

// LoadKey decodes a standard- or URL-safe base64 string into a Key.
func LoadKey(s string) (Key, error) {
	if s == "" {
		return Key{}, errors.New("master key is empty")
	}
	var raw []byte
	for _, dec := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		b, err := dec.DecodeString(s)
		if err == nil && len(b) == KeySize {
			raw = b
			break
		}
	}
	if raw == nil {
		return Key{}, fmt.Errorf("master key must decode to %d bytes (base64)", KeySize)
	}
	var k Key
	copy(k[:], raw)
	return k, nil
}

// Encrypt seals plaintext under key k. The output is the version-tagged
// container documented at the top of the file. Plaintext may be nil or
// empty; the result is still authenticated.
func Encrypt(k Key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, fmt.Errorf("constructing AES block: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("constructing GCM: %w", err)
	}

	out := make([]byte, 0, 1+NonceSize+len(plaintext)+TagSize)
	out = append(out, Version1)

	nonce := make([]byte, NonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("reading nonce: %w", err)
	}
	out = append(out, nonce...)

	out = gcm.Seal(out, nonce, plaintext, nil)
	return out, nil
}

// Decrypt opens a container produced by Encrypt under the same key. Returns
// ErrUnknownVersion if the version byte is unrecognized, ErrTruncated if the
// input is too short for the format, or a wrapped GCM error if the
// authentication tag does not match.
func Decrypt(k Key, container []byte) ([]byte, error) {
	if len(container) < 1+NonceSize+TagSize {
		return nil, ErrTruncated
	}
	version := container[0]
	if version != Version1 {
		return nil, fmt.Errorf("%w: %d", ErrUnknownVersion, version)
	}
	nonce := container[1 : 1+NonceSize]
	body := container[1+NonceSize:]

	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, fmt.Errorf("constructing AES block: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("constructing GCM: %w", err)
	}

	plaintext, err := gcm.Open(nil, nonce, body, nil)
	if err != nil {
		return nil, fmt.Errorf("opening sealed payload: %w", err)
	}
	return plaintext, nil
}

var (
	ErrUnknownVersion = errors.New("crypto: unknown version byte")
	ErrTruncated      = errors.New("crypto: ciphertext truncated")
)
