import type { UserRole } from "../api/types";

// Path prefixes that live in the admin shell. Anything matching
// one of these is forbidden to plain regular users (no admin
// orgs); the route gate redirects them home rather than letting
// the API 403 decorate a half-rendered admin page.
//
// /me/* is the end-user namespace. Admins are allowed to visit it
// (the "View as end user" affordance), but the data they see is
// scoped to their own ownerships, which is normally empty.
const ADMIN_PREFIXES = [
  "/dashboard",
  "/devices",
  "/overview",
  "/users",
  "/audit",
  "/system",
  "/channels",
  "/listings",
  "/deployments",
  "/organizations",
  "/groups",
  "/inbox",
];

const END_USER_PREFIXES = ["/me"];

// Subset of admin paths that an org admin (regular user with
// admin_organization_ids) can use. The rest stay platform-only —
// the page renders the API's 403 if the org admin types the URL,
// but the sidebar won't link them there.
const ORG_ADMIN_PREFIXES = [
  "/dashboard",
  "/devices",
  "/organizations",
  "/groups",
  "/inbox",
];

// AccessRole bundles the global role with the slice-11 org-admin
// status so callers can ask "should this user see the admin shell".
// It mirrors the AuthContext fields without coupling to that file.
export type AccessRole = {
  role: UserRole | undefined | null;
  adminOrganizationIDs?: readonly string[];
};

export function isOrgAdmin(role: AccessRole): boolean {
  return role.role === "regular" && (role.adminOrganizationIDs?.length ?? 0) > 0;
}

export function isAdminLike(role: AccessRole): boolean {
  return role.role === "platform_admin" || isOrgAdmin(role);
}

// roleHome is the canonical landing path for a role. The login
// flow uses it as the post-login fallback when location.state.from
// either isn't set or isn't accessible to the user's role.
//
// Org admins land on /dashboard (fleet picture for their orgs);
// platform admins keep /overview; plain regular users land on
// /me/dashboard. /devices and /me/devices remain reachable as
// drill-down targets from the dashboards.
export function roleHome(roleOrAccess: UserRole | AccessRole | undefined | null): string {
  if (roleOrAccess && typeof roleOrAccess === "object" && "role" in roleOrAccess) {
    if (roleOrAccess.role === "platform_admin") return "/overview";
    if (isOrgAdmin(roleOrAccess)) return "/dashboard";
    return "/me/dashboard";
  }
  if (roleOrAccess === "regular") return "/me/dashboard";
  return "/overview";
}

// isAccessible reports whether the supplied path is a sane
// destination for the given role. The match is prefix-based so
// nested routes (e.g. /devices/abc) inherit the parent's gating.
//
// Accepts either a UserRole (back-compat with the slice-5.5 call
// sites) or the slice-11 AccessRole shape that includes
// admin_organization_ids.
//
// "" / null / undefined / non-string inputs return false; callers
// fall back to roleHome(role).
export function isAccessible(
  path: unknown,
  roleOrAccess: UserRole | AccessRole | undefined | null,
): boolean {
  if (typeof path !== "string" || path === "" || !path.startsWith("/")) {
    return false;
  }
  const access: AccessRole =
    roleOrAccess && typeof roleOrAccess === "object" && "role" in roleOrAccess
      ? roleOrAccess
      : { role: (roleOrAccess as UserRole | undefined | null) ?? null };
  if (access.role === "platform_admin") {
    if (matchesAny(path, ADMIN_PREFIXES)) return true;
    if (matchesAny(path, END_USER_PREFIXES)) return true; // admins may visit /me/*
    return false;
  }
  if (access.role === "regular") {
    if (matchesAny(path, END_USER_PREFIXES)) return true;
    if (isOrgAdmin(access) && matchesAny(path, ORG_ADMIN_PREFIXES)) return true;
    return false;
  }
  return false;
}

function matchesAny(path: string, prefixes: readonly string[]): boolean {
  for (const p of prefixes) {
    if (path === p || path.startsWith(p + "/")) return true;
  }
  return false;
}
