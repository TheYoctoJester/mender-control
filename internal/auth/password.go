// Package auth implements password hashing, server-side sessions, CSRF
// double-submit, and the BcryptIdentitySource that backs v1's built-in user
// store. It is consumed by internal/api but does not import the HTTP layer
// itself.
package auth

import (
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// BcryptHasher is the production password hasher. Cost defaults to 12 per
// docs/planning/04-domain-model.md §2.2; configurable via AuthConfig.
type BcryptHasher struct {
	Cost int
}

func NewBcryptHasher(cost int) BcryptHasher { return BcryptHasher{Cost: cost} }

func (h BcryptHasher) Hash(password string) (string, error) {
	if password == "" {
		return "", errors.New("password is empty")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), h.Cost)
	if err != nil {
		return "", fmt.Errorf("hashing password: %w", err)
	}
	return string(b), nil
}

// VerifyPassword reports whether the supplied plaintext matches the stored
// hash. It returns nil on a match, ErrPasswordMismatch on a mismatch, and a
// wrapped error on storage corruption.
func VerifyPassword(hash, password string) error {
	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return ErrPasswordMismatch
		}
		return fmt.Errorf("verifying password: %w", err)
	}
	return nil
}

var ErrPasswordMismatch = errors.New("password does not match")
