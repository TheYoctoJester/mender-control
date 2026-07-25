// Package api hosts the HTTP layer of Mender Control. The Server struct
// wires repositories and the auth layer into a chi router; handlers are
// methods on Server. The package follows docs/planning/09-conventions.md §7
// with one deviation: handlers live in this package as methods on Server
// rather than in a handlers/ subpackage. The doc layout's intent (separation
// from domain types) is satisfied by the dto/ and middleware/ subpackages.
package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"github.com/TheYoctoJester/mender-control/internal/api/middleware"
	"github.com/TheYoctoJester/mender-control/internal/auth"
	"github.com/TheYoctoJester/mender-control/internal/config"
	"github.com/TheYoctoJester/mender-control/internal/domain/audit"
	"github.com/TheYoctoJester/mender-control/internal/domain/authz"
	"github.com/TheYoctoJester/mender-control/internal/domain/channel"
	"github.com/TheYoctoJester/mender-control/internal/domain/claim"
	"github.com/TheYoctoJester/mender-control/internal/domain/deployment"
	"github.com/TheYoctoJester/mender-control/internal/domain/device"
	"github.com/TheYoctoJester/mender-control/internal/domain/group"
	domimage "github.com/TheYoctoJester/mender-control/internal/domain/image"
	"github.com/TheYoctoJester/mender-control/internal/domain/invitation"
	"github.com/TheYoctoJester/mender-control/internal/domain/organization"
	"github.com/TheYoctoJester/mender-control/internal/domain/overview"
	"github.com/TheYoctoJester/mender-control/internal/domain/ownership"
	"github.com/TheYoctoJester/mender-control/internal/domain/release"
	"github.com/TheYoctoJester/mender-control/internal/domain/sysconfig"
	"github.com/TheYoctoJester/mender-control/internal/domain/user"
	"github.com/TheYoctoJester/mender-control/internal/mender"
	"github.com/TheYoctoJester/mender-control/internal/spa"
	"github.com/TheYoctoJester/mender-control/internal/worker"
)

// ImageStore is the surface the API uses to read uploaded images and
// to attach/detach them from entities. The postgres ImageRepository
// implements all of these; tests can supply a fake.
type ImageStore interface {
	Get(ctx context.Context, id uuid.UUID) (domimage.Image, error)
	GetMeta(ctx context.Context, id uuid.UUID) (domimage.Meta, error)
	Upsert(ctx context.Context, in domimage.NewInput) (domimage.Image, error)
	SetOrganizationImage(ctx context.Context, orgID uuid.UUID, imageID *uuid.UUID) error
	SetDeviceImage(ctx context.Context, deviceID uuid.UUID, imageID *uuid.UUID) error
	SetChannelImage(ctx context.Context, channelID uuid.UUID, imageID *uuid.UUID) error
	SetListingImage(ctx context.Context, listingID uuid.UUID, imageID *uuid.UUID) error
}

// WorkerInserter is the narrow surface the API uses to enqueue
// background jobs. The production implementation is *worker.Inserter;
// tests inject a fake. The API never processes jobs itself — only the
// worker process does, per docs/planning/02-architecture.md §2.2.
type WorkerInserter interface {
	EnqueueDeviceEvent(ctx context.Context, args worker.DeviceEventArgs) error
	EnqueueChunkCreate(ctx context.Context, args worker.MenderChunkCreateArgs) error
	EnqueueDeploymentAbort(ctx context.Context, args worker.DeploymentAbortArgs) error
	EnqueueReleaseSync(ctx context.Context, args worker.ReleaseSyncArgs) error
	EnqueueDeviceSync(ctx context.Context, args worker.DeviceSyncArgs) error
}

