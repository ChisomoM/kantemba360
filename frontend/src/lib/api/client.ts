import type { ApiEnvelope, Session } from "./types";

const API_URL = (import.meta.env.VITE_API_URL ?? "http://localhost:8080/api/v1").replace(/\/+$/, "");

const STORAGE_KEY = "kantemba360.session";

/** What we keep between page loads. */
export interface StoredSession {
  session: Session;
  shopSlug: string;
}

// The session lives in memory and localStorage. Phase 1 can move the refresh
// token to an httpOnly cookie; the API already rotates it on every use.
let current: StoredSession | null = load();
const listeners = new Set<(s: StoredSession | null) => void>();

function load(): StoredSession | null {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    return raw ? (JSON.parse(raw) as StoredSession) : null;
  } catch {
    return null;
  }
}

export function getStoredSession(): StoredSession | null {
  return current;
}

export function setStoredSession(next: StoredSession | null): void {
  current = next;
  if (next) localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  else localStorage.removeItem(STORAGE_KEY);
  listeners.forEach((fn) => fn(next));
}

/** Called when the session changes, including sign-out after a failed refresh. */
export function onSessionChange(fn: (s: StoredSession | null) => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export class ApiError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

interface RequestOptions {
  method?: "GET" | "POST" | "PUT" | "DELETE";
  body?: unknown;
  /** A multipart form (file uploads) sent instead of a JSON body. */
  form?: FormData;
  /** Shop link for routes that run before sign-in (login, forgot password). */
  tenant?: string;
  /** Send the access token. Default true. */
  auth?: boolean;
}

async function send(path: string, opts: RequestOptions, token?: string): Promise<Response> {
  const headers: Record<string, string> = { Accept: "application/json" };
  if (opts.body !== undefined && !opts.form) headers["Content-Type"] = "application/json";
  if (opts.tenant) headers["X-Tenant"] = opts.tenant;
  if (token) headers.Authorization = `Bearer ${token}`;
  return fetch(`${API_URL}/${path.replace(/^\/+/, "")}`, {
    method: opts.method ?? "GET",
    headers,
    body: opts.form ?? (opts.body === undefined ? undefined : JSON.stringify(opts.body)),
  });
}

async function parse<T>(res: Response): Promise<T> {
  let payload: Partial<ApiEnvelope<T>> & { error?: string } = {};
  try {
    payload = await res.json();
  } catch {
    // Empty or non-JSON body.
  }
  if (!res.ok) {
    throw new ApiError(res.status, payload.message || payload.error || `Request failed (${res.status})`);
  }
  return payload.data as T;
}

// One refresh at a time: parallel 401s wait for the same call, because the
// API rotates the refresh token and treats a second use as theft.
let refreshing: Promise<boolean> | null = null;

function refreshSession(): Promise<boolean> {
  if (!refreshing) {
    refreshing = (async () => {
      const stored = current;
      if (!stored) return false;
      try {
        const res = await send("auth/refresh", {
          method: "POST",
          body: { refresh_token: stored.session.refresh_token },
        });
        if (!res.ok) {
          setStoredSession(null);
          return false;
        }
        const session = await parse<Session>(res);
        setStoredSession({ ...stored, session });
        return true;
      } catch {
        return false;
      } finally {
        refreshing = null;
      }
    })();
  }
  return refreshing;
}

/** Calls the API and returns `data` from the response envelope. */
export async function api<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const useAuth = opts.auth ?? true;
  let res = await send(path, opts, useAuth ? current?.session.access_token : undefined);
  if (res.status === 401 && useAuth && current) {
    if (await refreshSession()) {
      res = await send(path, opts, current?.session.access_token);
    }
  }
  return parse<T>(res);
}
