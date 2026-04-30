package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

const (
	// SessionIDByteLen is the raw randomness behind a session ID. The encoded
	// form is base64url-RawURLEncoded so the column width sits comfortably
	// within the VARCHAR(64) limit on sessions.id.
	SessionIDByteLen = 32

	// CookieName is the session cookie name.
	CookieName = "mc_session"
)

// SessionStore is the auth-side facade over user.SessionRepository plus the
// Repository for last-login bookkeeping. It generates IDs, applies the
// configured durations, and runs the periodic cleanup loop.
type SessionStore struct {
	sessions      user.SessionRepository
	users         user.Repository
	defaultTTL    time.Duration
	rememberMeTTL time.Duration
	now           func() time.Time
}

type SessionStoreConfig struct {
	DefaultTTL    time.Duration
	RememberMeTTL time.Duration
}

func NewSessionStore(sessions user.SessionRepository, users user.Repository, cfg SessionStoreConfig) *SessionStore {
	if cfg.DefaultTTL == 0 {
		cfg.DefaultTTL = 24 * time.Hour
	}
	if cfg.RememberMeTTL == 0 {
		cfg.RememberMeTTL = 30 * 24 * time.Hour
	}
	return &SessionStore{
		sessions:      sessions,
		users:         users,
		defaultTTL:    cfg.DefaultTTL,
		rememberMeTTL: cfg.RememberMeTTL,
		now:           time.Now,
	}
}

// IssueOptions tunes a session at creation time.
type IssueOptions struct {
	RememberMe bool
	IPAddr     net.IP
	UserAgent  string
}

// Issue creates and persists a session for userID. It also touches the user's
// last_login_at so the API surface can show it.
func (s *SessionStore) Issue(ctx context.Context, userID uuid.UUID, opts IssueOptions) (user.Session, error) {
	id, err := generateSessionID()
	if err != nil {
		return user.Session{}, err
	}

	now := s.now().UTC()
	ttl := s.defaultTTL
	if opts.RememberMe {
		ttl = s.rememberMeTTL
	}

	ua := opts.UserAgent
	if len(ua) > user.MaxUserAgentLength {
		ua = ua[:user.MaxUserAgentLength]
	}

	sess := user.Session{
		ID:        id,
		UserID:    userID,
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
		IPAddr:    opts.IPAddr,
		UserAgent: ua,
	}
	if err := s.sessions.Create(ctx, sess); err != nil {
		return user.Session{}, fmt.Errorf("persisting session: %w", err)
	}
	if err := s.users.TouchLastLogin(ctx, userID, now); err != nil {
		// Last-login bookkeeping is best-effort; do not fail the login.
		slog.WarnContext(ctx, "touch last login failed", "user_id", userID, "error", err)
	}
	return sess, nil
}

// Resolve loads a session by ID and verifies it has not expired. ErrSessionExpired
// is returned for expired sessions; callers must treat them as logged out.
func (s *SessionStore) Resolve(ctx context.Context, id string) (user.Session, user.User, error) {
	sess, err := s.sessions.Get(ctx, id)
	if err != nil {
		return user.Session{}, user.User{}, err
	}
	if !sess.ExpiresAt.After(s.now()) {
		_ = s.sessions.Delete(ctx, id)
		return user.Session{}, user.User{}, user.ErrSessionExpired
	}
	u, err := s.users.Get(ctx, sess.UserID)
	if err != nil {
		return user.Session{}, user.User{}, err
	}
	if u.Status == user.StatusDisabled {
		_ = s.sessions.DeleteForUser(ctx, u.ID)
		return user.Session{}, user.User{}, user.ErrDisabled
	}
	return sess, u, nil
}

// Revoke deletes a single session. Idempotent.
func (s *SessionStore) Revoke(ctx context.Context, id string) error {
	return s.sessions.Delete(ctx, id)
}

// RunCleanup blocks, periodically deleting expired sessions, until ctx is
// canceled. Intended to be invoked as a goroutine from main.
func (s *SessionStore) RunCleanup(ctx context.Context, period time.Duration) {
	if period <= 0 {
		period = 5 * time.Minute
	}
	t := time.NewTicker(period)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n, err := s.sessions.DeleteExpired(ctx)
			if err != nil && !errors.Is(err, context.Canceled) {
				slog.WarnContext(ctx, "expired session cleanup failed", "error", err)
				continue
			}
			if n > 0 {
				slog.DebugContext(ctx, "removed expired sessions", "count", n)
			}
		}
	}
}

func generateSessionID() (string, error) {
	buf := make([]byte, SessionIDByteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("reading randomness: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
