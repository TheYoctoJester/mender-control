import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { createElement } from "react";
import { useCreateRole, useDeleteRole, useOrganizationRoles } from "./roles";

type FetchMock = ReturnType<typeof vi.fn> & typeof fetch;

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}
function emptyResponse(status = 204) {
  return new Response(null, { status });
}
function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client }, children);
  };
}

describe("role hooks", () => {
  let fetchSpy: FetchMock;
  beforeEach(() => {
    document.cookie = "mc_csrf=t";
    fetchSpy = vi.fn() as FetchMock;
    vi.stubGlobal("fetch", fetchSpy);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("useOrganizationRoles fetches the org's roles", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ items: [] }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useOrganizationRoles("org1"), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(fetchSpy.mock.calls[0][0]).toBe("/api/v1/organizations/org1/roles");
  });

  it("useOrganizationRoles stays disabled without an org id", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderHook(() => useOrganizationRoles(undefined), { wrapper: wrapper(client) });
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("useCreateRole POSTs key/name/capabilities", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ id: "r1" }, 201));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useCreateRole(), { wrapper: wrapper(client) });
    await result.current.mutateAsync({
      orgID: "org1",
      body: { key: "deployer", name: "Deployer", description: "", capabilities: ["device:deploy"] },
    });
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/organizations/org1/roles");
    expect(init?.method).toBe("POST");
    expect(JSON.parse(init?.body as string)).toEqual({
      key: "deployer",
      name: "Deployer",
      description: "",
      capabilities: ["device:deploy"],
    });
  });

  it("useDeleteRole DELETEs the role", async () => {
    fetchSpy.mockResolvedValue(emptyResponse(204));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useDeleteRole(), { wrapper: wrapper(client) });
    await result.current.mutateAsync({ orgID: "org1", roleID: "r1" });
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/organizations/org1/roles/r1");
    expect(init?.method).toBe("DELETE");
  });
});
