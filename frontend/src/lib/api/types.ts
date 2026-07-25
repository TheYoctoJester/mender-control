// Mirrors the Go DTO shapes in internal/api/dto. We hand-maintain these
// types in slice 4.5; later slices may generate them from OpenAPI.

// Slice 11 renamed the global role enum:
//   customer_admin -> platform_admin   (system-wide admin)
//   end_user       -> regular          (everyone else)
// Per-organization role lives on OrganizationMember (not here).
export type UserRole = "platform_admin" | "regular";
export type UserStatus = "active" | "disabled";

// /auth/login and /auth/me return a thinner user shape (no status,
// no created_at, no device_count) — the user is the caller. The
// /users endpoints use the full User shape below.
export type UserBrief = {
  id: string;
  email: string;
  display_name: string;
  role: UserRole;
  last_login_at?: string | null;
};

export type User = UserBrief & {
  status: UserStatus;
  created_at: string;
  device_count?: number;
};

// /auth/me grew an `impersonator` field in the impersonation
// slice: when set, the request is operating as the user in the
// body, while the session was originally opened by the
// impersonator (the admin). The SPA reads it to render the
// impersonation banner.
// EffectiveAccess maps an organization id to the capability keys the
// caller holds there (self plus descendants, cascaded over the org
// DAG). It is the authoritative UX gating signal.
export type EffectiveAccess = Record<string, string[]>;

export type AuthMeResponse = UserBrief & {
  impersonator?: UserBrief;
  // Deprecated: superseded by effective_access; kept until all
  // consumers derive admin-of-org from capabilities.
  admin_organization_ids: string[];
  effective_access?: EffectiveAccess | null;
};

export type ImpersonationStateResponse = {
  impersonating: boolean;
  user: UserBrief;
  impersonator?: UserBrief;
  // Deprecated: superseded by effective_access.
  admin_organization_ids?: string[] | null;
  effective_access?: EffectiveAccess | null;
};

export type LoginRequest = {
  email: string;
  password: string;
  remember_me?: boolean;
};

export type LoginResponse = {
  user: UserBrief;
  // Deprecated: superseded by effective_access.
  admin_organization_ids?: string[] | null;
  effective_access?: EffectiveAccess | null;
};

export type Page<T> = {
  items: T[];
  next_cursor?: string;
  total?: number;
};

export type ListUsersParams = {
  q?: string;
  role?: UserRole;
  status?: UserStatus;
  page_size?: number;
  cursor?: string;
  sort_by?: "email" | "created_at" | "last_login_at";
  sort_dir?: "asc" | "desc";
};

export type CreateUserRequest = {
  email: string;
  display_name: string;
  role: UserRole;
  initial_password: string;
};

export type UpdateUserRequest = {
  email?: string;
  display_name?: string;
  role?: UserRole;
  status?: UserStatus;
};

export type ResetUserPasswordRequest = {
  new_password: string;
};

// Self-service /me edits. Scope is narrower than the admin
// UpdateUserRequest: only display_name. Email/role/status remain
// admin-only in v1.
export type SelfUpdateRequest = {
  display_name?: string;
};

// Self-service password change. Unlike the admin reset, the user
// must prove they know the current password.
export type SelfPasswordRequest = {
  current_password: string;
  new_password: string;
};

export type AuditActor = {
  id: string;
  email: string;
  display_name: string;
};

export type AuditSubject = {
  type: string;
  id: string;
};

export type AuditEvent = {
  id: string;
  occurred_at: string;
  actor: AuditActor | null;
  action: string;
  subject: AuditSubject;
  severity: "info" | "warning" | "error";
  metadata?: Record<string, unknown>;
};

export type ListAuditParams = {
  from?: string;
  to?: string;
  actor_id?: string;
  action?: string;
  subject_type?: string;
  subject_id?: string;
  severity?: "info" | "warning" | "error";
  organization_id?: string;
  page_size?: number;
  cursor?: string;
  sort_dir?: "asc" | "desc";
};

// --- Organizations (slice 11) ------------------------------------------