// Server bundles the dependencies needed by the HTTP handlers.
type Server struct {
	cfg             *config.Config
	users           user.Repository
	sessions        *auth.SessionStore
	identity        user.IdentitySource
	hasher          auth.BcryptHasher
	userSvc         *user.Service
	auditSvc        *audit.Service
	menderProber    MenderProber
	menderArtifacts MenderArtifactClient
	sysconfigRepo   sysconfig.Repository
	menderPATs      mender.PATSecretStore
	devices         device.Repository
	ownerships      ownership.Repository
	channels        channel.Repository
	organizations   organization.Repository
	groups          group.Repository
	claims          claim.Repository
	claimAcceptTx   ClaimAcceptTxRunner
	deployments     deployment.Repository
	releases        release.Repository
	overview        overview.Repository
	images          ImageStore
	workerInserter  WorkerInserter
	authz           authz.Repository
	authorizer      *authz.Authorizer
	invitations     invitation.Repository
	validator       *validator.Validate
	logger          *slog.Logger
}

// ServerDeps groups Server dependencies. Keyword-style construction keeps
// NewServer calls readable as the dependency count grows past slice 3.
type ServerDeps struct {
	Config          *config.Config
	Users           user.Repository
	Sessions        *auth.SessionStore
	Identity        user.IdentitySource
	Hasher          auth.BcryptHasher
	UserSvc         *user.Service
	AuditSvc        *audit.Service
	MenderProber    MenderProber
	MenderArtifacts MenderArtifactClient
	SysConfig       sysconfig.Repository
	MenderPATStore  mender.PATSecretStore
	Devices         device.Repository
	Ownerships      ownership.Repository
	Channels        channel.Repository
	Organizations   organization.Repository
	Groups          group.Repository
	Claims          claim.Repository
	ClaimAcceptTx   ClaimAcceptTxRunner
	Deployments     deployment.Repository
	Releases        release.Repository
	Overview        overview.Repository
	Images          ImageStore
	WorkerInserter  WorkerInserter
	Authz           authz.Repository
	Invitations     invitation.Repository
	Logger          *slog.Logger
}

func NewServer(d ServerDeps) *Server {
	if d.MenderProber == nil {
		d.MenderProber = LiveProber{}
	}
	// Default the artifact client to a Live one wired against the
	// already-supplied PAT store + sysconfig repo. Tests inject a
	// fake; production gets the real path for free.
	if d.MenderArtifacts == nil && d.SysConfig != nil && d.MenderPATStore != nil {
		d.MenderArtifacts = LiveArtifactClient{
			SysConfig: d.SysConfig,
			PATStore:  d.MenderPATStore,
		}
	}
	// Default the accept-tx runner to the no-tx fake-friendly
	// runner when wired with in-memory repos. Production deps
	// (cmd/api) supply the Postgres-backed one.
	if d.ClaimAcceptTx == nil && d.Claims != nil && d.Ownerships != nil {
		d.ClaimAcceptTx = NewDirectClaimAcceptTxRunner(d.Claims, d.Ownerships, d.Devices)
	}
	var authorizer *authz.Authorizer
	if d.Authz != nil {
		authorizer = authz.NewAuthorizer(d.Authz)
	}
	return &Server{
		cfg:             d.Config,
		users:           d.Users,
		sessions:        d.Sessions,
		identity:        d.Identity,
		hasher:          d.Hasher,
		userSvc:         d.UserSvc,
		auditSvc:        d.AuditSvc,
		menderProber:    d.MenderProber,
		menderArtifacts: d.MenderArtifacts,
		sysconfigRepo:   d.SysConfig,
		menderPATs:      d.MenderPATStore,
		devices:         d.Devices,
		ownerships:      d.Ownerships,
		channels:        d.Channels,
		organizations:   d.Organizations,
		groups:          d.Groups,
		claims:          d.Claims,
		claimAcceptTx:   d.ClaimAcceptTx,
		deployments:     d.Deployments,
		releases:        d.Releases,
		overview:        d.Overview,
		images:          d.Images,
		workerInserter:  d.WorkerInserter,
		authz:           d.Authz,
		authorizer:      authorizer,
		invitations:     d.Invitations,
		validator:       validator.New(validator.WithRequiredStructEnabled()),
		logger:          d.Logger,
	}
}

