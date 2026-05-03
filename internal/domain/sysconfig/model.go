// Package sysconfig owns the singleton system_config record. v1 stores the
// Mender Server URL and PAT state, the webhook shared secret (encrypted at
// rest), branding (logo / colors / product name), and the operational
// intervals that the worker subsystem reads at runtime.
//
// See docs/planning/06-database-schema.md §4.11.
package sysconfig

import (
	"time"

	"github.com/google/uuid"
)

// PATState is the lifecycle state of the configured Mender Server PAT, as
// observed by the (later) PAT health worker. Slice 3.2 only persists this
// field; the worker that drives transitions arrives in a later slice.
type PATState string

const (
	PATStateUnconfigured     PATState = "unconfigured"
	PATStateValid            PATState = "valid"
	PATStateExpiringSoon     PATState = "expiring_soon"
	PATStateExpiringImminent PATState = "expiring_imminent"
	PATStateInvalid          PATState = "invalid"
	PATStateUnknown          PATState = "unknown"
)

func (s PATState) Valid() bool {
	switch s {
	case PATStateUnconfigured, PATStateValid, PATStateExpiringSoon,
		PATStateExpiringImminent, PATStateInvalid, PATStateUnknown:
		return true
	}
	return false
}

// SystemConfig holds the singleton configuration row. Fields map 1:1 with
// the system_config table, except WebhookSecret which is the decrypted form
// of the BYTEA column.
type SystemConfig struct {
	MenderServerURL          string
	MenderPATState           PATState
	MenderPATExpiresAt       *time.Time
	MenderPATLastVerifiedAt  *time.Time
	WebhookSecret            string

	BrandingPrimaryColor   string
	BrandingSecondaryColor string
	BrandingLogoURL        string
	BrandingProductName    string

	PollBaseIntervalSeconds   int
	DeviceSyncIntervalSeconds int
	AuditRetentionDays        int
	SessionDurationSeconds    int

	UpdatedAt time.Time
	UpdatedBy *uuid.UUID
}

// Default values match the SQL defaults so that callers can construct a
// reasonable starting point without round-tripping through Postgres.
const (
	// Primary CTA / brand-fill color. Magenta from mender.io's
	// design system; admins can override via /system/config.
	DefaultPrimaryColor = "#921267"
	// Secondary / link color. Teal, paired with the primary
	// magenta in mender.io's identity.
	DefaultSecondaryColor             = "#01869E"
	DefaultProductName                = "Mender Control"
	DefaultPollBaseIntervalSeconds    = 30
	DefaultDeviceSyncIntervalSeconds  = 900
	DefaultAuditRetentionDays         = 365
	DefaultSessionDurationSeconds     = 86400

	MaxLogoURLLength    = 512
	MaxServerURLLength  = 512
	MaxProductNameLen   = 128
)
