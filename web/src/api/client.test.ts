import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { APIError, apiRequest } from "./client";
import { useAuthStore } from "../store/auth";

/** A window, as far as the client is concerned.
 *
 *  The client only ever touches `window.location` -- the path, the query,
 *  the hash, the origin, and `assign` for the redirect. It never reaches for
 *  a document, an element or an event. So the whole browser is replaced by
 *  one plain object, and the tests run in Node without a DOM at all.
 *
 *  `assign` is a spy rather than a real navigation: the client is not being
 *  asked to navigate a browser, it is being asked to *decide where to go*,
 *  and the decision is the thing worth locking down. */
interface StubLocation {
  pathname: string;
  search: string;
  hash: string;
  origin: string;
  assign: ReturnType<typeof vi.fn>;
}

/** Replaces the window with one at the given place, and returns its
 *  location so a test can see where the client decided to send the user. */
function stubWindow(pathname = "/dashboard", search = "", hash = "") {
  const location: StubLocation = {
    pathname,
    search,
    hash,
    origin: "http://localhost:5173",
    assign: vi.fn()
  };
  vi.stubGlobal("window", { location });
  return location;
}

/** A fetch that answers with the given status and body. */
function stubFetch(status: number, body: unknown) {
  const fetchMock = vi.fn(async () => ({
    ok: status >= 200 && status < 300,
    status,
    json: async () => body
  }));
  vi.stubGlobal("fetch", fetchMock);
  return fetchMock;
}

/** The localStorage the auth store persists into is installed by the setup
 *  file, before the store is imported -- see src/test/setup.ts. */

beforeEach(() => {
  stubWindow();
  useAuthStore.setState({ token: null, user: null });
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("apiRequest", () => {
  it("returns the parsed body when the request succeeds", async () => {
    stubFetch(200, { id: 7, name: "board" });

    const result = await apiRequest<{ id: number; name: string }>("/api/v1/boards/7");

    expect(result).toEqual({ id: 7, name: "board" });
  });

  it("throws an APIError carrying the message the server sent", async () => {
    stubFetch(422, { error: { message: "title must not be empty" } });

    const thrown = await apiRequest("/api/v1/boards").catch((e: unknown) => e);

    expect(thrown).toBeInstanceOf(APIError);
    expect((thrown as APIError).message).toBe("title must not be empty");
    expect((thrown as APIError).status).toBe(422);
  });

  it("falls back to a message of its own when the server sent none", async () => {
    // The server's error envelope carries the message. When there is no
    // envelope, the caller still gets something better than "undefined".
    stubFetch(500, {});

    const thrown = await apiRequest("/api/v1/boards").catch((e: unknown) => e);

    expect(thrown).toBeInstanceOf(APIError);
    expect((thrown as APIError).message).toBe("Request failed with 500");
    expect((thrown as APIError).status).toBe(500);
  });

  it("throws an APIError when the body is not JSON at all", async () => {
    const fetchMock = vi.fn(async () => ({
      ok: false,
      status: 502,
      json: async () => {
        throw new Error("not json");
      }
    }));
    vi.stubGlobal("fetch", fetchMock);

    const thrown = await apiRequest("/api/v1/boards").catch((e: unknown) => e);

    expect(thrown).toBeInstanceOf(APIError);
    expect((thrown as APIError).status).toBe(502);
  });

  it("lets a network error through untouched", async () => {
    // A request that never reached the server is not an API error: there is
    // no status and no server message. Swallowing it and dressing it up as
    // one would tell the caller the server said something it never said.
    const networkError = new TypeError("Failed to fetch");
    const fetchMock = vi.fn(async () => {
      throw networkError;
    });
    vi.stubGlobal("fetch", fetchMock);

    const thrown = await apiRequest("/api/v1/boards").catch((e: unknown) => e);

    expect(thrown).toBe(networkError);
    expect(thrown).not.toBeInstanceOf(APIError);
  });
});

describe("apiRequest on 401", () => {
  it("redirects to the login page, carrying where the user was", async () => {
    const location = stubWindow("/projects/42", "?tab=logs", "#top");
    stubFetch(401, { error: { message: "token expired" } });

    await apiRequest("/api/v1/projects/42").catch(() => undefined);

    expect(location.assign).toHaveBeenCalledTimes(1);
    const target = location.assign.mock.calls[0][0] as string;
    expect(target.startsWith("http://localhost:5173/login")).toBe(true);
    const url = new URL(target);
    expect(url.pathname).toBe("/login");
    expect(url.searchParams.get("next")).toBe("/projects/42?tab=logs#top");
  });

  it("redirects even when the server sent no message", async () => {
    const location = stubWindow("/projects/42");
    stubFetch(401, {});

    await apiRequest("/api/v1/projects/42").catch(() => undefined);

    expect(location.assign).toHaveBeenCalledTimes(1);
  });

  it("still throws the APIError after redirecting", async () => {
    // The redirect is not the end of the call: the caller is told the
    // request failed, so it does not go on to render the response.
    stubFetch(401, { error: { message: "token expired" } });

    const thrown = await apiRequest("/api/v1/projects/42").catch((e: unknown) => e);

    expect(thrown).toBeInstanceOf(APIError);
    expect((thrown as APIError).status).toBe(401);
    expect((thrown as APIError).message).toBe("token expired");
  });

  it("logs the session out before sending the user to the login page", async () => {
    // The token is dead: leaving it in the store would let the next request
    // send it again, and the user would bounce between the login page and
    // the page they were on.
    useAuthStore.setState({
      token: "a-dead-token",
      user: { id: 1, username: "u", role: "admin", must_change_password: false }
    });
    stubFetch(401, { error: { message: "token expired" } });

    await apiRequest("/api/v1/projects/42").catch(() => undefined);

    expect(useAuthStore.getState().token).toBeNull();
    expect(useAuthStore.getState().user).toBeNull();
  });

  it("does not redirect for an error that is not a 401", async () => {
    const location = stubWindow("/projects/42");
    stubFetch(403, { error: { message: "forbidden" } });

    await apiRequest("/api/v1/projects/42").catch(() => undefined);

    expect(location.assign).not.toHaveBeenCalled();
  });

  it("does not redirect to the login page when it is already there", async () => {
    // Redirecting a page that is already the login page would reload it
    // and throw away whatever the user had typed into it.
    const location = stubWindow("/login");
    stubFetch(401, { error: { message: "token expired" } });

    await apiRequest("/api/v1/projects/42").catch(() => undefined);

    expect(location.assign).not.toHaveBeenCalled();
  });

  it("leaves the next parameter off when the user was at the root", async () => {
    // There is nothing to come back to, so the login page is given no
    // destination.
    const location = stubWindow("/");
    stubFetch(401, { error: { message: "token expired" } });

    await apiRequest("/api/v1/projects/42").catch(() => undefined);

    const target = location.assign.mock.calls[0][0] as string;
    const url = new URL(target);
    expect(url.pathname).toBe("/login");
    expect(url.searchParams.has("next")).toBe(false);
  });
});
