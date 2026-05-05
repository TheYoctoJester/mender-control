import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { apiRequest, ApiError } from "../api/client";
import type {
  AuthMeResponse,
  ImpersonationStateResponse,
  LoginRequest,
  UserBrief,
} from "../api/types";
import { AuthContext, type AuthContextValue, type AuthStatus } from "./context";

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<UserBrief | null>(null);
  const [impersonator, setImpersonator] = useState<UserBrief | null>(null);
  const [adminOrganizationIDs, setAdminOrganizationIDs] = useState<string[]>([]);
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
        setAdminOrganizationIDs(me.admin_organization_ids ?? []);
        setStatus("authenticated");
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setUser(null);
          setImpersonator(null);
          setAdminOrganizationIDs([]);
          setStatus("anonymous");
          return;
        }
        // Network or unexpected error — surface to the user via the
        // login page; for the bootstrap, treat as anonymous so the
        // login page renders.
        setUser(null);
        setImpersonator(null);
        setAdminOrganizationIDs([]);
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
      setStatus("anonymous");
    };
    window.addEventListener("mc:unauthorized", onUnauth);
    return () => window.removeEventListener("mc:unauthorized", onUnauth);
  }, []);

  const login = useCallback(async (req: LoginRequest) => {
    const res = await apiRequest<{
      user: UserBrief;
      admin_organization_ids?: string[] | null;
    }>("/api/v1/auth/login", {
      method: "POST",
      body: req,
    });
    setUser(res.user);
    setImpersonator(null);
    // The login response carries admin_organization_ids itself so
    // the org-admin gates resolve correctly on first paint without
    // a follow-up /auth/me round-trip. If the field happens to be
    // absent (older API), refresh() backfills it asynchronously.
    let adminOrgIDs: string[] = [];
    if (res.admin_organization_ids !== undefined) {
      adminOrgIDs = res.admin_organization_ids ?? [];
      setAdminOrganizationIDs(adminOrgIDs);
    } else {
      void apiRequest<AuthMeResponse>("/api/v1/auth/me").then((me) => {
        setAdminOrganizationIDs(me.admin_organization_ids ?? []);
      }).catch(() => setAdminOrganizationIDs([]));
    }
    setStatus("authenticated");
    return { user: res.user, adminOrganizationIDs: adminOrgIDs };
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
    setAdminOrganizationIDs([]);
    setStatus("anonymous");
  }, []);

  const impersonate = useCallback(async (userID: string) => {
    const res = await apiRequest<ImpersonationStateResponse>(
      `/api/v1/admin/impersonate/${userID}`,
      { method: "POST" },
    );
    setUser(res.user);
    setImpersonator(res.impersonator ?? null);
    // The impersonated user's admin orgs differ from the
    // impersonator's; the response carries them so the SPA can
    // navigate to the role-correct home synchronously.
    const adminOrgIDs = res.admin_organization_ids ?? [];
    setAdminOrganizationIDs(adminOrgIDs);
    setStatus("authenticated");
    return { user: res.user, adminOrganizationIDs: adminOrgIDs };
  }, []);

  const stopImpersonating = useCallback(async () => {
    const res = await apiRequest<ImpersonationStateResponse>(
      "/api/v1/auth/stop-impersonation",
      { method: "POST" },
    );
    setUser(res.user);
    setImpersonator(null);
    setAdminOrganizationIDs(res.admin_organization_ids ?? []);
    setStatus("authenticated");
    return res.user;
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      user,
      impersonator,
      adminOrganizationIDs,
      status,
      login,
      logout,
      refresh,
      impersonate,
      stopImpersonating,
    }),
    [user, impersonator, adminOrganizationIDs, status, login, logout, refresh, impersonate, stopImpersonating],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
