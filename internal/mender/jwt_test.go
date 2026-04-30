package mender

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// makePATJWT assembles a structurally-valid JWT (unsigned for test purposes)
// with the supplied body claims.
func makePATJWT(t *testing.T, body map[string]any) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	bodyJSON, _ := json.Marshal(body)
	bodyEnc := base64.RawURLEncoding.EncodeToString(bodyJSON)
	sig := base64.RawURLEncoding.EncodeToString([]byte("ignored"))
	return strings.Join([]string{header, bodyEnc, sig}, ".")
}

func TestDecodePATClaims_ExtractsPlanAndAddons(t *testing.T) {
	tok := makePATJWT(t, map[string]any{
		"mender.plan":   "enterprise",
		"mender.tenant": "000000000000000000000000",
		"sub":           "00000000-0000-0000-0000-000000000000",
		"iss":           "hosted.mender.io",
		"exp":           1780174398,
		"iat":           1777582398,
		"scp":           "mender.*",
		"mender.addons": []map[string]any{
			{"name": "troubleshoot", "enabled": true},
			{"name": "configure", "enabled": false},
			{"name": "monitor", "enabled": true},
		},
	})

	c, err := DecodePATClaims(tok)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if c.Plan != "enterprise" {
		t.Errorf("plan = %q", c.Plan)
	}
	if c.Tenant != "000000000000000000000000" {
		t.Errorf("tenant = %q", c.Tenant)
	}
	if len(c.Addons) != 2 {
		t.Errorf("addons = %v, want 2 enabled (troubleshoot, monitor)", c.Addons)
	}
}

func TestDecodePATClaims_RejectsMalformed(t *testing.T) {
	for _, in := range []string{"", "no.dots", "two.parts.", "...."} {
		if _, err := DecodePATClaims(in); err == nil {
			t.Errorf("expected error for %q", in)
		}
	}
}
