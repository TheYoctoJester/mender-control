import { useCallback, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { CurrentOrgContext } from "./context";

const STORAGE_KEY = "mc.currentOrg";

function readStored(): string | null {
  try {
    return window.localStorage.getItem(STORAGE_KEY);
  } catch {
    return null;
  }
}

// CurrentOrgProvider persists the header org switcher's selection
// across reloads. It holds only an id; the switcher resolves names and
// validates the id against the caller's accessible orgs.
export function CurrentOrgProvider({ children }: { children: ReactNode }) {
  const [currentOrgID, setState] = useState<string | null>(readStored);

  const setCurrentOrgID = useCallback((id: string | null) => {
    setState(id);
    try {
      if (id) window.localStorage.setItem(STORAGE_KEY, id);
      else window.localStorage.removeItem(STORAGE_KEY);
    } catch {
      // localStorage unavailable (private mode) — keep in-memory only.
    }
  }, []);

  const value = useMemo(() => ({ currentOrgID, setCurrentOrgID }), [currentOrgID, setCurrentOrgID]);
  return <CurrentOrgContext.Provider value={value}>{children}</CurrentOrgContext.Provider>;
}
