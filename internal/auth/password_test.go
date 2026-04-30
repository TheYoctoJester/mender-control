package auth

import (
	"errors"
	"testing"
)

func TestBcryptHasher_RoundTrip(t *testing.T) {
	h := NewBcryptHasher(4) // cost 4 keeps the test fast
	hash, err := h.Hash("hunter2")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hash == "" {
		t.Fatal("empty hash")
	}
	if err := VerifyPassword(hash, "hunter2"); err != nil {
		t.Errorf("verify match: %v", err)
	}
	if err := VerifyPassword(hash, "wrong"); !errors.Is(err, ErrPasswordMismatch) {
		t.Errorf("expected ErrPasswordMismatch, got %v", err)
	}
}

func TestBcryptHasher_RejectsEmpty(t *testing.T) {
	h := NewBcryptHasher(4)
	if _, err := h.Hash(""); err == nil {
		t.Error("expected error on empty password")
	}
}
