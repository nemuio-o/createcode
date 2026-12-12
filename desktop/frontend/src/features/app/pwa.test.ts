import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "https://createcode.example.ts.net/?session=s1&approval=ap1&keep=1" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage });
const { base64UrlToBytes, installPlatform, readDeepLink, withLinkedSessions } = await import("./pwa.ts");
const { keyboardInset: keyboardInsetForTest, watchVisualViewport } = await import("./viewport.ts");

test("readDeepLink accepts only same-origin session links and strips them from the address bar", () => {
  const origin = "https://createcode.example.ts.net";
  assert.deepEqual(readDeepLink(window.location.href, origin, true), { session: "s1", approval: "ap1" });
  assert.equal(window.location.search, "?keep=1", "only the deep-link parameters are removed");
  assert.equal(readDeepLink("https://evil.example/?session=s1", origin), null);
  assert.equal(readDeepLink("/?approval=ap1", origin), null, "an approval without a session is ignored");
  assert.deepEqual(readDeepLink("/?session=s2", origin), { session: "s2" });
  assert.equal(readDeepLink(`/?session=${"x".repeat(201)}`, origin), null);
});

test("base64UrlToBytes decodes an unpadded VAPID key", () => {
  const bytes = base64UrlToBytes("BP-_AQ");
  assert.deepEqual([...bytes], [0x04, 0xff, 0xbf, 0x01]);
});

test("installPlatform recognises iPhone, iPadOS desktop mode, and Android", () => {
  assert.equal(installPlatform({ userAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 18_4 like Mac OS X)", maxTouchPoints: 5 }), "ios");
  assert.equal(installPlatform({ userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", maxTouchPoints: 5 }), "ios");
  assert.equal(installPlatform({ userAgent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)", maxTouchPoints: 0 }), "desktop");
  assert.equal(installPlatform({ userAgent: "Mozilla/5.0 (Linux; Android 15; Pixel 9)", maxTouchPoints: 5 }), "android");
});

test("keyboardInset ignores small browser-chrome differences", () => {
  assert.equal(keyboardInsetForTest(800, { height: 790, offsetTop: 0 }), 0);
  assert.equal(keyboardInsetForTest(800, { height: 480, offsetTop: 0 }), 320);
  assert.equal(keyboardInsetForTest(800, { height: 480, offsetTop: 40 }), 280);
});

test("watchVisualViewport publishes the keyboard height and clears it on close", () => {
  const listeners = new Map<string, () => void>();
  const viewport = { height: 800, offsetTop: 0, addEventListener: (type: string, fn: () => void) => listeners.set(type, fn), removeEventListener: (type: string) => listeners.delete(type) };
  let scrolled = 0;
  const win = { innerHeight: 800, visualViewport: viewport as unknown as VisualViewport, scrollTo: () => { scrolled++; }, requestAnimationFrame: (fn: FrameRequestCallback) => { fn(0); return 1; }, cancelAnimationFrame: () => {} };
  const root = document.createElement("div");
  const stop = watchVisualViewport(root, win as never);
  assert.equal(root.style.getPropertyValue("--cc-keyboard-inset"), "0px");
  assert.equal(root.hasAttribute("data-keyboard"), false);
  viewport.height = 460;
  listeners.get("resize")?.();
  assert.equal(root.style.getPropertyValue("--cc-keyboard-inset"), "340px");
  assert.equal(root.hasAttribute("data-keyboard"), true);
  assert.equal(scrolled, 1, "the page is pinned to the top while the keyboard is open");
  stop();
  assert.equal(listeners.size, 0);
  assert.equal(root.style.getPropertyValue("--cc-keyboard-inset"), "");
});
test("sessions opened from a notification stay listed after a list refresh", () => {
  const list = [{ id: "a" }, { id: "b" }];
  assert.equal(withLinkedSessions(list, new Map()), list);
  assert.deepEqual(withLinkedSessions(list, new Map([["c", { id: "c" }]])).map((item) => item.id), ["a", "b", "c"]);
  assert.deepEqual(withLinkedSessions(list, new Map([["b", { id: "b" }]])).map((item) => item.id), ["a", "b"]);
});
