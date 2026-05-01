import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { createElement } from "react";
import { menderReleaseKeys, useListMenderReleases } from "./menderReleases";

type FetchMock = ReturnType<typeof vi.fn> & typeof fetch;

function jsonResponse(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return createElement(QueryClientProvider, { client }, children);
  };
}

describe("useListMenderReleases", () => {
  let fetchSpy: FetchMock;

  beforeEach(() => {
    fetchSpy = vi.fn() as FetchMock;
    vi.stubGlobal("fetch", fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("hits /api/v1/mender-releases with the q param", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ items: [] }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(
      () => useListMenderReleases({ q: "widget", page_size: 50 }),
      { wrapper: wrapper(client) },
    );
    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/mender-releases?q=widget&page_size=50");
  });

  it("uses the mender-releases key prefix so manual sync invalidations apply", () => {
    expect(menderReleaseKeys.all).toEqual(["mender-releases"]);
    expect(menderReleaseKeys.list({ page_size: 5 }).slice(0, 1)).toEqual(["mender-releases"]);
  });
});
