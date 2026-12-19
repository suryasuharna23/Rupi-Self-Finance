// The service worker makes the app open instantly and without a connection. It
// caches the app files only. Anything under /api is never stored: it holds the
// person's money data, and a stale or shared copy would be worse than no copy.
const CACHE = 'rupi-shell-v1';
const SHELL = ['/', '/app.css', '/app.js', '/icon.svg', '/manifest.webmanifest'];

self.addEventListener('install', (event) => {
  event.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (event) => {
  const req = event.request;
  const url = new URL(req.url);
  if (req.method !== 'GET' || url.origin !== self.location.origin) return;
  const path = req.mode === 'navigate' ? '/' : url.pathname;
  if (!SHELL.includes(path)) return; // the API and everything else goes straight to the network

  // Show the cached copy now and refresh it in the background, so an update
  // arrives on the next open without a version number to remember.
  event.respondWith(
    caches.open(CACHE).then(async (cache) => {
      const cached = await cache.match(path);
      const refresh = fetch(path, { cache: 'no-cache' })
        .then((res) => {
          if (res.ok && res.type === 'basic') cache.put(path, res.clone());
          return res;
        })
        .catch(() => null);
      if (cached) {
        event.waitUntil(refresh);
        return cached;
      }
      return (await refresh) || Response.error();
    })
  );
});
