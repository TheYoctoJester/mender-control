import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { AuthProvider } from "./provider";
import { useAuth } from "./hooks";
import { Cap } from "./capabilities";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function wrapper({ children }: { children: ReactNode }) {
  return <AuthProvider>{children}</AuthProvider>;
}

describe("AuthProvider capability derivation", () => {
  beforeEach(() => {
    document.cookie = "mc_csrf=test-csrf";
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("derives adminOrganizationIDs and can() from effective_access", async () => {
    const orgAdmin = "11111111-1111-1111-1111-111111111111";
    const orgViewer = "22222222-2222-2222-2222-222222222222";
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse({
          id: "u1",
          email: "u@example.com",
          display_name: "U",
          role: "regular",
          admin_organization_ids: [],
          effective_access: {
            [orgAdmin]: [Cap.OrgRead, Cap.MemberAdd, Cap.DeviceDeploy],
            [orgViewer]: [Cap.OrgRead, Cap.DeviceRead],
          },
        }),
      ),
    );

    const { result } = renderHook(() => useAuth(), { wrapper });
    await waitFor(() => expect(result.current.status).toBe("authenticated"));

    // Only the org granting member:add counts as an admin org.
    expect(result.current.adminOrganizationIDs).toEqual([orgAdmin]);
    // can() is org-scoped and cascades from effective_access.
    expect(result.current.can(Cap.MemberAdd, orgAdmin)).toBe(true);
    expect(result.current.can(Cap.MemberAdd, orgViewer)).toBe(false);
    expect(result.current.can(Cap.DeviceRead, orgViewer)).toBe(true);
    // Without an org, can() means "in any reachable org".
    expect(result.current.can(Cap.DeviceDeploy)).toBe(true);
    expect(result.current.can(Cap.OrgDelete)).toBe(false);
    expect(result.current.orgsWithCapability(Cap.OrgRead).sort()).toEqual(
      [orgAdmin, orgViewer].sort(),
    );
  });

  it("treats platform admins as able to do anything", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(async () =>
        jsonResponse({
          id: "admin",
          email: "admin@example.com",
          display_name: "Admin",
          role: "platform_admin",
          admin_organization_ids: [],
          effective_access: {},
        }),
      ),
    );
    const { result } = renderHook(() => useAuth(), { wrapper });
    await waitFor(() => expect(result.current.status).toBe("authenticated"));
    expect(result.current.can(Cap.OrgDelete, "anything")).toBe(true);
    expect(result.current.can(Cap.MemberAdd)).toBe(true);
  });
});
