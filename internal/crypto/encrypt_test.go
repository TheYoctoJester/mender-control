package crypto

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
)

func newKey(t *testing.T) Key {
	t.Helper()
	var k Key
	if _, err := rand.Read(k[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return k
}

func TestEncryptDecrypt_RoundTrip(t *testing.T) {
	k := newKey(t)
	plain := []byte("hunter2 — the secret PAT goes here")

	ct, err := Encrypt(k, plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if ct[0] != Version1 {
		t.Errorf("first byte = %d, want %d", ct[0], Version1)
	}
	if len(ct) != 1+NonceSize+len(plain)+TagSize {
		t.Errorf("ciphertext len = %d, want %d", len(ct), 1+NonceSize+len(plain)+TagSize)
	}

	got, err := Decrypt(k, ct)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if !bytes.Equal(got, plain) {
		t.Errorf("round-trip mismatch: %q vs %q", got, plain)
	}
}

func TestEncryptDecrypt_EmptyPlaintext(t *testing.T) {
	k := newKey(t)
	ct, err := Encrypt(k, nil)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	got, err := Decrypt(k, ct)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty plaintext, got %d bytes", len(got))
	}
}

func TestDecrypt_WrongKey(t *testing.T) {
	a := newKey(t)
	b := newKey(t)
	ct, _ := Encrypt(a, []byte("secret"))
	if _, err := Decrypt(b, ct); err == nil {
		t.Error("expected decrypt failure with wrong key")
	}
}

func TestDecrypt_TamperedCiphertext(t *testing.T) {
	k := newKey(t)
	ct, _ := Encrypt(k, []byte("secret"))
	ct[len(ct)-1] ^= 0x01 // flip a bit in the tag
	if _, err := Decrypt(k, ct); err == nil {
		t.Error("expected decrypt failure on tampered ciphertext")
	}
}

func TestDecrypt_RejectsUnknownVersion(t *testing.T) {
	k := newKey(t)
	ct, _ := Encrypt(k, []byte("secret"))
	ct[0] = 0xFF
	_, err := Decrypt(k, ct)
	if !errors.Is(err, ErrUnknownVersion) {
		t.Errorf("expected ErrUnknownVersion, got %v", err)
	}
}

func TestDecrypt_RejectsTruncated(t *testing.T) {
	k := newKey(t)
	ct, _ := Encrypt(k, []byte("secret"))
	short := ct[:NonceSize] // missing tag
	_, err := Decrypt(k, short)
	if !errors.Is(err, ErrTruncated) {
		t.Errorf("expected ErrTruncated, got %v", err)
	}
}

func TestEncrypt_NoncesAreUnique(t *testing.T) {
	k := newKey(t)
	a, _ := Encrypt(k, []byte("x"))
	b, _ := Encrypt(k, []byte("x"))
	if bytes.Equal(a[1:1+NonceSize], b[1:1+NonceSize]) {
		t.Error("nonces collided across encryptions; randomness broken")
	}
}

func TestLoadKey_StdEncoding(t *testing.T) {
	raw := make([]byte, KeySize)
	for i := range raw {
		raw[i] = byte(i)
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	k, err := LoadKey(encoded)
	if err != nil {
		t.Fatalf("LoadKey: %v", err)
	}
	if !bytes.Equal(k[:], raw) {
		t.Errorf("decoded key mismatch")
	}
}

func TestLoadKey_RawURLEncoding(t *testing.T) {
	raw := make([]byte, KeySize)
	for i := range raw {
		raw[i] = byte(i + 1)
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	k, err := LoadKey(encoded)
	if err != nil {
		t.Fatalf("LoadKey raw url: %v", err)
	}
	if !bytes.Equal(k[:], raw) {
		t.Errorf("decoded key mismatch")
	}
}

func TestLoadKey_RejectsWrongLength(t *testing.T) {
	short := base64.StdEncoding.EncodeToString([]byte("too short"))
	if _, err := LoadKey(short); err == nil {
		t.Error("expected error on short key")
	}
}

func TestLoadKey_RejectsEmpty(t *testing.T) {
	if _, err := LoadKey(""); err == nil {
		t.Error("expected error on empty key")
	}
}
