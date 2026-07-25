import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AuthProvider } from "../lib/auth/provider";
import { Cap } from "../lib/auth/capabilities";
import { ConfirmProvider } from "../lib/ui/ConfirmDialog";
import { RolesCard } from "./OrganizationRolesCard";

const ORG = "11111111-1111-1111-1111-111111111111";

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

// meFetch routes /auth/me to a regular user with the given caps at ORG
// and /organizations/{id}/roles to one default + one custom role. Any
// other URL 404s so an unexpected call is visible.
function meFetch(caps: string[]) {
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = typeof input === "string" ? input : input.toString();
    if (url.includes("/auth/me")) {
      return jsonResponse({
        id: "u1",
        email: "u@example.com",
        display_name: "U",
        role: "regular",
        admin_organization_ids: [],
        effective_access: { [ORG]: caps },
      });
    }
    if (url.includes(`/organizations/${ORG}/roles`)) {
      return jsonResponse({
        items: [
          { id: "r-default", key: "operator", name: "Operator", description: "", is_default: true, capabilities: [Cap.DeviceRead] },
          { id: "r-custom", key: "deployer", name: "Deployer", description: "", is_default: false, capabilities: [Cap.DeviceDeploy] },
        ],
      });
    }
    return jsonResponse({ message: "unexpected" }, 404);
  });
}

function renderCard() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <AuthProvider>
        <ConfirmProvider>
          <RolesCard orgID={ORG} />
        </ConfirmProvider>
      </AuthProvider>
    </QueryClientProvider>,
  );
}

describe("RolesCard capability gating", () => {
  beforeEach(() => {
    document.cookie = "mc_csrf=test-csrf";
  });
  afterEach(() => vi.unstubAllGlobals());

  it("role:read without role:manage renders roles read-only", async () => {
    vi.stubGlobal("fetch", meFetch([Cap.RoleRead]));
    renderCard();
    // The custom role row loads...
    expect(await screen.findByText("Deployer")).toBeInTheDocument();
    // ...but no authoring controls are offered.
    expect(screen.queryByRole("button", { name: "New role" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Edit" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Remove" })).not.toBeInTheDocument();
    // The custom row shows the read-only marker instead of Edit/Remove.
    expect(screen.getAllByText("read-only").length).toBeGreaterThan(0);
  });

  it("role:manage unlocks New role and per-row Edit/Remove", async () => {
    vi.stubGlobal("fetch", meFetch([Cap.RoleRead, Cap.RoleManage]));
    renderCard();
    expect(await screen.findByText("Deployer")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "New role" })).toBeInTheDocument(),
    );
    // The custom (non-default) role is editable; the default one stays read-only.
    expect(screen.getByRole("button", { name: "Edit" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove" })).toBeInTheDocument();
    expect(screen.getByText("read-only")).toBeInTheDocument(); // the default role row
  });
});
