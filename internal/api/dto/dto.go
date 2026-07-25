// Package dto holds the request and response wire types for the Mender
// Control HTTP API. They are deliberately separate from internal/domain types:
// domain types model the world, DTOs model the wire. See
// docs/planning/09-conventions.md §7.2.
package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
)

// --- Auth -------------------------------------------------------------------

type LoginRequest struct {
	Email      string `json:"email"       validate:"required,email,max=320"`
	Password   string `json:"password"    validate:"required,min=8,max=256"`
	RememberMe bool   `json:"remember_me"`
}

type LoginResponse struct {
	User UserBrief `json:"user"`
	// AdminOrganizationIDs ships in the login response so the SPA's
	// auth provider can render the admin shell on first paint
	// without a follow-up /auth/me round-trip. Mirrors the
	// MeResponse field.
	//
	// Superseded by EffectiveAccess (the SPA now derives admin-of-org
	// from the capability map); retained during the transition.
	AdminOrganizationIDs []uuid.UUID `json:"admin_organization_ids"`
	// EffectiveAccess maps each organization the caller can reach to
	// the capability keys that apply there (self plus descendants,
	// cascaded over the DAG). The SPA gates UI on this.
	EffectiveAccess map[string][]string `json:"effective_access"`
}

type UserBrief struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
}

func UserBriefFromDomain(u user.User) UserBrief {
	return UserBrief{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Role:        string(u.Role),
	}
}

type MeResponse struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	LastLoginAt *time.Time `json:"last_login_at"`
	// Impersonator is non-nil when the request is operating under
	// impersonation. The SPA reads it to render a "you are
	// impersonating X — stop" banner across both shells.
	Impersonator *UserBrief `json:"impersonator,omitempty"`
	// AdminOrganizationIDs lists every organization the caller is
	// an admin of (slice 11). The SPA uses it to decide whether to
	// render the admin shell at all and to show org-admin-only nav
	// entries; the backend still enforces authorization on every
	// request, so this is a UX hint rather than a security boundary.
	//
	// Superseded by EffectiveAccess; the SPA now derives admin-of-org
	// from the capability map. Retained during the transition.
	AdminOrganizationIDs []uuid.UUID `json:"admin_organization_ids"`
	// EffectiveAccess maps each reachable organization to the
	// capability keys that apply there (self plus descendants).
	EffectiveAccess map[string][]string `json:"effective_access"`
}

func MeResponseFromDomain(u user.User) MeResponse {
	return MeResponse{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Role:        string(u.Role),
		LastLoginAt: u.LastLoginAt,
	}
}

type CSRFResponse struct {
	CSRFToken string `json:"csrf_token"`
}

// ImpersonationStateResponse is returned by both
// POST /api/v1/admin/impersonate/{user_id} and
// POST /api/v1/auth/stop-impersonation.
type ImpersonationStateResponse struct {
	Impersonating bool `json:"impersonating"`
	// User is the EFFECTIVE identity after the call: the target on
	// start, the admin on stop.
	User UserBrief `json:"user"`
	// Impersonator is the session owner on a start call; nil on a
	// stop call.
	Impersonator *UserBrief `json:"impersonator,omitempty"`
	// AdminOrganizationIDs lists the orgs the EFFECTIVE user
	// (User above) is org-admin of. Mirrors the field on
	// LoginResponse / MeResponse so the SPA can pick the correct
	// post-impersonation home (/devices for an org admin,
	// /me/devices for a regular user, /overview for a platform
	// admin) without a follow-up /auth/me round-trip.
	//
	// Superseded by EffectiveAccess; retained during the transition.
	AdminOrganizationIDs []uuid.UUID `json:"admin_organization_ids"`
	// EffectiveAccess maps each reachable organization to the
	// capability keys that apply there for the EFFECTIVE user.
	EffectiveAccess map[string][]string `json:"effective_access"`
}

// --- Users (admin) ----------------------------------------------------------

type ListUserItem struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Role        string     `json:"role"`
	Status      string     `json:"status"`
	LastLoginAt *time.Time `json:"last_login_at"`
	CreatedAt   time.Time  `json:"created_at"`
	// DeviceCount is always 0 in slice 1 (devices arrive in slice 2). The
	// field is present so the API contract is forward-compatible.
	DeviceCount int `json:"device_count"`
}