// Routes returns the http.Handler that mounts every API route. The handler
// is shaped like a chi mux but exposed as plain http.Handler so callers
// don't need to import chi.
func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID())
	r.Use(middleware.Logger(s.logger))
	r.Use(middleware.Recovery())

	// SPA history-mode fallback: any GET that doesn't match an API
	// route is handed to the embedded React bundle. /api/* misses
	// still return JSON 404s. The SPA handler defers to its `next`
	// for /api/, /healthz, /readyz, /metrics prefixes — see
	// internal/spa/spa.go.
	jsonNotFound := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		WriteSimpleError(w, r, http.StatusNotFound, CodeNotFound, "not found")
	})
	spaHandler := spa.Handler(jsonNotFound)
	r.NotFound(spaHandler.ServeHTTP)

	// Public, no-auth routes.
	r.Get("/healthz", s.healthz)
	r.Get("/readyz", s.readyz)
	r.Post("/api/v1/auth/login", s.handleLogin)
	// Invitation acceptance is token-authenticated, so it lives with
	// the public routes (no session cookie, no CSRF) like login. The
	// token is the single-use credential.
	r.Post("/api/v1/invitations/{token}/accept", s.handleAcceptInvitation)
	r.Get("/api/v1/branding", s.handleGetBranding)
	// Public image fetch. Images are content-addressed (etag = id)
	// and immutable, so this lives outside the auth group — the
	// LoginPage and any unauthenticated marketing/embed surface can
	// render the branding logo.
	r.Get("/api/v1/images/{id}", s.handleGetImage)
	// Mender Server is the caller; signature-authenticated below.
	// Sits outside the auth-required group on purpose (no session
	// cookie, no CSRF token) and outside the admin group (Mender's
	// outbound traffic doesn't have a user identity).
	r.Post("/api/v1/webhooks/mender", s.handleMenderWebhook)

	// Authenticated routes.
	resolver := middleware.ResolveWithStore(s.sessions)
	cookieOpts := middleware.CookieOptions{
		Domain: s.cfg.Auth.CookieDomain,
		Secure: s.cfg.Auth.CookieSecure,
	}
	r.Group(func(g chi.Router) {
		g.Use(middleware.AuthRequired(resolver, s.write401, cookieOpts))
		g.Use(middleware.CSRF(s.writeCSRFInvalid))

		g.Post("/api/v1/auth/logout", s.handleLogout)
		g.Get("/api/v1/auth/me", s.handleMe)
		g.Get("/api/v1/auth/csrf", s.handleCSRF)
		// stop-impersonation must be reachable while the effective
		// role is the impersonated regular user, so it sits OUTSIDE
		// the PlatformAdminOnly subgroup below.
		g.Post("/api/v1/auth/stop-impersonation", s.handleStopImpersonation)
		g.Patch("/api/v1/me", s.handleSelfUpdate)
		g.Post("/api/v1/me/password", s.handleSelfPassword)
		g.Get("/api/v1/me/audit", s.handleListMyAudit)
		g.Get("/api/v1/me/devices", s.handleListMyDevices)
		g.Get("/api/v1/me/devices/{id}/deployments", s.handleListMyDeviceDeployments)
		g.Get("/api/v1/me/listings", s.handleListMyListings)
		g.Get("/api/v1/me/listings/{id}/artifact", s.handleMyListingArtifact)
		g.Get("/api/v1/me/channels", s.handleListMyChannels)
		g.Get("/api/v1/me/deployments", s.handleListMyDeployments)
		g.Get("/api/v1/me/organizations", s.handleListMyOrganizations)
		g.Get("/api/v1/me/overview", s.handleGetMyOverview)
		// Org-admin landing-page aggregator. Authenticated rather
		// than role-gated: it returns an empty payload (admin_org_count
		// = 0) for callers with no admin memberships, matching the
		// /me/inbox handler's "open to everyone, scoped to your
		// admin orgs" shape.
		g.Get("/api/v1/org-overview", s.handleGetOrgOverview)

		// Organization detail + members. Each route mounts a
		// capability gate (platform admin bypasses); the required
		// capability cascades down the org DAG.
		g.With(s.requireCap(authz.CapOrgRead, orgIDFromURL)).Get("/api/v1/organizations/{id}", s.handleGetOrganization)
		g.With(s.requireCap(authz.CapMemberRead, orgIDFromURL)).Get("/api/v1/organizations/{id}/members", s.handleListOrganizationMembers)
		g.With(s.requireCap(authz.CapOrgEdit, orgIDFromURL)).Patch("/api/v1/organizations/{id}", s.handleUpdateOrganization)
		g.With(s.requireCap(authz.CapMemberAdd, orgIDFromURL)).Post("/api/v1/organizations/{id}/members", s.handleAddOrganizationMember)
		g.With(s.requireCap(authz.CapMemberAssignRole, orgIDFromURL)).Patch("/api/v1/organizations/{id}/members/{user_id}", s.handleUpdateOrganizationMember)
		g.With(s.requireCap(authz.CapMemberRemove, orgIDFromURL)).Delete("/api/v1/organizations/{id}/members/{user_id}", s.handleRemoveOrganizationMember)
		g.With(s.requireCap(authz.CapOrgEdit, orgIDFromURL)).Put("/api/v1/organizations/{id}/image", s.handlePutOrganizationImage)
		g.With(s.requireCap(authz.CapOrgEdit, orgIDFromURL)).Delete("/api/v1/organizations/{id}/image", s.handleDeleteOrganizationImage)
			// org:delete cascades from an ancestor; only Owner holds it
			// among the defaults. Platform admins bypass via requireCap.
			g.With(s.requireCap(authz.CapOrgDelete, orgIDFromURL)).Delete("/api/v1/organizations/{id}", s.handleDeleteOrganization)

			// Ownership assign/unassign. The org is resolved from the
			// target device (request body / URL) inside the handler,
			// which enforces ownership:manage; hence no requireCap here.
			g.Post("/api/v1/ownerships", s.handleAssignOwnership)
			g.Delete("/api/v1/ownerships/by-device/{device_id}", s.handleUnassignOwnership)

		// Capability catalog + effective access. The catalog is static
		// and open to any authenticated user (the role editor needs
		// it); a user's own access needs no gate.
		g.Get("/api/v1/capabilities", s.handleListCapabilities)
		g.Get("/api/v1/me/access", s.handleGetMyAccess)

		// Audit log. Scoped inside the handler: platform admins see all
		// (incl. platform-level NULL-org events); others see events
		// stamped with an org where they hold audit:read.
		g.Get("/api/v1/audit", s.handleListAudit)

		// Org roles + hierarchy reads, gated on the URL's org.
		g.With(s.requireCap(authz.CapRoleRead, orgIDFromURL)).Get("/api/v1/organizations/{id}/roles", s.handleListOrganizationRoles)
		g.With(s.requireCap(authz.CapRoleManage, orgIDFromURL)).Post("/api/v1/organizations/{id}/roles", s.handleCreateOrganizationRole)
		g.With(s.requireCap(authz.CapRoleManage, orgIDFromURL)).Patch("/api/v1/organizations/{id}/roles/{role_id}", s.handleUpdateOrganizationRole)
		g.With(s.requireCap(authz.CapRoleManage, orgIDFromURL)).Delete("/api/v1/organizations/{id}/roles/{role_id}", s.handleDeleteOrganizationRole)

		// Invitations.
		g.With(s.requireCap(authz.CapMemberRead, orgIDFromURL)).Get("/api/v1/organizations/{id}/invitations", s.handleListInvitations)
		g.With(s.requireCap(authz.CapMemberAdd, orgIDFromURL)).Post("/api/v1/organizations/{id}/invitations", s.handleCreateInvitation)
		g.With(s.requireCap(authz.CapMemberAdd, orgIDFromURL)).Delete("/api/v1/organizations/{id}/invitations/{invite_id}", s.handleRevokeInvitation)
		g.Get("/api/v1/me/invitations", s.handleListMyInvitations)
		g.With(s.requireCap(authz.CapOrgViewHierarchy, orgIDFromURL)).Get("/api/v1/organizations/{id}/ancestors", s.handleListOrgAncestors)
		g.With(s.requireCap(authz.CapOrgViewHierarchy, orgIDFromURL)).Get("/api/v1/organizations/{id}/descendants", s.handleListOrgDescendants)
		g.With(s.requireCap(authz.CapOrgViewHierarchy, orgIDFromURL)).Get("/api/v1/organizations/{id}/parents", s.handleListOrgParents)
		g.With(s.requireCap(authz.CapOrgViewHierarchy, orgIDFromURL)).Get("/api/v1/organizations/{id}/children", s.handleListOrgChildren)

		// Org hierarchy mutations.
		g.With(s.requireCap(authz.CapOrgCreateSubOrg, orgIDFromURL)).Post("/api/v1/organizations/{id}/suborgs", s.handleCreateSubOrg)
		g.With(s.requireCap(authz.CapOrgReparent, orgIDFromURL)).Post("/api/v1/organizations/{id}/parents", s.handleAddOrgParent)
		g.With(s.requireCap(authz.CapOrgReparent, orgIDFromURL)).Delete("/api/v1/organizations/{id}/parents/{parent_id}", s.handleRemoveOrgParent)

		// Device groups. List/create resolve the org from the {org_id}
		// path; the {id} routes resolve the underlying org via
		// groupOrgIDFromURL.
		g.With(s.requireCap(authz.CapGroupRead, orgIDFromURL)).Get("/api/v1/organizations/{org_id}/groups", s.handleListOrganizationGroups)
		g.With(s.requireCap(authz.CapGroupCreate, orgIDFromURL)).Post("/api/v1/organizations/{org_id}/groups", s.handleCreateOrganizationGroup)
		g.With(s.requireCap(authz.CapGroupRead, s.groupOrgIDFromURL)).Get("/api/v1/groups/{id}", s.handleGetGroup)
		g.With(s.requireCap(authz.CapGroupEdit, s.groupOrgIDFromURL)).Patch("/api/v1/groups/{id}", s.handleUpdateGroup)
		g.With(s.requireCap(authz.CapGroupDelete, s.groupOrgIDFromURL)).Delete("/api/v1/groups/{id}", s.handleDeleteGroup)
		g.With(s.requireCap(authz.CapGroupRead, s.groupOrgIDFromURL)).Get("/api/v1/groups/{id}/devices", s.handleListGroupDevices)
		g.With(s.requireCap(authz.CapGroupAssignDevice, s.groupOrgIDFromURL)).Post("/api/v1/groups/{id}/devices/{device_id}", s.handleAddGroupMember)
		g.With(s.requireCap(authz.CapGroupAssignDevice, s.groupOrgIDFromURL)).Delete("/api/v1/groups/{id}/devices/{device_id}", s.handleRemoveGroupMember)
		g.With(s.requireCap(authz.CapGroupEdit, s.groupOrgIDFromURL)).Put("/api/v1/groups/{id}/image", s.handlePutGroupImage)
		g.With(s.requireCap(authz.CapGroupEdit, s.groupOrgIDFromURL)).Delete("/api/v1/groups/{id}/image", s.handleDeleteGroupImage)
		g.Get("/api/v1/me/groups", s.handleListMyGroups)

		// Device images. Permission (platform admin / org admin /
		// active owner) is evaluated inline in the handler so that a
		// member of the device's org without admin role gets a 404
		// (mirroring the claim-accept pattern at claim_handlers.go).
		g.Put("/api/v1/devices/{id}/image", s.handlePutDeviceImage)
		g.Delete("/api/v1/devices/{id}/image", s.handleDeleteDeviceImage)

		// Slice 11: /devices is now reachable by org admins too.
		// The handler resolves the caller's scope (platform admin
		// → unscoped; org admin → scoped to their orgs; regular
		// user → 403) and applies the org filter to the list.
		g.Get("/api/v1/devices", s.handleListDevices)
		// /devices/device-types must come before /devices/{id} so
		// chi doesn't bind id="device-types" — chi matches in
		// declaration order on the same prefix.
		g.Get("/api/v1/devices/device-types", s.handleListDeviceTypes)
		g.Get("/api/v1/devices/{id}", s.handleGetDevice)
		g.Get("/api/v1/devices/{id}/deployments", s.handleListDeviceDeployments)
		g.Patch("/api/v1/devices/{id}/organization", s.handleMoveDeviceToOrganization)

		// Slice 12: claim workflow. Create/cancel are
		// member-scoped (any authenticated user with a shared
		// org with the device). The pending-list per device is
		// admin-scoped via OrgAdminOnly resolved against the
		// device's organization_id.
		// By-key claim flow: the slice-12.5 replacement for the
		// device-id-based POST/DELETE path. Create via key,
		// cancel by claim id; both /me-scoped, both gated by the
		// repo's claimant-scoped Cancel.
		g.Post("/api/v1/me/claims/by-key", s.handleCreateClaimByKey)
		g.Delete("/api/v1/me/claims/{id}", s.handleCancelMyClaim)
		g.Get("/api/v1/me/claims", s.handleListMyClaims)
		g.With(s.requireCap(authz.CapClaimReview, s.claimOrgIDFromURL)).Get("/api/v1/devices/{id}/claims", s.handleListDeviceClaims)
		// Admin-driven claim-key regeneration, gated on the device's
		// org via the same device-id-to-org resolver.
		g.With(s.requireCap(authz.CapDeviceManageClaimKey, s.claimOrgIDFromURL)).Post("/api/v1/devices/{id}/claim-key/regenerate", s.handleRegenerateClaimKey)
		g.Post("/api/v1/claims/{id}/accept", s.handleAcceptClaim)
		g.Post("/api/v1/claims/{id}/reject", s.handleRejectClaim)
		g.Get("/api/v1/me/inbox", s.handleListMyInbox)

		g.Post("/api/v1/deployments", s.handleCreateDeployment)
		// The list is scoped inside the handler: platform admins see
		// all; others see deployments stamped with an org where they
		// hold deployment:read. Abort is gated on deployment:abort (or
		// initiator) in the handler.
		g.Get("/api/v1/deployments", s.handleListDeployments)
		g.Get("/api/v1/deployments/{id}", s.handleGetDeployment)
		g.Post("/api/v1/deployments/{id}/abort", s.handleAbortDeployment)

		// Admin-only routes.
		g.Group(func(a chi.Router) {
			a.Use(middleware.PlatformAdminOnly(s.write403))
			a.Get("/api/v1/users", s.handleListUsers)
			a.Post("/api/v1/users", s.handleCreateUser)
			a.Get("/api/v1/users/{id}", s.handleGetUser)
			a.Patch("/api/v1/users/{id}", s.handleUpdateUser)
			a.Post("/api/v1/users/{id}/password", s.handleResetUserPassword)
			a.Get("/api/v1/users/{id}/access", s.handleGetUserAccess)
			a.Get("/api/v1/system/config", s.handleGetSystemConfig)
			a.Patch("/api/v1/system/config", s.handlePatchSystemConfig)
			a.Post("/api/v1/system/mender/test", s.handleTestMender)
			a.Put("/api/v1/system/mender/pat", s.handlePutMenderPAT)
			a.Put("/api/v1/system/mender/webhook-secret", s.handleRotateWebhookSecret)
			a.Post("/api/v1/system/mender/sync-devices", s.handleSyncDevicesNow)
			a.Get("/api/v1/listings", s.handleListListings)
			a.Post("/api/v1/listings", s.handleCreateListing)
			a.Get("/api/v1/listings/{id}", s.handleGetListing)
			a.Patch("/api/v1/listings/{id}", s.handleUpdateListing)
			a.Delete("/api/v1/listings/{id}", s.handleDeleteListing)
			a.Get("/api/v1/listings/{id}/artifact", s.handleAdminListingArtifact)
			a.Get("/api/v1/channels", s.handleListChannels)
			a.Post("/api/v1/channels", s.handleCreateChannel)
			a.Get("/api/v1/channels/{id}", s.handleGetChannel)
			a.Patch("/api/v1/channels/{id}", s.handleUpdateChannel)
			a.Delete("/api/v1/channels/{id}", s.handleDeleteChannel)
			a.Post("/api/v1/channels/{id}/listings/{listing_id}", s.handleAttachListing)
			a.Delete("/api/v1/channels/{id}/listings/{listing_id}", s.handleDetachListing)
			a.Post("/api/v1/channels/{id}/subscribers/{user_id}", s.handleAddChannelSubscriber)
			a.Delete("/api/v1/channels/{id}/subscribers/{user_id}", s.handleRemoveChannelSubscriber)
			a.Post("/api/v1/channels/{id}/org-subscribers/{org_id}", s.handleAddChannelOrgSubscriber)
			a.Delete("/api/v1/channels/{id}/org-subscribers/{org_id}", s.handleRemoveChannelOrgSubscriber)
			a.Get("/api/v1/mender-releases", s.handleListMenderReleases)
			a.Post("/api/v1/mender-releases/sync", s.handleSyncMenderReleases)
			a.Get("/api/v1/admin/overview", s.handleAdminOverview)
			a.Post("/api/v1/admin/impersonate/{user_id}", s.handleImpersonate)
			a.Post("/api/v1/organizations", s.handleCreateOrganization)
			a.Get("/api/v1/organizations", s.handleListOrganizations)

			// Branding logo + admin-curated entity images.
			a.Put("/api/v1/system/branding-logo", s.handlePutBrandingLogo)
			a.Delete("/api/v1/system/branding-logo", s.handleDeleteBrandingLogo)
			a.Put("/api/v1/channels/{id}/image", s.handlePutChannelImage)
			a.Delete("/api/v1/channels/{id}/image", s.handleDeleteChannelImage)
			a.Put("/api/v1/listings/{id}/image", s.handlePutListingImage)
			a.Delete("/api/v1/listings/{id}/image", s.handleDeleteListingImage)
		})
	})

	return r
}

// requireCap builds a capability-gate middleware: the effective user
// must be a platform admin or hold `capability` at the org resolved
// from the URL by orgIDFrom (evaluated over the org DAG). Replaces the
// flat OrgAdminOnly/OrgMemberOnly gates.
func (s *Server) requireCap(capability string, orgIDFrom middleware.OrgIDFromRequest) func(http.Handler) http.Handler {
	return middleware.RequireCapability(s.authz.HasCapabilityAt, capability, orgIDFrom, s.write403)
}

// --- helper writers used by middleware --------------------------------------

func (s *Server) write401(w http.ResponseWriter, r *http.Request) {
	WriteSimpleError(w, r, http.StatusUnauthorized, CodeUnauthenticated, "authentication required")
}

func (s *Server) write403(w http.ResponseWriter, r *http.Request) {
	WriteSimpleError(w, r, http.StatusForbidden, CodeForbidden, "admin role required")
}

func (s *Server) writeCSRFInvalid(w http.ResponseWriter, r *http.Request) {
	WriteSimpleError(w, r, http.StatusUnauthorized, CodeCSRFInvalid, "csrf token missing or mismatched")
}

// --- health -----------------------------------------------------------------

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}
