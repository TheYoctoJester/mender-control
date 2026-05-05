//go:build test || integration

package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func TestBcryptIdentitySource_Authenticate(t *testing.T) {
	ctx := context.Background()
	repo := user.NewFake()
	hasher := NewBcryptHasher(4)
	hash, hashErr := hasher.Hash("hunter2")
	if hashErr != nil {
		t.Fatalf("hash: %v", hashErr)
	}
	now := time.Now().UTC().Truncate(time.Second)
	u := user.User{
		ID:           uuid.New(),
		Email:        "auth-test@example.com",
		DisplayName:  "Auth",
		Role:         user.RolePlatformAdmin,
		Status:       user.StatusActive,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}

	src := NewBcryptIdentitySource(repo)

	got, err := src.Authenticate(ctx, user.Credentials{Email: "AUTH-test@example.com", Password: "hunter2"})
	if err != nil {
		t.Fatalf("authenticate happy: %v", err)
	}
	if got.ID != u.ID {
		t.Errorf("got id %v, want %v", got.ID, u.ID)
	}

	if _, err := src.Authenticate(ctx, user.Credentials{Email: u.Email, Password: "wrong"}); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Errorf("wrong password: expected ErrInvalidCredentials, got %v", err)
	}
	if _, err := src.Authenticate(ctx, user.Credentials{Email: "missing@example.com", Password: "hunter2"}); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Errorf("unknown user: expected ErrInvalidCredentials, got %v", err)
	}

	if err := repo.SetStatus(ctx, u.ID, user.StatusDisabled); err != nil {
		t.Fatalf("disable: %v", err)
	}
	// Disabled-account login MUST collapse to ErrInvalidCredentials
	// on the wire so the response is indistinguishable from a wrong-
	// password attempt; otherwise the status code is an account-
	// enumeration oracle.
	if _, err := src.Authenticate(ctx, user.Credentials{Email: u.Email, Password: "hunter2"}); !errors.Is(err, user.ErrInvalidCredentials) {
		t.Errorf("disabled user: expected ErrInvalidCredentials, got %v", err)
	}
}

func TestBcryptIdentitySource_Capabilities(t *testing.T) {
	src := NewBcryptIdentitySource(user.NewFake())
	caps := src.Capabilities()
	if !caps.SupportsPasswordAuth || !caps.SupportsPasswordReset {
		t.Errorf("missing expected caps: %+v", caps)
	}
	if caps.SupportsExternalProvisioning || caps.SupportsMFA {
		t.Errorf("unexpected caps set: %+v", caps)
	}
}
