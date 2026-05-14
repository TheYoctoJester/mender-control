import { describe, expect, it } from "vitest";
import { isAccessible, isAdminLike, isOrgAdmin, roleHome } from "./routes";

describe("roleHome", () => {
  it("returns /me/dashboard for regular users", () => {
    expect(roleHome("regular")).toBe("/me/dashboard");
  });

  it("returns /overview for platform_admin", () => {
    expect(roleHome("platform_admin")).toBe("/overview");
  });

  it("falls back to /overview for null/undefined", () => {
    expect(roleHome(null)).toBe("/overview");
    expect(roleHome(undefined)).toBe("/overview");
  });
});

describe("isAccessible", () => {
  it("platform_admin can visit admin paths", () => {
    expect(isAccessible("/devices", "platform_admin")).toBe(true);
    expect(isAccessible("/users", "platform_admin")).toBe(true);
    expect(isAccessible("/system/mender", "platform_admin")).toBe(true);
    expect(isAccessible("/audit", "platform_admin")).toBe(true);
    expect(isAccessible("/channels", "platform_admin")).toBe(true);
    expect(isAccessible("/channels/abc", "platform_admin")).toBe(true);
    expect(isAccessible("/deployments", "platform_admin")).toBe(true);
    expect(isAccessible("/deployments/abc", "platform_admin")).toBe(true);
    expect(isAccessible("/system/mender/releases", "platform_admin")).toBe(true);
  });

  it("regular users can visit /me/deployments but not /deployments", () => {
    expect(isAccessible("/me/deployments", "regular")).toBe(true);
    expect(isAccessible("/me/deployments/abc", "regular")).toBe(true);
    expect(isAccessible("/deployments", "regular")).toBe(false);
  });

  it("platform_admin can visit /me/* (the View-as-end-user affordance)", () => {
    expect(isAccessible("/me/devices", "platform_admin")).toBe(true);
    expect(isAccessible("/me", "platform_admin")).toBe(true);
  });

  it("regular users can visit /me/* but not admin paths", () => {
    expect(isAccessible("/me/devices", "regular")).toBe(true);
    expect(isAccessible("/devices", "regular")).toBe(false);
    expect(isAccessible("/users", "regular")).toBe(false);
    expect(isAccessible("/system", "regular")).toBe(false);
    expect(isAccessible("/audit", "regular")).toBe(false);
  });

  it("matches by prefix so nested routes inherit", () => {
    expect(isAccessible("/devices/abc", "platform_admin")).toBe(true);
    expect(isAccessible("/devices/abc", "regular")).toBe(false);
    expect(isAccessible("/me/devices/xyz", "regular")).toBe(true);
  });

  it("rejects empty / non-string / not-leading-slash inputs", () => {
    expect(isAccessible("", "regular")).toBe(false);
    expect(isAccessible(null, "regular")).toBe(false);
    expect(isAccessible(undefined, "regular")).toBe(false);
    expect(isAccessible(42 as unknown, "regular")).toBe(false);
    expect(isAccessible("relative/path", "regular")).toBe(false);
  });

  it("does not match a prefix that is also a substring", () => {
    // "/me-something" must not match "/me".
    expect(isAccessible("/melange", "regular")).toBe(false);
    expect(isAccessible("/devicestuff", "platform_admin")).toBe(false);
  });

  it("rejects every path for null/undefined role", () => {
    expect(isAccessible("/devices", null)).toBe(false);
    expect(isAccessible("/me/devices", undefined)).toBe(false);
  });

  it("regular org-admin can visit /devices and /organizations only", () => {
    const access = { role: "regular" as const, adminOrganizationIDs: ["org-1"] };
    expect(isAccessible("/devices", access)).toBe(true);
    expect(isAccessible("/devices/abc", access)).toBe(true);
    expect(isAccessible("/organizations", access)).toBe(true);
    expect(isAccessible("/organizations/org-1", access)).toBe(true);
    expect(isAccessible("/me/devices", access)).toBe(true); // any-authenticated paths
    // Platform-only paths still reject.
    expect(isAccessible("/users", access)).toBe(false);
    expect(isAccessible("/audit", access)).toBe(false);
    expect(isAccessible("/system", access)).toBe(false);
    expect(isAccessible("/listings", access)).toBe(false);
  });

  it("regular without admin orgs is treated as plain end user", () => {
    const access = { role: "regular" as const, adminOrganizationIDs: [] };
    expect(isAccessible("/devices", access)).toBe(false);
    expect(isAccessible("/me/devices", access)).toBe(true);
  });
});

describe("isOrgAdmin / isAdminLike", () => {
  it("regular with admin orgs is org-admin and admin-like", () => {
    const access = { role: "regular" as const, adminOrganizationIDs: ["a"] };
    expect(isOrgAdmin(access)).toBe(true);
    expect(isAdminLike(access)).toBe(true);
  });
  it("regular without admin orgs is neither", () => {
    const access = { role: "regular" as const, adminOrganizationIDs: [] };
    expect(isOrgAdmin(access)).toBe(false);
    expect(isAdminLike(access)).toBe(false);
  });
  it("platform_admin is admin-like but not org-admin (semantically)", () => {
    const access = { role: "platform_admin" as const, adminOrganizationIDs: [] };
    expect(isOrgAdmin(access)).toBe(false);
    expect(isAdminLike(access)).toBe(true);
  });
});

describe("roleHome with AccessRole", () => {
  it("platform_admin → /overview", () => {
    expect(roleHome({ role: "platform_admin", adminOrganizationIDs: [] })).toBe("/overview");
  });
  it("regular org-admin → /dashboard", () => {
    expect(roleHome({ role: "regular", adminOrganizationIDs: ["a"] })).toBe("/dashboard");
  });
  it("regular without admin orgs → /me/dashboard", () => {
    expect(roleHome({ role: "regular", adminOrganizationIDs: [] })).toBe("/me/dashboard");
  });
});

describe("isAccessible — dashboards", () => {
  it("platform_admin can visit /dashboard", () => {
    expect(isAccessible("/dashboard", "platform_admin")).toBe(true);
  });
  it("regular org-admin can visit /dashboard", () => {
    const access = { role: "regular" as const, adminOrganizationIDs: ["a"] };
    expect(isAccessible("/dashboard", access)).toBe(true);
  });
  it("regular without admin orgs cannot visit /dashboard", () => {
    const access = { role: "regular" as const, adminOrganizationIDs: [] };
    expect(isAccessible("/dashboard", access)).toBe(false);
  });
  it("regular users can visit /me/dashboard", () => {
    expect(isAccessible("/me/dashboard", "regular")).toBe(true);
  });
});
