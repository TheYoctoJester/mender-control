import { createContext } from "react";
import type { EffectiveAccess, LoginRequest, UserBrief } from "../api/types";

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
  // adminOrganizationIDs is the list of orgs the caller effectively
  // administers. Derived from effectiveAccess (orgs granting the
  // member:add capability); empty for non-admin regulars; ignored when
  // user.role === "platform_admin" (admins of every org implicitly).
  adminOrganizationIDs: string[];
  // effectiveAccess maps each reachable org to the capability keys the
  // caller holds there (self plus descendants, cascaded over the DAG).
  effectiveAccess: EffectiveAccess;
  // can reports whether the caller holds `capability`. With an orgID,
  // it checks that org; without one, any reachable org. Platform
  // admins are allowed everything (they bypass on the backend too).
  can: (capability: string, orgID?: string) => boolean;
  // orgsWithCapability returns the ids of orgs granting `capability`.
  orgsWithCapability: (capability: string) => string[];
  // orgCapabilities is the union of capability keys the caller holds in
  // any org — the signal the shell/route gates use.
  orgCapabilities: ReadonlySet<string>;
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
  orgCapabilities: ReadonlySet<string>;
};

export type ImpersonateResult = {
  user: UserBrief;
  adminOrganizationIDs: string[];
  orgCapabilities: ReadonlySet<string>;
};

export const AuthContext = createContext<AuthContextValue | null>(null);
