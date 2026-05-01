import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { createElement } from "react";
import { useListMyDevices, myDeviceKeys } from "./myDevices";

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

describe("useListMyDevices", () => {
  let fetchSpy: FetchMock;

  beforeEach(() => {
    fetchSpy = vi.fn() as FetchMock;
    vi.stubGlobal("fetch", fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("hits /api/v1/me/devices, not /api/v1/devices", async () => {
    fetchSpy.mockResolvedValue(jsonResponse({ items: [] }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useListMyDevices({ page_size: 10 }), {
      wrapper: wrapper(client),
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/me/devices?page_size=10");
  });

  it("uses the meDevicesKey prefix so ownership invalidations apply", () => {
    expect(myDeviceKeys.all).toEqual(["me", "devices"]);
    expect(myDeviceKeys.list({ page_size: 5 }).slice(0, 2)).toEqual(["me", "devices"]);
  });
});
