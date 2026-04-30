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
}

func NewBcryptIdentitySource(repo user.Repository) *BcryptIdentitySource {
	return &BcryptIdentitySource{repo: repo}
}

func (s *BcryptIdentitySource) Authenticate(ctx context.Context, creds user.Credentials) (user.User, error) {
	email := user.NormalizeEmail(creds.Email)
	if email == "" || creds.Password == "" {
		return user.User{}, user.ErrInvalidCredentials
	}

	u, err := s.repo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			// Indistinguishable from a wrong password by design.
			return user.User{}, user.ErrInvalidCredentials
		}
		return user.User{}, fmt.Errorf("looking up user: %w", err)
	}

	if u.Status == user.StatusDisabled {
		return user.User{}, user.ErrDisabled
	}

	if err := VerifyPassword(u.PasswordHash, creds.Password); err != nil {
		if errors.Is(err, ErrPasswordMismatch) {
			return user.User{}, user.ErrInvalidCredentials
		}
		return user.User{}, err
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