export type Organization = {
  id: string;
  name: string;
  description: string;
  created_at: string;
  updated_at: string;
  // image_url is the SPA-renderable URL for the org's avatar,
  // or null when no image is attached. Always either an absolute
  // URL (external CDN) or a same-origin /api/v1/images/<id> path.
  image_url: string | null;
};

export type ListOrganizationsResponse = {
  items: Organization[];
};

export type CreateOrganizationRequest = {
  name: string;
  description?: string;
  // Optional initial Owner (platform-admin create flow).
  owner_user_id?: string;
};

export type UpdateOrganizationRequest = {
  name?: string;
  description?: string;
};

export type OrganizationMember = {
  user_id: string;
  organization_id: string;
  email: string;
  display_name: string;
  global_role: UserRole;
  role_id: string;
  role_key: string;
  role_name: string;
  // role aliases role_key for consumers not yet migrated.
  role: string;
  joined_at: string;
};

export type AddOrganizationMemberRequest = {
  user_id: string;
  role_id: string;
};

export type UpdateOrganizationMemberRequest = {
  role_id: string;
};

export type MyOrganizationItem = {
  organization_id: string;
  name: string;
  description: string;
  role_id: string;
  role_name: string;
  joined_at: string;
};

export type MyOrganizationsResponse = {
  items: MyOrganizationItem[];
};

// --- Device groups -----------------------------------------------------

export type Group = {
  id: string;
  organization_id: string;
  name: string;
  description: string;
  device_count: number;
  created_at: string;
  updated_at: string;
  image_url: string | null;
};

export type ListGroupsResponse = {
  items: Group[];
};

export type CreateGroupRequest = {
  name: string;
  description?: string;
};

export type UpdateGroupRequest = {
  name?: string;
  description?: string;
};

// GroupRef is the compact shape used on device rows to render
// group pills without pulling the full Group payload.
export type GroupRef = {
  id: string;
  name: string;
};

export type MoveDeviceRequest = {
  // null uncategorizes the device (clears its organization_id).
  organization_id: string | null;
};

// --- Claims (slice 12) ----------------------------------------------------

export type ClaimStatus =
  | "pending"
  | "accepted"
  | "rejected"
  | "cancelled"
  | "auto_rejected";

export type DeviceClaim = {
  id: string;
  device_id: string;
  organization_id: string;
  claimant_id: string;
  claimant_email: string;
  claimant_display_name: string;
  device_name: string;
  device_type: string;
  status: ClaimStatus;
  note: string;
  resolved_at: string | null;
  resolved_by: string | null;
  resolution_note: string;
  created_at: string;
  updated_at: string;
};

export type ResolveClaimRequest = {
  note?: string;
};

export type ListClaimsResponse = {
  items: DeviceClaim[];
};

export type AcceptClaimResponse = {
  claim: DeviceClaim;
  ownership: OwnershipResponse;
};

// --- Inbox (slice 12) ----------------------------------------------------

export type InboxItem = {
  type: "device_claim";
  claim?: DeviceClaim;
};

export type InboxResponse = {
  pending_claims_count: number;
  items: InboxItem[];
};

export type SystemConfigBranding = {
  primary_color: string;
  secondary_color: string;
  logo_url: string;
  product_name: string;
};

export type SystemConfigOperational = {
  poll_base_interval_seconds: number;
  device_sync_interval_seconds: number;
  audit_retention_days: number;
  session_duration_seconds: number;
};

export type SystemConfigMender = {
  server_url: string;
  pat_state: "unconfigured" | "valid" | "expiring_soon" | "expiring_imminent" | "invalid" | "unknown";
  pat_expires_at?: string | null;
  pat_last_verified_at?: string | null;
  webhook_configured: boolean;
};

export type SystemConfigActor = {
  id: string;
  email: string;
  display_name: string;
};

export type SystemConfig = {
  mender: SystemConfigMender;
  branding: SystemConfigBranding;
  operational: SystemConfigOperational;
  updated_at: string;
  updated_by: SystemConfigActor | null;
};

export type PatchSystemConfigRequest = {
  branding?: Partial<SystemConfigBranding>;
  operational?: Partial<SystemConfigOperational>;
};

export type MenderProbeRequest = {
  server_url: string;
  pat: string;
};

