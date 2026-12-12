import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { SearchView } from "./SearchView.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, Event: dom.window.Event, MouseEvent: dom.window.MouseEvent, IS_REACT_ACT_ENVIRONMENT: true });
Object.assign(globalThis, { requestAnimationFrame: (callback: FrameRequestCallback) => { callback(0); return 1; } });
Object.defineProperties(dom.window.HTMLElement.prototype, {
  attachEvent: { configurable: true, value() {} },
  detachEvent: { configurable: true, value() {} },
});

function setup() {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}
function typeQuery(container: HTMLElement, value: string) {
  const input = container.querySelector<HTMLInputElement>("input[placeholder^='Search messages']")!;
  const setter = Object.getOwnPropertyDescriptor(dom.window.HTMLInputElement.prototype, "value")?.set;
  setter?.call(input, value);
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: { target: { value: string } }) => void }>)[key] : undefined;
  props?.onChange?.({ target: { value } });
}
function toggleCheckbox(input: HTMLInputElement) {
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: { target: { checked: boolean } }) => void }>)[key] : undefined;
  props?.onChange?.({ target: { checked: !input.checked } });
}
test("does not search empty input and renders matching context as safe highlighted text", async () => {
  const originalFetch = globalThis.fetch;
  let requests = 0;
  globalThis.fetch = async (_input, init) => {
    requests++;
    const request = JSON.parse(String(init?.body)) as { path: string };
    assert.match(request.path, /q=Error/i);
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [{ id: "m:1:2", kind: "message", sessionId: "s1", seq: 2, role: "assistant", updatedAt: 10, snippet: "before Error <img src=x> after", matchCount: 1 }], hasMore: false }), headers: {} }), { status: 200 });
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], onClose() {}, onOpenHit() {} })); });
    await new Promise((resolve) => setTimeout(resolve, 220));
    assert.equal(requests, 0);
    await act(async () => { typeQuery(view.container, "Error"); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 230)); });
    assert.equal(requests, 1);
    assert.equal(view.container.querySelectorAll(".search-results-body mark").length, 1);
    assert.equal(view.container.querySelector("img"), null);
    assert.match(view.container.textContent || "", /before Error <img src=x> after/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("a stale response cannot replace results for a newer query", async () => {
  const originalFetch = globalThis.fetch;
  const requests: string[] = [];
  const signals: Array<AbortSignal | null | undefined> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    requests.push(request.path);
    signals.push(init?.signal);
    await new Promise((resolve) => setTimeout(resolve, request.path.includes("first") ? 120 : 5));
    const term = request.path.includes("first") ? "first" : "second";
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [{ id: term, kind: "message", sessionId: "s1", seq: 1, snippet: term, matchCount: 1 }], hasMore: false }), headers: {} }), { status: 200 });
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], onClose() {}, onOpenHit() {} })); });
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "first", onClose() {}, onOpenHit() {} })); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 205)); });
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "second", onClose() {}, onOpenHit() {} })); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 310)); });
    assert.equal(signals[0]?.aborted, true);
    assert.equal(requests.length, 2);
    assert.match(view.container.textContent || "", /second/);
    assert.doesNotMatch(view.container.textContent || "", /first/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("keeps current-session search scoped, pages results and returns exact targets", async () => {
  const originalFetch = globalThis.fetch;
  const paths: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    paths.push(request.path);
    const nextPage = request.path.includes("cursor=next");
    const item = nextPage
      ? { id: "log:s1:9", kind: "log", sessionId: "s1", eventId: 9, snippet: "needle log", matchCount: 1 }
      : { id: "message:s1:4", kind: "message", sessionId: "s1", seq: 4, snippet: "needle message", matchCount: 1 };
    const body = { items: [item], nextCursor: nextPage ? "" : "next", hasMore: !nextPage };
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify(body), headers: {} }), { status: 200 });
  };
  const view = setup();
  const opened: Array<{ id: string; query: string }> = [];
  let closed = false;
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], currentSessionId: "s1", initialQuery: "needle", onClose() { closed = true; }, onOpenHit(hit, query) { opened.push({ id: hit.id, query }); } })); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    assert.ok(paths[0]?.includes("scope=session"));
    assert.ok(paths[0]?.includes("session=s1"));
    assert.deepEqual(new URLSearchParams(paths[0]?.split("?")[1]).getAll("types"), ["message", "log", "session", "project"]);
    const first = view.container.querySelector<HTMLButtonElement>(".search-result")!;
    await act(async () => first.click());
    assert.deepEqual(opened[0], { id: "message:s1:4", query: "needle" });
    await act(async () => view.container.querySelector<HTMLButtonElement>(".search-results-body > button.secondary")?.click());
    assert.equal(view.container.querySelectorAll(".search-result").length, 2);
    assert.ok(paths[1]?.includes("cursor=next"));
    const second = view.container.querySelectorAll<HTMLButtonElement>(".search-result")[1];
    await act(async () => second.click());
    assert.deepEqual(opened[1], { id: "log:s1:9", query: "needle" });
    await act(async () => view.container.querySelector<HTMLButtonElement>(".search-view-header .secondary")?.click());
    assert.equal(closed, true);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("scope shortcuts update an already mounted search view and discard stale responses", async () => {
  const originalFetch = globalThis.fetch;
  const paths: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    paths.push(request.path);
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [], hasMore: false }), headers: {} }), { status: 200 });
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SearchView, { sessions: [], projects: [], currentSessionId: "s1", initialQuery: "needle", scopeRequest: { scope: "session", revision: 1 }, onClose() {}, onOpenHit() {} })));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    await act(async () => view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "needle", scopeRequest: { scope: "all", revision: 2 }, onClose() {}, onOpenHit() {} })));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    await act(async () => view.root.render(createElement(SearchView, { sessions: [], projects: [], currentSessionId: "s2", initialQuery: "needle", scopeRequest: { scope: "session", revision: 3 }, onClose() {}, onOpenHit() {} })));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    assert.match(paths[0], /scope=session/);
    assert.match(paths[0], /session=s1/);
    assert.match(paths[1], /scope=all/);
    assert.match(paths[2], /scope=session/);
    assert.match(paths[2], /session=s2/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("an explicit captured project scope wins over the default scope and uses its captured path", async () => {
  const originalFetch = globalThis.fetch;
  const paths: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    paths.push(request.path);
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [], hasMore: false }), headers: {} }), { status: 200 });
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SearchView, {
      sessions: [], projects: [], initialQuery: "needle", initialScope: "all",
      currentProjectPath: "C:/work/captured",
      scopeRequest: { scope: "project", revision: 8 }, onClose() {}, onOpenHit() {},
    })));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    assert.match(paths[0], /scope=project/);
    assert.match(paths[0], /project=C%3A%2Fwork%2Fcaptured/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("F3 and Shift+F3 move focus through exact search results", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [1, 2].map((seq) => ({ id: `m:${seq}`, kind: "message", sessionId: "s1", seq, snippet: `needle ${seq}`, matchCount: 1 })), hasMore: false }), headers: {} }), { status: 200 });
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "needle", onClose() {}, onOpenHit() {} })); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    const input = view.container.querySelector<HTMLInputElement>("input[placeholder^='Search messages']")!;
    await act(async () => input.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "F3", bubbles: true })));
    assert.equal(document.activeElement, view.container.querySelector("[data-search-result='0']"));
    await act(async () => view.container.querySelector<HTMLButtonElement>("[data-search-result='0']")!.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "F3", bubbles: true })));
    assert.equal(document.activeElement, view.container.querySelector("[data-search-result='1']"));
    await act(async () => view.container.querySelector<HTMLButtonElement>("[data-search-result='1']")!.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "F3", shiftKey: true, bubbles: true })));
    assert.equal(document.activeElement, view.container.querySelector("[data-search-result='0']"));
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("copies only the active query and filters without persisting them", async () => {
  const originalDescriptor = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  let copied = "";
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: Object.assign(dom.window.navigator, { clipboard: { writeText: async (value: string) => { copied = value; } } }) });
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], currentSessionId: "s1", initialQuery: "needle", onClose() {}, onOpenHit() {} })); });
    await act(async () => view.container.querySelector<HTMLButtonElement>(".search-copy-row button")?.click());
    assert.match(copied, /q=needle/);
    assert.match(copied, /scope=session/);
    assert.match(copied, /session=s1/);
    assert.equal(view.container.querySelector("[role=status]")?.textContent, "Search filters copied.");
  } finally {
    if (originalDescriptor) Object.defineProperty(globalThis, "navigator", originalDescriptor);
    else Reflect.deleteProperty(globalThis, "navigator");
    view.cleanup();
  }
});

