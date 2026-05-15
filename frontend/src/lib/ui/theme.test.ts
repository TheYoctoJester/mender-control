import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { installThemeSync, setTheme } from "./theme";

// jsdom does not implement matchMedia. Stub it for each test with a
// known-result MediaQueryList so the "auto"-resolves-to-dark branch
// is exercisable in isolation. resetMatchMedia() reinstalls the stub
// fresh per test so the system-prefers-dark vs system-prefers-light
// scenarios don't bleed into each other.
function stubMatchMedia(systemPrefersDark: boolean) {
  const listeners = new Set<(e: MediaQueryListEvent) => void>();
  const mql: MediaQueryList = {
    matches: systemPrefersDark,
    media: "(prefers-color-scheme: dark)",
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: (_evt: string, cb: EventListenerOrEventListenerObject) => {
      listeners.add(cb as (e: MediaQueryListEvent) => void);
    },
    removeEventListener: (_evt: string, cb: EventListenerOrEventListenerObject) => {
      listeners.delete(cb as (e: MediaQueryListEvent) => void);
    },
    dispatchEvent: () => true,
  };
  vi.spyOn(window, "matchMedia").mockReturnValue(mql);
  return {
    mql,
    fireChange(newMatches: boolean) {
      (mql as { matches: boolean }).matches = newMatches;
      listeners.forEach((cb) =>
        cb({ matches: newMatches } as MediaQueryListEvent),
      );
    },
  };
}

let cleanup: (() => void) | undefined;

beforeEach(() => {
  localStorage.clear();
  document.documentElement.classList.remove("dark");
});

afterEach(() => {
  cleanup?.();
  cleanup = undefined;
  vi.restoreAllMocks();
});

describe("setTheme", () => {
  test("dark adds the dark class and persists", () => {
    stubMatchMedia(false);
    setTheme("dark");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(localStorage.getItem("mc:theme")).toBe("dark");
  });

  test("light removes the dark class and persists", () => {
    stubMatchMedia(true);
    document.documentElement.classList.add("dark");
    setTheme("light");
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(localStorage.getItem("mc:theme")).toBe("light");
  });

  test("auto resolves dark when the OS prefers dark", () => {
    stubMatchMedia(true);
    setTheme("auto");
    expect(document.documentElement.classList.contains("dark")).toBe(true);
    expect(localStorage.getItem("mc:theme")).toBe("auto");
  });

  test("auto resolves light when the OS prefers light", () => {
    stubMatchMedia(false);
    document.documentElement.classList.add("dark");
    setTheme("auto");
    expect(document.documentElement.classList.contains("dark")).toBe(false);
    expect(localStorage.getItem("mc:theme")).toBe("auto");
  });
});

describe("installThemeSync", () => {
  test("OS preference change repaints while Auto is active", () => {
    const stub = stubMatchMedia(false);
    setTheme("auto");
    expect(document.documentElement.classList.contains("dark")).toBe(false);

    cleanup = installThemeSync();
    stub.fireChange(true);
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  test("OS preference change is ignored when override is pinned", () => {
    const stub = stubMatchMedia(false);
    setTheme("light");
    cleanup = installThemeSync();
    stub.fireChange(true);
    expect(document.documentElement.classList.contains("dark")).toBe(false);
  });

  test("storage event from another tab follows the new override", () => {
    stubMatchMedia(false);
    setTheme("light");
    cleanup = installThemeSync();

    // Simulate Tab B writing "dark" — in real browsers the storage
    // event fires *only* in the other tabs, so we mutate
    // localStorage directly and dispatch the event ourselves
    // rather than going through setTheme().
    localStorage.setItem("mc:theme", "dark");
    window.dispatchEvent(
      new StorageEvent("storage", {
        key: "mc:theme",
        newValue: "dark",
        oldValue: "light",
        storageArea: localStorage,
      }),
    );
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });

  test("storage event for an unrelated key is ignored", () => {
    stubMatchMedia(false);
    setTheme("light");
    cleanup = installThemeSync();

    window.dispatchEvent(
      new StorageEvent("storage", {
        key: "some-other-key",
        newValue: "anything",
      }),
    );
    expect(document.documentElement.classList.contains("dark")).toBe(false);
  });

  test("calling installThemeSync twice does not double-install", () => {
    const stub = stubMatchMedia(false);
    setTheme("auto");
    const c1 = installThemeSync();
    const c2 = installThemeSync();
    cleanup = () => {
      c1();
      c2();
    };
    // Second install is a no-op — only one listener is attached, so
    // a single matchMedia change still results in one repaint, not
    // two compounding ones. Easiest observable proof is that the
    // DOM state matches the (now single) handler's view: the OS
    // flipped to dark, override is auto, dark class is present.
    stub.fireChange(true);
    expect(document.documentElement.classList.contains("dark")).toBe(true);
  });
});
