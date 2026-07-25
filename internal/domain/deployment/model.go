// Package deployment models a Mender Control deployment and the
// per-chunk Mender Server deployments it fans out to. See
// docs/planning/04-domain-model.md §6 and 06-database-schema.md
// §4.7-§4.8. The third entity in those docs (DeviceDeployment,
// per-device drill-down) is deferred to a follow-up slice; the
// aggregated statistics on the chunk row are sufficient for the
// v1 progress UI.
package deployment

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusPending        Status = "pending"
	StatusInProgress     Status = "in_progress"
	StatusFinished       Status = "finished"
	StatusAborted        Status = "aborted"
	StatusFailed         Status = "failed"
	StatusPartialFailure Status = "partial_failure"
)

func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusInProgress, StatusFinished,
		StatusAborted, StatusFailed, StatusPartialFailure:
		return true
	}
	return false
}

func (s Status) Terminal() bool {
	switch s {
	case StatusFinished, StatusAborted, StatusFailed, StatusPartialFailure:
		return true
	}
	return false
}

// AggregatedStatistics matches Mender Server's per-deployment
// aggregated counts plus our own additions. Names match the JSON
// keys Mender returns; the zero values are the natural starting
// point at creation time.
type AggregatedStatistics struct {
	Total            int `json:"total"`
	Pending          int `json:"pending"`
	Downloading      int `json:"downloading"`
	Installing       int `json:"installing"`
	Rebooting        int `json:"rebooting"`
	Success          int `json:"success"`
	Failed           int `json:"failed"`
	NoArtifact       int `json:"noartifact"`
	AlreadyInstalled int `json:"already_installed"`
	Aborted          int `json:"aborted"`
	Decommissioned   int `json:"decommissioned"`
}

func (a AggregatedStatistics) Add(b AggregatedStatistics) AggregatedStatistics {
	return AggregatedStatistics{
		Total:            a.Total + b.Total,
		Pending:          a.Pending + b.Pending,
		Downloading:      a.Downloading + b.Downloading,
		Installing:       a.Installing + b.Installing,
		Rebooting:        a.Rebooting + b.Rebooting,
		Success:          a.Success + b.Success,
		Failed:           a.Failed + b.Failed,
		NoArtifact:       a.NoArtifact + b.NoArtifact,
		AlreadyInstalled: a.AlreadyInstalled + b.AlreadyInstalled,
		Aborted:          a.Aborted + b.Aborted,
		Decommissioned:   a.Decommissioned + b.Decommissioned,
	}
}

// Deployment is Mender Control's record of "the user clicked
// Deploy". It owns N MenderDeployment rows (one per chunk).
type Deployment struct {
	ID                uuid.UUID
	Name              string
	InitiatedByUserID uuid.UUID
	ReleaseID         uuid.UUID
	// OrganizationID is the org this deployment is scoped to for
	// org:read/abort. Set at creation from the target devices' common
	// org; nil when the targets span multiple orgs (or none), in which
	// case it is visible only to platform admins in the org-scoped list.
	OrganizationID  *uuid.UUID
	TargetDeviceIDs []uuid.UUID
	Status            Status
	ChunkSize         int
	Statistics        AggregatedStatistics
	StartedAt         *time.Time
	FinishedAt        *time.Time
	AbortedAt         *time.Time
	AbortedBy         *uuid.UUID
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// CreationStatus tracks whether the worker has successfully
// posted a given chunk to Mender Server.
type CreationStatus string

const (
	CreationPending CreationStatus = "pending_create"
	CreationCreated CreationStatus = "created"
	CreationFailed  CreationStatus = "create_failed"
)

// MenderDeployment is one chunk per row. It carries the local
// chunk index, the optional Mender-side deployment ID (set by the
// worker once the POST succeeds), and the polling bookkeeping
// (last_polled_at, next_poll_at, consecutive_unchanged_polls)
// driving the adaptive interval algorithm in
// 03-mender-server-integration.md §6.2.
type MenderDeployment struct {
	ID                        uuid.UUID
	DeploymentID              uuid.UUID
	ChunkIndex                int
	ChunkTotal                int
	MenderDeploymentID        string
	DeviceIDs                 []uuid.UUID
	Status                    string
	CreationStatus            CreationStatus
	CreationError             string
	CreationAttempts          int
	LastPolledAt              *time.Time
	NextPollAt                *time.Time
	ConsecutiveUnchangedPolls int
	Statistics                AggregatedStatistics
	CreatedAt                 time.Time
	UpdatedAt                 time.Time
}

// Defaults pinned at creation time per
// docs/planning/03-mender-server-integration.md §11.
const (
	DefaultChunkSize         = 5000
	DefaultMaxDevices        = 1_000_000
	MaxNameLength            = 256
	DefaultPollBaseInterval  = 30 * time.Second
	MaxPollInterval          = 10 * time.Minute
	UnchangedPollsBeforeBack = 3
)

var (
	ErrNotFound       = errors.New("deployment not found")
	ErrTargetEmpty    = errors.New("deployment must target at least one device")
	ErrTooManyDevices = errors.New("deployment exceeds the maximum target size")
	ErrNotOwner       = errors.New("end user can only target devices they own")
)
