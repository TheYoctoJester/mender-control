import { useSyncExternalStore } from "react";

// Tri-state theme override. "auto" follows the OS via
// prefers-color-scheme; "light" / "dark" pin it explicitly. The
// resolved mode (which one is *actually* applied right now) is
// reported separately so menus can show the system's pick under
// the "Auto" label.
export type Theme = "light" | "dark" | "auto";
export type ResolvedTheme = "light" | "dark";

const STORAGE_KEY = "mc:theme";

const subscribers = new Set<() => void>();

function readStored(): Theme {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw === "light" || raw === "dark" || raw === "auto") return raw;
  } catch {
    // localStorage can throw in private windows; fall through.
  }
  return "auto";
}

function systemPrefersDark(): boolean {
  return (
    typeof window !== "undefined" &&
    window.matchMedia("(prefers-color-scheme: dark)").matches
  );
}

function resolve(t: Theme): ResolvedTheme {
  if (t === "auto") return systemPrefersDark() ? "dark" : "light";
  return t;
}

function applyDOM(resolved: ResolvedTheme) {
  if (typeof document === "undefined") return;
  document.documentElement.classList.toggle("dark", resolved === "dark");
}

export function setTheme(t: Theme) {
  try {
    localStorage.setItem(STORAGE_KEY, t);
  } catch {
    // Ignored; the override won't persist across reloads but the
    // current session still flips correctly.
  }
  applyDOM(resolve(t));
  subscribers.forEach((fn) => fn());
}

function subscribe(cb: () => void): () => void {
  subscribers.add(cb);
  return () => {
    subscribers.delete(cb);
  };
}

// React 18 SSR snapshot — never used (this app has no SSR) but the
// hook contract requires it.
const ssrSnapshot: Theme = "auto";

export function useTheme(): { theme: Theme; resolved: ResolvedTheme } {
  const theme = useSyncExternalStore(subscribe, readStored, () => ssrSnapshot);
  return { theme, resolved: resolve(theme) };
}

// installThemeSync wires up the listeners that keep the SPA's
// theme in sync with the world while it's running:
//
//   - matchMedia change → repaint when the OS preference flips
//     under an "Auto" override.
//   - storage event → another tab wrote to mc:theme, follow it.
//
// Idempotent — calling it twice is harmless. Invoked once from App.
let installed = false;
export function installThemeSync(): () => void {
  if (installed || typeof window === "undefined") return () => {};
  installed = true;

  const mq = window.matchMedia("(prefers-color-scheme: dark)");
  const onMediaChange = () => {
    if (readStored() === "auto") {
      applyDOM(resolve("auto"));
      subscribers.forEach((fn) => fn());
    }
  };
  mq.addEventListener("change", onMediaChange);

  const onStorage = (e: StorageEvent) => {
    // The `storage` event only fires in *other* tabs, so this is
    // strictly the cross-tab path; the originating tab already
    // re-rendered via setTheme().
    if (e.key !== STORAGE_KEY) return;
    applyDOM(resolve(readStored()));
    subscribers.forEach((fn) => fn());
  };
  window.addEventListener("storage", onStorage);

  // Reconcile the DOM once on install: the inline bootstrap in
  // index.html runs before any storage write, so if the user
  // overrode "auto" with "light" in a previous session and the
  // bootstrap already applied it, this is a no-op. But if a
  // different tab updated the preference, this brings us in sync.
  applyDOM(resolve(readStored()));
  return () => {
    mq.removeEventListener("change", onMediaChange);
    window.removeEventListener("storage", onStorage);
    installed = false;
  };
}
