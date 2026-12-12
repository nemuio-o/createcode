import { desktopApiHeaders, json } from "../../api";

export type InstallPlatform = "ios" | "android" | "desktop";
export type PushState =
  | "unsupported"
  | "needs-install"
  | "insecure"
  | "denied"
  | "off"
  | "on";

type BeforeInstallPromptEvent = Event & { prompt: () => Promise<void>; userChoice: Promise<{ outcome: "accepted" | "dismissed" }> };

const SUBSCRIPTION_KEY = "createcode.push.subscriptionId";

let deferredInstall: BeforeInstallPromptEvent | null = null;
const installListeners = new Set<() => void>();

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

export function installPlatform(nav: Pick<Navigator, "userAgent" | "maxTouchPoints"> = navigator): InstallPlatform {
  const agent = nav.userAgent || "";
  if (/iPhone|iPad|iPod/i.test(agent) || (/Macintosh/i.test(agent) && (nav.maxTouchPoints || 0) > 1)) return "ios";
  if (/Android/i.test(agent)) return "android";
  return "desktop";
}

export function isStandalone(win: Window = window) {
  const legacy = (win.navigator as Navigator & { standalone?: boolean }).standalone === true;
  return legacy || (typeof win.matchMedia === "function" && win.matchMedia("(display-mode: standalone)").matches);
}

export async function registerServiceWorker(nav: Navigator = navigator): Promise<ServiceWorkerRegistration | null> {
  if (!("serviceWorker" in nav) || !window.isSecureContext) return null;
  try {
    return await nav.serviceWorker.register("/sw.js", { scope: "/", updateViaCache: "none" });
  } catch {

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
  try { localStorage.setItem(SUBSCRIPTION_KEY, created.id); } catch {  }
  return "on";
}

export async function disablePush(): Promise<PushState> {
  let id = "";
  try { id = localStorage.getItem(SUBSCRIPTION_KEY) || ""; } catch {  }
  if (id) {
    try { await json(`/push/subscriptions/${encodeURIComponent(id)}`, "DELETE"); } catch {  }
    try { localStorage.removeItem(SUBSCRIPTION_KEY); } catch {  }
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

export function readDeepLink(raw: string, origin = window.location.origin, strip = false): DeepLink | null {
  let url: URL;
  try { url = new URL(raw, origin); } catch { return null; }
  if (url.origin !== origin) return null;
  const session = url.searchParams.get("session")?.trim() || "";
  const approval = url.searchParams.get("approval")?.trim() || "";
  if (strip && (url.searchParams.has("session") || url.searchParams.has("approval"))) {
    url.searchParams.delete("session");
    url.searchParams.delete("approval");
    try { window.history.replaceState(window.history.state, "", url.pathname + url.search + url.hash); } catch {  }
  }
  if (!session || session.length > 200) return null;
  return approval ? { session, approval } : { session };
}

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
  try { payload = raw ? JSON.parse(raw) as Record<string, unknown> : {}; } catch {  }
  if (!response.ok) {
    const detail = payload.detail || payload.title || raw || `Upload failed (${response.status})`;
    throw new Error(`${file.name}: ${String(detail)}`);
  }
  if (typeof payload.path !== "string" || !payload.path) throw new Error(`${file.name}: the server returned no stored path.`);
  return payload as unknown as UploadResult;
}

export function withLinkedSessions<T extends { id: string }>(list: T[], linked: ReadonlyMap<string, T>): T[] {
  if (linked.size === 0) return list;
  const known = new Set(list.map((item) => item.id));
  const extra = [...linked.values()].filter((item) => !known.has(item.id));
  return extra.length ? [...list, ...extra] : list;
}

