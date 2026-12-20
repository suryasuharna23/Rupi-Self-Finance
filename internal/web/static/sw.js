// The service worker makes the app open instantly and without a connection. It
// keeps the app's own files only (listed at build time). Anything under /api is
// never stored: it holds the person's money data, and a stale or shared copy
// would be worse than no copy.
//
// The two placeholders are replaced by the build (see vite.config.ts). A new
// build changes this file, so the browser installs it and drops the old cache.
const CACHE = "rupi-739fe1a084f8"
const SHELL = ["/","/apple-touch-icon.png","/assets/chart-Dzs4Uw2W.js","/assets/dashboard-BdXOALvZ.js","/assets/fraunces-latin-opsz-italic-BY_xkvmD.woff2","/assets/fraunces-latin-opsz-normal-CKNOLCeG.woff2","/assets/geist-latin-wght-normal-BgDaEnEv.woff2","/assets/index-2I6IRSzQ.css","/assets/index-BdBBiciG.js","/assets/insights-Dxc2F2sc.js","/icon-192.png","/icon-512.png","/icon-maskable-512.png","/icon.svg","/manifest.webmanifest","/theme.js"]

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()))
})

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  )
})

self.addEventListener("fetch", (event) => {
  const req = event.request
  const url = new URL(req.url)
  if (req.method !== "GET" || url.origin !== self.location.origin) return
  const path = req.mode === "navigate" ? "/" : url.pathname
  if (!SHELL.includes(path)) return // the API and everything else goes straight to the network
  // Built files never change under the same name, so the cached copy is right.
  event.respondWith(caches.open(CACHE).then((cache) => cache.match(path)).then((hit) => hit || fetch(req)))
})
