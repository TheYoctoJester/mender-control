package mender

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
)

// PATClaims is the subset of the Mender PAT JWT body we read for diagnostics
// and bootstrap UX. We never validate the JWT signature locally — the
// server-side Probe is the source of truth for validity. Decoding the body
// is purely to surface plan/expiry to the operator without an extra API
// round-trip.
type PATClaims struct {
	Plan      string   `json:"mender.plan"`
	Tenant    string   `json:"mender.tenant"`
	Subject   string   `json:"sub"`
	Issuer    string   `json:"iss"`
	ExpiresAt int64    `json:"exp"`
	IssuedAt  int64    `json:"iat"`
	Addons    []string `json:"-"`
	Scope     string   `json:"scp"`
}

// patAddon is the shape Mender uses inside the JWT addons array; we flatten
// to []string so callers don't need to unpack the nested objects.
type patAddon struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// DecodePATClaims parses the unverified body of a Mender PAT JWT. Returns an
// error on a malformed token; never validates the signature.
func DecodePATClaims(token string) (PATClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return PATClaims{}, fmt.Errorf("token does not have three JWT segments")
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		// Some tokens use base64-with-padding; tolerate both.
		body, err = base64.URLEncoding.DecodeString(parts[1])
		if err != nil {
			return PATClaims{}, fmt.Errorf("decoding JWT body: %w", err)
		}
	}

	var raw struct {
		Plan    string     `json:"mender.plan"`
		Tenant  string     `json:"mender.tenant"`
		Subject string     `json:"sub"`
		Issuer  string     `json:"iss"`
		Exp     int64      `json:"exp"`
		Iat     int64      `json:"iat"`
		Addons  []patAddon `json:"mender.addons"`
		Scope   string     `json:"scp"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return PATClaims{}, fmt.Errorf("parsing JWT body: %w", err)
	}

	addons := make([]string, 0, len(raw.Addons))
	for _, a := range raw.Addons {
		if a.Enabled {
			addons = append(addons, a.Name)
		}
	}
	return PATClaims{
		Plan:      raw.Plan,
		Tenant:    raw.Tenant,
		Subject:   raw.Subject,
		Issuer:    raw.Issuer,
		ExpiresAt: raw.Exp,
		IssuedAt:  raw.Iat,
		Addons:    addons,
		Scope:     raw.Scope,
	}, nil
}
