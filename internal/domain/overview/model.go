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

// Repository is implemented by Postgres in production and by a
// trivial in-memory Fake for tests.
type Repository interface {
	Snapshot(ctx context.Context) (Snapshot, error)
}