type ListUsersResponse struct {
	Items      []ListUserItem `json:"items"`
	NextCursor string         `json:"next_cursor"`
	Total      *int           `json:"total"`
}

func ListUserItemFromDomain(u user.User) ListUserItem {
	return ListUserItem{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Role:        string(u.Role),
		Status:      string(u.Status),
		LastLoginAt: u.LastLoginAt,
		CreatedAt:   u.CreatedAt,
	}
}

type CreateUserRequest struct {
	Email            string `json:"email"               validate:"required,email,max=320"`
	DisplayName      string `json:"display_name"        validate:"required,min=1,max=256"`
	Role             string `json:"role"                validate:"required,oneof=regular platform_admin"`
	InitialPassword  string `json:"initial_password"    validate:"omitempty,min=8,max=256"`
	SendWelcomeEmail *bool  `json:"send_welcome_email"`
}

type CreateUserResponse struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

func CreateUserResponseFromDomain(u user.User) CreateUserResponse {
	return CreateUserResponse{
		ID:          u.ID,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Role:        string(u.Role),
		Status:      string(u.Status),
		CreatedAt:   u.CreatedAt,
	}
}

// UpdateUserRequest is the admin-side PATCH body. Every field is
// optional; nil means "leave unchanged". Email change rides through
// here too — uniqueness is enforced by the unique index on
// lower(email), surfaced as 409.
type UpdateUserRequest struct {
	Email       *string `json:"email"        validate:"omitempty,email,max=320"`
	DisplayName *string `json:"display_name" validate:"omitempty,min=1,max=256"`
	Role        *string `json:"role"         validate:"omitempty,oneof=regular platform_admin"`
	Status      *string `json:"status"       validate:"omitempty,oneof=active disabled"`
}

// ResetUserPasswordRequest carries the new plaintext password. The
// admin types it once, communicates it to the user out-of-band; v1
// has no welcome-email / password-reset-token flow.
type ResetUserPasswordRequest struct {
	NewPassword string `json:"new_password" validate:"required,min=12,max=256"`
}

// SelfUpdateRequest is the self-service /me PATCH body. Scope is
// deliberately narrower than UpdateUserRequest — role and status
// are admin-only, and email is also admin-only in v1 (changing
// the login identifier needs out-of-band coordination an
// authenticated session can't safely provide alone).
type SelfUpdateRequest struct {
	DisplayName *string `json:"display_name" validate:"omitempty,min=1,max=256"`
}

// SelfPasswordRequest is the self-service password-change body.
// Unlike the admin-side reset, the user must prove they know the
// current password — defends against a hijacked session pivoting
// to a credential change.
type SelfPasswordRequest struct {
	CurrentPassword string `json:"current_password" validate:"required,min=1,max=256"`
	NewPassword     string `json:"new_password"     validate:"required,min=12,max=256"`
}

// --- Audit (admin) ----------------------------------------------------------

type AuditActor struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
}

type AuditEventItem struct {
	ID         uuid.UUID      `json:"id"`
	OccurredAt time.Time      `json:"occurred_at"`
	Actor      *AuditActor    `json:"actor"`
	Action     string         `json:"action"`
	Subject    AuditSubject   `json:"subject"`
	Severity   string         `json:"severity"`
	Metadata   map[string]any `json:"metadata"`
}

type AuditSubject struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

type ListAuditResponse struct {
	Items      []AuditEventItem `json:"items"`
	NextCursor string           `json:"next_cursor"`
	Total      *int             `json:"total"`
}

// AuditEventItemFromDomain converts a domain Event to the wire shape. Actor
// resolution happens at the handler level (it's a join), so the actor
// argument is supplied by the caller; pass nil for system events or
// unresolvable users.
func AuditEventItemFromDomain(e audit.Event, actor *AuditActor) AuditEventItem {
	return AuditEventItem{
		ID:         e.ID,
		OccurredAt: e.OccurredAt,
		Actor:      actor,
		Action:     e.Action,
		Subject:    AuditSubject{Type: string(e.Subject.Type), ID: e.Subject.ID},
		Severity:   string(e.Severity),
		Metadata:   e.Metadata,
	}
}

// --- System / Mender bootstrap (admin) -------------------------------------

