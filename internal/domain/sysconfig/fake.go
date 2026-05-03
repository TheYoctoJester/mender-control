//go:build test || integration

package sysconfig

import (
	"context"
	"sync"
	"time"
)

// Fake is an in-memory Repository for unit tests. Holds a single
// SystemConfig value with sensible defaults that match the SQL seed.
type Fake struct {
	mu  sync.Mutex
	cfg SystemConfig
}

func NewFake() *Fake {
	return &Fake{
		cfg: SystemConfig{
			MenderPATState:            PATStateUnconfigured,
			BrandingPrimaryColor:      DefaultPrimaryColor,
			BrandingSecondaryColor:    DefaultSecondaryColor,
			BrandingProductName:       DefaultProductName,
			PollBaseIntervalSeconds:   DefaultPollBaseIntervalSeconds,
			DeviceSyncIntervalSeconds: DefaultDeviceSyncIntervalSeconds,
			AuditRetentionDays:        DefaultAuditRetentionDays,
			SessionDurationSeconds:    DefaultSessionDurationSeconds,
			UpdatedAt:                 time.Now().UTC(),
		},
	}
}

func (f *Fake) Get(_ context.Context) (SystemConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.cfg
	return c, nil
}

func (f *Fake) Update(_ context.Context, cfg SystemConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = cfg
	return nil
}

// Snapshot returns the current config for inspection in tests.
func (f *Fake) Snapshot() SystemConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg
}
