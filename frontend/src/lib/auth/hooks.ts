import { useCallback, useContext } from "react";
import { AuthContext } from "./context";

export function useAuth() {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used inside <AuthProvider>");
  }
  return ctx;
}

// useOrgCan binds capability checks to a single org so per-org pages
// and cards read as can(Cap.X) rather than repeating the org id at
// every call site. Returns false when orgID is undefined/null (an
// uncategorized device or a not-yet-loaded org) so gates fail closed;
// platform admins still pass via the underlying can().
export function useOrgCan(orgID: string | null | undefined) {
  const { can } = useAuth();
  return useCallback(
    (capability: string) => !!orgID && can(capability, orgID),
    [can, orgID],
  );
}
