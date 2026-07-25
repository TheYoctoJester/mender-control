import { describe, expect, it } from "vitest";
import { isAccessible, isAdminLike, isOrgAdmin, roleHome } from "./routes";
import { Cap } from "./capabilities";

// A regular user holding a set of org capabilities (union across their
// orgs). Admin-ish = has member:add; operator-ish = device:read only.
const orgAdmin = {
  role: "regular" as const,
  orgCapabilities: new Set<string>([Cap.MemberAdd, Cap.OrgRead, Cap.DeviceRead, Cap.GroupRead]),
};
const operator = {
  role: "regular" as const,
  orgCapabilities: new Set<string>([Cap.DeviceRead, Cap.OrgRead, Cap.GroupRead]),
};
const plainRegular = { role: "regular" as const, orgCapabilities: new Set<string>() };
// An auditor-ish user: read deployments + audit in their org(s).
const deploymentAuditor = {
  role: "regular" as const,
  orgCapabilities: new Set<string>([Cap.OrgRead, Cap.DeploymentRead, Cap.AuditRead]),
};

describe("roleHome", () => {
  it("returns /me/dashboard for a bare regular role", () => {
    expect(roleHome("regular")).toBe("/me/dashboard");
  });
  it("returns /overview for platform_admin", () => {
    expect(roleHome("platform_admin")).toBe("/overview");
  });
  it("falls back to /overview for null/undefined", () => {
    expect(roleHome(null)).toBe("/overview");
    expect(roleHome(undefined)).toBe("/overview");
  });
  it("platform_admin → /overview, org-capable → /dashboard, plain → /me/dashboard", () => {
    expect(roleHome({ role: "platform_admin", orgCapabilities: new Set() })).toBe("/overview");
    expect(roleHome(operator)).toBe("/dashboard");
    expect(roleHome(plainRegular)).toBe("/me/dashboard");
  });
});

describe("isAccessible", () => {
  it("platform_admin can visit every known admin path", () => {
    for (const p of [
      "/devices",
      "/users",
      "/system/mender",
      "/audit",
      "/channels",
      "/channels/abc",
      "/deployments",
      "/deployments/abc",
      "/system/mender/releases",
      "/organizations",
      "/organizations/abc",
      "/dashboard",
    ]) {
      expect(isAccessible(p, "platform_admin")).toBe(true);
    }
  });

  it("regular users can visit /me/* but not platform paths", () => {
    expect(isAccessible("/me/deployments", "regular")).toBe(true);
    expect(isAccessible("/me/deployments/abc", "regular")).toBe(true);
    expect(isAccessible("/deployments", "regular")).toBe(false);
    expect(isAccessible("/users", "regular")).toBe(false);
    expect(isAccessible("/system", "regular")).toBe(false);
    expect(isAccessible("/audit", "regular")).toBe(false);
  });

  it("platform_admin can visit /me/* (view-as-end-user)", () => {
    expect(isAccessible("/me/devices", "platform_admin")).toBe(true);
    expect(isAccessible("/me", "platform_admin")).toBe(true);
  });

  it("rejects unknown / malformed paths for everyone", () => {
    expect(isAccessible("/melange", "regular")).toBe(false);
    expect(isAccessible("/devicestuff", "platform_admin")).toBe(false);
    expect(isAccessible("", "regular")).toBe(false);
    expect(isAccessible(null, "regular")).toBe(false);
    expect(isAccessible(undefined, "regular")).toBe(false);
    expect(isAccessible(42 as unknown, "regular")).toBe(false);
    expect(isAccessible("relative/path", "regular")).toBe(false);
    expect(isAccessible("/devices", null)).toBe(false);
  });

  it("an operator (device:read only) reaches the device/group/dashboard views", () => {
    expect(isAccessible("/dashboard", operator)).toBe(true);
    expect(isAccessible("/devices", operator)).toBe(true);
    expect(isAccessible("/devices/abc", operator)).toBe(true);
    expect(isAccessible("/groups", operator)).toBe(true);
    expect(isAccessible("/organizations/org-1", operator)).toBe(true); // org:read
    // The org list is now reachable by anyone with org access (it
    // scopes to the caller's orgs); platform pages stay closed.
    expect(isAccessible("/organizations", operator)).toBe(true);
    expect(isAccessible("/users", operator)).toBe(false);
    expect(isAccessible("/inbox", operator)).toBe(false); // no claim:review
    // Deployments/audit are now capability-scoped, not platform-only.
    expect(isAccessible("/deployments", operator)).toBe(false); // no deployment:read
    expect(isAccessible("/audit", operator)).toBe(false); // no audit:read
  });

  it("deployment:read / audit:read open the deployments and audit views", () => {
    expect(isAccessible("/deployments", deploymentAuditor)).toBe(true);
    expect(isAccessible("/deployments/abc", deploymentAuditor)).toBe(true);
    expect(isAccessible("/audit", deploymentAuditor)).toBe(true);
    // Still no access to the truly platform-only pages.
    expect(isAccessible("/users", deploymentAuditor)).toBe(false);
    expect(isAccessible("/channels", deploymentAuditor)).toBe(false);
  });

  it("an org admin (member:add) reaches org detail and the org list", () => {
    expect(isAccessible("/devices", orgAdmin)).toBe(true);
    expect(isAccessible("/organizations/org-1", orgAdmin)).toBe(true);
    expect(isAccessible("/organizations", orgAdmin)).toBe(true); // their orgs
    expect(isAccessible("/users", orgAdmin)).toBe(false);
  });

  it("a plain regular (no org capability) is confined to /me/*", () => {
    expect(isAccessible("/devices", plainRegular)).toBe(false);
    expect(isAccessible("/dashboard", plainRegular)).toBe(false);
    // No org access → not even the (now org-scoped) org list.
    expect(isAccessible("/organizations", plainRegular)).toBe(false);
    expect(isAccessible("/me/devices", plainRegular)).toBe(true);
  });
});

describe("isOrgAdmin / isAdminLike", () => {
  it("org admin (member:add) is org-admin and admin-like", () => {
    expect(isOrgAdmin(orgAdmin)).toBe(true);
    expect(isAdminLike(orgAdmin)).toBe(true);
  });
  it("operator (device:read only) is admin-like (enters shell) but not org-admin", () => {
    expect(isOrgAdmin(operator)).toBe(false);
    expect(isAdminLike(operator)).toBe(true);
  });
  it("plain regular is neither", () => {
    expect(isOrgAdmin(plainRegular)).toBe(false);
    expect(isAdminLike(plainRegular)).toBe(false);
  });
  it("platform_admin is admin-like but not org-admin", () => {
    const a = { role: "platform_admin" as const, orgCapabilities: new Set<string>() };
    expect(isOrgAdmin(a)).toBe(false);
    expect(isAdminLike(a)).toBe(true);
  });
});
