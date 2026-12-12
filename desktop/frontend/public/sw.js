"use strict";

const DECLARATIVE_MAGIC = 8030;

self.addEventListener("install", () => {
  self.skipWaiting();
});

self.addEventListener("activate", (event) => {
  event.waitUntil(self.clients.claim());
});

function safeTarget(raw) {
  try {
    const url = new URL(typeof raw === "string" ? raw : "/", self.location.origin);
    if (url.origin !== self.location.origin) return new URL("/", self.location.origin).href;
    return url.href;
  } catch {
    return new URL("/", self.location.origin).href;
  }
}

function readMessage(event) {
  if (!event.data) return null;
  try {
    const message = event.data.json();
    if (!message || message.web_push !== DECLARATIVE_MAGIC || typeof message.notification !== "object") return null;
    return message.notification;
  } catch {
    return null;
  }
}

self.addEventListener("push", (event) => {
  const note = readMessage(event);
  if (!note) return;
  const title = typeof note.title === "string" && note.title ? note.title : "CreateCode";
  const badge = Number.parseInt(note.app_badge, 10);
  const work = [
    self.registration.showNotification(title, {
      body: typeof note.body === "string" ? note.body : "",
      tag: typeof note.tag === "string" ? note.tag : undefined,
      lang: typeof note.lang === "string" ? note.lang : undefined,
      silent: note.silent === true,
      icon: "/icons/icon-192.png",
      badge: "/icons/badge-96.png",
      data: { navigate: safeTarget(note.navigate) },
    }),
  ];
  if (Number.isFinite(badge) && badge > 0 && self.navigator.setAppBadge) work.push(self.navigator.setAppBadge(badge).catch(() => undefined));
  event.waitUntil(Promise.all(work));
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const target = safeTarget(event.notification.data && event.notification.data.navigate);
  event.waitUntil((async () => {
    const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    for (const client of windows) {
      if (new URL(client.url).origin !== self.location.origin) continue;
      await client.focus();

      client.postMessage({ type: "createcode:navigate", url: target });
      return;
    }
    await self.clients.openWindow(target);
  })());
});

