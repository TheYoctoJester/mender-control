import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { createElement } from "react";
import {
  useGetUser,
  useResetUserPassword,
  useUpdateUser,
} from "./users";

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

describe("user-edit hooks", () => {
  let fetchSpy: FetchMock;

  beforeEach(() => {
    fetchSpy = vi.fn() as FetchMock;
    vi.stubGlobal("fetch", fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("useGetUser fetches /api/v1/users/{id}", async () => {
    fetchSpy.mockResolvedValue(
      jsonResponse({
        id: "u1",
        email: "alice@example.com",
        display_name: "Alice",
        role: "regular",
        status: "active",
        created_at: "2026-01-01T00:00:00Z",
      }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useGetUser("u1"), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/users/u1");
  });

  it("useGetUser stays disabled without an id", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderHook(() => useGetUser(undefined), { wrapper: wrapper(client) });
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("useUpdateUser PATCHes the right URL and body", async () => {
    fetchSpy.mockResolvedValue(
      jsonResponse({
        id: "u1",
        email: "alice@example.com",
        display_name: "Alice 2",
        role: "regular",
        status: "active",
        created_at: "2026-01-01T00:00:00Z",
      }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useUpdateUser(), { wrapper: wrapper(client) });

    await result.current.mutateAsync({
      id: "u1",
      body: { display_name: "Alice 2" },
    });

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/users/u1");
    expect(init?.method).toBe("PATCH");
    expect(JSON.parse(init?.body as string)).toEqual({ display_name: "Alice 2" });
  });

  it("useResetUserPassword POSTs to /api/v1/users/{id}/password", async () => {
    fetchSpy.mockResolvedValue(emptyResponse(204));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(() => useResetUserPassword(), {
      wrapper: wrapper(client),
    });

    await result.current.mutateAsync({
      id: "u1",
      body: { new_password: "012345678901" },
    });

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/users/u1/password");
    expect(init?.method).toBe("POST");
    expect(JSON.parse(init?.body as string)).toEqual({ new_password: "012345678901" });
  });
});
