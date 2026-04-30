//go:build test || integration

package user

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type stubHasher struct{ prefix string }

func (s stubHasher) Hash(p string) (string, error) { return s.prefix + p, nil }

func TestNormalizeEmail(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  Alice@Example.COM ", "alice@example.com"},
		{"BOB@host", "bob@host"},
		{"", ""},
	}
	for _, c := range cases {
		if got := NormalizeEmail(c.in); got != c.want {
			t.Errorf("NormalizeEmail(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestValidateEmail_Accepts(t *testing.T) {
	for _, ok := range []string{
		"a@b.co",
		"first.last+tag@example.com",
		"x@y",
	} {
		if err := ValidateEmail(ok); err != nil {
			t.Errorf("ValidateEmail(%q) unexpected error %v", ok, err)
		}
	}
}

func TestValidateEmail_Rejects(t *testing.T) {
	cases := []struct {
		in     string
		reason string
	}{
		{"", "empty"},
		{"NotLowercase@Example.com", "case"},
		{"no-at-sign", "syntax"},
		{`"Display" <a@b.co>`, "display name disallowed"},
		{strings.Repeat("a", 320) + "@b.co", "too long"},
	}
	for _, c := range cases {
		if err := ValidateEmail(c.in); err == nil {
			t.Errorf("ValidateEmail(%q) accepted, want %s rejection", c.in, c.reason)
		}
	}
}

func TestService_Create_HappyPath(t *testing.T) {
	repo := NewFake()
	svc := NewService(repo)
	ctx := context.Background()

	u, err := svc.Create(ctx, CreateInput{
		Email:       "  Alice@Example.com",
		DisplayName: " Alice ",
		Role:        RoleEndUser,
		Password:    "hunter2",
	}, stubHasher{prefix: "h:"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if u.Email != "alice@example.com" {
		t.Errorf("email not normalized: %q", u.Email)
	}
	if u.DisplayName != "Alice" {
		t.Errorf("display name not trimmed: %q", u.DisplayName)
	}
	if u.PasswordHash != "h:hunter2" {
		t.Errorf("password not hashed: %q", u.PasswordHash)
	}
	if u.Status != StatusActive {
		t.Errorf("default status not active: %q", u.Status)
	}
	if u.ID == uuid.Nil {
		t.Errorf("id was zero")
	}
}

func TestService_Create_RejectsDuplicateEmail(t *testing.T) {
	repo := NewFake()
	svc := NewService(repo)
	ctx := context.Background()
	in := CreateInput{Email: "x@y.co", DisplayName: "X", Role: RoleEndUser, Password: "p"}

	if _, err := svc.Create(ctx, in, stubHasher{}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	_, err := svc.Create(ctx, in, stubHasher{})
	if !errors.Is(err, ErrAlreadyExists) {
		t.Errorf("expected ErrAlreadyExists, got %v", err)
	}
}

func TestService_Create_RejectsBadInput(t *testing.T) {
	repo := NewFake()
	svc := NewService(repo)
	ctx := context.Background()

	cases := map[string]CreateInput{
		"empty email":    {Email: "", DisplayName: "X", Role: RoleEndUser, Password: "p"},
		"bad email":      {Email: "not-an-email", DisplayName: "X", Role: RoleEndUser, Password: "p"},
		"bad role":       {Email: "x@y.co", DisplayName: "X", Role: Role("bogus"), Password: "p"},
		"empty password": {Email: "x@y.co", DisplayName: "X", Role: RoleEndUser, Password: ""},
		"long display":   {Email: "x@y.co", DisplayName: strings.Repeat("a", 257), Role: RoleEndUser, Password: "p"},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := svc.Create(ctx, in, stubHasher{})
			if !IsValidationError(err) {
				t.Errorf("expected validation error, got %v", err)
			}
		})
	}
}

func TestRoleAndStatus_Valid(t *testing.T) {
	if !RoleEndUser.Valid() || !RoleCustomerAdmin.Valid() {
		t.Error("declared roles must validate")
	}
	if Role("foo").Valid() {
		t.Error("undeclared role accepted")
	}
	if !StatusActive.Valid() || !StatusDisabled.Valid() {
		t.Error("declared statuses must validate")
	}
	if Status("foo").Valid() {
		t.Error("undeclared status accepted")
	}
}
