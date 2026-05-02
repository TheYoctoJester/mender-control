//go:build test || integration

package user

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
)

// Fake is an in-memory Repository + SessionRepository for use in unit tests of
// dependent packages. It is build-tagged so production code cannot depend on
// it.
type Fake struct {
	mu       sync.Mutex
	users    map[uuid.UUID]User
	emails   map[string]uuid.UUID
	sessions map[string]Session
}

func NewFake() *Fake {
	return &Fake{
		users:    map[uuid.UUID]User{},
		emails:   map[string]uuid.UUID{},
		sessions: map[string]Session{},
	}
}

func (f *Fake) Create(_ context.Context, u User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.emails[u.Email]; exists {
		return ErrAlreadyExists
	}
	f.users[u.ID] = u
	f.emails[u.Email] = u.ID
	return nil
}

func (f *Fake) Get(_ context.Context, id uuid.UUID) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (f *Fake) GetByEmail(_ context.Context, email string) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.emails[NormalizeEmail(email)]
	if !ok {
		return User{}, ErrNotFound
	}
	return f.users[id], nil
}

func (f *Fake) Update(_ context.Context, u User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	existing, ok := f.users[u.ID]
	if !ok {
		return ErrNotFound
	}
	if existing.Email != u.Email {
		if _, taken := f.emails[u.Email]; taken {
			return ErrAlreadyExists
		}
		delete(f.emails, existing.Email)
		f.emails[u.Email] = u.ID
	}
	f.users[u.ID] = u
	return nil
}

func (f *Fake) SetPassword(_ context.Context, id uuid.UUID, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return ErrNotFound
	}
	u.PasswordHash = hash
	u.UpdatedAt = time.Now().UTC()
	f.users[id] = u
	return nil
}

func (f *Fake) SetStatus(_ context.Context, id uuid.UUID, status Status) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return ErrNotFound
	}
	u.Status = status
	u.UpdatedAt = time.Now().UTC()
	f.users[id] = u
	return nil
}

func (f *Fake) TouchLastLogin(_ context.Context, id uuid.UUID, when time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok {
		return ErrNotFound
	}
	t := when.UTC()
	u.LastLoginAt = &t
	u.UpdatedAt = t
	f.users[id] = u
	return nil
}

func (f *Fake) List(_ context.Context, filter ListFilter) (pagination.Page[User], error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	pr := filter.PageRequest.Normalized()
	out := make([]User, 0, len(f.users))
	for _, u := range f.users {
		if filter.Role != nil && u.Role != *filter.Role {
			continue
		}
		if filter.Status != nil && u.Status != *filter.Status {
			continue
		}
		if filter.Search != "" {
			needle := strings.ToLower(filter.Search)
			if !strings.Contains(strings.ToLower(u.Email), needle) &&
				!strings.Contains(strings.ToLower(u.DisplayName), needle) {
				continue
			}
		}
		out = append(out, u)
	}

	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})

	if len(out) > pr.PageSize {
		out = out[:pr.PageSize]
	}

	total := len(out)
	return pagination.Page[User]{Items: out, Total: &total}, nil
}

func (f *Fake) CountActivePlatformAdmins(_ context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, u := range f.users {
		if u.Role == RolePlatformAdmin && u.Status == StatusActive {
			n++
		}
	}
	return n, nil
}

// --- Sessions ---------------------------------------------------------------

func (f *Fake) CreateSession(_ context.Context, s Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sessions[s.ID] = s
	return nil
}

func (f *Fake) GetSession(_ context.Context, id string) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[id]
	if !ok {
		return Session{}, ErrSessionNotFound
	}
	return s, nil
}

func (f *Fake) DeleteSession(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, id)
	return nil
}

func (f *Fake) DeleteSessionsForUser(_ context.Context, userID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, s := range f.sessions {
		if s.UserID == userID {
			delete(f.sessions, id)
		}
	}
	return nil
}

func (f *Fake) DeleteExpiredSessions(_ context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now()
	var n int64
	for id, s := range f.sessions {
		if !s.ExpiresAt.After(now) {
			delete(f.sessions, id)
			n++
		}
	}
	return n, nil
}

func (f *Fake) SetSessionImpersonation(_ context.Context, sessionID string, impersonated *uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if impersonated == nil {
		s.ImpersonatedUserID = nil
	} else {
		v := *impersonated
		s.ImpersonatedUserID = &v
	}
	f.sessions[sessionID] = s
	return nil
}

// FakeSession exposes the Fake as a SessionRepository under the
// SessionRepository interface name. It returns the receiver wrapped to
// expose the session methods under the SessionRepository interface — useful
// when a test needs both the user and session repositories from a single
// in-memory backing store.
func (f *Fake) Sessions() SessionRepository { return (*sessionFacade)(f) }

type sessionFacade Fake

func (s *sessionFacade) Create(ctx context.Context, sess Session) error {
	return (*Fake)(s).CreateSession(ctx, sess)
}

func (s *sessionFacade) Get(ctx context.Context, id string) (Session, error) {
	return (*Fake)(s).GetSession(ctx, id)
}

func (s *sessionFacade) Delete(ctx context.Context, id string) error {
	return (*Fake)(s).DeleteSession(ctx, id)
}

func (s *sessionFacade) DeleteForUser(ctx context.Context, userID uuid.UUID) error {
	return (*Fake)(s).DeleteSessionsForUser(ctx, userID)
}

func (s *sessionFacade) DeleteExpired(ctx context.Context) (int64, error) {
	return (*Fake)(s).DeleteExpiredSessions(ctx)
}

func (s *sessionFacade) SetImpersonation(ctx context.Context, sessionID string, impersonated *uuid.UUID) error {
	return (*Fake)(s).SetSessionImpersonation(ctx, sessionID, impersonated)
}