test("individual type chips remove only their type and an empty type selection stays empty", async () => {
  const originalFetch = globalThis.fetch;
  let requests = 0;
  globalThis.fetch = async () => { requests++; return new Response(JSON.stringify({ status: 200, body: '{"items":[]}', headers: {} }), { status: 200 }); };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "needle", onClose() {}, onOpenHit() {} })); });
    await act(async () => { view.container.querySelectorAll<HTMLInputElement>(".search-kind-filter input").forEach(toggleCheckbox); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    assert.equal(requests, 0);
    assert.match(view.container.textContent || "", /Select at least one search type/);
    const messages = view.container.querySelector<HTMLInputElement>(".search-kind-filter input")!;
    await act(async () => toggleCheckbox(messages));
    assert.equal(view.container.querySelectorAll(".search-chips button").length, 1);
    assert.match(view.container.querySelector(".search-chips")?.textContent || "", /Messages/);
    await act(async () => view.container.querySelector<HTMLButtonElement>(".search-chips button")?.click());
    assert.equal(messages.checked, false);
    assert.equal(view.container.querySelectorAll(".search-chips button").length, 0);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("relative-period pagination reuses the original time boundary", async () => {
  const originalFetch = globalThis.fetch;
  const originalNow = Date.now;
  const paths: URLSearchParams[] = [];
  let now = 1800000000000;
  Date.now = () => now;
  globalThis.fetch = async (_input, init) => {
    const path = JSON.parse(String(init?.body)).path;
    paths.push(new URL(path, "http://test").searchParams);
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [], nextCursor: paths.length === 1 ? "cursor-one" : "", hasMore: paths.length === 1 }), headers: {} }), { status: 200 });
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "needle", initialPeriod: "24h", onClose() {}, onOpenHit() {} })));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    now += 60000;
    await act(async () => ([...view.container.querySelectorAll("button")].find((button) => button.textContent === "Load more") as HTMLButtonElement).click());
    assert.equal(paths.length, 2);
    assert.equal(paths[1].get("cursor"), "cursor-one");
    assert.equal(paths[1].get("since"), paths[0].get("since"));
  } finally { Date.now = originalNow; globalThis.fetch = originalFetch; view.cleanup(); }
});

