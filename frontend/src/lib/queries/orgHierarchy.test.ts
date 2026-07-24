import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { createElement } from "react";
import {
  useAddOrgParent,
  useCreateSubOrg,
  useOrgChildren,
  useRemoveOrgParent,
} from "./orgHierarchy";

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

describe("org hierarchy hooks", () => {
  let fetchSpy: FetchMock;
  beforeEach(() => {
    document.cookie = "mc_csrf=t";
    fetchSpy = vi.fn() as FetchMock;
    vi.stubGlobal("fetch", fetchSpy);
  });
  afterEach(() => vi.unstubAllGlobals());

  it("useOrgChildren fetches the children endpoint", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ items: [] }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useOrgChildren("org1"), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    expect(fetchSpy.mock.calls[0][0]).toBe("/api/v1/organizations/org1/children");
  });

  it("useCreateSubOrg POSTs to the suborgs endpoint", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ id: "c1" }, 201));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useCreateSubOrg(), { wrapper: wrapper(client) });
    await result.current.mutateAsync({ parentID: "org1", body: { name: "Child" } });
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/organizations/org1/suborgs");
    expect(init?.method).toBe("POST");
  });

  it("useAddOrgParent POSTs parent_id", async () => {
    fetchSpy.mockResolvedValue(emptyResponse(204));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useAddOrgParent(), { wrapper: wrapper(client) });
    await result.current.mutateAsync({ orgID: "child", body: { parent_id: "p1" } });
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/organizations/child/parents");
    expect(init?.method).toBe("POST");
    expect(JSON.parse(init?.body as string)).toEqual({ parent_id: "p1" });
  });

  it("useRemoveOrgParent DELETEs the edge", async () => {
    fetchSpy.mockResolvedValue(emptyResponse(204));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useRemoveOrgParent(), { wrapper: wrapper(client) });
    await result.current.mutateAsync({ orgID: "child", parentID: "p1" });
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/organizations/child/parents/p1");
    expect(init?.method).toBe("DELETE");
  });
});
