import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { apiRequest, ApiError } from "../api/client";
import type {
  AuthMeResponse,
  EffectiveAccess,
  ImpersonationStateResponse,
  LoginRequest,
  LoginResponse,
  UserBrief,
} from "../api/types";
import { AuthContext, type AuthContextValue, type AuthStatus } from "./context";
import { ADMIN_ORG_CAP } from "./capabilities";

// deriveAdminOrgIDs returns the orgs the caller effectively
// administers: those granting the member-management capability.
function deriveAdminOrgIDs(ea: EffectiveAccess): string[] {
  return Object.entries(ea)
    .filter(([, caps]) => caps.includes(ADMIN_ORG_CAP))
    .map(([id]) => id);
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<UserBrief | null>(null);
  const [impersonator, setImpersonator] = useState<UserBrief | null>(null);
  const [effectiveAccess, setEffectiveAccess] = useState<EffectiveAccess>({});
  const [status, setStatus] = useState<AuthStatus>("loading");
  const inFlight = useRef<Promise<void> | null>(null);

  const refresh = useCallback(async () => {
    if (inFlight.current) {
      await inFlight.current;
      return;
    }
    const p = (async () => {
      try {
        const me = await apiRequest<AuthMeResponse>("/api/v1/auth/me");
        setUser(me);
        setImpersonator(me.impersonator ?? null);
        setEffectiveAccess(me.effective_access ?? {});
        setStatus("authenticated");
      } catch (err) {
        if (!(err instanceof ApiError) || err.status === 401) {
          // 401 → anonymous. Network/unexpected → also treat as
          // anonymous so the login page renders on bootstrap.
        }
        setUser(null);
        setImpersonator(null);
        setEffectiveAccess({});
        setStatus("anonymous");
      }
    })();
    inFlight.current = p;
    try {
      await p;
    } finally {
      inFlight.current = null;
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    const onUnauth = () => {
      setUser(null);
      setImpersonator(null);
      setEffectiveAccess({});
      setStatus("anonymous");
    };
    window.addEventListener("mc:unauthorized", onUnauth);
    return () => window.removeEventListener("mc:unauthorized", onUnauth);
  }, []);

  const login = useCallback(async (req: LoginRequest) => {
    const res = await apiRequest<LoginResponse>("/api/v1/auth/login", {
      method: "POST",
      body: req,
    });
    setUser(res.user);
    setImpersonator(null);
    // The login response carries effective_access so the org gates
    // resolve on first paint without a follow-up /auth/me round-trip.
    // If absent (older API), refresh() backfills asynchronously.
    let ea: EffectiveAccess = {};
    if (res.effective_access !== undefined && res.effective_access !== null) {
      ea = res.effective_access;
      setEffectiveAccess(ea);
    } else {
      void apiRequest<AuthMeResponse>("/api/v1/auth/me")
        .then((me) => setEffectiveAccess(me.effective_access ?? {}))
        .catch(() => setEffectiveAccess({}));
    }
    setStatus("authenticated");
    return {
      user: res.user,
      adminOrganizationIDs: deriveAdminOrgIDs(ea),
      orgCapabilities: new Set(Object.values(ea).flat()),
    };
  }, []);

  const logout = useCallback(async () => {
    try {
      await apiRequest<void>("/api/v1/auth/logout", { method: "POST" });
    } catch {
      // Even if the server call fails (e.g. session already gone),
      // clear local state — the user clicked Log out for a reason.
    }
    setUser(null);
    setImpersonator(null);
    setEffectiveAccess({});
    setStatus("anonymous");
  }, []);

  const impersonate = useCallback(async (userID: string) => {
    const res = await apiRequest<ImpersonationStateResponse>(
      `/api/v1/admin/impersonate/${userID}`,
      { method: "POST" },
    );
    setUser(res.user);
    setImpersonator(res.impersonator ?? null);
    const ea = res.effective_access ?? {};
    setEffectiveAccess(ea);
    setStatus("authenticated");
    return {
      user: res.user,
      adminOrganizationIDs: deriveAdminOrgIDs(ea),
      orgCapabilities: new Set(Object.values(ea).flat()),
    };
  }, []);

  const stopImpersonating = useCallback(async () => {
    const res = await apiRequest<ImpersonationStateResponse>(
      "/api/v1/auth/stop-impersonation",
      { method: "POST" },
    );
    setUser(res.user);
    setImpersonator(null);
    setEffectiveAccess(res.effective_access ?? {});
    setStatus("authenticated");
    return res.user;
  }, []);

  const isPlatformAdmin = user?.role === "platform_admin";

  const can = useCallback(
    (capability: string, orgID?: string): boolean => {
      if (isPlatformAdmin) return true;
      if (orgID) return (effectiveAccess[orgID] ?? []).includes(capability);
      return Object.values(effectiveAccess).some((caps) => caps.includes(capability));
    },
    [effectiveAccess, isPlatformAdmin],
  );

  const orgsWithCapability = useCallback(
    (capability: string): string[] =>
      Object.entries(effectiveAccess)
        .filter(([, caps]) => caps.includes(capability))
        .map(([id]) => id),
    [effectiveAccess],
  );

  const adminOrganizationIDs = useMemo(
    () => deriveAdminOrgIDs(effectiveAccess),
    [effectiveAccess],
  );

  const orgCapabilities = useMemo<ReadonlySet<string>>(
    () => new Set(Object.values(effectiveAccess).flat()),
    [effectiveAccess],
  );

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      impersonator,
      adminOrganizationIDs,
      effectiveAccess,
      can,
      orgsWithCapability,
      orgCapabilities,
      status,
      login,
      logout,
      refresh,
      impersonate,
      stopImpersonating,
    }),
    [
      user,
      impersonator,
      adminOrganizationIDs,
      effectiveAccess,
      can,
      orgsWithCapability,
      orgCapabilities,
      status,
      login,
      logout,
      refresh,
      impersonate,
      stopImpersonating,
    ],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
