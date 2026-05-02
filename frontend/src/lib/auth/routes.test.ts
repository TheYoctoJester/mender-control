import { describe, expect, it } from "vitest";
import { isAccessible, roleHome } from "./routes";

describe("roleHome", () => {
  it("returns /me/devices for end_user", () => {
    expect(roleHome("end_user")).toBe("/me/devices");
  });

  it("returns /overview for customer_admin", () => {
    expect(roleHome("customer_admin")).toBe("/overview");
  });

  it("falls back to /overview for null/undefined", () => {
    expect(roleHome(null)).toBe("/overview");
    expect(roleHome(undefined)).toBe("/overview");
  });
});

describe("isAccessible", () => {
  it("admin can visit admin paths", () => {
    expect(isAccessible("/devices", "customer_admin")).toBe(true);
    expect(isAccessible("/users", "customer_admin")).toBe(true);
    expect(isAccessible("/system/mender", "customer_admin")).toBe(true);
    expect(isAccessible("/audit", "customer_admin")).toBe(true);
    expect(isAccessible("/channel", "customer_admin")).toBe(true);
    expect(isAccessible("/deployments", "customer_admin")).toBe(true);
    expect(isAccessible("/deployments/abc", "customer_admin")).toBe(true);
    expect(isAccessible("/system/mender/releases", "customer_admin")).toBe(true);
  });

  it("end_user can visit /me/deployments but not /deployments", () => {
    expect(isAccessible("/me/deployments", "end_user")).toBe(true);
    expect(isAccessible("/me/deployments/abc", "end_user")).toBe(true);
    expect(isAccessible("/deployments", "end_user")).toBe(false);
  });

  it("admin can visit /me/* (the View-as-end-user affordance)", () => {
    expect(isAccessible("/me/devices", "customer_admin")).toBe(true);
    expect(isAccessible("/me", "customer_admin")).toBe(true);
  });

  it("end_user can visit /me/* but not admin paths", () => {
    expect(isAccessible("/me/devices", "end_user")).toBe(true);
    expect(isAccessible("/devices", "end_user")).toBe(false);
    expect(isAccessible("/users", "end_user")).toBe(false);
    expect(isAccessible("/system", "end_user")).toBe(false);
    expect(isAccessible("/audit", "end_user")).toBe(false);
  });

  it("matches by prefix so nested routes inherit", () => {
    expect(isAccessible("/devices/abc", "customer_admin")).toBe(true);
    expect(isAccessible("/devices/abc", "end_user")).toBe(false);
    expect(isAccessible("/me/devices/xyz", "end_user")).toBe(true);
  });

  it("rejects empty / non-string / not-leading-slash inputs", () => {
    expect(isAccessible("", "end_user")).toBe(false);
    expect(isAccessible(null, "end_user")).toBe(false);
    expect(isAccessible(undefined, "end_user")).toBe(false);
    expect(isAccessible(42 as unknown, "end_user")).toBe(false);
    expect(isAccessible("relative/path", "end_user")).toBe(false);
  });

  it("does not match a prefix that is also a substring", () => {
    // "/me-something" must not match "/me".
    expect(isAccessible("/melange", "end_user")).toBe(false);
    expect(isAccessible("/devicestuff", "customer_admin")).toBe(false);
  });

  it("rejects every path for null/undefined role", () => {
    expect(isAccessible("/devices", null)).toBe(false);
    expect(isAccessible("/me/devices", undefined)).toBe(false);
  });
});
