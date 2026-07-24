import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { CurrentOrgProvider } from "./CurrentOrgProvider";
import { useCurrentOrg } from "./context";

function wrapper({ children }: { children: ReactNode }) {
  return <CurrentOrgProvider>{children}</CurrentOrgProvider>;
}

describe("CurrentOrgProvider", () => {
  beforeEach(() => window.localStorage.clear());
  afterEach(() => window.localStorage.clear());

  it("defaults to null (all organizations)", () => {
    const { result } = renderHook(() => useCurrentOrg(), { wrapper });
    expect(result.current.currentOrgID).toBeNull();
  });

  it("sets and persists the selected org, and clears it", () => {
    const { result } = renderHook(() => useCurrentOrg(), { wrapper });
    act(() => result.current.setCurrentOrgID("org-123"));
    expect(result.current.currentOrgID).toBe("org-123");
    expect(window.localStorage.getItem("mc.currentOrg")).toBe("org-123");
    act(() => result.current.setCurrentOrgID(null));
    expect(result.current.currentOrgID).toBeNull();
    expect(window.localStorage.getItem("mc.currentOrg")).toBeNull();
  });

  it("restores a persisted selection on mount", () => {
    window.localStorage.setItem("mc.currentOrg", "org-persisted");
    const { result } = renderHook(() => useCurrentOrg(), { wrapper });
    expect(result.current.currentOrgID).toBe("org-persisted");
  });
});