type TestMenderRequest struct {
	ServerURL string `json:"server_url" validate:"omitempty,url"`
	PAT       string `json:"pat"        validate:"omitempty,min=8"`
}

type TestMenderIdentity struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type TestMenderResponse struct {
	Reachable bool                `json:"reachable"`
	Identity  *TestMenderIdentity `json:"identity"`
	Plan      string              `json:"plan"`
	TenantID  string              `json:"tenant_id"`
	Addons    []string            `json:"addons"`
	Errors    []string            `json:"errors"`
}

type PutMenderPATRequest struct {
	PAT       string `json:"pat"        validate:"required,min=8"`
	ServerURL string `json:"server_url" validate:"omitempty,url"`
}

type PutMenderPATResponse struct {
	PATState          string    `json:"pat_state"`
	PATExpiresAt      time.Time `json:"pat_expires_at"`
	PATLastVerifiedAt time.Time `json:"pat_last_verified_at"`
}

// RotateWebhookSecretResponse carries the freshly-minted webhook
// secret. The plaintext is shown to the admin EXACTLY ONCE; subsequent
// reads of /system/config only return the webhook_configured boolean.
type RotateWebhookSecretResponse struct {
	Secret    string    `json:"secret"`
	RotatedAt time.Time `json:"rotated_at"`
}

// BrandingResponse is the public-safe subset of system_config used by
// the SPA to whitelabel the chrome (product name, primary color, logo).
// Served without auth so the LoginPage can render before a session
// exists. No PAT, webhook, or operational tunables leak.
type BrandingResponse struct {
	ProductName    string `json:"product_name"`
	PrimaryColor   string `json:"primary_color"`
	SecondaryColor string `json:"secondary_color"`
	LogoURL        string `json:"logo_url"`
}

// --- System config (admin) -------------------------------------------------

type SystemConfigMender struct {
	ServerURL         string     `json:"server_url"`
	PATState          string     `json:"pat_state"`
	PATExpiresAt      *time.Time `json:"pat_expires_at"`
	PATLastVerifiedAt *time.Time `json:"pat_last_verified_at"`
	WebhookConfigured bool       `json:"webhook_configured"`
}

type SystemConfigBranding struct {
	PrimaryColor   string `json:"primary_color"`
	SecondaryColor string `json:"secondary_color"`
	LogoURL        string `json:"logo_url"`
	ProductName    string `json:"product_name"`
}

type SystemConfigOperational struct {
	PollBaseIntervalSeconds   int `json:"poll_base_interval_seconds"`
	DeviceSyncIntervalSeconds int `json:"device_sync_interval_seconds"`
	AuditRetentionDays        int `json:"audit_retention_days"`
	SessionDurationSeconds    int `json:"session_duration_seconds"`
}

