import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  HTMLInputElement: dom.window.HTMLInputElement,
  HTMLSelectElement: dom.window.HTMLSelectElement,
  HTMLTextAreaElement: dom.window.HTMLTextAreaElement,
  HTMLDialogElement: dom.window.HTMLDialogElement,
  Node: dom.window.Node,
  Event: dom.window.Event,
  InputEvent: dom.window.InputEvent,
  MouseEvent: dom.window.MouseEvent,
  localStorage: dom.window.localStorage,
  IS_REACT_ACT_ENVIRONMENT: true,
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
});
Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
Object.defineProperty(dom.window, "matchMedia", { configurable: true, value: globalThis.matchMedia });
Object.defineProperty(dom.window, "innerWidth", { configurable: true, value: 1280 });
Object.defineProperties(dom.window.HTMLDialogElement.prototype, {
  showModal: { configurable: true, value() { this.setAttribute("open", ""); } },
  close: { configurable: true, value() { this.removeAttribute("open"); } },
});

class TestEventSource {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 2;
  static instances: TestEventSource[] = [];
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  constructor(public url: string) { TestEventSource.instances.push(this); }
  addEventListener() {}
  close() { this.readyState = 2; }
}
Object.assign(globalThis, { EventSource: TestEventSource });

function response(value: unknown) {
  return new Response(JSON.stringify(value), { status: 200, headers: { "Content-Type": "application/json" } });
}

function installBackend() {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (input, init) => {
    const url = new URL(String(input), "http://localhost");
    if (url.pathname === "/desktop-api/connection") return response({ connected: true, configured: true, baseURL: "http://tab-structure.test", recoveryScope: "tab-structure" });
    if (url.pathname === "/desktop-api/new-sections" || url.pathname === "/desktop-api/live-injections") return response([]);
    if (url.pathname === "/desktop-api/drafts") return response([]);
    if (url.pathname !== "/desktop-api/request") return response({});
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    const path = new URL(request.path, "http://tab-structure.test");
    const body = request.body ? JSON.parse(request.body) : undefined;
    let result: unknown = {};
    if (path.pathname === "/api/v1/sessions") result = { items: [] };
    else if (path.pathname === "/api/v1/projects") result = { items: [] };
    else if (path.pathname === "/api/v1/status") result = { runs: [] };
    else if (path.pathname === "/api/v1/notifications") result = { items: [] };
    else if (path.pathname === "/api/v1/approvals") result = { items: [] };
    else if (path.pathname === "/api/v1/models") result = { items: [] };
    else if (path.pathname === "/api/v1/settings") result = { baseURL: "", model: "", profile: "test", apiKeySet: true };
    else if (path.pathname === "/api/v1/ui/settings") result = { notificationRetentionDays: 30, homeSections: ["tasks", "projects", "news"], restoreTabs: true, newsFeedURL: "" };
    else if (path.pathname === "/api/v1/agents") result = { items: [] };
    else if (path.pathname === "/api/v1/sessions/archived" || path.pathname === "/api/v1/trash") result = { items: [] };
    void body;
    return response({ status: 200, body: JSON.stringify(result), headers: {} });
  };
  return () => { globalThis.fetch = originalFetch; };
}

async function mountApp() {
  localStorage.setItem("createcode.workspace", JSON.stringify({
    restore: true,
    serverURL: "http://tab-structure.test",
    workspace: false,
    appTabs: [{ id: "home", kind: "home" }],
    activeTabId: "home",
  }));
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const { default: App } = await import("./App.tsx");
  await act(async () => { root.render(createElement(App)); await new Promise((resolve) => setTimeout(resolve, 0)); });
  return { container, cleanup: () => { act(() => root.unmount()); container.remove(); localStorage.clear(); } };
}

const wait = (ms: number) => act(async () => { await new Promise((resolve) => setTimeout(resolve, ms)); });

test("an event stream the browser closed after a server error is reopened", async () => {
  const restoreFetch = installBackend();
  const app = await mountApp();
  try {
    await wait(0);
    const live = TestEventSource.instances.filter((source) => source.readyState !== TestEventSource.CLOSED);
    assert.equal(live.length, 1, "one event stream is open");
    const first = live[0];
    const before = TestEventSource.instances.length;
    // An HTTP 500 answer: the browser fires error and moves to CLOSED for good.
    await act(async () => { first.readyState = TestEventSource.CLOSED; first.onerror?.(); });
    assert.ok(app.container.textContent?.length, "the app stays on screen");
    await wait(1200);
    assert.equal(TestEventSource.instances.length, before + 1, "a new stream is opened after the backoff");
    const next = TestEventSource.instances.at(-1)!;
    assert.match(next.url, /^\/desktop-api\/events/);
    await act(async () => { next.readyState = TestEventSource.OPEN; next.onopen?.(); });
    await wait(2500);
    assert.equal(TestEventSource.instances.length, before + 1, "an open stream is left alone");
  } finally { app.cleanup(); restoreFetch(); }
});

test("an event stream that is only reconnecting natively is not replaced", async () => {
  const restoreFetch = installBackend();
  const app = await mountApp();
  try {
    await wait(0);
    const first = TestEventSource.instances.filter((source) => source.readyState !== TestEventSource.CLOSED).at(-1)!;
    const before = TestEventSource.instances.length;
    // A dropped connection: the browser keeps it CONNECTING and retries itself.
    await act(async () => { first.readyState = TestEventSource.CONNECTING; first.onerror?.(); });
    await wait(1200);
    assert.equal(TestEventSource.instances.length, before, "the native retry keeps its Last-Event-ID");
  } finally { app.cleanup(); restoreFetch(); }
});
