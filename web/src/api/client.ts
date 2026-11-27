import { mockResponse } from "./mock";
import { useAuthStore } from "../store/auth";

const API_BASE = import.meta.env.VITE_API_BASE_URL ?? "";
const MOCKS_ENABLED = import.meta.env.DEV && import.meta.env.VITE_ENABLE_MOCKS === "true";

export class APIError extends Error {
  status: number;

  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

function redirectToLoginOnUnauthorized() {
  const { logout } = useAuthStore.getState();
  logout();

  if (window.location.pathname === "/login") return;

  const currentPath = `${window.location.pathname}${window.location.search}${window.location.hash}`;
  const loginURL = new URL("/login", window.location.origin);
  if (currentPath !== "/") {
    loginURL.searchParams.set("next", currentPath);
  }
  window.location.assign(loginURL.toString());
}

/** The session's own token.
 *
 *  The token lives in one place -- the auth store -- and every request reads it
 *  from there rather than being handed it. A caller that passed a token in
 *  could pass a stale one, and there were thirty-odd places that had to
 *  remember to. Read at call time, not at module load, so a sign-in that
 *  happens after the page loaded still sends the new token. */
export function sessionToken(): string | null {
  return useAuthStore.getState().token;
}

/** Fetches a path from the API, signed as whoever is signed in.
 *
 *  The session's token is used unless a token is passed here. Passing `null`
 *  says "no token at all", which is what an endpoint that answers to a
 *  different credential -- a shared report -- wants. */
export async function apiRequest<T>(path: string, init: RequestInit = {}, token?: string | null): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Content-Type", "application/json");
  const bearer = token === undefined ? sessionToken() : token;
  if (bearer) {
    headers.set("Authorization", `Bearer ${bearer}`);
  }
  try {
    const res = await fetch(`${API_BASE}${path}`, { ...init, headers });
    const json = await res.json().catch(() => ({}));
    if (!res.ok) {
      const message = json?.error?.message ?? `Request failed with ${res.status}`;
      if (res.status === 401) {
        redirectToLoginOnUnauthorized();
      }
      throw new APIError(res.status, message);
    }
    return json as T;
  } catch (error) {
    if (error instanceof APIError) throw error;
    // Only a network failure reaches the mock. An HTTP error is the server's
    // answer and is never papered over.
    if (MOCKS_ENABLED) {
      return mockResponse(path, init) as T;
    }
    throw error;
  }
}

export function withQuery(path: string, params: Record<string, string | number | undefined>) {
  const query = new URLSearchParams();
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== "") query.set(key, String(value));
  });
  const raw = query.toString();
  return raw ? `${path}?${raw}` : path;
}

/** The URL of an event stream.
 *
 *  An EventSource cannot carry an Authorization header, so the token goes in
 *  the query string instead -- which is why this is the one place that still
 *  takes a token explicitly. The server reads it from `access_token` and
 *  accepts either a session token or an MCP token there. */
export function streamURL(path: string, token?: string | null) {
  const url = new URL(`${API_BASE}${path}`, window.location.origin);
  const bearer = token ?? sessionToken();
  if (bearer) url.searchParams.set("access_token", bearer);
  return url.toString();
}