test("backward search navigation starts at the last result and respects manual focus", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [1, 2, 3].map((seq) => ({ id: `m:${seq}`, kind: "message", sessionId: "s1", seq, snippet: `needle ${seq}`, matchCount: 1 })) }), headers: {} }), { status: 200 });
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "needle", onClose() {}, onOpenHit() {} })));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    const input = view.container.querySelector(".search-query input")!;
    const buttons = view.container.querySelectorAll<HTMLButtonElement>("[data-search-result]");
    await act(async () => input.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "F3", shiftKey: true, bubbles: true })));
    assert.equal(document.activeElement, buttons[2]);
    await act(async () => buttons[0].focus());
    await act(async () => buttons[0].dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "F3", bubbles: true })));
    assert.equal(document.activeElement, buttons[1]);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("copying filters after a search keeps the resolved date and omits pagination limit", async () => {
  const originalFetch = globalThis.fetch;
  const originalDescriptor = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  let copied = "";
  let since = "";
  globalThis.fetch = async (_input, init) => {
    since = new URL(JSON.parse(String(init?.body)).path, "http://test").searchParams.get("since") || "";
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [] }), headers: {} }), { status: 200 });
  };
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: Object.assign(dom.window.navigator, { clipboard: { writeText: async (value: string) => { copied = value; } } }) });
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "needle", initialPeriod: "24h", onClose() {}, onOpenHit() {} })));
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    await act(async () => view.container.querySelector<HTMLButtonElement>(".search-copy-row button")?.click());
    const params = new URLSearchParams(copied);
    assert.ok(since);
    assert.equal(params.get("since"), since);
    assert.equal(params.has("limit"), false);
  } finally {
    globalThis.fetch = originalFetch;
    if (originalDescriptor) Object.defineProperty(globalThis, "navigator", originalDescriptor); else Reflect.deleteProperty(globalThis, "navigator");
    view.cleanup();
  }
});

