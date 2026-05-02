import { useEffect, useState } from "react";

// useAutoDismiss returns a [value, set, clear] tuple that mirrors a
// regular useState<string | null>, with one twist: setting a non-null
// value schedules a setTimeout to null it out after `ttlMs` (default
// 4 seconds). The timer is cancelled on subsequent set/clear or on
// unmount, so rapid successive saves don't pile up timers.
//
// Used for the "Saved." / "Email updated." banners on edit forms;
// the banner used to stick forever, which left stale UI on the page
// well after the action completed.
export function useAutoDismiss(ttlMs = 4000) {
  const [value, setValue] = useState<string | null>(null);

  useEffect(() => {
    if (value === null) return;
    const t = window.setTimeout(() => setValue(null), ttlMs);
    return () => window.clearTimeout(t);
  }, [value, ttlMs]);

  return [value, setValue] as const;
}
