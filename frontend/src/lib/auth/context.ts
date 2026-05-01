import { createContext } from "react";
import type { LoginRequest, UserBrief } from "../api/types";

// The context object lives in its own file (not the .tsx that
// holds AuthProvider) so React Fast Refresh can hot-reload the
// provider without invalidating every consumer that imports the
// context. See react-refresh/only-export-components.

export type AuthStatus = "loading" | "authenticated" | "anonymous";

export type AuthContextValue = {
  user: UserBrief | null;
  status: AuthStatus;
  login: (req: LoginRequest) => Promise<UserBrief>;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
};

export const AuthContext = createContext<AuthContextValue | null>(null);
