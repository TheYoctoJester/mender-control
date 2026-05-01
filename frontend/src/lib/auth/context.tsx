import { createContext, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { apiRequest, ApiError } from "../api/client";
import type { AuthMeResponse, LoginRequest, UserBrief } from "../api/types";

export type AuthStatus = "loading" | "authenticated" | "anonymous";

export type AuthContextValue = {
  user: UserBrief | null;
  status: AuthStatus;
  login: (req: LoginRequest) => Promise<UserBrief>;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
};

export const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<UserBrief | null>(null);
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
        setStatus("authenticated");
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          setUser(null);
          setStatus("anonymous");
          return;
        }
        // Network or unexpected error — surface to the user via the
        // login page; for the bootstrap, treat as anonymous so the
        // login page renders.
        setUser(null);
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
      setStatus("anonymous");
    };
    window.addEventListener("mc:unauthorized", onUnauth);
    return () => window.removeEventListener("mc:unauthorized", onUnauth);
  }, []);

  const login = useCallback(async (req: LoginRequest) => {
    const res = await apiRequest<{ user: UserBrief }>("/api/v1/auth/login", {
      method: "POST",
      body: req,
    });
    setUser(res.user);
    setStatus("authenticated");
    return res.user;
  }, []);

  const logout = useCallback(async () => {
    try {
      await apiRequest<void>("/api/v1/auth/logout", { method: "POST" });
    } catch {
      // Even if the server call fails (e.g. session already gone),
      // clear local state — the user clicked Log out for a reason.
    }
    setUser(null);
    setStatus("anonymous");
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({ user, status, login, logout, refresh }),
    [user, status, login, logout, refresh],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}