type SystemConfigActor struct {
	ID          uuid.UUID `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
}

type SystemConfigResponse struct {
	Mender      SystemConfigMender      `json:"mender"`
	Branding    SystemConfigBranding    `json:"branding"`
	Operational SystemConfigOperational `json:"operational"`
	UpdatedAt   time.Time               `json:"updated_at"`
	UpdatedBy   *SystemConfigActor      `json:"updated_by"`
}

// PatchSystemConfigRequest mirrors §9.2 — every field is optional, with
// pointer-to-struct + pointer-to-field so the handler can distinguish
// "field omitted" from "field explicitly set to its zero value".
type PatchSystemConfigRequest struct {
	Branding    *PatchBranding    `json:"branding"    validate:"omitempty"`
	Operational *PatchOperational `json:"operational" validate:"omitempty"`
}

type PatchBranding struct {
	PrimaryColor   *string `json:"primary_color"   validate:"omitempty,hexcolor"`
	SecondaryColor *string `json:"secondary_color" validate:"omitempty,hexcolor"`
	LogoURL        *string `json:"logo_url"        validate:"omitempty,url|len=0"`
	ProductName    *string `json:"product_name"    validate:"omitempty,max=128"`
}

type PatchOperational struct {
	PollBaseIntervalSeconds   *int `json:"poll_base_interval_seconds"   validate:"omitempty,min=5"`
	DeviceSyncIntervalSeconds *int `json:"device_sync_interval_seconds" validate:"omitempty,min=60"`
	AuditRetentionDays        *int `json:"audit_retention_days"         validate:"omitempty,min=1"`
	SessionDurationSeconds    *int `json:"session_duration_seconds"     validate:"omitempty,min=300"`
}

// --- Devices (admin in slice 4.1; user filter arrives with ownership) -----

type DeviceItem struct {
	ID                uuid.UUID         `json:"id"`
	Name              string            `json:"name"`
	Status            string            `json:"status"`
	DeviceType        string            `json:"device_type"`
	InstalledArtifact string            `json:"installed_artifact"`
	LastSeenAt        *time.Time        `json:"last_seen_at"`
	LastInventorySync time.Time         `json:"last_inventory_sync"`
	InventoryAttrs    map[string]any    `json:"inventory_attrs"`
	Tags              map[string]string `json:"tags"`
	// OrganizationID is nullable. A nil value renders as `null`
	// in JSON and indicates an uncategorized device. The admin
	// SPA shows it as an "Uncategorized" pill.
	OrganizationID *uuid.UUID `json:"organization_id"`
	// ClaimKey is omitted from /me/devices responses — physical
	// possession of the device (and visibility of the key the
	// manufacturer printed/displayed) is the auth signal for end
	// users. Admin-side responses populate this; regular org
	// members do not see other devices' keys.
	ClaimKey      string     `json:"claim_key,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	ActiveOwnerID *uuid.UUID `json:"active_owner_id"`
	// ImageURL is the self-URL for an uploaded avatar
	// (/api/v1/images/<id>), or nil when no image is attached.
	ImageURL *string `json:"image_url"`
	// Groups is the list of device groups this device currently
	// belongs to, in name-sorted order. Populated by handlers
	// that list or fetch devices; empty (not nil) when the
	// device is in no groups. Same shape on admin and /me
	// surfaces — regular members were granted read visibility
	// of their owned devices' group memberships.
	Groups []GroupRef `json:"groups"`
}

type ListDevicesResponse struct {
	Items      []DeviceItem `json:"items"`
	NextCursor string       `json:"next_cursor"`
	Total      *int         `json:"total"`
}

// ListDeviceTypesResponse is GET /api/v1/devices/device-types —
// distinct device_type strings observed on cached devices,
// org-scoped like ListDevicesResponse. Used by the SPA's
// listing-create dialog to surface in-fleet device types as
// click-to-add chips.
type ListDeviceTypesResponse struct {
	Items []string `json:"items"`
}

// MoveDeviceRequest carries the target org_id for the admin
// PATCH /devices/{id}/organization. A nil value uncategorizes
// the device (sets organization_id to NULL). The validator no
// longer marks the field required — JSON `null` and an absent
// field both yield the same in-Go pointer state.
type MoveDeviceRequest struct {
	OrganizationID *uuid.UUID `json:"organization_id"`
}

// RegenerateClaimKeyResponse carries the freshly minted claim key
// for the admin-only POST /api/v1/devices/{id}/claim-key/regenerate
// endpoint. Admins copy this and re-distribute it; the previous
// value stops working immediately.
type RegenerateClaimKeyResponse struct {
	ClaimKey string `json:"claim_key"`
}

type DeviceOwnershipInfo struct {
	OwnerID    uuid.UUID `json:"owner_id"`
	AssignedAt time.Time `json:"assigned_at"`
	AssignedBy uuid.UUID `json:"assigned_by"`
	Notes      string    `json:"notes"`
}

type DeviceDetailResponse struct {
	Device          DeviceItem           `json:"device"`
	ActiveOwnership *DeviceOwnershipInfo `json:"active_ownership"`
}

// --- Ownerships (slice 5) ------------------------------------------------

type AssignOwnershipRequest struct {
	DeviceID uuid.UUID `json:"device_id" validate:"required"`
	OwnerID  uuid.UUID `json:"owner_id"  validate:"required"`
	Notes    string    `json:"notes"     validate:"omitempty,max=1000"`
	// Reassign flips Assign from "409 if already owned" to "atomic
	// unassign-then-assign". Defaults to false to keep accidental
	// overwrites visible.
	Reassign bool `json:"reassign"`
}

