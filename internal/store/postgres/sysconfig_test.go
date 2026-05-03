//go:build integration

package postgres

import (
	"crypto/rand"
	"testing"
	"time"

	"github.com/TheYoctoJester/mender-control/internal/crypto"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

func newTestKey(t *testing.T) crypto.Key {
	t.Helper()
	var k crypto.Key
	if _, err := rand.Read(k[:]); err != nil {
		t.Fatalf("rand: %v", err)
	}
	return k
}

func TestSystemConfigRepository_DefaultRow(t *testing.T) {
	pool := startContainer(t)
	if _, err := pool.Exec(t.Context(), `UPDATE system_config SET mender_server_url = '', mender_webhook_secret = NULL, branding_primary_color = '#921267', branding_secondary_color = '#01869E', branding_logo_url = '', branding_product_name = 'Mender Control', poll_base_interval_seconds = 30, device_sync_interval_seconds = 900, audit_retention_days = 365, session_duration_seconds = 86400, mender_pat_state = 'unconfigured', mender_pat_expires_at = NULL, mender_pat_last_verified_at = NULL, updated_by = NULL WHERE id = 1`); err != nil {
		t.Fatalf("reset: %v", err)
	}
	repo := NewSystemConfigRepository(pool, newTestKey(t))

	cfg, err := repo.Get(t.Context())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if cfg.MenderPATState != sysconfig.PATStateUnconfigured {
		t.Errorf("default pat_state = %q, want unconfigured", cfg.MenderPATState)
	}
	if cfg.BrandingPrimaryColor != sysconfig.DefaultPrimaryColor {
		t.Errorf("default primary = %q, want %q", cfg.BrandingPrimaryColor, sysconfig.DefaultPrimaryColor)
	}
	if cfg.BrandingSecondaryColor != sysconfig.DefaultSecondaryColor {
		t.Errorf("default secondary = %q, want %q", cfg.BrandingSecondaryColor, sysconfig.DefaultSecondaryColor)
	}
	if cfg.BrandingProductName != sysconfig.DefaultProductName {
		t.Errorf("default product = %q", cfg.BrandingProductName)
	}
	if cfg.WebhookSecret != "" {
		t.Errorf("expected empty webhook secret, got %q", cfg.WebhookSecret)
	}
}

func TestSystemConfigRepository_RoundTripWithEncryptedSecret(t *testing.T) {
	pool := startContainer(t)
	key := newTestKey(t)
	repo := NewSystemConfigRepository(pool, key)

	got, err := repo.Get(t.Context())
	if err != nil {
		t.Fatalf("initial get: %v", err)
	}

	got.MenderServerURL = "https://hosted.mender.io"
	got.MenderPATState = sysconfig.PATStateValid
	exp := time.Now().UTC().Add(180 * 24 * time.Hour).Truncate(time.Microsecond)
	got.MenderPATExpiresAt = &exp
	got.WebhookSecret = "totally-secret-shared-string"
	got.BrandingPrimaryColor = "#1a2b3c"
	got.BrandingProductName = "Mendertron 9000"
	got.PollBaseIntervalSeconds = 60
	got.DeviceSyncIntervalSeconds = 1800
	got.AuditRetentionDays = 30
	got.SessionDurationSeconds = 7200
	got.UpdatedAt = time.Now().UTC().Truncate(time.Microsecond)

	if updErr := repo.Update(t.Context(), got); updErr != nil {
		t.Fatalf("update: %v", updErr)
	}

	again, err := repo.Get(t.Context())
	if err != nil {
		t.Fatalf("re-get: %v", err)
	}
	if again.MenderServerURL != got.MenderServerURL {
		t.Errorf("server url mismatch")
	}
	if again.MenderPATState != got.MenderPATState {
		t.Errorf("pat state mismatch")
	}
	if again.MenderPATExpiresAt == nil || !again.MenderPATExpiresAt.Equal(exp) {
		t.Errorf("pat expires_at mismatch: %v vs %v", again.MenderPATExpiresAt, exp)
	}
	if again.WebhookSecret != got.WebhookSecret {
		t.Errorf("webhook secret round-trip failed: %q vs %q", again.WebhookSecret, got.WebhookSecret)
	}
	if again.BrandingPrimaryColor != got.BrandingPrimaryColor {
		t.Errorf("color mismatch")
	}
	if again.BrandingProductName != got.BrandingProductName {
		t.Errorf("product mismatch")
	}
	if again.PollBaseIntervalSeconds != got.PollBaseIntervalSeconds {
		t.Errorf("poll interval mismatch")
	}
}

func TestSystemConfigRepository_DecryptWithWrongKeyFails(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool) // ensure no encrypted state from a sibling test leaks in
	keyA := newTestKey(t)
	keyB := newTestKey(t)

	repoA := NewSystemConfigRepository(pool, keyA)
	cfg, err := repoA.Get(t.Context())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	cfg.WebhookSecret = "secret"
	cfg.UpdatedAt = time.Now().UTC()
	if err := repoA.Update(t.Context(), cfg); err != nil {
		t.Fatalf("update: %v", err)
	}

	repoB := NewSystemConfigRepository(pool, keyB)
	if _, err := repoB.Get(t.Context()); err == nil {
		t.Error("expected decrypt error with wrong key, got nil")
	}
}

func TestSystemConfigRepository_UpdatedByForeignKey(t *testing.T) {
	pool := startContainer(t)
	truncateAll(t, pool)
	repo := NewSystemConfigRepository(pool, newTestKey(t))
	users := NewUserRepository(pool)

	// Re-seed system_config since truncateAll cascades through it.
	if _, err := pool.Exec(t.Context(), `INSERT INTO system_config (id) VALUES (1) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatalf("seed system_config: %v", err)
	}

	admin := mustNewUser(t, "admin@example.com", user.RolePlatformAdmin)
	if err := users.Create(t.Context(), admin); err != nil {
		t.Fatalf("create user: %v", err)
	}

	cfg, err := repo.Get(t.Context())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	id := admin.ID
	cfg.UpdatedBy = &id
	cfg.UpdatedAt = time.Now().UTC()
	if updErr := repo.Update(t.Context(), cfg); updErr != nil {
		t.Fatalf("update: %v", updErr)
	}

	again, err := repo.Get(t.Context())
	if err != nil {
		t.Fatalf("re-get: %v", err)
	}
	if again.UpdatedBy == nil || *again.UpdatedBy != admin.ID {
		t.Errorf("updated_by = %v, want %v", again.UpdatedBy, admin.ID)
	}
}
