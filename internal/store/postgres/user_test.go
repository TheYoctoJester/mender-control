//go:build integration

package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func mustNewUser(t *testing.T, email string, role user.Role) user.User {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Microsecond)
	return user.User{
		ID:           uuid.New(),
		Email:        email,
		DisplayName:  "Test " + email,
		Role:         role,
		Status:       user.StatusActive,
		PasswordHash: "$2a$12$abcdefghijklmnopqrstuv",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

func TestUserRepository_CreateAndGet(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewUserRepository(pool)
	ctx := t.Context()

	u := mustNewUser(t, "alice@example.com", user.RoleEndUser)
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := repo.Get(ctx, u.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Email != u.Email || got.Role != u.Role || got.Status != u.Status {
		t.Errorf("round-trip mismatch: got %+v want %+v", got, u)
	}
	if got.LastLoginAt != nil {
		t.Errorf("expected nil last_login_at, got %v", got.LastLoginAt)
	}
}

func TestUserRepository_GetByEmail(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewUserRepository(pool)
	ctx := t.Context()

	u := mustNewUser(t, "bob@example.com", user.RoleCustomerAdmin)
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := repo.GetByEmail(ctx, "BOB@example.com") // exercises the lowercase normalization
	if err != nil {
		t.Fatalf("get by email: %v", err)
	}
	if got.ID != u.ID {
		t.Errorf("got id %v, want %v", got.ID, u.ID)
	}

	if _, err := repo.GetByEmail(ctx, "missing@example.com"); !errors.Is(err, user.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestUserRepository_DuplicateEmail(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewUserRepository(pool)
	ctx := t.Context()

	u := mustNewUser(t, "dup@example.com", user.RoleEndUser)
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("first create: %v", err)
	}
	u2 := mustNewUser(t, "dup@example.com", user.RoleEndUser)
	err := repo.Create(ctx, u2)
	if !errors.Is(err, user.ErrAlreadyExists) {
		t.Errorf("expected ErrAlreadyExists, got %v", err)
	}
}

func TestUserRepository_SetPasswordAndStatus(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewUserRepository(pool)
	ctx := t.Context()

	u := mustNewUser(t, "carol@example.com", user.RoleCustomerAdmin)
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := repo.SetPassword(ctx, u.ID, "new-hash"); err != nil {
		t.Fatalf("set password: %v", err)
	}
	if err := repo.SetStatus(ctx, u.ID, user.StatusDisabled); err != nil {
		t.Fatalf("set status: %v", err)
	}

	got, err := repo.Get(ctx, u.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.PasswordHash != "new-hash" {
		t.Errorf("password hash not updated: %q", got.PasswordHash)
	}
	if got.Status != user.StatusDisabled {
		t.Errorf("status not updated: %q", got.Status)
	}
}

func TestUserRepository_TouchLastLogin(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewUserRepository(pool)
	ctx := t.Context()

	u := mustNewUser(t, "dan@example.com", user.RoleEndUser)
	if err := repo.Create(ctx, u); err != nil {
		t.Fatalf("create: %v", err)
	}

	when := time.Now().UTC().Truncate(time.Second)
	if err := repo.TouchLastLogin(ctx, u.ID, when); err != nil {
		t.Fatalf("touch last login: %v", err)
	}

	got, err := repo.Get(ctx, u.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.LastLoginAt == nil {
		t.Fatal("expected non-nil last_login_at")
	}
	if !got.LastLoginAt.Equal(when) {
		t.Errorf("last_login_at = %v, want %v", got.LastLoginAt, when)
	}
}

func TestUserRepository_ListPagination(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewUserRepository(pool)
	ctx := t.Context()

	// Insert 5 users with increasing CreatedAt; they sort by created_at DESC.
	base := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 5; i++ {
		u := mustNewUser(t, "u"+string(rune('a'+i))+"@example.com", user.RoleEndUser)
		u.CreatedAt = base.Add(time.Duration(i) * time.Second)
		u.UpdatedAt = u.CreatedAt
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}

	page1, err := repo.List(ctx, user.ListFilter{
		PageRequest: pagination.PageRequest{PageSize: 3, SortDir: pagination.DirDesc},
	})
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	if len(page1.Items) != 3 {
		t.Errorf("page 1 size = %d, want 3", len(page1.Items))
	}
	if page1.NextCursor == "" {
		t.Error("expected NextCursor on partial page")
	}

	page2, err := repo.List(ctx, user.ListFilter{
		PageRequest: pagination.PageRequest{Cursor: page1.NextCursor, PageSize: 3},
	})
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if len(page2.Items) != 2 {
		t.Errorf("page 2 size = %d, want 2", len(page2.Items))
	}
	if page2.NextCursor != "" {
		t.Errorf("expected empty NextCursor on final page, got %q", page2.NextCursor)
	}
}

func TestUserRepository_ListFilters(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewUserRepository(pool)
	ctx := t.Context()

	for _, spec := range []struct {
		email string
		role  user.Role
	}{
		{"admin1@example.com", user.RoleCustomerAdmin},
		{"admin2@example.com", user.RoleCustomerAdmin},
		{"end1@example.com", user.RoleEndUser},
		{"end2@example.com", user.RoleEndUser},
	} {
		u := mustNewUser(t, spec.email, spec.role)
		if err := repo.Create(ctx, u); err != nil {
			t.Fatalf("create %q: %v", spec.email, err)
		}
	}

	role := user.RoleCustomerAdmin
	page, err := repo.List(ctx, user.ListFilter{
		Role:        &role,
		PageRequest: pagination.PageRequest{PageSize: 50},
	})
	if err != nil {
		t.Fatalf("list by role: %v", err)
	}
	if got := len(page.Items); got != 2 {
		t.Errorf("admin filter returned %d users, want 2", got)
	}

	page, err = repo.List(ctx, user.ListFilter{
		Search:      "admin",
		PageRequest: pagination.PageRequest{PageSize: 50},
	})
	if err != nil {
		t.Fatalf("list by search: %v", err)
	}
	if got := len(page.Items); got != 2 {
		t.Errorf("search 'admin' returned %d users, want 2", got)
	}
}

func TestSessionRepository_RoundTrip(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	users := NewUserRepository(pool)
	sessions := NewSessionRepository(pool)
	ctx := t.Context()

	u := mustNewUser(t, "session@example.com", user.RoleEndUser)
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	s := user.Session{
		ID:        "test-session-id-0123456789abcdefghijklmn",
		UserID:    u.ID,
		CreatedAt: now,
		ExpiresAt: now.Add(24 * time.Hour),
		UserAgent: "test/1.0",
	}
	if err := sessions.Create(ctx, s); err != nil {
		t.Fatalf("create session: %v", err)
	}

	got, err := sessions.Get(ctx, s.ID)
	if err != nil {
		t.Fatalf("get session: %v", err)
	}
	if got.UserID != u.ID || !got.ExpiresAt.Equal(s.ExpiresAt) || got.UserAgent != "test/1.0" {
		t.Errorf("session round-trip mismatch: %+v", got)
	}

	if err := sessions.Delete(ctx, s.ID); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if _, err := sessions.Get(ctx, s.ID); !errors.Is(err, user.ErrSessionNotFound) {
		t.Errorf("expected ErrSessionNotFound, got %v", err)
	}
}

func TestSessionRepository_DeleteExpired(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	users := NewUserRepository(pool)
	sessions := NewSessionRepository(pool)
	ctx := t.Context()

	u := mustNewUser(t, "expired@example.com", user.RoleEndUser)
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}

	now := time.Now().UTC()
	expired := user.Session{
		ID:        "expired-session-id-0123456789abcdef",
		UserID:    u.ID,
		CreatedAt: now.Add(-2 * time.Hour),
		ExpiresAt: now.Add(-1 * time.Hour),
	}
	live := user.Session{
		ID:        "live-session-id-0123456789abcdefghi",
		UserID:    u.ID,
		CreatedAt: now,
		ExpiresAt: now.Add(time.Hour),
	}
	for _, s := range []user.Session{expired, live} {
		if err := sessions.Create(ctx, s); err != nil {
			t.Fatalf("create session: %v", err)
		}
	}

	n, err := sessions.DeleteExpired(ctx)
	if err != nil {
		t.Fatalf("delete expired: %v", err)
	}
	if n != 1 {
		t.Errorf("DeleteExpired returned %d, want 1", n)
	}

	if _, err := sessions.Get(ctx, expired.ID); !errors.Is(err, user.ErrSessionNotFound) {
		t.Errorf("expired session still present: %v", err)
	}
	if _, err := sessions.Get(ctx, live.ID); err != nil {
		t.Errorf("live session unexpectedly removed: %v", err)
	}
}
