package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/domain/pagination"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// UserRepository implements user.Repository against PostgreSQL via the
// sqlc-generated query layer in gen/.
type UserRepository struct {
	pool *pgxpool.Pool
}

func NewUserRepository(pool *pgxpool.Pool) *UserRepository {
	return &UserRepository{pool: pool}
}

func (r *UserRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *UserRepository) Create(ctx context.Context, u user.User) error {
	err := r.q().CreateUser(ctx, gen.CreateUserParams{
		ID:           u.ID,
		Email:        u.Email,
		DisplayName:  u.DisplayName,
		Role:         string(u.Role),
		Status:       string(u.Status),
		PasswordHash: u.PasswordHash,
		LastLoginAt:  toTimestamptzPtr(u.LastLoginAt),
		CreatedAt:    toTimestamptz(u.CreatedAt),
		UpdatedAt:    toTimestamptz(u.UpdatedAt),
	})
	if err != nil {
		return mapPGError(err, user.ErrAlreadyExists)
	}
	return nil
}

func (r *UserRepository) Get(ctx context.Context, id uuid.UUID) (user.User, error) {
	row, err := r.q().GetUserByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return user.User{}, user.ErrNotFound
		}
		return user.User{}, fmt.Errorf("getting user by id: %w", err)
	}
	return rowToUser(row), nil
}

func (r *UserRepository) GetByEmail(ctx context.Context, email string) (user.User, error) {
	row, err := r.q().GetUserByEmail(ctx, user.NormalizeEmail(email))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return user.User{}, user.ErrNotFound
		}
		return user.User{}, fmt.Errorf("getting user by email: %w", err)
	}
	return rowToUser(row), nil
}

func (r *UserRepository) Update(ctx context.Context, u user.User) error {
	err := r.q().UpdateUser(ctx, gen.UpdateUserParams{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Role:        string(u.Role),
		Status:      string(u.Status),
		LastLoginAt: toTimestamptzPtr(u.LastLoginAt),
		UpdatedAt:   toTimestamptz(time.Now().UTC()),
	})
	if err != nil {
		return mapPGError(err, user.ErrAlreadyExists)
	}
	return nil
}

func (r *UserRepository) SetPassword(ctx context.Context, id uuid.UUID, hash string) error {
	return r.q().SetUserPassword(ctx, gen.SetUserPasswordParams{
		ID:           id,
		PasswordHash: hash,
		UpdatedAt:    toTimestamptz(time.Now().UTC()),
	})
}

func (r *UserRepository) SetStatus(ctx context.Context, id uuid.UUID, status user.Status) error {
	return r.q().SetUserStatus(ctx, gen.SetUserStatusParams{
		ID:        id,
		Status:    string(status),
		UpdatedAt: toTimestamptz(time.Now().UTC()),
	})
}

func (r *UserRepository) TouchLastLogin(ctx context.Context, id uuid.UUID, when time.Time) error {
	return r.q().TouchUserLastLogin(ctx, gen.TouchUserLastLoginParams{
		ID:          id,
		LastLoginAt: toTimestamptz(when.UTC()),
	})
}

func (r *UserRepository) List(ctx context.Context, filter user.ListFilter) (pagination.Page[user.User], error) {
	pr := filter.PageRequest.Normalized()

	cursor, err := DecodeCursor(pr.Cursor)
	if err != nil {
		return pagination.Page[user.User]{}, err
	}

	params := gen.ListUsersParams{
		Role:     stringPtr(filter.Role),
		Status:   stringPtr(filter.Status),
		Search:   nonEmptyPtr(filter.Search),
		// pr.PageSize is bounded to pagination.MaxPageSize (1000) by Normalized(),
		// well below int32's range; G115 is a false positive here.
		PageSize: int32(pr.PageSize) + 1, //nolint:gosec // fetch one extra to detect more pages
	}
	if !cursor.K.IsZero() {
		params.CursorCreatedAt = toTimestamptz(cursor.K)
		id := cursor.I
		params.CursorID = &id
	}

	rows, err := r.q().ListUsers(ctx, params)
	if err != nil {
		return pagination.Page[user.User]{}, fmt.Errorf("listing users: %w", err)
	}

	more := len(rows) > pr.PageSize
	if more {
		rows = rows[:pr.PageSize]
	}

	items := make([]user.User, 0, len(rows))
	for _, row := range rows {
		items = append(items, rowToUser(row))
	}

	page := pagination.Page[user.User]{Items: items}
	if more && len(items) > 0 {
		last := items[len(items)-1]
		page.NextCursor = EncodeCursor(Cursor{K: last.CreatedAt, I: last.ID})
	}
	return page, nil
}

func (r *UserRepository) CountActivePlatformAdmins(ctx context.Context) (int, error) {
	n, err := r.q().CountActivePlatformAdmins(ctx)
	if err != nil {
		return 0, fmt.Errorf("counting active platform admins: %w", err)
	}
	return int(n), nil
}

// --- mapping helpers --------------------------------------------------------

func rowToUser(g gen.User) user.User {
	return user.User{
		ID:           g.ID,
		Email:        g.Email,
		DisplayName:  g.DisplayName,
		Role:         user.Role(g.Role),
		Status:       user.Status(g.Status),
		PasswordHash: g.PasswordHash,
		LastLoginAt:  fromTimestamptzPtr(g.LastLoginAt),
		CreatedAt:    g.CreatedAt.Time,
		UpdatedAt:    g.UpdatedAt.Time,
	}
}

func toTimestamptz(t time.Time) pgtype.Timestamptz {
	if t.IsZero() {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func toTimestamptzPtr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

func fromTimestamptzPtr(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	t := ts.Time
	return &t
}

func stringPtr[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	s := string(*v)
	return &s
}

func nonEmptyPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// mapPGError converts a Postgres unique-violation into the supplied conflict
// sentinel; other errors are returned as-is.
func mapPGError(err error, onUniqueViolation error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return onUniqueViolation
	}
	return err
}
