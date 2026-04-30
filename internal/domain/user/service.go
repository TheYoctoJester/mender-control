package user

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service composes Repository operations that span more than a single call,
// applies cross-cutting validation, and ensures invariants like email
// uniqueness pre-write.
type Service struct {
	repo Repository
	now  func() time.Time
}

// PasswordHasher is the narrow contract Service needs from the password layer.
// The concrete implementation lives in internal/auth.
type PasswordHasher interface {
	Hash(password string) (string, error)
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// CreateInput is the validated input to Service.Create. Plaintext password
// stays inside this struct; the repository sees only the hash.
type CreateInput struct {
	Email       string
	DisplayName string
	Role        Role
	Password    string
}

func (in *CreateInput) normalize() {
	in.Email = NormalizeEmail(in.Email)
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	if in.DisplayName == "" {
		in.DisplayName = localPart(in.Email)
	}
}

func (in CreateInput) validate() error {
	if err := ValidateEmail(in.Email); err != nil {
		return err
	}
	if l := len(in.DisplayName); l == 0 || l > MaxDisplayNameLength {
		return newValidationError("display_name", fmt.Sprintf("must be 1..%d characters", MaxDisplayNameLength))
	}
	if !in.Role.Valid() {
		return newValidationError("role", "must be 'end_user' or 'customer_admin'")
	}
	if in.Password == "" {
		return newValidationError("password", "must not be empty")
	}
	return nil
}

// Create validates, hashes the password, and persists a new user. Returns
// ErrAlreadyExists if the email is already taken.
func (s *Service) Create(ctx context.Context, in CreateInput, hasher PasswordHasher) (User, error) {
	in.normalize()
	if err := in.validate(); err != nil {
		return User{}, err
	}

	hash, err := hasher.Hash(in.Password)
	if err != nil {
		return User{}, fmt.Errorf("hashing password: %w", err)
	}

	now := s.now().UTC()
	u := User{
		ID:           uuid.New(),
		Email:        in.Email,
		DisplayName:  in.DisplayName,
		Role:         in.Role,
		Status:       StatusActive,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := s.repo.Create(ctx, u); err != nil {
		return User{}, err
	}
	return u, nil
}

// ValidateEmail enforces lowercase, length, and RFC 5322 syntactic shape, with
// the additional rule that the address must be the bare addr-spec (no display
// name).
func ValidateEmail(email string) error {
	if email == "" {
		return newValidationError("email", "must not be empty")
	}
	if email != strings.ToLower(email) {
		return newValidationError("email", "must be lowercase")
	}
	if len(email) > MaxEmailLength {
		return newValidationError("email", fmt.Sprintf("must be at most %d characters", MaxEmailLength))
	}
	addr, err := mail.ParseAddress(email)
	if err != nil {
		return newValidationError("email", "must be a valid RFC 5322 address")
	}
	if addr.Name != "" || addr.Address != email {
		return newValidationError("email", "must be a bare address with no display name")
	}
	return nil
}

func localPart(email string) string {
	if i := strings.IndexByte(email, '@'); i > 0 {
		return email[:i]
	}
	return email
}

// IsValidationError reports whether err is a *ValidationError. Convenience
// over errors.As where only the type matters.
func IsValidationError(err error) bool {
	var ve *ValidationError
	return errors.As(err, &ve)
}
