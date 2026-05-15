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
	// ttlOverride lets callers (production wires it to sysconfig) supply a
	// per-Issue TTL that wins over defaultTTL. Returning 0 means "fall
	// back to defaultTTL". Read once per Issue so System config edits
	// take effect on the next session created.
	ttlOverride func(ctx context.Context) time.Duration
	now         func() time.Time
}

type SessionStoreConfig struct {
	DefaultTTL    time.Duration
	RememberMeTTL time.Duration
	// TTLOverride, when non-nil, is consulted before defaultTTL on
	// every Issue. The intended production wiring is sysconfig.Get →
	// SessionDurationSeconds; tests can leave it nil.
	TTLOverride func(ctx context.Context) time.Duration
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
		ttlOverride:   cfg.TTLOverride,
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
	// RememberMe always wins; otherwise consult the dynamic override
	// (sysconfig in production) and fall back to the compile-time
	// default if it's missing or zero.
	ttl := s.defaultTTL
	if !opts.RememberMe && s.ttlOverride != nil {
		if v := s.ttlOverride(ctx); v > 0 {
			ttl = v
		}
	}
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

// ResolvedSession carries the result of validating a session cookie:
// the session row itself, the effective user the request acts as,
// and (when impersonation is active) the original session owner.
type ResolvedSession struct {
	Session       user.Session
	EffectiveUser user.User
	// Impersonator is non-nil when Session.ImpersonatedUserID is set;
	// it holds the session-owner user (the admin). The middleware
	// uses this to surface the impersonator on the request context
	// so /auth/me can show "you're acting as X" and the audit
	// codes for start/stop have the real human as actor.
	Impersonator *user.User
}

// Resolve loads a session by ID, validates it has not expired, and
// resolves the effective user the request will act as. When the
// session has impersonated_user_id set, the effective user is the
// impersonated one and Impersonator is filled with the session
// owner; the rest of the API treats the request as if the
// impersonated user had logged in directly.
//
// ErrSessionExpired is returned for expired sessions, ErrDisabled
// for disabled users (either side of impersonation), and the
// session is dropped before returning.
func (s *SessionStore) Resolve(ctx context.Context, id string) (ResolvedSession, error) {
	sess, err := s.sessions.Get(ctx, id)
	if err != nil {
		return ResolvedSession{}, err
	}
	if !sess.ExpiresAt.After(s.now()) {
		_ = s.sessions.Delete(ctx, id)
		return ResolvedSession{}, user.ErrSessionExpired
	}
	owner, err := s.users.Get(ctx, sess.UserID)
	if err != nil {
		return ResolvedSession{}, err
	}
	if owner.Status == user.StatusDisabled {
		_ = s.sessions.DeleteForUser(ctx, owner.ID)
		return ResolvedSession{}, user.ErrDisabled
	}

	if sess.ImpersonatedUserID == nil {
		return ResolvedSession{Session: sess, EffectiveUser: owner}, nil
	}

	// Impersonation in progress: the effective identity is the
	// impersonated user; the session owner becomes the
	// impersonator, surfaced to handlers but not used as the
	// effective identity.
	impersonated, err := s.users.Get(ctx, *sess.ImpersonatedUserID)
	if err != nil {
		// The target user was deleted (FK is ON DELETE CASCADE on
		// the impersonated_user_id column, so we shouldn't see
		// this in practice). Clear impersonation and fall back to
		// the admin's identity.
		_ = s.sessions.SetImpersonation(ctx, sess.ID, nil)
		sess.ImpersonatedUserID = nil
		return ResolvedSession{Session: sess, EffectiveUser: owner}, nil
	}
	if impersonated.Status == user.StatusDisabled {
		// Refuse to impersonate a disabled user; clear and act as
		// the admin until a fresh impersonation is started.
		_ = s.sessions.SetImpersonation(ctx, sess.ID, nil)
		sess.ImpersonatedUserID = nil
		return ResolvedSession{Session: sess, EffectiveUser: owner}, nil
	}

	imp := owner
	return ResolvedSession{
		Session:       sess,
		EffectiveUser: impersonated,
		Impersonator:  &imp,
	}, nil
}

// SetImpersonation flips the impersonated_user_id column on a session
// row. Callers (the impersonate / stop handlers) construct the
// userID; pass nil to stop. This wraps the SessionRepository so the
// rest of the codebase doesn't reach into it directly.
func (s *SessionStore) SetImpersonation(ctx context.Context, sessionID string, impersonated *uuid.UUID) error {
	return s.sessions.SetImpersonation(ctx, sessionID, impersonated)
}

// Revoke deletes a single session. Idempotent.
func (s *SessionStore) Revoke(ctx context.Context, id string) error {
	return s.sessions.Delete(ctx, id)
}

// RevokeForUser deletes every session belonging to the user.
// Used by the platform-admin disable flow and the admin
// password-reset flow so a logged-in tab can't keep working
// past the action. Idempotent.
func (s *SessionStore) RevokeForUser(ctx context.Context, userID uuid.UUID) error {
	return s.sessions.DeleteForUser(ctx, userID)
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
