const CACHE_NAME = 'agentcote-shell-v14';
const SHELL_ASSETS = [
  './',
  './index.html',
  './style.css',
  './app.js',
  './board.js',
  './portfolio.js',
  './consolelogin.js',
  './crypto.js',
  './manifest.webmanifest',
  './logo.svg',
  './favicon.svg',
  './apple-touch-icon.png',
  './icon-192.png',
  './icon-512.png',
  './vendor/pocketbase.es.mjs',
];

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(CACHE_NAME).then((cache) => cache.addAll(SHELL_ASSETS))
  );
});

self.addEventListener('message', (event) => {
  if (event.data && event.data.type === 'SKIP_WAITING') {
    self.skipWaiting();
  }
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) =>
        Promise.all(
          keys
            .filter((k) => k.startsWith('agentcote-shell-') && k !== CACHE_NAME)
            .map((k) => caches.delete(k))
        )
      )
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (event) => {
  const req = event.request;
  if (!req || req.method !== 'GET') return;

  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  // Never cache API calls, SSE streams, or PocketBase admin routes.
  if (url.pathname.startsWith('/api/') || url.pathname.startsWith('/_/')) return;

  // Revalidate with the hub every time, so a deploy is not hidden by the browser's HTTP cache.
  // A navigation Request cannot take an init object, so fetch it by URL.
  const net = req.mode === 'navigate' ? fetch(req.url, { cache: 'no-cache' }) : fetch(req, { cache: 'no-cache' });
  event.respondWith(
    net
      .then((res) => {
        if (res && res.ok && res.type === 'basic') {
          const copy = res.clone();
          caches.open(CACHE_NAME).then((cache) => cache.put(req, copy)).catch(() => {});
        }
        return res;
      })
      .catch(() => caches.match(req))
  );
});