test("invalid custom date warning follows the selected language immediately", async () => {
  const { setLanguage } = await import("../../i18n.ts");
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SearchView, { sessions: [], projects: [], onClose() {}, onOpenHit() {} })));
    const period = view.container.querySelectorAll<HTMLSelectElement>(".search-filter-grid select")[1];
    await act(async () => { period.value = "custom"; period.dispatchEvent(new dom.window.Event("change", { bubbles: true })); });
    const dates = view.container.querySelectorAll<HTMLInputElement>('input[type="date"]');
    function updateDate(input: HTMLInputElement, value: string) {
      const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
      const props = key ? (input as unknown as Record<string, { onChange: (event: { target: { value: string } }) => void }>)[key] : undefined;
      props?.onChange({ target: { value } });
    }
    await act(async () => { updateDate(dates[0], "2026-12-10"); updateDate(dates[1], "2026-12-01"); });
    assert.match(view.container.textContent || "", /start date must not be later/);
    await act(async () => { setLanguage("ja"); });
    assert.match(view.container.textContent || "", /開始日は終了日以前/);
  } finally { act(() => { setLanguage("en"); }); view.cleanup(); }
});

test("the detail follows the result in focus and opens where it was found", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => {
    const body = { items: [
      { id: "message:s1:4", kind: "message", sessionId: "s1", seq: 4, role: "user", snippet: "first needle", matchCount: 1 },
      { id: "message:s1:7", kind: "message", sessionId: "s1", seq: 7, role: "assistant", snippet: "second needle", matchCount: 3 },
    ], nextCursor: "", hasMore: false };
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify(body), headers: {} }), { status: 200 });
  };
  const view = setup();
  const opened: string[] = [];
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "needle", onClose() {}, onOpenHit(hit) { opened.push(hit.id); } })); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 220)); });
    const detail = () => view.container.querySelector(".search-detail")!;
    assert.ok(view.container.querySelector(".search-results.has-detail"));
    assert.match(detail().textContent || "", /first needle/);
    const second = view.container.querySelectorAll<HTMLButtonElement>(".search-result")[1];
    await act(async () => { second.dispatchEvent(new dom.window.FocusEvent("focusin", { bubbles: true })); second.focus(); });
    assert.match(detail().textContent || "", /second needle/);
    assert.match(detail().textContent || "", /Matches3/);
    await act(async () => detail().querySelector<HTMLButtonElement>(".search-detail-open")!.click());
    assert.deepEqual(opened, ["message:s1:7"]);
  } finally {
    view.cleanup();
    globalThis.fetch = originalFetch;
  }
});

test("a failed search hides the count, explains the failure and retries; the first result is marked as shown", async () => {
  const originalFetch = globalThis.fetch;
  let requests = 0;
  globalThis.fetch = async () => {
    requests++;
    if (requests === 1) return new Response(JSON.stringify({ status: 429, body: JSON.stringify({ detail: "too many requests" }), headers: {} }), { status: 200 });
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [{ id: "m:1", kind: "message", sessionId: "s1", seq: 1, snippet: "Error here", matchCount: 1 }], hasMore: false }), headers: {} }), { status: 200 });
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchView, { sessions: [], projects: [], initialQuery: "Error", onClose() {}, onOpenHit() {} })); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 230)); });
    const failure = view.container.querySelector(".search-failure")!;
    assert.ok(failure, "the failure block is shown");
    assert.match(failure.textContent || "", /limiting requests/);
    assert.doesNotMatch(view.container.querySelector(".search-results-tools")?.textContent || "", /match/, "no count while the number is unknown");
    const retry = [...failure.querySelectorAll("button")].find((button) => button.textContent === "Retry")!;
    await act(async () => { retry.click(); });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 230)); });
    assert.equal(requests, 2, "Retry runs the search again");
    assert.equal(view.container.querySelector(".search-failure"), null);
    assert.match(view.container.querySelector(".search-results-tools")?.textContent || "", /^1 match$/);
    const row = view.container.querySelector(".search-result")!;
    assert.ok(row.classList.contains("active"), "the row in the detail pane is marked");
    assert.equal(row.getAttribute("aria-current"), "true");
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