type OwnershipResponse struct {
	ID           uuid.UUID  `json:"id"`
	DeviceID     uuid.UUID  `json:"device_id"`
	OwnerID      uuid.UUID  `json:"owner_id"`
	AssignedAt   time.Time  `json:"assigned_at"`
	AssignedBy   uuid.UUID  `json:"assigned_by"`
	UnassignedAt *time.Time `json:"unassigned_at"`
	UnassignedBy *uuid.UUID `json:"unassigned_by"`
	Notes        string     `json:"notes"`
}

// --- Channels and Listings (slice 8, renamed slice 8.1) -------------------
//
// Slice 8 introduced a two-level model — per-release Listings and
// named Channels that hold them. Slice 8.1 renamed catalog→channel
// and catalog_release→listing across the stack to match the
// user-facing vocabulary (app-store metaphor).

type ListingResponse struct {
	ID                uuid.UUID `json:"id"`
	Name              string    `json:"name"`
	MenderReleaseName string    `json:"mender_release_name"`
	Description       string    `json:"description"`
	Changelog         string    `json:"changelog"`
	DeviceTypes       []string  `json:"device_types"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	ImageURL          *string   `json:"image_url"`
}

type ListListingsResponse struct {
	Items      []ListingResponse `json:"items"`
	NextCursor string            `json:"next_cursor"`
	Total      *int              `json:"total"`
}

type CreateListingRequest struct {
	Name              string   `json:"name"                validate:"required,min=1,max=256"`
	MenderReleaseName string   `json:"mender_release_name" validate:"required,min=1,max=256"`
	Description       string   `json:"description"         validate:"omitempty,max=8192"`
	Changelog         string   `json:"changelog"           validate:"omitempty,max=8192"`
	DeviceTypes       []string `json:"device_types"        validate:"omitempty,dive,min=1,max=256"`
}

type UpdateListingRequest struct {
	Name        *string   `json:"name"         validate:"omitempty,min=1,max=256"`
	Description *string   `json:"description"  validate:"omitempty,max=8192"`
	Changelog   *string   `json:"changelog"    validate:"omitempty,max=8192"`
	DeviceTypes *[]string `json:"device_types" validate:"omitempty,dive,min=1,max=256"`
}

type ChannelResponse struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Visible     bool      `json:"visible"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	ImageURL    *string   `json:"image_url"`
}

type ListChannelsResponse struct {
	Items []ChannelResponse `json:"items"`
}

type CreateChannelRequest struct {
	Name        string `json:"name"        validate:"required,min=1,max=256"`
	Description string `json:"description" validate:"omitempty,max=8192"`
	Visible     bool   `json:"visible"`
}

type UpdateChannelRequest struct {
	Name        *string `json:"name"        validate:"omitempty,min=1,max=256"`
	Description *string `json:"description" validate:"omitempty,max=8192"`
	Visible     *bool   `json:"visible"`
}

type ChannelDetailResponse struct {
	Channel        ChannelResponse            `json:"channel"`
	Listings       []ListingResponse          `json:"listings"`
	Subscribers    []ChannelSubscriberItem    `json:"subscribers"`
	OrgSubscribers []ChannelOrgSubscriberItem `json:"org_subscribers"`
}

type ChannelSubscriberItem struct {
	UserID       uuid.UUID `json:"user_id"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"display_name"`
	Role         string    `json:"role"`
	SubscribedAt time.Time `json:"subscribed_at"`
}

// ChannelOrgSubscriberItem is one org-subscription row in the
// channel-detail response. Mirrors ChannelSubscriberItem but for
// organizations: every member of the org gains visibility on the
// channel.
type ChannelOrgSubscriberItem struct {
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	SubscribedAt   time.Time `json:"subscribed_at"`
}

// ArtifactDownloadResponse is the body returned by GET
// /api/v1/listings/{id}/artifact and its /me/ sibling. The url is
// a short-lived signed URL pointing at Mender Server's artifact
// storage; the SPA opens it in a new tab. expires_at is surfaced
// for UX so the caller can tell the user when the link goes stale.
type ArtifactDownloadResponse struct {
	URL        string    `json:"url"`
	ExpiresAt  time.Time `json:"expires_at"`
	Filename   string    `json:"filename"`
	DeviceType string    `json:"device_type"`
	ArtifactID string    `json:"artifact_id"`
}

