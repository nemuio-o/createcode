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
  static readonly OPEN = 1;
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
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
    appTabs: [{ id: "home", kind: "home" }, { id: "new:section-1", kind: "new", sectionId: "section-1" }],
    activeTabId: "home",
  }));
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const { default: App } = await import("./App.tsx");
  await act(async () => { root.render(createElement(App)); await new Promise((resolve) => setTimeout(resolve, 0)); });
  return { container, cleanup: () => { act(() => root.unmount()); container.remove(); localStorage.clear(); } };
}

function ownedNodes(tablist: Element): Element[] {
  const ids = (tablist.getAttribute("aria-owns") || "").split(/\s+/).filter(Boolean);
  if (!ids.length) return [...tablist.children];
  return ids.map((id) => tablist.ownerDocument.getElementById(id)).filter((node): node is HTMLElement => !!node);
}

test("the first Tab stop is a skip link that moves focus to the main content", async () => {
  const restoreFetch = installBackend();
  const app = await mountApp();
  try {
    const first = app.container.querySelector<HTMLElement>("a[href], button:not([disabled]), input, select, textarea, [tabindex]:not([tabindex='-1'])");
    assert.ok(first?.classList.contains("skip-link"), "the skip link comes before the title bar and sidebar");
    await act(async () => { first!.click(); });
    assert.equal(document.activeElement?.id, "main-content", "it moves focus to the main content");
  } finally { app.cleanup(); restoreFetch(); }
});

test("the app tablist owns only tabs while close and add buttons sit outside it", async () => {
  const restoreFetch = installBackend();
  const app = await mountApp();
  try {
    const tablist = app.container.querySelector('.tabbar [role="tablist"]');
    assert.ok(tablist, "the workspace strip keeps a tablist");
    const owned = ownedNodes(tablist);
    assert.ok(owned.length >= 2);
    assert.ok(owned.every((node) => node.getAttribute("role") === "tab"), "the tablist owns only role=tab elements");
    assert.equal(owned.filter((node) => node.getAttribute("aria-selected") === "true").length, 1, "exactly one tab is selected");

    const close = app.container.querySelector<HTMLButtonElement>('.app-tabs button[aria-label^="Close"]');
    const add = app.container.querySelector<HTMLButtonElement>(".app-tabs .tab-add");
    assert.ok(close && add);
    assert.equal(close.getAttribute("role"), null);
    assert.equal(add.getAttribute("role"), null);
    assert.equal(owned.includes(close), false, "the close button is not owned by the tablist");
    assert.equal(owned.includes(add), false, "the add button is not owned by the tablist");
  } finally { app.cleanup(); restoreFetch(); }
});

test("the workspace panel tablist owns only tabs while close and add buttons sit outside it", async () => {
  const restoreFetch = installBackend();
  const app = await mountApp();
  try {
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(app.container.querySelector(".workspace-panel-tab"), null, "no panel is open until it is asked for");
    const field = app.container.querySelector<HTMLInputElement>(".workspace-launcher input");
    assert.ok(field, "the empty pane offers a place to type what to open");
    await act(async () => {
      const key = Object.keys(field).find((name) => name.startsWith("__reactProps$"))!;
      (field as unknown as Record<string, { onChange: (event: unknown) => void }>)[key].onChange({ target: { value: "example.com" } });
    });
    await act(async () => { app.container.querySelector<HTMLButtonElement>(".workspace-launcher li button")!.click(); });
    const tablist = app.container.querySelector('.workspace-tabs [role="tablist"]');
    assert.ok(tablist, "the workspace strip keeps a tablist");
    const owned = ownedNodes(tablist);
    assert.ok(owned.length >= 1);
    assert.ok(owned.every((node) => node.getAttribute("role") === "tab"), "the workspace tablist owns only role=tab elements");
    assert.equal(owned.filter((node) => node.getAttribute("aria-selected") === "true").length, 1, "exactly one panel tab is selected");

    const close = app.container.querySelector<HTMLButtonElement>(".workspace-panel-tab > .icon");
    const add = app.container.querySelector<HTMLButtonElement>(".workspace-tab-add button");
    assert.ok(close, "panel tabs keep their close button");
    assert.equal(close.getAttribute("role"), null);
    assert.equal(owned.includes(close), false, "the close button is not owned by the tablist");
    if (add) assert.equal(owned.includes(add), false, "the add button is not owned by the tablist");
  } finally { app.cleanup(); restoreFetch(); }
});

test("the settings category tablist owns only tabs and its group headings are not focusable", async () => {
  const restoreFetch = installBackend();
  const app = await mountApp();
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    const tablist = app.container.querySelector('.settings-categories [role="tablist"]');
    assert.ok(tablist, "the settings sidebar keeps a tablist");
    const owned = ownedNodes(tablist);
    assert.ok(owned.length > 0);
    assert.ok(owned.every((node) => node.getAttribute("role") === "tab"), "the category tablist owns only role=tab elements");

    const headings = [...app.container.querySelectorAll(".settings-categories h3")];
    assert.ok(headings.length > 0);
    assert.ok(headings.every((heading) => !heading.hasAttribute("tabindex")), "group headings are not focusable");
    assert.ok(headings.every((heading) => !owned.includes(heading)), "group headings are outside the owned list");
  } finally { app.cleanup(); restoreFetch(); }
});

test("the sidebar lists every thread: no filter control, and a filter saved by an older version hides nothing", async () => {
  const restoreFetch = installBackend();
  localStorage.setItem("createcode.workspace", JSON.stringify({ ...JSON.parse(localStorage.getItem("createcode.workspace") || "{}"), sidebarShow: { "http://tab-structure.test": "running" } }));
  const app = await mountApp();
  try {
    const label = app.container.querySelector(".sidebar .section-label--with-count");
    assert.ok(label, "the Threads label is there");
    assert.equal(label.querySelector("select, button"), null, "no control beside the count");
    assert.equal(app.container.querySelectorAll(".sidebar .session-link").length, Number(label.querySelector(".section-label-count")?.textContent), "every counted thread is listed");
  } finally { app.cleanup(); restoreFetch(); }
});

