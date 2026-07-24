import { createContext, useContext } from "react";

// CurrentOrg holds the org the admin has focused via the header org
// switcher. null means "all organizations" (no org narrowing). It is a
// UX scope hint only — the backend still enforces what the caller may
// see; a narrowed org outside the caller's scope is rejected there.
export type CurrentOrgValue = {
  currentOrgID: string | null;
  setCurrentOrgID: (id: string | null) => void;
};

export const CurrentOrgContext = createContext<CurrentOrgValue | null>(null);

export function useCurrentOrg(): CurrentOrgValue {
  const ctx = useContext(CurrentOrgContext);
  if (!ctx) {
    throw new Error("useCurrentOrg must be used within a CurrentOrgProvider");
  }
  return ctx;
}
