package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/crypto"
	"github.com/TheYoctoJester/mender-control/internal/mender"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// MenderPATSecretRepository implements mender.PATSecretStore against
// PostgreSQL. The token is encrypted with the master key on Save and
// decrypted on Get; callers see plaintext.
type MenderPATSecretRepository struct {
	pool *pgxpool.Pool
	key  crypto.Key
}

func NewMenderPATSecretRepository(pool *pgxpool.Pool, key crypto.Key) *MenderPATSecretRepository {
	return &MenderPATSecretRepository{pool: pool, key: key}
}

func (r *MenderPATSecretRepository) q() *gen.Queries { return gen.New(r.pool) }

func (r *MenderPATSecretRepository) Get(ctx context.Context) (mender.PATSecret, error) {
	row, err := r.q().GetMenderPATSecret(ctx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return mender.PATSecret{}, mender.ErrPATSecretNotFound
		}
		return mender.PATSecret{}, fmt.Errorf("getting mender_pat_secret: %w", err)
	}
	plaintext, err := crypto.Decrypt(r.key, row.EncryptedToken)
	if err != nil {
		return mender.PATSecret{}, fmt.Errorf("decrypting PAT: %w", err)
	}
	return mender.PATSecret{
		Token:     string(plaintext),
		PATID:     row.PatID,
		CreatedAt: row.CreatedAt.Time,
	}, nil
}

func (r *MenderPATSecretRepository) Save(ctx context.Context, s mender.PATSecret) error {
	if s.Token == "" {
		return errors.New("mender pat secret: empty token")
	}
	if s.PATID == "" {
		return errors.New("mender pat secret: empty pat id")
	}
	encrypted, err := crypto.Encrypt(r.key, []byte(s.Token))
	if err != nil {
		return fmt.Errorf("encrypting PAT: %w", err)
	}
	return r.q().UpsertMenderPATSecret(ctx, gen.UpsertMenderPATSecretParams{
		EncryptedToken: encrypted,
		PatID:          s.PATID,
		CreatedAt:      toTimestamptz(s.CreatedAt),
	})
}

func (r *MenderPATSecretRepository) Clear(ctx context.Context) error {
	return r.q().DeleteMenderPATSecret(ctx)
}
