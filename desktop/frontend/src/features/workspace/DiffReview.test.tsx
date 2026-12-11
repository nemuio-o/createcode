import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import DiffReview from "./DiffReview.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  Node: dom.window.Node,
  Event: dom.window.Event,
  MouseEvent: dom.window.MouseEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
});
Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });

const savedComment = {
  id: 1,
  session_id: "session-a",
  file: "a.go",
  line: 1,
  side: "new",
  body: "Please fix this line",
  old_line: 0,
  new_line: 1,
  code: "new line",
  revision: "base-revision",
  resolved: false,
  anchor_state: "matched",
  response_run_id: "run-failed",
  response_state: "failed",
};

async function flush() {
  await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
}

test("DiffReview retries only a saved comment response and reuses its key after an unknown result", async () => {
  const originalFetch = globalThis.fetch;
  const requests: Array<{ method: string; path: string; body?: string; headers: Record<string, string> }> = [];
  let retryCalls = 0;
  globalThis.fetch = async (_input, init) => {
    const bridgeRequest = JSON.parse(String(init?.body)) as {
      method: string;
      path: string;
      body?: string;
      headers?: Record<string, string>;
    };
    requests.push({
      method: bridgeRequest.method,
      path: bridgeRequest.path,
      ...(bridgeRequest.body ? { body: bridgeRequest.body } : {}),
      headers: bridgeRequest.headers || {},
    });
    let status = 200;
    let body = JSON.stringify({ items: [savedComment] });
    if (bridgeRequest.path.endsWith("/comments/1/respond")) {
      retryCalls++;
      if (retryCalls === 1) {
        status = 503;
        body = JSON.stringify({ detail: "synthetic response admission failure" });
      } else {
        status = 202;
        body = JSON.stringify({ comment: { ...savedComment, response_run_id: "run-retried", response_state: "pending" }, runID: "run-retried" });
      }
    }
    return new Response(JSON.stringify({ status, body, headers: {} }), { status: 200 });
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(DiffReview, {
      sessionID: "session-a",
      diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old line\n+new line\n",
      visibleDiff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old line\n+new line\n",
      version: 0,
      onReply: () => {},
      initialScroll: 0,
      onScroll: () => {},
    })));
    await flush();
    const retry = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Retry assistant response"));
    assert.ok(retry, "a failed assistant response exposes an explicit retry action");

    await act(async () => { retry.click(); await flush(); });
    assert.match(container.textContent || "", /Comment remains saved/);
    const retryAgain = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Retry assistant response"));
    assert.ok(retryAgain, "a failed retry keeps the saved comment retryable");
    await act(async () => { retryAgain.click(); await flush(); });

    const responsePosts = requests.filter((request) => request.method === "POST" && request.path.endsWith("/comments/1/respond"));
    assert.equal(responsePosts.length, 2);
    assert.equal(responsePosts[0].body, "{}");
    assert.equal(responsePosts[1].body, "{}");
    assert.equal(responsePosts[0].headers["Idempotency-Key"], responsePosts[1].headers["Idempotency-Key"], "ambiguous retry reuses the same idempotency key");
    assert.equal(requests.filter((request) => request.method === "POST" && request.path.endsWith("/comments")).length, 0, "retry does not create another comment");
    assert.equal(requests.filter((request) => request.method === "PATCH").length, 0, "retry does not change resolution state");
    assert.match(container.textContent || "", /Please fix this line/);
    assert.match(container.textContent || "", /Unresolved/);
  } finally {
    act(() => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("DiffReview can reopen a resolved comment after the resolve request settles", async () => {
  const originalFetch = globalThis.fetch;
  const requests: Array<{ method: string; path: string; body?: string; headers: Record<string, string> }> = [];
  let resolved = false;
  let etagVersion = 0;
  globalThis.fetch = async (_input, init) => {
    const bridgeRequest = JSON.parse(String(init?.body)) as {
      method: string;
      path: string;
      body?: string;
      headers?: Record<string, string>;
    };
    requests.push({
      method: bridgeRequest.method,
      path: bridgeRequest.path,
      ...(bridgeRequest.body ? { body: bridgeRequest.body } : {}),
      headers: bridgeRequest.headers || {},
    });

    let body = JSON.stringify({ items: [{ ...savedComment, resolved }] });
    let headers: Record<string, string> = {};
    if (bridgeRequest.path.endsWith("/comments/1")) {
      if (bridgeRequest.method === "PATCH") {
        const update = JSON.parse(bridgeRequest.body || "{}") as { resolved?: boolean };
        resolved = Boolean(update.resolved);
        etagVersion++;
        body = JSON.stringify({ comment: { ...savedComment, resolved } });
      } else {
        body = JSON.stringify({ comment: { ...savedComment, resolved } });
        headers = { ETag: `"comment-v${etagVersion}"` };
      }
    }
    return new Response(JSON.stringify({ status: 200, body, headers }), { status: 200 });
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(DiffReview, {
      sessionID: "session-a",
      diff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old line\n+new line\n",
      visibleDiff: "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old line\n+new line\n",
      version: 0,
      onReply: () => {},
      initialScroll: 0,
      onScroll: () => {},
    })));
    await flush();

    const resolve = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Resolve"));
    assert.ok(resolve);
    await act(async () => { resolve.click(); await flush(); });
    assert.doesNotMatch(container.textContent || "", /Please fix this line/, "resolved comments are hidden by default");

    const showResolved = container.querySelector<HTMLInputElement>('input[type="checkbox"]');
    assert.ok(showResolved);
    await act(async () => { showResolved.click(); await flush(); });
    assert.match(container.textContent || "", /Resolved/);

    const reopen = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Reopen"));
    assert.ok(reopen);
    assert.equal(reopen.disabled, false, "Reopen is enabled after Resolve and refresh have completed");
    await act(async () => { reopen.click(); await flush(); });

    const resolveAgain = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Resolve"));
    assert.ok(resolveAgain);
    assert.match(container.textContent || "", /Unresolved/);
    const patches = requests.filter((request) => request.method === "PATCH");
    assert.equal(patches.length, 2);
    assert.deepEqual(patches.map((request) => JSON.parse(request.body || "{}")), [{ resolved: true }, { resolved: false }]);
    assert.deepEqual(patches.map((request) => request.headers["If-Match"]), ['"comment-v0"', '"comment-v1"']);
  } finally {
    act(() => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("DiffReview shows old and new text side by side when the diff area is wide", async () => {
  const originalFetch = globalThis.fetch;
  const originalObserver = (globalThis as { ResizeObserver?: unknown }).ResizeObserver;
  let report: ((width: number) => void) | undefined;
  (globalThis as { ResizeObserver?: unknown }).ResizeObserver = class {
    constructor(private readonly callback: (entries: Array<{ contentRect: { width: number } }>) => void) {}
    observe() { report = (width) => this.callback([{ contentRect: { width } }]); }
    disconnect() { report = undefined; }
  };
  globalThis.fetch = async () => new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [] }), headers: {} }), { status: 200 });
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const diff = "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@\n keep\n-old line\n+new line\n";
  try {
    act(() => root.render(createElement(DiffReview, { sessionID: "session-a", diff, visibleDiff: diff, version: 0, onReply: () => {}, initialScroll: 0, onScroll: () => {} })));
    await flush();
    assert.equal(container.querySelector(".review-split-row"), null, "narrow by default: one column");
    await act(async () => { report?.(800); await flush(); });
    const rows = [...container.querySelectorAll(".review-split-row")];
    assert.equal(rows.length, 2);
    assert.deepEqual(rows.map((row) => [...row.querySelectorAll("code")].map((code) => code.textContent)), [["keep", "keep"], ["old line", "new line"]]);
    assert.equal(rows[0].querySelectorAll("button.line-comment").length, 1, "an unchanged line is commented on from one side only");
    await act(async () => { report?.(600); await flush(); });
    assert.equal(container.querySelector(".review-split-row"), null);
  } finally {
    act(() => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
    (globalThis as { ResizeObserver?: unknown }).ResizeObserver = originalObserver;
  }
});