export type MenderProbeResponse = {
  reachable: boolean;
  identity?: { id: string; email: string };
  plan?: string;
  tenant_id?: string;
  addons?: string[];
  errors?: string[];
};

export type PutMenderPATResponse = {
  pat_state: string;
  pat_expires_at: string;
  pat_last_verified_at: string;
};

// Returned exactly once when the webhook secret is generated/rotated.
// Subsequent reads of /system/config never include the secret value;
// only `mender.webhook_configured` (boolean) leaks.
export type RotateWebhookSecretResponse = {
  secret: string;
  rotated_at: string;
};

// Public-safe branding shape served at GET /api/v1/branding (no auth).
// Used by the SPA to whitelabel chrome before a session exists.
export type Branding = {
  product_name: string;
  primary_color: string;
  secondary_color: string;
  logo_url: string;
};

export type DeviceStatus =
  | "pending"
  | "accepted"
  | "rejected"
  | "preauthorized"
  | "noauth";

export type DeviceOwnershipInfo = {
  owner_id: string;
  assigned_at: string;
  assigned_by: string;
  notes: string;
};

export type DeviceDetailResponse = {
  device: DeviceListItem;
  active_ownership: DeviceOwnershipInfo | null;
};

export type DeviceListItem = {
  id: string;
  name: string;
  status: DeviceStatus;
  device_type: string;
  installed_artifact: string;
  last_seen_at?: string | null;
  last_inventory_sync?: string | null;
  inventory_attrs?: Record<string, unknown>;
  tags?: Record<string, string>;
  // organization_id is null for uncategorized devices — devices
  // that arrived from the Mender Server worker but haven't been
  // placed into any org yet. Admin surfaces show an
  // "Uncategorized" pill in that case.
  organization_id: string | null;
  // claim_key is admin-only: the backend omits it from
  // /me/devices responses entirely, so end-user code must treat
  // it as absent. Admin surfaces (DeviceDetailPage,
  // DevicesPage) read it for the regenerate affordance.
  claim_key?: string;
  created_at?: string;
  updated_at?: string;
  active_owner_id?: string | null;
  image_url: string | null;
  // groups is the list of device groups this row is a member of,
  // name-sorted. Empty when the device is in no groups. The same
  // shape ships on /devices (admin) and /me/devices (end-user).
  groups: GroupRef[];
};

export type CreateClaimByKeyRequest = {
  key: string;
  note?: string;
  // organization_id is required only when the resolved device
  // is uncategorized AND the caller is a member of multiple
  // organizations. The SPA's ClaimByKeyDialog picks the value
  // (auto when 1 org, dropdown when 2+); single-org and
  // already-placed-device flows leave this undefined.
  organization_id?: string;
};

export type RegenerateClaimKeyResponse = {
  claim_key: string;
};

export type ListDevicesParams = {
  status?: DeviceStatus;
  device_type?: string;
  q?: string;
  has_owner?: boolean;
  organization_id?: string;
  // group_id narrows the list to devices that are members of the
  // named group. The server validates UUID-shape and 400s on a
  // malformed value, so the SPA can always pass a raw param.
  group_id?: string;
  page_size?: number;
  cursor?: string;
  sort_by?: "created_at" | "last_seen_at" | "name";
  sort_dir?: "asc" | "desc";
};

export type AssignOwnershipRequest = {
  device_id: string;
  owner_id: string;
  notes?: string;
  reassign?: boolean;
};

export type OwnershipResponse = {
  id: string;
  device_id: string;
  owner_id: string;
  assigned_at: string;
  assigned_by: string;
  unassigned_at: string | null;
  unassigned_by: string | null;
  notes: string;
};

// --- Channels (slice 8) ---------------------------------------------------
//
// Slice 8 split slice 6's flat "catalog_entries" into two concepts:
// Listing (the per-Mender-release row with display metadata)
// and Channel (the named admin-curated container).

export type Listing = {
  id: string;
  name: string;
  mender_release_name: string;
  description: string;
  changelog: string;
  device_types: string[];
  created_at: string;
  updated_at: string;
  image_url: string | null;
};

export type ListListingsParams = {
  q?: string;
  page_size?: number;
  cursor?: string;
};

