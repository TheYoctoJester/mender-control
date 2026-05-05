import { createContext } from "react";
import type { LoginRequest, UserBrief } from "../api/types";

// The context object lives in its own file (not the .tsx that
// holds AuthProvider) so React Fast Refresh can hot-reload the
// provider without invalidating every consumer that imports the
// context. See react-refresh/only-export-components.

export type AuthStatus = "loading" | "authenticated" | "anonymous";

export type AuthContextValue = {
  user: UserBrief | null;
  // impersonator is set when the current session is acting as
  // `user` on behalf of an admin. The SPA reads it to render the
  // banner; the underlying session cookie is unchanged.
  impersonator: UserBrief | null;
  // adminOrganizationIDs is the slice-11 list of orgs the caller is
  // org-admin of. Empty for regular non-admin users; ignored when
  // user.role === "platform_admin" (those are admins of every org).
  adminOrganizationIDs: string[];
  status: AuthStatus;
  // The login result mirrors the wire response so callers can
  // redirect to the role-correct home synchronously, without
  // waiting for the /auth/me round-trip that backfills admin
  // organization membership.
  login: (req: LoginRequest) => Promise<LoginResult>;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
  impersonate: (userID: string) => Promise<ImpersonateResult>;
  stopImpersonating: () => Promise<UserBrief>;
};

export type LoginResult = {
  user: UserBrief;
  adminOrganizationIDs: string[];
};

export type ImpersonateResult = {
  user: UserBrief;
  adminOrganizationIDs: string[];
};

export const AuthContext = createContext<AuthContextValue | null>(null);
