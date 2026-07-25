import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { createElement } from "react";
import {
  useAcceptInvitation,
  useCreateInvitation,
  useOrganizationInvitations,
  useRevokeInvitation,
} from "./invitations";

type FetchMock = ReturnType<typeof vi.fn> & typeof fetch;

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}
function emptyResponse(status = 204) {
  return new Response(null, { status });
}
function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client }, children);
  };
}

describe("invitation hooks", () => {
  let fetchSpy: FetchMock;
  beforeEach(() => {
    document.cookie = "mc_csrf=t";
    fetchSpy = vi.fn() as FetchMock;
    vi.stubGlobal("fetch", fetchSpy);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("useOrganizationInvitations fetches the list", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ items: [] }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useOrganizationInvitations("org1"), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(fetchSpy.mock.calls[0][0]).toBe("/api/v1/organizations/org1/invitations");
  });

  it("useCreateInvitation POSTs email + role_id", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ id: "i1", token: "tok" }, 201));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useCreateInvitation(), { wrapper: wrapper(client) });
    const inv = await result.current.mutateAsync({ orgID: "org1", body: { email: "a@b.co", role_id: "role-op" } });
    expect(inv.token).toBe("tok");
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/organizations/org1/invitations");
    expect(init?.method).toBe("POST");
    expect(JSON.parse(init?.body as string)).toEqual({ email: "a@b.co", role_id: "role-op" });
  });

  it("useRevokeInvitation DELETEs by id", async () => {
    fetchSpy.mockResolvedValue(emptyResponse(204));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useRevokeInvitation(), { wrapper: wrapper(client) });
    await result.current.mutateAsync({ orgID: "org1", inviteID: "i1" });
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/organizations/org1/invitations/i1");
    expect(init?.method).toBe("DELETE");
  });

  it("useAcceptInvitation POSTs to the public token endpoint", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ organization_id: "o", organization_name: "Acme", account_created: false }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useAcceptInvitation(), { wrapper: wrapper(client) });
    await result.current.mutateAsync({ token: "tok", body: {} });
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/invitations/tok/accept");
    expect(init?.method).toBe("POST");
  });
});
