package postgres

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// SessionRepository implements user.SessionRepository.
type SessionRepository struct {
	pool *pgxpool.Pool
}

func NewSessionRepository(pool *pgxpool.Pool) *SessionRepository {
	return &SessionRepository{pool: pool}
}

func (r *SessionRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *SessionRepository) Create(ctx context.Context, s user.Session) error {
	ua := s.UserAgent
	var uaPtr *string
	if ua != "" {
		uaPtr = &ua
	}
	return r.q().CreateSession(ctx, gen.CreateSessionParams{
		ID:        s.ID,
		UserID:    s.UserID,
		CreatedAt: toTimestamptz(s.CreatedAt),
		ExpiresAt: toTimestamptz(s.ExpiresAt),
		IpAddr:    ipToAddr(s.IPAddr),
		UserAgent: uaPtr,
	})
}

func (r *SessionRepository) Get(ctx context.Context, id string) (user.Session, error) {
	row, err := r.q().GetSession(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return user.Session{}, user.ErrSessionNotFound
		}
		return user.Session{}, fmt.Errorf("getting session: %w", err)
	}

	s := user.Session{
		ID:        row.ID,
		UserID:    row.UserID,
		CreatedAt: row.CreatedAt.Time,
		ExpiresAt: row.ExpiresAt.Time,
	}
	if row.UserAgent != nil {
		s.UserAgent = *row.UserAgent
	}
	if row.IpAddr != nil && row.IpAddr.IsValid() {
		s.IPAddr = row.IpAddr.AsSlice()
	}
	if row.ImpersonatedUserID != nil {
		v := *row.ImpersonatedUserID
		s.ImpersonatedUserID = &v
	}
	return s, nil
}

func (r *SessionRepository) Delete(ctx context.Context, id string) error {
	return r.q().DeleteSession(ctx, id)
}

func (r *SessionRepository) DeleteForUser(ctx context.Context, userID uuid.UUID) error {
	return r.q().DeleteSessionsForUser(ctx, userID)
}

func (r *SessionRepository) DeleteExpired(ctx context.Context) (int64, error) {
	return r.q().DeleteExpiredSessions(ctx)
}

// SetImpersonation flips the impersonated_user_id on the row whose
// id is sessionID. Pass nil to stop impersonating. Returns
// user.ErrSessionNotFound when the row is missing.
func (r *SessionRepository) SetImpersonation(ctx context.Context, sessionID string, impersonated *uuid.UUID) error {
	rows, err := r.q().SetSessionImpersonation(ctx, gen.SetSessionImpersonationParams{
		ID:                 sessionID,
		ImpersonatedUserID: impersonated,
	})
	if err != nil {
		return fmt.Errorf("setting session impersonation: %w", err)
	}
	if rows == 0 {
		return user.ErrSessionNotFound
	}
	return nil
}

func ipToAddr(ip []byte) *netip.Addr {
	if len(ip) == 0 {
		return nil
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return nil
	}
	return &addr
}