// MyChannelItem is one row in GET /me/channels: a visible channel
// the caller is subscribed to, with the listings reachable through
// it (filtered to the caller's actively-owned device types). Empty
// `listings` is meaningful — it means the channel is set up for
// the user but nothing in it matches their devices yet.
type MyChannelItem struct {
	Channel  ChannelResponse   `json:"channel"`
	Listings []ListingResponse `json:"listings"`
}

type ListMyChannelsResponse struct {
	Items []MyChannelItem `json:"items"`
}

// --- Deployments (slice 7) -------------------------------------------------

type CreateDeploymentRequest struct {
	Name      string      `json:"name"             validate:"required,min=1,max=256"`
	ReleaseID uuid.UUID   `json:"release_id" validate:"required"`
	DeviceIDs []uuid.UUID `json:"device_ids"       validate:"required,min=1,max=1000000,dive,required"`
	// ChunkSize is optional; the handler defaults to the v1
	// constant from 03-mender-server-integration.md §11.
	ChunkSize int `json:"chunk_size" validate:"omitempty,min=1,max=5000"`
}

type DeploymentStatistics struct {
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

type DeploymentItem struct {
	ID                uuid.UUID            `json:"id"`
	Name              string               `json:"name"`
	InitiatedByUserID uuid.UUID            `json:"initiated_by_user_id"`
	ReleaseID         uuid.UUID            `json:"release_id"`
	OrganizationID    *uuid.UUID           `json:"organization_id"`
	Status            string               `json:"status"`
	ChunkSize         int                  `json:"chunk_size"`
	DeviceCount       int                  `json:"device_count"`
	Statistics        DeploymentStatistics `json:"statistics"`
	StartedAt         *time.Time           `json:"started_at"`
	FinishedAt        *time.Time           `json:"finished_at"`
	AbortedAt         *time.Time           `json:"aborted_at"`
	AbortedBy         *uuid.UUID           `json:"aborted_by"`
	CreatedAt         time.Time            `json:"created_at"`
	UpdatedAt         time.Time            `json:"updated_at"`
}

type DeploymentChunkItem struct {
	ID                 uuid.UUID            `json:"id"`
	ChunkIndex         int                  `json:"chunk_index"`
	ChunkTotal         int                  `json:"chunk_total"`
	MenderDeploymentID string               `json:"mender_deployment_id"`
	DeviceIDs          []uuid.UUID          `json:"device_ids"`
	Status             string               `json:"status"`
	CreationStatus     string               `json:"creation_status"`
	CreationError      string               `json:"creation_error"`
	Statistics         DeploymentStatistics `json:"statistics"`
	LastPolledAt       *time.Time           `json:"last_polled_at"`
	NextPollAt         *time.Time           `json:"next_poll_at"`
}

type DeploymentDetailResponse struct {
	Deployment DeploymentItem        `json:"deployment"`
	Chunks     []DeploymentChunkItem `json:"chunks"`
}

type ListDeploymentsResponse struct {
	Items      []DeploymentItem `json:"items"`
	NextCursor string           `json:"next_cursor"`
	Total      *int             `json:"total"`
}

// --- Mender releases (slice 7.5) -------------------------------------------

type MenderReleaseItem struct {
	Name          string     `json:"name"`
	DeviceTypes   []string   `json:"device_types"`
	ArtifactCount int        `json:"artifact_count"`
	ModifiedAt    *time.Time `json:"modified_at"`
	LastSyncedAt  time.Time  `json:"last_synced_at"`
}

type ListMenderReleasesResponse struct {
	Items []MenderReleaseItem `json:"items"`
}

type SyncMenderReleasesResponse struct {
	Enqueued bool `json:"enqueued"`
}

// --- Admin overview (admin landing page) -----------------------------------

type AdminOverviewResponse struct {
	Devices     OverviewDeviceCounts     `json:"devices"`
	Deployments OverviewDeploymentCounts `json:"deployments"`
	Channels    OverviewChannelCounts    `json:"channels"`
	Mender      OverviewMenderHealth     `json:"mender"`
	GeneratedAt time.Time                `json:"generated_at"`
}

type OverviewDeviceCounts struct {
	Total         int `json:"total"`
	Accepted      int `json:"accepted"`
	Pending       int `json:"pending"`
	Rejected      int `json:"rejected"`
	Preauthorized int `json:"preauthorized"`
	Noauth        int `json:"noauth"`
}

type OverviewDeploymentCounts struct {
	Total          int `json:"total"`
	Pending        int `json:"pending"`
	InProgress     int `json:"in_progress"`
	Finished       int `json:"finished"`
	Failed         int `json:"failed"`
	PartialFailure int `json:"partial_failure"`
	Aborted        int `json:"aborted"`
	ActiveInFlight int `json:"active_in_flight"`
}

type OverviewChannelCounts struct {
	Channels        int `json:"channels"`
	VisibleChannels int `json:"visible_channels"`
	Listings        int `json:"listings"`
	SubscribedUsers int `json:"subscribed_users"`
}

type OverviewMenderHealth struct {
	ServerURL         string     `json:"server_url"`
	PATState          string     `json:"pat_state"`
	PATExpiresAt      *time.Time `json:"pat_expires_at"`
	PATLastVerifiedAt *time.Time `json:"pat_last_verified_at"`
	DaysToExpiry      *int       `json:"days_to_expiry"`
	// DeviceSyncIntervalSeconds lets the SPA reason about how stale
	// PATLastVerifiedAt is: anything older than ~2× the configured
	// interval is suspicious (worker stuck, PAT silently rejected,
	// etc.).
	DeviceSyncIntervalSeconds int `json:"device_sync_interval_seconds"`
}

// --- Role-scoped dashboards (org admin, regular user) ----------------------

// OverviewDeviceTypeCount is one row in a "devices grouped by
// device_type" breakdown. Used by the org-admin dashboard.
type OverviewDeviceTypeCount struct {
	DeviceType string `json:"device_type"`
	Count      int    `json:"count"`
}

// OrgOverviewResponse backs GET /api/v1/org-overview. The caller's
// admin_organization_ids are resolved server-side from session +
// memberships; everything below is the aggregate across those orgs.
// AdminOrgCount lets the SPA distinguish "you have no admin scope"
// (render empty state) from "you have scope but no devices yet".
type OrgOverviewResponse struct {
	Devices            OverviewDeviceCounts      `json:"devices"`
	DeviceTypes        []OverviewDeviceTypeCount `json:"device_types"`
	PendingClaimsCount int                       `json:"pending_claims_count"`
	RecentDeployments  []DeploymentItem          `json:"recent_deployments"`
	AdminOrgCount      int                       `json:"admin_org_count"`
	GeneratedAt        time.Time                 `json:"generated_at"`
}

// MyOverviewResponse backs GET /api/v1/me/overview. Device counts
// are over the caller's actively-owned devices; pending claims are
// the caller's own (claimant_id = caller); recent deployments are
// the caller's last-initiated.
type MyOverviewResponse struct {
	Devices            OverviewDeviceCounts `json:"devices"`
	PendingClaimsCount int                  `json:"pending_claims_count"`
	RecentDeployments  []DeploymentItem     `json:"recent_deployments"`
	GeneratedAt        time.Time            `json:"generated_at"`
}

// --- Organizations (slice 11) ---------------------------------------------

type OrganizationResponse struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	ImageURL    *string   `json:"image_url"`
}

