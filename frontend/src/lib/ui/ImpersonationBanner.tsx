import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useAuth } from "../auth/hooks";
import { roleHome } from "../auth/routes";
import { Button } from "./Button";

// ImpersonationBanner sits at the top of every shell when the
// session is currently impersonating. The same component is
// imported by AppShell (rare — admin won't normally see it
// since impersonation strips admin role) and EndUserShell (the
// usual case once the admin started impersonating).
export function ImpersonationBanner() {
  const { user, impersonator, stopImpersonating } = useAuth();
  const navigate = useNavigate();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!impersonator || !user) return null;

  async function onStop() {
    setBusy(true);
    setError(null);
    try {
      const back = await stopImpersonating();
      navigate(roleHome(back.role), { replace: true });
    } catch (err) {
      setError((err as Error).message ?? "Could not stop impersonating.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="border-b border-amber-300 bg-amber-100 px-4 py-2 text-xs text-amber-900 dark:border-amber-700 dark:bg-amber-900 dark:text-amber-100">
      <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3">
        <div>
          {/* The handler refuses to impersonate platform admins, so
              user.role here is always "regular". The previous
              two-armed conditional carried a dead branch. */}
          You're impersonating <strong>{user.email}</strong>; signed in as{" "}
          <strong>{impersonator.email}</strong>.
        </div>
        <div className="flex items-center gap-2">
          {error ? <span className="text-red-700 dark:text-red-300">{error}</span> : null}
          <Button size="sm" variant="secondary" onClick={onStop} disabled={busy}>
            {busy ? "Stopping…" : "Stop impersonating"}
          </Button>
        </div>
      </div>
    </div>
  );
}
