package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
)

const (
	// CSRFCookieName is the cookie name carrying the CSRF token. Per
	// docs/planning/05-api-spec.md §1.3 it is NOT HttpOnly so the SPA can
	// read it and echo it in X-CSRF-Token.
	CSRFCookieName = "mc_csrf"

	// CSRFHeaderName is the request header that must echo the CSRF cookie
	// for state-changing requests.
	CSRFHeaderName = "X-CSRF-Token"

	// CSRFTokenByteLen is the raw randomness behind the token.
	CSRFTokenByteLen = 32
)

var ErrCSRFMismatch = errors.New("csrf token mismatch")

// GenerateCSRFToken returns a fresh opaque token suitable for the mc_csrf
// cookie value.
func GenerateCSRFToken() (string, error) {
	buf := make([]byte, CSRFTokenByteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("reading randomness: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// VerifyCSRFToken constant-time compares the cookie value to the header value
// and reports ErrCSRFMismatch if they differ. Empty tokens are rejected.
func VerifyCSRFToken(cookieValue, headerValue string) error {
	if cookieValue == "" || headerValue == "" {
		return ErrCSRFMismatch
	}
	if subtle.ConstantTimeCompare([]byte(cookieValue), []byte(headerValue)) != 1 {
		return ErrCSRFMismatch
	}
	return nil
}
