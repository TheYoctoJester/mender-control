package mender

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
)

// SignatureHeader is the HTTP header Mender Server sends with every
// webhook delivery, holding the HMAC-SHA256 of the raw body keyed with
// the configured shared secret. See docs/planning/03-mender-server-
// integration.md §7.1 and `00-research-findings.md` §1.
const SignatureHeader = "X-Men-Signature"

// VerifyWebhookSignature returns nil if got equals the HMAC-SHA256 of
// body keyed with secret, encoded as lowercase hex. Comparison is
// constant-time. The Mender docs do not pin an encoding; lowercase
// hex matches the format observed in Mender's own integrations and
// is the most common convention for HMAC headers.
//
// Returns ErrSignatureMismatch when the header does not match, or
// when secret/got/body is missing/malformed. The handler maps that to
// 401 with no detail in the response body.
func VerifyWebhookSignature(secret []byte, body []byte, got string) error {
	if len(secret) == 0 {
		return ErrWebhookNotConfigured
	}
	if got == "" {
		return ErrSignatureMismatch
	}
	gotBytes, err := hex.DecodeString(got)
	if err != nil {
		return ErrSignatureMismatch
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	want := mac.Sum(nil)
	if !hmac.Equal(gotBytes, want) {
		return ErrSignatureMismatch
	}
	return nil
}

// SignWebhookBody is the inverse, used in tests to forge a
// well-signed delivery without dragging the Mender stack in.
func SignWebhookBody(secret []byte, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

var (
	ErrSignatureMismatch    = errors.New("mender: webhook signature mismatch")
	ErrWebhookNotConfigured = errors.New("mender: webhook secret not configured")
)
