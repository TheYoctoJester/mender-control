// Package audit owns the AuditEvent entity, the Repository interface, and a
// Service that handlers and workers use to record events. The log is
// append-only at this layer; only the maintenance compaction job ever
// removes rows.
//
// See docs/planning/04-domain-model.md §7 and 06-database-schema.md §4.10.
package audit

import (
	"time"

	"github.com/google/uuid"
)

type Severity string

const (
	SeverityInfo    Severity = "info"
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

func (s Severity) Valid() bool {
	return s == SeverityInfo || s == SeverityWarning || s == SeverityError
}

// SubjectType is a string enum covering the entity classes the audit log can
// describe. Matches the vocabulary in 04-domain-model.md §7.1.
type SubjectType string

const (
	SubjectUser       SubjectType = "user"
	SubjectDevice     SubjectType = "device"
	SubjectDeployment SubjectType = "deployment"
	// SubjectListing is the slice-8.1 successor to the slice-6
	// "catalog_entry" subject. The persisted string stays
	// "catalog_entry" so audit rows written before the rename
	// (slice 6 onwards) keep reading verbatim — audit is
	// append-only, and a string-level rename would break
	// historical-row interpretation. New code refers to the
	// constant by its updated name; the wire/storage value is
	// unchanged.
	SubjectListing SubjectType = "catalog_entry"
	// SubjectChannel covers the slice-8 channels container. Until
	// 2026-05-02 channel.* events were misemitted under
	// SubjectListing because no constant existed; rows from before
	// that date carry subject_type="catalog_entry" with a channel
	// UUID in subject.id. Append-only: those rows are not
	// rewritten — filtering by "channel" surfaces only events
	// emitted after the fix.
	SubjectChannel SubjectType = "channel"
	// SubjectOrganization covers the slice-11 organizations table.
	// organization.* events stamp subject_type="organization" with
	// the organization UUID in subject.id; for membership events
	// (organization.member.add / remove / role_change) the affected
	// user id rides in metadata.user_id.
	SubjectOrganization SubjectType = "organization"
	// SubjectGroup covers device-group entities. group.* events
	// stamp subject_type="group" with the group UUID in subject.id;
	// device-membership events (group.member.add/remove/
	// auto_remove) carry the device id in metadata.device_id.
	SubjectGroup  SubjectType = "group"
	SubjectPAT    SubjectType = "pat"
	SubjectSystem SubjectType = "system"
)

type Subject struct {
	Type SubjectType
	ID   string
}

// Action codes follow the <subject_type>.<verb> form. Slice 1 introduces the
// authentication and user-management actions; later slices extend the
// vocabulary as more handlers gain audit emission.
const (
	ActionUserLogin         = "user.login"
	ActionUserLoginFailed   = "user.login_failed"
	ActionUserLogout        = "user.logout"
	ActionUserCreate        = "user.create"
	ActionUserUpdate        = "user.update"
	ActionUserDisable       = "user.disable"
	ActionUserEnable        = "user.enable"
	ActionUserPasswordReset = "user.password_reset"

	// Slice 11 organizations.
	ActionOrgCreate           = "organization.create"
	ActionOrgUpdate           = "organization.update"
	ActionOrgDelete           = "organization.delete"
	ActionOrgMemberAdd        = "organization.member.add"
	ActionOrgMemberRemove     = "organization.member.remove"
	ActionOrgMemberRoleChange = "organization.member.role_change"

	// Org DAG (org_dag_rbac). Edge changes are stamped on the child
	// org with parent_id in metadata; role changes on the owning org.
	ActionOrgEdgeAdd    = "organization.edge.add"
	ActionOrgEdgeRemove = "organization.edge.remove"
	ActionOrgRoleCreate = "organization.role.create"
	ActionOrgRoleUpdate = "organization.role.update"
	ActionOrgRoleDelete = "organization.role.delete"

	// Invitations. Stamped on the target org; metadata carries email
	// and role.
	ActionOrgInviteCreate = "organization.invite.create"
	ActionOrgInviteRevoke = "organization.invite.revoke"
	ActionOrgInviteAccept = "organization.invite.accept"

	// Slice 12 claim workflow. All stamped subject_type=device
	// with claim_id (and other relevant ids) in metadata.
	ActionClaimCreate        = "claim.create"
	ActionClaimCancel        = "claim.cancel"
	ActionClaimAccept        = "claim.accept"
	ActionClaimReject        = "claim.reject"
	ActionClaimAutoReject    = "claim.auto_reject"
	ActionClaimKeyRegenerate = "claim.key_regenerate"

	// Device placement (or unplacement, with new = nil).
	// Subject is the device; metadata carries previous_org_id,
	// new_org_id, and reason ("admin_patch" or "claim_accept").
	ActionDeviceOrganizationSet = "device.organization_set"

	// Artifact download (admin and end-user). Subject is the
	// listing; metadata carries the artifact_id, device_type, and
	// the URL's expires_at so historical lookups are still
	// meaningful even though the URL itself is dead.
	ActionListingArtifactDownload = "listing.artifact_download"

	// Image uploads. Subject is the entity that owns the image (the
	// branding logo's subject is the singleton system_config row so
	// its subject_type stays SubjectSystem). Metadata carries
	// image_id, mime, size_bytes, width, height; clear-events also
	// include previous_image_id.
	ActionBrandingLogoSet   = "branding.logo_set"
	ActionBrandingLogoClear = "branding.logo_clear"
	ActionOrgImageSet       = "organization.image_set"
	ActionOrgImageClear     = "organization.image_clear"
	ActionDeviceImageSet    = "device.image_set"
	ActionDeviceImageClear  = "device.image_clear"
	ActionChannelImageSet   = "channel.image_set"
	ActionChannelImageClear = "channel.image_clear"
	ActionListingImageSet   = "listing.image_set"
	ActionListingImageClear = "listing.image_clear"

	// Device groups. Subject is the group; metadata carries
	// device_id for member events. group.member.auto_remove is
	// emitted by the device-org-change cascade with
	// reason="device_org_changed".
	ActionGroupCreate           = "group.create"
	ActionGroupUpdate           = "group.update"
	ActionGroupDelete           = "group.delete"
	ActionGroupMemberAdd        = "group.member.add"
	ActionGroupMemberRemove     = "group.member.remove"
	ActionGroupMemberAutoRemove = "group.member.auto_remove"
	ActionGroupImageSet         = "group.image_set"
	ActionGroupImageClear       = "group.image_clear"
)

// Event is the audit record persisted in the audit_events table. ActorID is
// nil for system-originated events; ActorEmail is denormalized so the log
// survives user-lifecycle changes.
type Event struct {
	ID             uuid.UUID
	OccurredAt     time.Time
	ActorID        *uuid.UUID
	ActorEmail     string
	Action         string
	Subject        Subject
	Severity       Severity
	Metadata       map[string]any
	OrganizationID *uuid.UUID
}

// MaxActionLength matches the column width on audit_events.action.
const MaxActionLength = 128

// MaxSubjectIDLength matches audit_events.subject_id.
const MaxSubjectIDLength = 128

// MaxActorEmailLength matches audit_events.actor_email.
const MaxActorEmailLength = 320
