// Progressive Web App helpers for `createcode serve --web`.
//
// Everything here is a no-op in the desktop shell: the Service Worker, the
// install guide and Web Push only make sense when the UI is served by the web
// server over the same origin (CSP `script-src 'self'`, so /sw.js is a plain
// same-origin file, never inline or from a CDN).
import { desktopApiHeaders, json } from "../../api";

export type InstallPlatform = "ios" | "android" | "desktop";
export type PushState =
  | "unsupported" // no Service Worker / PushManager / Notification in this browser
  | "needs-install" // iOS: Web Push exists only for a Home Screen web app
  | "insecure" // not a secure context (push needs HTTPS or localhost)
  | "denied" // the user blocked notifications for this site
  | "off"
  | "on";

type BeforeInstallPromptEvent = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: "accepted" | "dismissed" }> };

const SUBSCRIPTION_KEY = "createcode.push.subscriptionId";

let deferredInstall: BeforeInstallPromptEvent | null = null;
const installListeners = new Set<() => void>();

/** Capture Chrome's install prompt so the guide can offer a real Install button. */
export function watchInstallPrompt(target: Window = window) {
  target.addEventListener("beforeinstallprompt", (event) => {
    event.preventDefault();
    deferredInstall = event as BeforeInstallPromptEvent;
    installListeners.forEach((listener) => listener());
  });
  target.addEventListener("appinstalled", () => {
    deferredInstall = null;
    installListeners.forEach((listener) => listener());
  });
}

export function onInstallPromptChange(listener: () => void) {
  installListeners.add(listener);
  return () => { installListeners.delete(listener); };
}

export function canPromptInstall() {
  return deferredInstall !== null;
}

export async function promptInstall(): Promise<boolean> {
  const event = deferredInstall;
  if (!event) return false;
  deferredInstall = null;
  await event.prompt();
  const choice = await event.userChoice;
  installListeners.forEach((listener) => listener());
  return choice.outcome === "accepted";
}

/** Which install instructions apply. iPadOS reports itself as a Mac with touch. */
export function installPlatform(nav: Pick<Navigator, "userAgent" | "maxTouchPoints"> = navigator): InstallPlatform {
  const agent = nav.userAgent || "";
  if (/iPhone|iPad|iPod/i.test(agent) || (/Macintosh/i.test(agent) && (nav.maxTouchPoints || 0) > 1)) return "ios";
  if (/Android/i.test(agent)) return "android";
  return "desktop";
}

/** True when the page runs as an installed Home Screen / standalone app. */
export function isStandalone(win: Window = window) {
  const legacy = (win.navigator as Navigator & { standalone?: boolean }).standalone === true;
  return legacy || (typeof win.matchMedia === "function" && win.matchMedia("(display-mode: standalone)").matches);
}

/** Register /sw.js once the web server confirmed this is a web session. */
export async function registerServiceWorker(nav: Navigator = navigator): Promise<ServiceWorkerRegistration | null> {
  if (!("serviceWorker" in nav) || !window.isSecureContext) return null;
  try {
    return await nav.serviceWorker.register("/sw.js", { scope: "/", updateViaCache: "none" });
  } catch {
    // A failed registration only disables install and push; the app still works.
    return null;
  }
}

function pushSupported() {
  return "serviceWorker" in navigator && typeof window.PushManager !== "undefined" && typeof window.Notification !== "undefined";
}

export async function pushState(): Promise<PushState> {
  if (!window.isSecureContext) return "insecure";
  if (!pushSupported()) return installPlatform() === "ios" && !isStandalone() ? "needs-install" : "unsupported";
  if (installPlatform() === "ios" && !isStandalone()) return "needs-install";
  if (Notification.permission === "denied") return "denied";
  const registration = await navigator.serviceWorker.getRegistration("/");
  const subscription = await registration?.pushManager.getSubscription();
  return subscription ? "on" : "off";
}

/** VAPID public keys travel as base64url; PushManager wants the raw bytes. */
export function base64UrlToBytes(value: string): Uint8Array<ArrayBuffer> {
  const padded = value.replace(/-/g, "+").replace(/_/g, "/").padEnd(Math.ceil(value.length / 4) * 4, "=");
  const binary = atob(padded);
  const bytes = new Uint8Array(new ArrayBuffer(binary.length));
  for (let index = 0; index < binary.length; index++) bytes[index] = binary.charCodeAt(index);
  return bytes;
}

function deviceLabel() {
  const platform = installPlatform();
  return platform === "ios" ? "iPhone or iPad" : platform === "android" ? "Android" : "Browser";
}

/**
 * Ask for permission (must run from a tap), subscribe with the server's VAPID
 * key and register the subscription. Only the operator session may do this;
 * the server rejects anything else.
 */
