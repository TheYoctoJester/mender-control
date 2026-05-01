import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ApiError, apiRequest, readCookie } from "./client";

type FetchMock = ReturnType<typeof vi.fn> & typeof fetch;

function jsonResponse(status: number, body: unknown, headers: Record<string, string> = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  });
}

describe("readCookie", () => {
  beforeEach(() => {
    document.cookie = "mc_csrf=abc%3D1234; path=/";
  });
  afterEach(() => {
    document.cookie = "mc_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/";
  });

  it("returns the decoded cookie value", () => {
    expect(readCookie("mc_csrf")).toBe("abc=1234");
  });

  it("returns null when missing", () => {
    expect(readCookie("nope")).toBeNull();
  });
});

describe("apiRequest", () => {
  let fetchSpy: FetchMock;

  beforeEach(() => {
    fetchSpy = vi.fn() as FetchMock;
    vi.stubGlobal("fetch", fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    document.cookie = "mc_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/";
  });

  it("includes credentials and Accept on every request", async () => {
    fetchSpy.mockResolvedValue(jsonResponse(200, { ok: true }));
    await apiRequest("/api/v1/auth/me");

    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const [, init] = fetchSpy.mock.calls[0];
    expect(init.credentials).toBe("same-origin");
    expect((init.headers as Record<string, string>).Accept).toBe("application/json");
  });

  it("does not attach X-CSRF-Token on safe methods", async () => {
    document.cookie = "mc_csrf=tok123; path=/";
    fetchSpy.mockResolvedValue(jsonResponse(200, { ok: true }));
    await apiRequest("/api/v1/users", { method: "GET" });

    const [, init] = fetchSpy.mock.calls[0];
    expect((init.headers as Record<string, string>)["X-CSRF-Token"]).toBeUndefined();
  });

  it("attaches X-CSRF-Token from the mc_csrf cookie on state-changing methods", async () => {
    document.cookie = "mc_csrf=tok123; path=/";
    fetchSpy.mockResolvedValue(jsonResponse(200, { ok: true }));
    await apiRequest("/api/v1/users", { method: "POST", body: { foo: "bar" } });

    const [, init] = fetchSpy.mock.calls[0];
    const headers = init.headers as Record<string, string>;
    expect(headers["X-CSRF-Token"]).toBe("tok123");
    expect(headers["Content-Type"]).toBe("application/json");
    expect(init.body).toBe(JSON.stringify({ foo: "bar" }));
  });

  it("throws ApiError on non-2xx and dispatches mc:unauthorized on 401", async () => {
    const handler = vi.fn();
    window.addEventListener("mc:unauthorized", handler);

    fetchSpy.mockResolvedValue(
      jsonResponse(401, { error: { code: "unauthenticated", message: "no session" } }),
    );

    await expect(apiRequest("/api/v1/auth/me")).rejects.toMatchObject({
      name: "ApiError",
      status: 401,
    });
    expect(handler).toHaveBeenCalledOnce();

    window.removeEventListener("mc:unauthorized", handler);
  });

  it("does NOT dispatch mc:unauthorized when /auth/login itself returns 401", async () => {
    const handler = vi.fn();
    window.addEventListener("mc:unauthorized", handler);

    fetchSpy.mockResolvedValue(
      jsonResponse(401, { error: { code: "invalid_credentials", message: "bad creds" } }),
    );

    await expect(
      apiRequest("/api/v1/auth/login", { method: "POST", body: { email: "x", password: "y" } }),
    ).rejects.toBeInstanceOf(ApiError);
    expect(handler).not.toHaveBeenCalled();

    window.removeEventListener("mc:unauthorized", handler);
  });

  it("returns undefined for 204 responses", async () => {
    fetchSpy.mockResolvedValue(new Response(null, { status: 204 }));
    const out = await apiRequest("/api/v1/auth/logout", { method: "POST" });
    expect(out).toBeUndefined();
  });

  it("encodes query params and skips empty values", async () => {
    fetchSpy.mockResolvedValue(jsonResponse(200, { items: [] }));
    await apiRequest("/api/v1/users", { query: { q: "alice", role: "", page_size: 10 } });

    const [url] = fetchSpy.mock.calls[0];
    expect(url).toBe("/api/v1/users?q=alice&page_size=10");
  });
});
