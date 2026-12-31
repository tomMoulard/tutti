// The service worker of Tutti. It keeps the page and its files, to open them
// without a connection. The messages are not here: src/saved.ts keeps them.

const store = "tutti-page";
const wait = (ms) => new Promise((done) => setTimeout(done, ms));

/** Keeps a page after all its files. Then no page on the device is incomplete. */
async function keepPage(page) {
  const text = await page.clone().text();
  const cache = await caches.open(store);
  const old = await cache.match("/");
  if (old && (await old.text()) === text) return;
  const list = await fetch("/page-files.json", { cache: "no-store" });
  if (!list.ok) return;
  const names = (await list.json()).map((name) => `/${name}`);
  const scripts = [...text.matchAll(/<script src="([^"]+)"/g)].map((m) => m[1]);
  // The page and the list are from two versions while a build runs.
  if (scripts.length === 0 || scripts.some((s) => !names.includes(s))) return;
  for (const name of names) if (!(await cache.match(name))) await cache.add(name);
  await cache.put("/", page);
  for (const { url } of await cache.keys()) {
    const { pathname } = new URL(url);
    if (pathname !== "/" && !names.includes(pathname)) await cache.delete(url);
  }
}

/** The page of the hub, or the one of this device when the hub is slow or away. */
async function openPage(e) {
  const old = await caches.match("/", { cacheName: store });
  const fresh = fetch(e.request).then((page) => {
    if (page.ok) e.waitUntil(keepPage(page.clone()).catch(() => undefined));
    return page.ok || !old ? page : old;
  });
  if (!old) return fresh;
  return Promise.race([fresh.catch(() => old), wait(1500).then(() => old)]);
}

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => {
  // The first page opened before this worker.
  const start = async () => {
    await self.clients.claim();
    await keepPage(await fetch("/", { cache: "no-store" }));
  };
  e.waitUntil(start().catch(() => undefined));
});
self.addEventListener("fetch", (e) => {
  const { pathname, origin } = new URL(e.request.url);
  if (origin !== self.location.origin || e.request.method !== "GET") return;
  if (e.request.mode === "navigate" && pathname === "/") e.respondWith(openPage(e));
  // The name of these files changes with their content.
  if (/^\/(_expo|assets)\//.test(pathname))
    e.respondWith(caches.match(pathname, { cacheName: store }).then((file) => file ?? fetch(e.request)));
});

/**
 * Shows a notification of the hub, also when Tutti is closed. An open page gets
 * the same one, so the second one only takes the place of the first.
 */
async function showPush(n) {
  const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
  // The user looks at Tutti. Safari stops the notifications of a page that
  // does not show one of them.
  const { userAgent } = self.navigator;
  const safari = /^((?!chrome|android|firefox).)*safari/i.test(userAgent);
  // A phone stops an open page after some time, and then the page is silent.
  const page = windows.length > 0 && !/android|iphone|ipad/i.test(userAgent);
  if (!safari && !n.test && windows.some((w) => w.focused)) return;
  const tag = n.target || "tutti";
  const [old] = await self.registration.getNotifications({ tag });
  const again = old?.data?.id === n.id;
  await self.registration.showNotification(n.title, {
    body: n.body,
    tag,
    icon: "/icon-192.png",
    data: { target: n.target, id: n.id },
    actions: n.actions,
    silent: n.silent || again || (n.ownSound && page),
    renotify: !again,
  });
}
self.addEventListener("push", (e) => e.waitUntil(showPush(e.data.json())));

// A browser shows buttons on a notification only from a service worker.
self.addEventListener("notificationclick", (e) => {
  const { target } = e.notification.data;
  e.notification.close();
  const act = async () => {
    const [page] = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    if (!page) {
      const chat = target + (e.action && `#${e.action}`);
      return self.clients.openWindow(target ? `/?chat=${encodeURIComponent(chat)}` : "/");
    }
    if (!["archive", "read", "mutehour", "onlynamed"].includes(e.action)) await page.focus();
    page.postMessage({ target, button: e.action });
  };
  e.waitUntil(act());
});