export async function enablePush(): Promise<PushState> {
  const state = await pushState();
  if (state !== "off" && state !== "on") return state;
  const permission = await Notification.requestPermission();
  if (permission !== "granted") return permission === "denied" ? "denied" : "off";
  const registration = (await navigator.serviceWorker.getRegistration("/")) || (await registerServiceWorker());
  if (!registration) return "unsupported";
  await navigator.serviceWorker.ready;
  const { publicKey } = await json<{ publicKey: string }>("/push/vapid-public-key");
  let subscription = await registration.pushManager.getSubscription();
  if (subscription) {
    // A subscription made with another server's key cannot receive our pushes.
    const current = subscription.options.applicationServerKey;
    const expected = base64UrlToBytes(publicKey);
    const same = current && current.byteLength === expected.byteLength && new Uint8Array(current).every((byte, index) => byte === expected[index]);
    if (!same) {
      await subscription.unsubscribe();
      subscription = null;
    }
  }
  subscription ??= await registration.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: base64UrlToBytes(publicKey) });
  const body = subscription.toJSON();
  const created = await json<{ id: string }>("/push/subscriptions", "POST", {
    endpoint: body.endpoint,
    keys: { p256dh: body.keys?.p256dh, auth: body.keys?.auth },
    label: deviceLabel(),
  });
  try { localStorage.setItem(SUBSCRIPTION_KEY, created.id); } catch { /* Storage may be blocked; the server still has the subscription. */ }
  return "on";
}

export async function disablePush(): Promise<PushState> {
  let id = "";
  try { id = localStorage.getItem(SUBSCRIPTION_KEY) || ""; } catch { /* ignore */ }
  if (id) {
    try { await json(`/push/subscriptions/${encodeURIComponent(id)}`, "DELETE"); } catch { /* Already removed on the server. */ }
    try { localStorage.removeItem(SUBSCRIPTION_KEY); } catch { /* ignore */ }
  }
  const registration = await navigator.serviceWorker?.getRegistration("/");
  const subscription = await registration?.pushManager.getSubscription();
  await subscription?.unsubscribe();
  return pushState();
}

export async function sendTestPush(): Promise<number> {
  const result = await json<{ sent: number }>("/push/test", "POST", {});
  return result.sent;
}

export type DeepLink = { session: string; approval?: string };

/**
 * Read a notification deep link (/?session=<id>&approval=<id>). Only
 * same-origin URLs count. With `strip`, the parameters are removed from the
 * address bar so a reload does not reopen the link.
 */
export function readDeepLink(raw: string, origin = window.location.origin, strip = false): DeepLink | null {
  let url: URL;
  try { url = new URL(raw, origin); } catch { return null; }
  if (url.origin !== origin) return null;
  const session = url.searchParams.get("session")?.trim() || "";
  const approval = url.searchParams.get("approval")?.trim() || "";
  if (strip && (url.searchParams.has("session") || url.searchParams.has("approval"))) {
    url.searchParams.delete("session");
    url.searchParams.delete("approval");
    try { window.history.replaceState(window.history.state, "", url.pathname + url.search + url.hash); } catch { /* ignore */ }
  }
  if (!session || session.length > 200) return null;
  return approval ? { session, approval } : { session };
}

/** End the browser session on the web server (cookie + CSRF). */
export async function logoutWeb(): Promise<void> {
  const response = await fetch("/desktop-api/logout", {
    method: "POST",
    credentials: "same-origin",
    headers: desktopApiHeaders("POST", { "Content-Type": "application/json" }),
    body: "{}",
  });
  if (!response.ok && response.status !== 401) throw new Error(`Sign out failed (${response.status})`);
}

export type UploadResult = { path: string; bytes: number; mediaType: string; image: boolean };

/**
 * Store a file in the session workspace through POST /api/v1/uploads. The web
 * server authenticates the session cookie and needs the CSRF header; the
 * /desktop-api/request envelope cannot carry binary bodies.
 */
export async function uploadToSession(sessionID: string, file: File, signal?: AbortSignal): Promise<UploadResult> {
  const response = await fetch(`/api/v1/uploads?sessionID=${encodeURIComponent(sessionID)}`, {
    method: "POST",
    credentials: "same-origin",
    headers: desktopApiHeaders("POST", {
      "Content-Type": file.type || "application/octet-stream",
      "X-Filename": encodeURIComponent(file.name),
    }),
    body: file,
    signal,
  });
  const raw = await response.text();
  let payload: Record<string, unknown> = {};
  try { payload = raw ? JSON.parse(raw) as Record<string, unknown> : {}; } catch { /* plain text error */ }
  if (!response.ok) {
    const detail = payload.detail || payload.title || raw || `Upload failed (${response.status})`;
    throw new Error(`${file.name}: ${String(detail)}`);
  }
  if (typeof payload.path !== "string" || !payload.path) throw new Error(`${file.name}: the server returned no stored path.`);
  return payload as unknown as UploadResult;
}

/**
 * Keep sessions opened from a notification link visible even when the session
 * list does not include them (archived, or beyond the first page). Linked
 * sessions already in the list are not duplicated.
 */
export function withLinkedSessions<T extends { id: string }>(list: T[], linked: ReadonlyMap<string, T>): T[] {
  if (linked.size === 0) return list;
  const known = new Set(list.map((item) => item.id));
  const extra = [...linked.values()].filter((item) => !known.has(item.id));
  return extra.length ? [...list, ...extra] : list;
}
