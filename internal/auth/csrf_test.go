package auth

import (
	"errors"
	"testing"
)

func TestCSRFToken_RoundTrip(t *testing.T) {
	tok, err := GenerateCSRFToken()
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if tok == "" {
		t.Fatal("empty token")
	}
	if err := VerifyCSRFToken(tok, tok); err != nil {
		t.Errorf("verify match: %v", err)
	}
}

func TestCSRFToken_Mismatch(t *testing.T) {
	a, _ := GenerateCSRFToken()
	b, _ := GenerateCSRFToken()
	if err := VerifyCSRFToken(a, b); !errors.Is(err, ErrCSRFMismatch) {
		t.Errorf("expected ErrCSRFMismatch, got %v", err)
	}
}

func TestCSRFToken_RejectsEmpty(t *testing.T) {
	tok, _ := GenerateCSRFToken()
	if err := VerifyCSRFToken("", tok); !errors.Is(err, ErrCSRFMismatch) {
		t.Errorf("empty cookie accepted: %v", err)
	}
	if err := VerifyCSRFToken(tok, ""); !errors.Is(err, ErrCSRFMismatch) {
		t.Errorf("empty header accepted: %v", err)
	}
}
