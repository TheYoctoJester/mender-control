import { describe, expect, it } from "vitest";
import { isAccessible, roleHome } from "./routes";

describe("roleHome", () => {
  it("returns /me/devices for regular users", () => {
    expect(roleHome("regular")).toBe("/me/devices");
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
    expect(isAccessible("/channel", "platform_admin")).toBe(true);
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
});
