import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { StorageOverview } from "./StorageOverview.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function response(status: number, body: unknown = {}) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

test("shows only server-reported storage measurements and refreshes on request", async () => {
  const originalFetch = globalThis.fetch;
  let reads = 0;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    assert.equal(request.method, "GET");
    assert.equal(request.path, "/api/v1/storage");
    reads++;
    return response(200, { page_size: 4096, page_count: 4, free_pages: 1, db_bytes: reads * 16384, reclaim_bytes: 4096, sessions: 2, archived: 1, trashed: 0, messages: 7, message_bytes: 1536, projects: 3, agents: 1 });
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(StorageOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /16 KiB/);
    assert.match(view.container.textContent || "", /7 messages · 1\.5 KiB/);
    assert.match(view.container.textContent || "", /Provider and model token totals, costs, budget controls, and cache usage are not available/);
    assert.equal(view.container.querySelectorAll("dt").length, 8);
    const refresh = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Refresh")!;
    await act(async () => { refresh.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(reads, 2);
    assert.match(view.container.textContent || "", /32 KiB/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("keeps a failed storage request distinct from an empty measurement", async () => {
  const originalFetch = globalThis.fetch;
  let fail = true;
  let reads = 0;
  globalThis.fetch = async () => {
    reads++;
    return fail ? response(503, { detail: "isolated storage failure" }) : response(200, { page_size: 4096, page_count: 1, free_pages: 0, db_bytes: 4096, reclaim_bytes: 0, sessions: 0, archived: 0, trashed: 0, messages: 0, message_bytes: 0, projects: 0, agents: 0 });
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(StorageOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Could not load storage measurements/);
    assert.equal(view.container.querySelector(".storage-overview-grid"), null);
    fail = false;
    const retry = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Retry loading")!;
    await act(async () => { retry.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(reads, 2);
    assert.match(view.container.textContent || "", /Database size/);
    assert.match(view.container.textContent || "", /0 messages · 0 B/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("rejects incomplete storage responses instead of filling missing values with zero", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => response(200, { db_bytes: 0 });
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(StorageOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /invalid storage measurements/);
    assert.equal(view.container.querySelector(".storage-overview-grid"), null);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("language switch translates the loaded storage view without refetching", async () => {
  const { setLanguage } = await import("../../i18n.ts");
  const originalFetch = globalThis.fetch;
  let requests = 0;
  globalThis.fetch = async () => { requests++; return response(200, { page_size: 4096, page_count: 1, free_pages: 0, db_bytes: 4096, reclaim_bytes: 0, sessions: 0, archived: 0, trashed: 0, messages: 2, message_bytes: 0, projects: 0, agents: 0 }); };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(StorageOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Database size/);
    await act(async () => { setLanguage("ja"); });
    assert.match(view.container.textContent || "", /データベース容量/);
    assert.match(view.container.textContent || "", /2 件/);
    assert.equal(requests, 1);
    await act(async () => { setLanguage("en"); });
    assert.match(view.container.textContent || "", /Database size/);
  } finally { await act(async () => { setLanguage("en"); }); globalThis.fetch = originalFetch; view.cleanup(); }
});
