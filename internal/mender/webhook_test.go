package mender

import (
	"errors"
	"strings"
	"testing"
)

func TestVerifyWebhookSignature_Roundtrip(t *testing.T) {
	secret := []byte("test-secret")
	body := []byte(`{"id":"abc","type":"device-status-changed","data":{"id":"d","status":"accepted"}}`)
	sig := SignWebhookBody(secret, body)

	if err := VerifyWebhookSignature(secret, body, sig); err != nil {
		t.Errorf("Verify on roundtripped sig: %v", err)
	}
}

func TestVerifyWebhookSignature_MismatchOnTamper(t *testing.T) {
	secret := []byte("test-secret")
	body := []byte(`{"id":"abc"}`)
	sig := SignWebhookBody(secret, body)

	if err := VerifyWebhookSignature(secret, []byte(`{"id":"different"}`), sig); !errors.Is(err, ErrSignatureMismatch) {
		t.Errorf("expected ErrSignatureMismatch on body tamper, got %v", err)
	}
}

func TestVerifyWebhookSignature_MismatchOnWrongSecret(t *testing.T) {
	body := []byte(`{"id":"abc"}`)
	sig := SignWebhookBody([]byte("good"), body)

	if err := VerifyWebhookSignature([]byte("bad"), body, sig); !errors.Is(err, ErrSignatureMismatch) {
		t.Errorf("expected ErrSignatureMismatch on wrong secret, got %v", err)
	}
}

func TestVerifyWebhookSignature_RejectsEmptySecret(t *testing.T) {
	if err := VerifyWebhookSignature(nil, []byte("body"), "deadbeef"); !errors.Is(err, ErrWebhookNotConfigured) {
		t.Errorf("expected ErrWebhookNotConfigured, got %v", err)
	}
}

func TestVerifyWebhookSignature_RejectsEmptyHeader(t *testing.T) {
	if err := VerifyWebhookSignature([]byte("secret"), []byte("body"), ""); !errors.Is(err, ErrSignatureMismatch) {
		t.Errorf("expected ErrSignatureMismatch on empty header, got %v", err)
	}
}

func TestVerifyWebhookSignature_RejectsMalformedHex(t *testing.T) {
	if err := VerifyWebhookSignature([]byte("secret"), []byte("body"), "not-hex!"); !errors.Is(err, ErrSignatureMismatch) {
		t.Errorf("expected ErrSignatureMismatch on malformed hex, got %v", err)
	}
}

func TestSignWebhookBody_HexEncoded(t *testing.T) {
	sig := SignWebhookBody([]byte("k"), []byte("v"))
	if len(sig) != 64 {
		t.Errorf("expected 64 hex chars (HMAC-SHA256 hex), got %d", len(sig))
	}
	if strings.ContainsAny(sig, "ABCDEF") {
		t.Errorf("expected lowercase hex, got %q", sig)
	}
}
