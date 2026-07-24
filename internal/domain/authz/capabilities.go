package authz

// Capability keys, mirroring the catalog seeded by the org_dag_rbac
// migration. Referencing these constants (rather than raw strings)
// when wiring routes and checks keeps the middleware honest against
// the catalog. Only delegable, org-scoped capabilities live here;
// platform-only powers (user management, system config, impersonation,
// channel/listing/release curation, top-level org create/list) stay
// behind the platform_admin check and are deliberately not modelled
// as capabilities.
const (
	CapOrgRead          = "org:read"
	CapOrgEdit          = "org:edit"
	CapOrgCreateSubOrg  = "org:create-suborg"
	CapOrgReparent      = "org:reparent"
	CapOrgDelete        = "org:delete"
	CapOrgViewHierarchy = "org:view-hierarchy"

	CapMemberRead       = "member:read"
	CapMemberAdd        = "member:add"
	CapMemberRemove     = "member:remove"
	CapMemberAssignRole = "member:assign-role"

	CapRoleRead   = "role:read"
	CapRoleManage = "role:manage"

	CapDeviceRead           = "device:read"
	CapDeviceEdit           = "device:edit"
	CapDeviceDeploy         = "device:deploy"
	CapDeviceReassignOrg    = "device:reassign-org"
	CapDeviceManageClaimKey = "device:manage-claim-key"

	CapGroupRead         = "group:read"
	CapGroupCreate       = "group:create"
	CapGroupEdit         = "group:edit"
	CapGroupDelete       = "group:delete"
	CapGroupAssignDevice = "group:assign-device" //nolint:gosec // capability key, not a credential

	CapClaimReview = "claim:review"

	CapDeploymentRead  = "deployment:read"
	CapDeploymentAbort = "deployment:abort"

	CapOwnershipManage = "ownership:manage"

	CapAuditRead = "audit:read"
)
