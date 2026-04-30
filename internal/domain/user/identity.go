package user

import "context"

// IdentitySource resolves the authoritative user identity for a given
// subject. v1 has a single implementation, BcryptIdentitySource (in
// internal/auth), backed by the local users table. v1.5+ may add an
// OIDCIdentitySource alongside or in place of it.
//
// See docs/planning/04-domain-model.md §2.5.
type IdentitySource interface {
	// Authenticate returns the User matching the supplied credentials, or an
	// error categorizable via errors.Is. ErrInvalidCredentials is the
	// indistinguishable failure surface for both "no such user" and "wrong
	// password" — callers must not branch on which.
	Authenticate(ctx context.Context, creds Credentials) (User, error)

	// Resolve returns the User corresponding to a stable external subject,
	// creating the local row on first sight if the source supports
	// just-in-time provisioning.
	Resolve(ctx context.Context, subject ExternalSubject) (User, error)

	// Capabilities advertises what the source supports.
	Capabilities() IdentitySourceCapabilities
}

type Credentials struct {
	Email    string
	Password string
}

type ExternalSubject struct {
	Issuer      string
	Subject     string
	Email       string
	DisplayName string
	Claims      map[string]any
}

type IdentitySourceCapabilities struct {
	SupportsPasswordAuth         bool
	SupportsExternalProvisioning bool
	SupportsPasswordReset        bool
	SupportsMFA                  bool
}
