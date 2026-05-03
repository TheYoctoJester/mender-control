package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TheYoctoJester/mender-control/internal/crypto"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/store/postgres/gen"
)

// SystemConfigRepository implements sysconfig.Repository against PostgreSQL.
// The webhook secret is encrypted with the supplied master key before
// storage and decrypted on read; callers see plaintext only.
type SystemConfigRepository struct {
	pool *pgxpool.Pool
	key  crypto.Key
}

func NewSystemConfigRepository(pool *pgxpool.Pool, key crypto.Key) *SystemConfigRepository {
	return &SystemConfigRepository{pool: pool, key: key}
}

func (r *SystemConfigRepository) q() *gen.Queries { return gen.New(r.pool) }

// ErrSystemConfigMissing is returned by Get if, somehow, the seed row is not
// present. Should be impossible in practice — the migration seeds it — but
// we surface a clear error rather than panic if the operator deletes it.
var ErrSystemConfigMissing = errors.New("system_config singleton row is missing")

func (r *SystemConfigRepository) Get(ctx context.Context) (sysconfig.SystemConfig, error) {
	row, err := r.q().GetSystemConfig(ctx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sysconfig.SystemConfig{}, ErrSystemConfigMissing
		}
		return sysconfig.SystemConfig{}, fmt.Errorf("getting system_config: %w", err)
	}

	cfg := sysconfig.SystemConfig{
		MenderServerURL:           row.MenderServerUrl,
		MenderPATState:            sysconfig.PATState(row.MenderPatState),
		MenderPATExpiresAt:        fromTimestamptzPtr(row.MenderPatExpiresAt),
		MenderPATLastVerifiedAt:   fromTimestamptzPtr(row.MenderPatLastVerifiedAt),
		BrandingPrimaryColor:      row.BrandingPrimaryColor,
		BrandingSecondaryColor:    row.BrandingSecondaryColor,
		BrandingLogoURL:           row.BrandingLogoUrl,
		BrandingProductName:       row.BrandingProductName,
		PollBaseIntervalSeconds:   int(row.PollBaseIntervalSeconds),
		DeviceSyncIntervalSeconds: int(row.DeviceSyncIntervalSeconds),
		AuditRetentionDays:        int(row.AuditRetentionDays),
		SessionDurationSeconds:    int(row.SessionDurationSeconds),
		UpdatedAt:                 row.UpdatedAt.Time,
		UpdatedBy:                 row.UpdatedBy,
	}

	if len(row.MenderWebhookSecret) > 0 {
		plaintext, err := crypto.Decrypt(r.key, row.MenderWebhookSecret)
		if err != nil {
			return sysconfig.SystemConfig{}, fmt.Errorf("decrypting webhook secret: %w", err)
		}
		cfg.WebhookSecret = string(plaintext)
	}
	return cfg, nil
}

func (r *SystemConfigRepository) Update(ctx context.Context, cfg sysconfig.SystemConfig) error {
	if !cfg.MenderPATState.Valid() {
		return fmt.Errorf("invalid pat state: %q", cfg.MenderPATState)
	}

	var encryptedSecret []byte
	if cfg.WebhookSecret != "" {
		ct, err := crypto.Encrypt(r.key, []byte(cfg.WebhookSecret))
		if err != nil {
			return fmt.Errorf("encrypting webhook secret: %w", err)
		}
		encryptedSecret = ct
	}

	if cfg.UpdatedAt.IsZero() {
		cfg.UpdatedAt = time.Now().UTC()
	}

	return r.q().UpdateSystemConfig(ctx, gen.UpdateSystemConfigParams{
		MenderServerUrl:           cfg.MenderServerURL,
		MenderPatState:            string(cfg.MenderPATState),
		MenderPatExpiresAt:        toTimestamptzPtr(cfg.MenderPATExpiresAt),
		MenderPatLastVerifiedAt:   toTimestamptzPtr(cfg.MenderPATLastVerifiedAt),
		MenderWebhookSecret:       encryptedSecret,
		BrandingPrimaryColor:      cfg.BrandingPrimaryColor,
		BrandingSecondaryColor:    cfg.BrandingSecondaryColor,
		BrandingLogoUrl:           cfg.BrandingLogoURL,
		BrandingProductName:       cfg.BrandingProductName,
		// G115: configured intervals are bounded to plausible day-counts in the
		// CHECK constraint and validated in domain code; the int->int32 cast is safe.
		PollBaseIntervalSeconds:   int32(cfg.PollBaseIntervalSeconds),   //nolint:gosec
		DeviceSyncIntervalSeconds: int32(cfg.DeviceSyncIntervalSeconds), //nolint:gosec
		AuditRetentionDays:        int32(cfg.AuditRetentionDays),        //nolint:gosec
		SessionDurationSeconds:    int32(cfg.SessionDurationSeconds),    //nolint:gosec
		UpdatedAt:                 toTimestamptz(cfg.UpdatedAt),
		UpdatedBy:                 cfg.UpdatedBy,
	})
}
