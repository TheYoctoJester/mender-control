// Package release owns Mender Control's local cache of releases
// discovered on Mender Server. It mirrors the slice-4 device cache:
// a worker pulls every page of /api/management/v1/deployments/releases
// and upserts here; the API serves it read-only. The catalog handler
// hard-validates incoming mender_release_name against this cache, so
// admins can't typo a name into existence.
//
// See docs/planning/03-mender-server-integration.md §7 (releases) and
// 04-domain-model.md §5 (catalog).
package release

import (
	"errors"
	"time"
)

// Release is one row in mender_releases. The release name doubles as
// the primary key — Mender Server enforces uniqueness, and there's no
// stable surrogate id we can rely on across API versions.
type Release struct {
	Name           string
	DeviceTypes    []string
	ArtifactCount  int
	ModifiedAt     *time.Time
	LastSyncedAt   time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

const (
	MaxNameLength = 256
)

var (
	ErrNotFound = errors.New("mender release not found in cache")
)
