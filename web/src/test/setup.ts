/** The browser bits the tests need, installed before anything is imported.
 *
 *  The auth store persists the session through zustand's persist
 *  middleware, and that middleware resolves its storage when the store is
 *  created -- that is, when the module is first imported. A setup file is
 *  the only place early enough for that: by the time a test file's own
 *  imports have run, the store already exists, and it would have been built
 *  with no storage at all.
 *
 *  The storage here is a map, and the window is one plain object with a
 *  location. Neither the store nor the API client asks for anything more:
 *  the store writes a session, and the client reads `window.location` and
 *  calls `assign`. A full DOM would buy nothing that these two do not
 *  already cover, and would bring its own answers about how `location`
 *  behaves. */

/** A localStorage backed by a map. */
const items = new Map<string, string>();

const storage = {
  getItem: (key: string) => items.get(key) ?? null,
  setItem: (key: string, value: string) => void items.set(key, value),
  removeItem: (key: string) => void items.delete(key),
  clear: () => items.clear(),
  key: (index: number) => [...items.keys()][index] ?? null,
  get length() {
    return items.size;
  }
};

Object.defineProperty(globalThis, "localStorage", {
  configurable: true,
  writable: true,
  value: storage
});

/** A window with only the location on it.
 *
 *  `assign` is a no-op that records where it was sent: the tests care about
 *  the decision to go to the login page, not about a browser navigating.
 *
 *  The storage hangs off the window as well as off the global, because
 *  zustand's persist middleware reaches for `window.localStorage` -- not
 *  for the bare `localStorage` -- and a browser has both pointing at the
 *  same thing. */
export const navigation: string[] = [];

Object.defineProperty(globalThis, "window", {
  configurable: true,
  writable: true,
  value: {
    localStorage: storage,
    location: {
      pathname: "/",
      search: "",
      hash: "",
      origin: "http://localhost:5173",
      assign: (target: string) => void navigation.push(target)
    }
  }
});
