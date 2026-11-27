/* Postdare Go service worker.
 *
 * Strategy (lightweight, no build plugin):
 *  - App shell (index.html, manifest, icons) is precached on install so the app
 *    can boot offline; a missing optional asset must not fail the install.
 *  - Hashed static assets (/assets/*, icons, favicon) are served
 *    stale-while-revalidate: cached copy first, network refresh in the
 *    background so the next visit is fresh.
 *  - Navigations are network-first so the user always gets the latest shell,
 *    falling back to the cached shell when offline.
 *  - Business / sensitive traffic is never cached: /api/*, SSE streams, reports,
 *    logs, attachments, any request carrying an Authorization header or an
 *    access_token query parameter (the EventSource fallback), and every
 *    non-GET method.
 *
 * Updates: versioned cache names + skipWaiting/clientsClaim so a new build
 * replaces the old one on the next visit without blocking the first paint.
 */

const VERSION = "postdare-v1";
const SHELL_CACHE = `${VERSION}-shell`;
const ASSET_CACHE = `${VERSION}-assets`;

const SHELL_ASSETS = [
  "/",
  "/index.html",
  "/manifest.webmanifest",
  "/favicon.svg",
  "/icons/icon-192.png",
  "/icons/icon-512.png",
  "/icons/icon-maskable-512.png",
  "/icons/apple-touch-icon.png"
];

function isSensitive(url, request) {
  if (request.method !== "GET") return true;
  if (request.headers.get("authorization")) return true;
  const path = url.pathname;
  if (path.startsWith("/api/")) return true;
  if (path.includes("/stream")) return true;
  if (url.searchParams.has("access_token")) return true;
  // Report / log / attachment payloads are large and private.
  if (/\/reports\//.test(path) || /\.log$/.test(path) || /\/attachments\//.test(path)) return true;
  return false;
}

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(SHELL_CACHE)
      .then((cache) => Promise.allSettled(SHELL_ASSETS.map((asset) => cache.add(asset))))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((key) => !key.startsWith(VERSION)).map((key) => caches.delete(key))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);

  // Same-origin only; everything else (API on another host, CDNs) is untouched.
  if (url.origin !== self.location.origin) return;
  if (isSensitive(url, request)) return;

  // Navigations: network-first, offline fallback to the cached shell.
  if (request.mode === "navigate") {
    event.respondWith(
      fetch(request)
        .then((response) => {
          const copy = response.clone();
          caches.open(SHELL_CACHE).then((cache) => cache.put("/index.html", copy));
          return response;
        })
        .catch(() => caches.match("/index.html").then((cached) => cached || caches.match("/")))
    );
    return;
  }

  // Static assets: stale-while-revalidate.
  event.respondWith(
    caches.match(request).then((cached) => {
      const network = fetch(request)
        .then((response) => {
          if (response && response.ok) {
            const copy = response.clone();
            caches.open(ASSET_CACHE).then((cache) => cache.put(request, copy));
          }
          return response;
        })
        .catch(() => cached);
      return cached || network;
    })
  );
});
