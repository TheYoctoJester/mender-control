import type { UserRole } from "../api/types";
import { Cap } from "./capabilities";

// /me/* is the end-user namespace, open to any authenticated user.
const END_USER_PREFIXES = ["/me"];

// AccessRole bundles the global role with the set of capabilities the
// caller holds in ANY organization (the union over effective_access).
// This drives shell entry and per-path gating; the backend remains the
// real authority.
export type AccessRole = {
  role: UserRole | undefined | null;
  orgCapabilities?: ReadonlySet<string>;
};

function caps(a: AccessRole): ReadonlySet<string> {
  return a.orgCapabilities ?? new Set<string>();
}

function hasOrgAccess(a: AccessRole): boolean {
  return caps(a).size > 0;
}

// isOrgAdmin: a regular user who administers at least one org (holds the
// member-management capability there). Kept for callers that want the
// narrower "org admin" notion rather than "any org access".
export function isOrgAdmin(a: AccessRole): boolean {
  return a.role === "regular" && caps(a).has(Cap.MemberAdd);
}

// isAdminLike answers "may this user enter the org shell at all" — a
// platform admin, or any user holding at least one org capability
// (operator, viewer, auditor, admin, …). Non-org-capable regulars stay
// in the end-user shell.
export function isAdminLike(a: AccessRole): boolean {
  return a.role === "platform_admin" || hasOrgAccess(a);
}

// roleHome is the canonical landing path. Platform admins → /overview;
// anyone with org access → /dashboard (scoped to their orgs); everyone
// else → /me/dashboard.
export function roleHome(roleOrAccess: UserRole | AccessRole | undefined | null): string {
  if (roleOrAccess && typeof roleOrAccess === "object" && "role" in roleOrAccess) {
    if (roleOrAccess.role === "platform_admin") return "/overview";
    if (hasOrgAccess(roleOrAccess)) return "/dashboard";
    return "/me/dashboard";
  }
  if (roleOrAccess === "regular") return "/me/dashboard";
  return "/overview";
}

// pathRequirement classifies a path: "self" (any authenticated user),
// "platform" (platform admin only), "any" (any org capability), a
// specific capability key, or "unknown" (deny — not a real route root).
function pathRequirement(path: string): string {
  for (const p of END_USER_PREFIXES) {
    if (path === p || path.startsWith(p + "/")) return "self";
  }
  // The org list is reachable by anyone with org access: a platform
  // admin sees every org; a non-platform user sees the orgs they
  // belong to (the page branches on role). A single org's detail
  // still needs org:read on that org.
  if (path === "/organizations") return "any";
  if (path.startsWith("/organizations/")) return Cap.OrgRead; // a single org's detail
  const top = "/" + path.split("/")[1];
  switch (top) {
    case "/dashboard":
      return "any";
    case "/devices":
      return Cap.DeviceRead;
    case "/groups":
      return Cap.GroupRead;
    case "/inbox":
      return Cap.ClaimReview;
    case "/audit":
      return Cap.AuditRead;
    case "/deployments":
      return Cap.DeploymentRead;
    case "/overview":
    case "/users":
    case "/system":
    case "/channels":
    case "/listings":
      return "platform";
    default:
      return "unknown";
  }
}

// isAccessible reports whether the path is a sane destination for the
// caller. Route-root based; the backend still enforces authorization.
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
  if (!access.role) return false;

  const req = pathRequirement(path);
  if (req === "unknown") return false;
  if (req === "self") return true;
  if (access.role === "platform_admin") return true; // sees every known admin path
  if (req === "platform") return false;
  if (req === "any") return hasOrgAccess(access);
  return caps(access).has(req);
}
