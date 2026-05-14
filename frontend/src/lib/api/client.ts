// Thin fetch wrapper for the Mender Control API.
//
// Concerns owned here:
//   - Same-origin requests (the SPA is served by the API in production
//     and proxied to it in development). No baseURL prefixing beyond
//     "/api/v1".
//   - CSRF replay: the server sets a non-HttpOnly `mc_csrf` cookie on
//     login and refresh; for state-changing methods we read it and
//     send it back as `X-CSRF-Token`. Safe methods (GET, HEAD) skip it.
//   - 401 → emit a CustomEvent so the auth context can clear state and
//     redirect to /login.
//   - Errors are normalised to a typed ApiError with the status code
//     and the parsed { code, message } body when present.

// The Go API wraps every error in { error: { code, message, details? },
// request_id? }. We expose the inner ErrorBody to callers and keep the
// raw envelope around for debugging.
export type ApiErrorBody = {
  code?: string;
  message?: string;
  details?: Record<string, unknown>;
};

export type ApiErrorEnvelope = {
  error?: ApiErrorBody;
  request_id?: string;
};

export class ApiError extends Error {
  public readonly status: number;
  public readonly code?: string;
  public readonly body?: ApiErrorBody;
  public readonly envelope?: ApiErrorEnvelope;

  constructor(status: number, message: string, envelope?: ApiErrorEnvelope) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.envelope = envelope;
    this.body = envelope?.error;
    this.code = envelope?.error?.code;
  }
}

const SAFE_METHODS = new Set(["GET", "HEAD", "OPTIONS"]);

export function readCookie(name: string): string | null {
  // The cookie API in document.cookie returns a flat string; split and
  // find the first matching name. The SPA only ever inspects mc_csrf;
  // mc_session is HttpOnly and never visible here.
  const target = name + "=";
  for (const part of document.cookie.split(";")) {
    const trimmed = part.trim();
    if (trimmed.startsWith(target)) {
      return decodeURIComponent(trimmed.slice(target.length));
    }
  }
  return null;
}

export type ApiRequestOptions = {
  method?: string;
  body?: unknown;
  signal?: AbortSignal;
  query?: Record<string, string | number | boolean | undefined>;
};

export async function apiRequest<T>(path: string, opts: ApiRequestOptions = {}): Promise<T> {
  const method = (opts.method ?? "GET").toUpperCase();
  const headers: Record<string, string> = {
    Accept: "application/json",
  };
  let body: BodyInit | undefined;
  if (opts.body !== undefined) {
    headers["Content-Type"] = "application/json";
    body = JSON.stringify(opts.body);
  }
  if (!SAFE_METHODS.has(method)) {
    const csrf = readCookie("mc_csrf");
    if (csrf) {
      headers["X-CSRF-Token"] = csrf;
    }
  }

  const url = buildUrl(path, opts.query);
  const res = await fetch(url, {
    method,
    headers,
    body,
    credentials: "same-origin",
    signal: opts.signal,
  });

  if (res.status === 401 && path !== "/api/v1/auth/login") {
    // Tell the AuthProvider to clear its cached user. Pages decide
    // whether to redirect; the AuthProvider handles the navigation.
    window.dispatchEvent(new CustomEvent("mc:unauthorized"));
  }

  if (res.status === 204) {
    return undefined as T;
  }

  const contentType = res.headers.get("Content-Type") ?? "";
  const text = await res.text();
  let parsed: unknown = undefined;
  if (text && contentType.includes("application/json")) {
    try {
      parsed = JSON.parse(text);
    } catch {
      // Fall through; the raw text is below.
    }
  }

  if (!res.ok) {
    const env = (parsed as ApiErrorEnvelope | undefined) ?? undefined;
    const message = env?.error?.message ?? text ?? res.statusText;
    throw new ApiError(res.status, message, env);
  }

  return parsed as T;
}

// apiUpload sends a single file as multipart/form-data under the
// field name "file". Used by the image upload endpoints, which the
// general apiRequest can't model because it JSON-encodes bodies.
// Mirrors apiRequest's CSRF and error handling.
export async function apiUpload<T>(path: string, file: File, method: string = "PUT"): Promise<T> {
  const headers: Record<string, string> = {
    Accept: "application/json",
  };
  const csrf = readCookie("mc_csrf");
  if (csrf) {
    headers["X-CSRF-Token"] = csrf;
  }
  const form = new FormData();
  form.append("file", file);

  const res = await fetch(path, {
    method,
    headers,
    body: form,
    credentials: "same-origin",
  });

  if (res.status === 401) {
    window.dispatchEvent(new CustomEvent("mc:unauthorized"));
  }
  if (res.status === 204) {
    return undefined as T;
  }

  const contentType = res.headers.get("Content-Type") ?? "";
  const text = await res.text();
  let parsed: unknown = undefined;
  if (text && contentType.includes("application/json")) {
    try {
      parsed = JSON.parse(text);
    } catch {
      // fall through
    }
  }
  if (!res.ok) {
    const env = (parsed as ApiErrorEnvelope | undefined) ?? undefined;
    const message = env?.error?.message ?? text ?? res.statusText;
    throw new ApiError(res.status, message, env);
  }
  return parsed as T;
}

function buildUrl(path: string, query?: ApiRequestOptions["query"]): string {
  if (!query) return path;
  const params = new URLSearchParams();
  for (const [k, v] of Object.entries(query)) {
    if (v === undefined || v === null || v === "") continue;
    params.set(k, String(v));
  }
  const qs = params.toString();
  return qs ? `${path}?${qs}` : path;
}
