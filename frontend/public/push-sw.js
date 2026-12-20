// Web push handlers, pulled into the generated workbox SW via
// vite.config.ts workbox.importScripts. Plain JS on purpose: it runs in the
// service worker scope and is never bundled. Payload = backend
// webpush.PushMessage { title, body, icon, tag, url, data }.
self.addEventListener("push", (event) => {
  let msg = {};
  try {
    msg = event.data ? event.data.json() : {};
  } catch {
    msg = { body: event.data ? event.data.text() : "" };
  }
  event.waitUntil(
    self.registration.showNotification(msg.title || "Home Warehouse", {
      body: msg.body || "",
      icon: msg.icon || "/icon-192.png",
      tag: msg.tag,
      data: { url: msg.url || "/" },
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const url = new URL(
    (event.notification.data && event.notification.data.url) || "/",
    self.location.origin,
  ).href;
  event.waitUntil(
    self.clients
      .matchAll({ type: "window", includeUncontrolled: true })
      .then((wins) => {
        const win = wins.find((w) => w.url.startsWith(self.location.origin));
        // navigate() rejects for a client this SW doesn't control yet.
        if (win)
          return win
            .focus()
            .then(() => win.navigate(url))
            .catch(() => self.clients.openWindow(url));
        return self.clients.openWindow(url);
      }),
  );
});
