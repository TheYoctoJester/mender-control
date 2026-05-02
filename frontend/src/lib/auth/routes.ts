import type { UserRole } from "../api/types";

// Path prefixes the customer admin owns. Anything matching one of
// these is forbidden to end users; the route gate redirects them
// home rather than letting the API 403 decorate a half-rendered
// admin page.
//
// /me/* is the end-user namespace. Admins are allowed to visit it
// (the "View as end user" affordance), but the data they see is
// scoped to their own ownerships, which is normally empty.
const ADMIN_PREFIXES = [
  "/devices",
  "/overview",
  "/users",
  "/audit",
  "/system",
  "/channel",
  "/channels",
  "/listings",
  "/deployments",
];

const END_USER_PREFIXES = ["/me"];

// roleHome is the canonical landing path for a role. The login
// flow uses it as the post-login fallback when location.state.from
// either isn't set or isn't accessible to the user's role.
export function roleHome(role: UserRole | undefined | null): string {
  if (role === "end_user") return "/me/devices";
  return "/overview";
}

// isAccessible reports whether the supplied path is a sane
// destination for the given role. The match is prefix-based so
// nested routes (e.g. /devices/abc) inherit the parent's gating.
//
// "" / null / undefined / non-string inputs return false; callers
// fall back to roleHome(role).
export function isAccessible(path: unknown, role: UserRole | undefined | null): boolean {
  if (typeof path !== "string" || path === "" || !path.startsWith("/")) {
    return false;
  }
  if (role === "customer_admin") {
    if (matchesAny(path, ADMIN_PREFIXES)) return true;
    if (matchesAny(path, END_USER_PREFIXES)) return true; // admins may visit /me/*
    return false;
  }
  if (role === "end_user") {
    return matchesAny(path, END_USER_PREFIXES);
  }
  return false;
}

function matchesAny(path: string, prefixes: readonly string[]): boolean {
  for (const p of prefixes) {
    if (path === p || path.startsWith(p + "/")) return true;
  }
  return false;
}
