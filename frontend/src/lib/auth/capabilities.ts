// Capability keys, mirroring the backend authz catalog
// (internal/domain/authz/capabilities.go). Used for capability-gated
// UI. The backend is always the security boundary; these gate what the
// SPA shows.

export const Cap = {
  OrgRead: "org:read",
  OrgEdit: "org:edit",
  OrgCreateSubOrg: "org:create-suborg",
  OrgReparent: "org:reparent",
  OrgDelete: "org:delete",
  OrgViewHierarchy: "org:view-hierarchy",

  MemberRead: "member:read",
  MemberAdd: "member:add",
  MemberRemove: "member:remove",
  MemberAssignRole: "member:assign-role",

  RoleRead: "role:read",
  RoleManage: "role:manage",

  DeviceRead: "device:read",
  DeviceEdit: "device:edit",
  DeviceDeploy: "device:deploy",
  DeviceReassignOrg: "device:reassign-org",
  DeviceManageClaimKey: "device:manage-claim-key",

  GroupRead: "group:read",
  GroupCreate: "group:create",
  GroupEdit: "group:edit",
  GroupDelete: "group:delete",
  GroupAssignDevice: "group:assign-device",

  ClaimReview: "claim:review",

  DeploymentRead: "deployment:read",
  DeploymentAbort: "deployment:abort",

  OwnershipManage: "ownership:manage",

  AuditRead: "audit:read",
} as const;

// ADMIN_ORG_CAP marks an org the caller effectively administers. It is
// the capability the old "org admin" role implied (managing members);
// the SPA derives adminOrganizationIDs from it.
export const ADMIN_ORG_CAP = Cap.MemberAdd;
