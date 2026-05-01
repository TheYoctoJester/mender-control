//go:build test || integration

package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func newFakeStore(t *testing.T) (*SessionStore, *user.Fake, user.User) {
	t.Helper()
	repo := user.NewFake()
	now := time.Now().UTC().Truncate(time.Second)
	u := user.User{
		ID:           uuid.New(),
		Email:        "session-test@example.com",
		DisplayName:  "Session",
		Role:         user.RoleEndUser,
		Status:       user.StatusActive,
		PasswordHash: "ignored",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	store := NewSessionStore(repo.Sessions(), repo, SessionStoreConfig{
		DefaultTTL:    time.Hour,
		RememberMeTTL: 24 * time.Hour,
	})
	return store, repo, u
}

func TestSessionStore_IssueAndResolve(t *testing.T) {
	store, _, u := newFakeStore(t)
	ctx := context.Background()

	sess, err := store.Issue(ctx, u.ID, IssueOptions{UserAgent: "test/1.0"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if sess.ID == "" {
		t.Fatal("empty session id")
	}
	if !sess.ExpiresAt.After(sess.CreatedAt) {
		t.Errorf("expires_at not after created_at: %v vs %v", sess.ExpiresAt, sess.CreatedAt)
	}

	got, err := store.Resolve(ctx, sess.ID)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.Session.ID != sess.ID || got.EffectiveUser.ID != u.ID {
		t.Errorf("resolve mismatch: %+v %+v", got.Session, got.EffectiveUser)
	}
	if got.Impersonator != nil {
		t.Errorf("non-impersonating session should leave Impersonator nil; got %+v", got.Impersonator)
	}
}

func TestSessionStore_RememberMeExtendsTTL(t *testing.T) {
	store, _, u := newFakeStore(t)
	ctx := context.Background()

	short, _ := store.Issue(ctx, u.ID, IssueOptions{})
	long, _ := store.Issue(ctx, u.ID, IssueOptions{RememberMe: true})

	if !long.ExpiresAt.After(short.ExpiresAt.Add(23*time.Hour)) {
		t.Errorf("remember-me did not extend TTL: short=%v long=%v", short.ExpiresAt, long.ExpiresAt)
	}
}

func TestSessionStore_TruncatesUserAgent(t *testing.T) {
	store, _, u := newFakeStore(t)
	ctx := context.Background()

	long := strings.Repeat("a", user.MaxUserAgentLength+50)
	sess, err := store.Issue(ctx, u.ID, IssueOptions{UserAgent: long})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if len(sess.UserAgent) != user.MaxUserAgentLength {
		t.Errorf("user agent len = %d, want %d", len(sess.UserAgent), user.MaxUserAgentLength)
	}
}

func TestSessionStore_ResolveExpired(t *testing.T) {
	store, repo, u := newFakeStore(t)
	ctx := context.Background()

	// Manufacture a session that's already expired.
	expired := user.Session{
		ID:        "expired-id",
		UserID:    u.ID,
		CreatedAt: time.Now().Add(-2 * time.Hour),
		ExpiresAt: time.Now().Add(-1 * time.Hour),
	}
	if err := repo.Sessions().Create(ctx, expired); err != nil {
		t.Fatalf("seed expired session: %v", err)
	}

	_, err := store.Resolve(ctx, expired.ID)
	if !errors.Is(err, user.ErrSessionExpired) {
		t.Errorf("expected ErrSessionExpired, got %v", err)
	}
}

func TestSessionStore_ResolveDisabledUser(t *testing.T) {
	store, repo, u := newFakeStore(t)
	ctx := context.Background()

	sess, _ := store.Issue(ctx, u.ID, IssueOptions{})
	if err := repo.SetStatus(ctx, u.ID, user.StatusDisabled); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	_, err := store.Resolve(ctx, sess.ID)
	if !errors.Is(err, user.ErrDisabled) {
		t.Errorf("expected ErrDisabled, got %v", err)
	}
}
