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
		Role:         user.RoleRegular,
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

	if !long.ExpiresAt.After(short.ExpiresAt.Add(23 * time.Hour)) {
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

// TestSessionStore_TTLOverride pins that the SessionStoreConfig
// override callback wins over DefaultTTL on Issue. Production wires
// it to sysconfig.Get → SessionDurationSeconds; this test pins the
// mechanism so a regression doesn't silently fall back to env.
func TestSessionStore_TTLOverride(t *testing.T) {
	repo := user.NewFake()
	now := time.Now().UTC().Truncate(time.Second)
	u := user.User{
		ID:           uuid.New(),
		Email:        "ttl-override@example.com",
		DisplayName:  "TTL",
		Role:         user.RoleRegular,
		Status:       user.StatusActive,
		PasswordHash: "ignored",
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("create: %v", err)
	}

	store := NewSessionStore(repo.Sessions(), repo, SessionStoreConfig{
		DefaultTTL:    time.Hour,
		RememberMeTTL: 24 * time.Hour,
		TTLOverride: func(_ context.Context) time.Duration {
			return 5 * time.Minute
		},
	})
	ctx := context.Background()
	sess, err := store.Issue(ctx, u.ID, IssueOptions{})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	got := sess.ExpiresAt.Sub(sess.CreatedAt)
	if got != 5*time.Minute {
		t.Errorf("ttl override ignored: ttl=%v, want 5m", got)
	}

	// Remember-me must still bypass the override and use rememberMeTTL.
	rmSess, err := store.Issue(ctx, u.ID, IssueOptions{RememberMe: true})
	if err != nil {
		t.Fatalf("issue remember-me: %v", err)
	}
	if got := rmSess.ExpiresAt.Sub(rmSess.CreatedAt); got != 24*time.Hour {
		t.Errorf("remember-me TTL = %v, want 24h", got)
	}
}

// TestSessionStore_TTLOverride_ZeroFallsBack pins that an override
// returning 0 (e.g. sysconfig fetch failed) keeps the static
// DefaultTTL rather than dropping to a useless 0-duration session.
func TestSessionStore_TTLOverride_ZeroFallsBack(t *testing.T) {
	repo := user.NewFake()
	u := user.User{
		ID: uuid.New(), Email: "zero@example.com",
		Status: user.StatusActive, PasswordHash: "ignored",
	}
	if err := repo.Create(context.Background(), u); err != nil {
		t.Fatalf("create: %v", err)
	}
	store := NewSessionStore(repo.Sessions(), repo, SessionStoreConfig{
		DefaultTTL:  time.Hour,
		TTLOverride: func(_ context.Context) time.Duration { return 0 },
	})
	sess, err := store.Issue(context.Background(), u.ID, IssueOptions{})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if got := sess.ExpiresAt.Sub(sess.CreatedAt); got != time.Hour {
		t.Errorf("zero override should fall back to DefaultTTL; got %v", got)
	}
	// Suppress unused-import warning when strings isn't otherwise referenced.
	_ = strings.HasPrefix
}