export type CreateListingRequest = {
  name: string;
  mender_release_name: string;
  description?: string;
  changelog?: string;
  device_types?: string[];
};

export type UpdateListingRequest = {
  name?: string;
  description?: string;
  changelog?: string;
  device_types?: string[];
};

export type Channel = {
  id: string;
  name: string;
  description: string;
  visible: boolean;
  created_at: string;
  updated_at: string;
  image_url: string | null;
};

export type ListChannelsResponse = {
  items: Channel[];
};

// Distinct device_type strings observed on cached devices
// (org-scoped for the caller). Used by the listing-create dialog
// to surface in-fleet types as one-click suggestion chips.
export type ListDeviceTypesResponse = {
  items: string[];
};

export type CreateChannelRequest = {
  name: string;
  description?: string;
  visible: boolean;
};

export type UpdateChannelRequest = {
  name?: string;
  description?: string;
  visible?: boolean;
};

export type ChannelSubscriber = {
  user_id: string;
  email: string;
  display_name: string;
  role: UserRole;
  subscribed_at: string;
};

// One row in ChannelDetail.org_subscribers: an org whose members
// inherit visibility on the channel. Mirrors ChannelSubscriber
// but at the organization axis.
export type ChannelOrgSubscriber = {
  organization_id: string;
  name: string;
  description: string;
  subscribed_at: string;
};

export type ChannelDetail = {
  channel: Channel;
  listings: Listing[];
  subscribers: ChannelSubscriber[];
  org_subscribers: ChannelOrgSubscriber[];
};

// MyChannelItem is GET /me/channels — the visible channels the
// caller is subscribed to plus the listings reachable through
// each (already filtered to the caller's owned device types). An
// empty `listings` array means the channel applies to the user
// but nothing in it matches their devices yet.
export type MyChannelItem = {
  channel: Channel;
  listings: Listing[];
};

export type ListMyChannelsResponse = {
  items: MyChannelItem[];
};

// ArtifactDownload is the response body of the /artifact endpoint
// (admin and /me/ sibling). The URL is a short-lived signed link
// to Mender Server's artifact storage; the SPA opens it in a new
// tab and surfaces expires_at so the user knows when it goes
// stale.
export type ArtifactDownload = {
  url: string;
  expires_at: string;
  filename: string;
  device_type: string;
  artifact_id: string;
};

// --- Deployments (slice 7) ----------------------------------------------

export type DeploymentStatus =
  | "pending"
  | "in_progress"
  | "finished"
  | "failed"
  | "partial_failure"
  | "aborted";

export type DeploymentStatistics = {
  total: number;
  pending: number;
  downloading: number;
  installing: number;
  rebooting: number;
  success: number;
  failed: number;
  noartifact: number;
  already_installed: number;
  aborted: number;
  decommissioned: number;
};

export type DeploymentItem = {
  id: string;
  name: string;
  initiated_by_user_id: string;
  release_id: string;
  organization_id: string | null;
  status: DeploymentStatus;
  chunk_size: number;
  device_count: number;
  statistics: DeploymentStatistics;
  started_at: string | null;
  finished_at: string | null;
  aborted_at: string | null;
  aborted_by: string | null;
  created_at: string;
  updated_at: string;
};

export type DeploymentChunkItem = {
  id: string;
  chunk_index: number;
  chunk_total: number;
  mender_deployment_id: string;
  device_ids: string[];
  status: string;
  creation_status: "pending_create" | "created" | "create_failed";
  creation_error: string;
  statistics: DeploymentStatistics;
  last_polled_at: string | null;
  next_poll_at: string | null;
};

export type DeploymentDetail = {
  deployment: DeploymentItem;
  chunks: DeploymentChunkItem[];
};

export type CreateDeploymentRequest = {
  name: string;
  release_id: string;
  device_ids: string[];
  chunk_size?: number;
};

export type ListDeploymentsParams = {
  status?: DeploymentStatus;
  organization_id?: string;
  page_size?: number;
  cursor?: string;
  sort_by?: "created_at";
  sort_dir?: "asc" | "desc";
};

// --- Mender releases (slice 7.5) -----------------------------------------

