// Package overview owns the admin landing-page aggregator. It's a
// read-only synthesis of data already living in other domain
// repositories (devices, deployments, channels, sysconfig); the
// dedicated package exists to give the SQL-shaped aggregator
// queries a place that doesn't bend any single domain's repo
// interface out of shape.
package overview

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type DeviceCounts struct {
	Total         int
	Accepted      int
	Pending       int
	Rejected      int
	Preauthorized int
	Noauth        int
}

type DeploymentCounts struct {
	Total          int
	Pending        int
	InProgress     int
	Finished       int
	Failed         int
	PartialFailure int
	Aborted        int
}

type ChannelCounts struct {
	Channels        int
	VisibleChannels int
	Listings        int
	SubscribedUsers int
}

// Snapshot is the single struct returned by the aggregator. PAT
// state lives on system_config and is loaded by the handler, not
// here — the overview repository is purely tabular.
type Snapshot struct {
	Devices     DeviceCounts
	Deployments DeploymentCounts
	Channels    ChannelCounts
	GeneratedAt time.Time
}

// TypeCount is one row in a "devices grouped by device_type"
// breakdown — used by the org-admin dashboard's Device-types card.
type TypeCount struct {
	DeviceType string
	Count      int
}

// OrgSnapshot is the org-admin dashboard's aggregator output:
// device-by-status and device-by-type breakdowns, both scoped to
// the orgs the caller admins. PendingClaimsCount and recent
// deployments come from sibling repositories at the handler layer;
// they're not on the snapshot.
type OrgSnapshot struct {
	Devices     DeviceCounts
	DeviceTypes []TypeCount
	GeneratedAt time.Time
}

// OwnerSnapshot is the regular-user dashboard's aggregator output:
// device-by-status scoped to devices the caller actively owns.
// Like OrgSnapshot, claim/deployment lists are joined in by the
// handler.
type OwnerSnapshot struct {
	Devices     DeviceCounts
	GeneratedAt time.Time
}

// Repository is implemented by Postgres in production and by a
// trivial in-memory Fake for tests.
type Repository interface {
	Snapshot(ctx context.Context) (Snapshot, error)

	// SnapshotForOrgs returns counts scoped to the supplied orgs.
	// An empty slice yields zeroed counts (not an error) — that's
	// the "regular user with no admin memberships" case, and a
	// caller using this method has already decided to render the
	// empty-state.
	SnapshotForOrgs(ctx context.Context, orgIDs []uuid.UUID) (OrgSnapshot, error)

	// SnapshotForOwner returns counts scoped to devices the supplied
	// user actively owns (ownerships.owner_id = userID AND
	// unassigned_at IS NULL).
	SnapshotForOwner(ctx context.Context, userID uuid.UUID) (OwnerSnapshot, error)
}