type ListOrganizationsResponse struct {
	Items []OrganizationResponse `json:"items"`
}

type CreateOrganizationRequest struct {
	Name        string `json:"name"        validate:"required,min=1,max=256"`
	Description string `json:"description" validate:"omitempty,max=8192"`
	// OwnerUserID optionally nominates an initial Owner for the new
	// top-level org so it starts with an effective admin (platform
	// admins aren't modelled as org members). Omit to leave the org
	// platform-managed until an Owner is assigned from its detail page.
	OwnerUserID *uuid.UUID `json:"owner_user_id" validate:"omitempty"`
}

type UpdateOrganizationRequest struct {
	Name        *string `json:"name"        validate:"omitempty,min=1,max=256"`
	Description *string `json:"description" validate:"omitempty,max=8192"`
}

type OrganizationMemberResponse struct {
	UserID         uuid.UUID `json:"user_id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Email          string    `json:"email"`
	DisplayName    string    `json:"display_name"`
	GlobalRole     string    `json:"global_role"`
	// RoleID/RoleKey/RoleName identify the assigned role. Role is kept
	// as an alias of RoleKey for consumers not yet migrated.
	RoleID   uuid.UUID `json:"role_id"`
	RoleKey  string    `json:"role_key"`
	RoleName string    `json:"role_name"`
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joined_at"`
}