export type MenderReleaseItem = {
  name: string;
  device_types: string[];
  artifact_count: number;
  modified_at: string | null;
  last_synced_at: string;
};

export type ListMenderReleasesParams = {
  q?: string;
  page_size?: number;
};

export type ListMenderReleasesResponse = {
  items: MenderReleaseItem[];
};

export type SyncMenderReleasesResponse = {
  enqueued: boolean;
};

// --- Admin overview --------------------------------------------------------

export type OverviewDeviceCounts = {
  total: number;
  accepted: number;
  pending: number;
  rejected: number;
  preauthorized: number;
  noauth: number;
};

export type OverviewDeploymentCounts = {
  total: number;
  pending: number;
  in_progress: number;
  finished: number;
  failed: number;
  partial_failure: number;
  aborted: number;
  active_in_flight: number;
};

export type OverviewChannelCounts = {
  channels: number;
  visible_channels: number;
  listings: number;
  subscribed_users: number;
};

export type OverviewMenderHealth = {
  server_url: string;
  pat_state: SystemConfigMender["pat_state"];
  pat_expires_at: string | null;
  pat_last_verified_at: string | null;
  days_to_expiry: number | null;
  device_sync_interval_seconds: number;
};

export type AdminOverviewResponse = {
  devices: OverviewDeviceCounts;
  deployments: OverviewDeploymentCounts;
  channels: OverviewChannelCounts;
  mender: OverviewMenderHealth;
  generated_at: string;
};

// One row in the "devices grouped by device_type" breakdown the
// org-admin dashboard renders. Counts are scoped to the caller's
// admin orgs.
export type OverviewDeviceTypeCount = {
  device_type: string;
  count: number;
};

// GET /api/v1/org-overview — backs the org-admin dashboard.
// admin_org_count lets the SPA distinguish "you have no admin
// scope" (count = 0) from "you have scope but no devices yet"
// (count > 0 and devices.total = 0).
export type OrgOverviewResponse = {
  devices: OverviewDeviceCounts;
  device_types: OverviewDeviceTypeCount[];
  pending_claims_count: number;
  recent_deployments: DeploymentItem[];
  admin_org_count: number;
  generated_at: string;
};

// GET /api/v1/me/overview — backs the regular-user dashboard.
export type MyOverviewResponse = {
  devices: OverviewDeviceCounts;
  pending_claims_count: number;
  recent_deployments: DeploymentItem[];
  generated_at: string;
};

// --- RBAC: capabilities, roles, hierarchy, invitations, access ------------

// GET /api/v1/capabilities
export type Capability = {
  key: string;
  resource: string;
  action: string;
  description: string;
};
export type ListCapabilitiesResponse = { items: Capability[] };

// A default (platform) or custom (org-owned) role and its capability keys.
export type Role = {
  id: string;
  organization_id: string | null;
  key: string;
  name: string;
  description: string;
  is_default: boolean;
  is_admin_grant: boolean;
  capabilities: string[];
};
export type ListRolesResponse = { items: Role[] };
export type CreateRoleRequest = {
  key: string;
  name: string;
  description: string;
  capabilities: string[];
};
export type UpdateRoleRequest = {
  name: string;
  description: string;
  capabilities: string[];
};

// Org hierarchy (DAG) reads.
export type OrgRef = { id: string; name: string };
export type OrgRelativesResponse = { items: OrgRef[] };
export type AddParentRequest = { parent_id: string };

// Invitations.
export type Invitation = {
  id: string;
  organization_id: string;
  email: string;
  role_id: string;
  role_name: string;
  status: "pending" | "accepted" | "revoked" | "expired";
  expires_at: string;
  created_at: string;
  token?: string;
};
export type ListInvitationsResponse = { items: Invitation[] };
export type CreateInvitationRequest = { email: string; role_id: string };
export type MyInvitationItem = {
  id: string;
  organization_id: string;
  organization_name: string;
  role_name: string;
  expires_at: string;
};
export type MyInvitationsResponse = { items: MyInvitationItem[] };
export type AcceptInvitationRequest = { password?: string; display_name?: string };
export type AcceptInvitationResponse = {
  organization_id: string;
  organization_name: string;
  account_created: boolean;
};
