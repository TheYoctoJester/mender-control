package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// BcryptIdentitySource is the v1 IdentitySource backed by the local users
// table and bcrypt-hashed passwords. v1.5+ may add OIDCIdentitySource
// alongside it.
type BcryptIdentitySource struct {
	repo user.Repository
	// dummyHash is a precomputed bcrypt hash burned at construction
	// time. The Authenticate path runs CompareHashAndPassword against
	// this hash on the unknown-email branch so an unknown email and
	// an existing-but-wrong-password attempt take comparable wall
	// time. Without it, the absence of a bcrypt round on the
	// unknown-email branch is a timing oracle for account
	// enumeration.
	dummyHash string
}

// dummyHashCost is independent of AuthConfig.BcryptCost on purpose:
// the goal is to match the cost of the configured hasher, which the
// Identity source doesn't see directly. Cost 12 matches the production
// default; tests that bring up the source with a faster hasher will
// observe a small bias on the unknown-email branch, which is fine —
// it only matters in production.
const dummyHashCost = 12

// NewBcryptIdentitySource constructs the source. It precomputes a
// dummy bcrypt hash to flatten authenticate timing on the unknown-
// email branch.
func NewBcryptIdentitySource(repo user.Repository) *BcryptIdentitySource {
	dummy, err := NewBcryptHasher(dummyHashCost).Hash("dummy-password-for-timing-flattening")
	if err != nil {
		// bcrypt.GenerateFromPassword can only fail with an
		// invalid cost; cost 12 is well within range. Panicking
		// here is appropriate because the alternative is shipping
		// an enumeration oracle.
		panic(fmt.Errorf("precomputing dummy bcrypt hash: %w", err))
	}
	return &BcryptIdentitySource{repo: repo, dummyHash: dummy}
}

func (s *BcryptIdentitySource) Authenticate(ctx context.Context, creds user.Credentials) (user.User, error) {
	email := user.NormalizeEmail(creds.Email)
	if email == "" || creds.Password == "" {
		return user.User{}, user.ErrInvalidCredentials
	}

	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			// Run a fake bcrypt comparison so the timing of an
			// unknown-email attempt matches that of a wrong-
			// password attempt against an existing account.
			// Without it, the absence of a hash round is a
			// reliable account-enumeration oracle.
			_ = VerifyPassword(s.dummyHash, creds.Password)
			return user.User{}, user.ErrInvalidCredentials
		}
		return user.User{}, fmt.Errorf("looking up user: %w", err)
	}

	// Verify password BEFORE checking status. Two reasons:
	//   1. The HTTP response and the Authenticate error must be
	//      identical for "wrong password on active account" and
	//      "any password on disabled account" — otherwise an
	//      attacker can enumerate disabled accounts with one try.
	//   2. We always pay the bcrypt cost on the existing-account
	//      branch regardless of status, matching the unknown-email
	//      branch above.
	if err := VerifyPassword(u.PasswordHash, creds.Password); err != nil {
		if errors.Is(err, ErrPasswordMismatch) {
			return user.User{}, user.ErrInvalidCredentials
		}
		return user.User{}, err
	}
	if u.Status == user.StatusDisabled {
		// Treat as invalid credentials on the wire so disabled-
		// account enumeration via login is closed off. The audit
		// emitter still records user.login_failed with the
		// attempted email so an admin can see the activity.
		return user.User{}, user.ErrInvalidCredentials
	}
	return u, nil
}

func (s *BcryptIdentitySource) Resolve(_ context.Context, _ user.ExternalSubject) (user.User, error) {
	return user.User{}, errors.New("bcrypt identity source does not support external subjects")
}

func (s *BcryptIdentitySource) Capabilities() user.IdentitySourceCapabilities {
	return user.IdentitySourceCapabilities{
		SupportsPasswordAuth:  true,
		SupportsPasswordReset: true,
	}
}
