// A browser shows buttons on a notification only from a service worker. This
// one does nothing else, and it keeps no copy of the page.
self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const act = async () => {
    const [page] = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    if (!page) return self.clients.openWindow("/");
    if (e.action !== "archive" && e.action !== "read") await page.focus();
    page.postMessage({ target: e.notification.data, button: e.action });
  };
  e.waitUntil(act());
});