type AddOrganizationMemberRequest struct {
	UserID uuid.UUID `json:"user_id" validate:"required"`
	RoleID uuid.UUID `json:"role_id" validate:"required"`
}

type UpdateOrganizationMemberRequest struct {
	RoleID uuid.UUID `json:"role_id" validate:"required"`
}

type MyOrganizationItem struct {
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	RoleID         uuid.UUID `json:"role_id"`
	RoleName       string    `json:"role_name"`
	JoinedAt       time.Time `json:"joined_at"`
}

type MyOrganizationsResponse struct {
	Items []MyOrganizationItem `json:"items"`
}

// --- Device groups --------------------------------------------------------

type GroupResponse struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	DeviceCount    int       `json:"device_count"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	ImageURL       *string   `json:"image_url"`
}

type ListGroupsResponse struct {
	Items []GroupResponse `json:"items"`
}

type CreateGroupRequest struct {
	Name        string `json:"name"        validate:"required,min=1,max=256"`
	Description string `json:"description" validate:"omitempty,max=8192"`
}

type UpdateGroupRequest struct {
	Name        *string `json:"name"        validate:"omitempty,min=1,max=256"`
	Description *string `json:"description" validate:"omitempty,max=8192"`
}

// GroupRef is the compact shape used on device-item rows to render
// group pills. The detail page fetches GroupResponse instead.
type GroupRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// --- Claims (slice 12) ----------------------------------------------------

type ClaimResponse struct {
	ID                  uuid.UUID  `json:"id"`
	DeviceID            uuid.UUID  `json:"device_id"`
	OrganizationID      uuid.UUID  `json:"organization_id"`
	ClaimantID          uuid.UUID  `json:"claimant_id"`
	ClaimantEmail       string     `json:"claimant_email"`
	ClaimantDisplayName string     `json:"claimant_display_name"`
	DeviceName          string     `json:"device_name"`
	DeviceType          string     `json:"device_type"`
	Status              string     `json:"status"`
	Note                string     `json:"note"`
	ResolvedAt          *time.Time `json:"resolved_at"`
	ResolvedBy          *uuid.UUID `json:"resolved_by"`
	ResolutionNote      string     `json:"resolution_note"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// CreateClaimByKeyRequest is the body for POST /api/v1/me/claims/by-key
// — the slice-12.5 replacement for "pick an unowned device and click
// Claim". The end user types the short key printed on / displayed by
// the device; the handler resolves it to a device and creates a
// pending claim. Admin still confirms in /inbox.
//
// OrganizationID is optional and only consulted when the resolved
// device is uncategorized. In that case the claimant must
// declare which org the device should be placed into on accept;
// the SPA picks automatically when the user has exactly one
// membership and surfaces a dropdown when they have multiple.
// Required validation lives in the handler rather than as a
// struct tag because the requirement is conditional on device
// state.
type CreateClaimByKeyRequest struct {
	Key            string     `json:"key"             validate:"required,min=4,max=32"`
	Note           string     `json:"note"            validate:"omitempty,max=4096"`
	OrganizationID *uuid.UUID `json:"organization_id"`
}

type ResolveClaimRequest struct {
	Note string `json:"note" validate:"omitempty,max=4096"`
}

type ListClaimsResponse struct {
	Items []ClaimResponse `json:"items"`
}

// AcceptClaimResponse echoes both the resolved Claim and the
// freshly-created Ownership so the SPA can update both queries
// without a follow-up round-trip.
type AcceptClaimResponse struct {
	Claim     ClaimResponse     `json:"claim"`
	Ownership OwnershipResponse `json:"ownership"`
}

// --- Inbox (slice 12) -----------------------------------------------------

type InboxResponse struct {
	PendingClaimsCount int         `json:"pending_claims_count"`
	Items              []InboxItem `json:"items"`
}

// InboxItem is a typed envelope so the SPA can dispatch on Type.
// Today the only Type is "device_claim"; future entry types
// (PAT expiring, deployment failed) can land beside it.
type InboxItem struct {
	Type  string         `json:"type"`
	Claim *ClaimResponse `json:"claim,omitempty"`
}
