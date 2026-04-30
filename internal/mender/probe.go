package mender

import (
	"context"
	"encoding/json"
	"fmt"
)

// UserMe is the subset of Mender Server's `useradm/users/me` response we
// rely on. The full schema includes more fields (verified, tfa_status,
// roles, login_ts, etc.) that we don't need at the bootstrap probe stage;
// they can be added if a later slice grows a use for them.
type UserMe struct {
	ID       string `json:"id"`
	Email    string `json:"email"`
	TenantID string `json:"tenant_id"`
}

// Probe is the bootstrap-time reachability + auth check. It calls
// `GET /api/management/v1/useradm/users/me` and returns the identifier of
// the account the configured PAT belongs to. The customer-admin onboarding
// UX uses this to confirm the supplied URL+PAT pair is valid before
// persisting it.
//
// Errors: a *mender.Error with Cat=auth_invalid (401) on bad PAT,
// auth_forbidden (403) on insufficient role, transient_network on
// reachability problems, transient_5xx on Mender outages.
func (c *Client) Probe(ctx context.Context) (UserMe, error) {
	body, err := c.do(ctx, "GET", "/api/management/v1/useradm/users/me", nil)
	if err != nil {
		return UserMe{}, err
	}
	var u UserMe
	if err := json.Unmarshal(body, &u); err != nil {
		return UserMe{}, fmt.Errorf("decoding /useradm/users/me response: %w", err)
	}
	return u, nil
}
