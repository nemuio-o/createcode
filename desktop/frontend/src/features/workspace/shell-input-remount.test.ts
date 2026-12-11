import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { ShellDeliveryNotice, useShellInputBlocked } from "./ShellDeliveryNotice.ts";
import { shellInputQueue, ShellInputQueue, ShellInputQueueStatus } from "./shellInputQueue.ts";
import { restoreUnknownDeliveries, unknownDeliveryLedger } from "./safety.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", {
  url: "http://localhost",
});
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  MouseEvent: dom.window.MouseEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
});
Object.defineProperty(globalThis, "navigator", {
  configurable: true,
  value: dom.window.navigator,
});

function ShellInputHarness({ queue, identity }: { queue: ShellInputQueue; identity: string }) {
  const blocked = useShellInputBlocked(identity);
  return createElement(
    "div",
    null,
    createElement(ShellDeliveryNotice, { identity }),
    createElement(ShellInputQueueStatus, { queue }),
    createElement("button", { onClick: () => queue.enqueue("input 2") }, "Send input 2"),
    createElement("textarea", { disabled: blocked }),
  );
}

function controls(container: HTMLElement, queue: ShellInputQueue, identity: string) {
  const root = createRoot(container);
  act(() => root.render(createElement(ShellInputHarness, { queue, identity })));
  return root;
}

test("Shell input order survives panel unmount while the first request is pending", async () => {
  const identity = JSON.stringify(["server", "cwd", "session", "terminal-remount-order"]);
  const calls: string[] = [];
  let releaseFirst!: () => void;
  const firstResponse = new Promise<void>((resolve) => (releaseFirst = resolve));
  const queue = new ShellInputQueue(identity, async (item) => {
    calls.push(item.text);
    if (calls.length === 1) await firstResponse;
  });
  const container = document.createElement("div");
  document.body.append(container);
  let root = controls(container, queue, identity);
  act(() => assert.equal(queue.enqueue("input 1"), true));
  assert.deepEqual(calls, ["input 1"]);
  act(() => root.unmount());

  root = controls(container, queue, identity);
  act(() => container.querySelector("button")?.dispatchEvent(new MouseEvent("click", { bubbles: true })));
  assert.deepEqual(calls, ["input 1"]);
  await act(async () => {
    releaseFirst();
    await firstResponse;
    await new Promise((resolve) => setImmediate(resolve));
  });
  assert.deepEqual(calls, ["input 1", "input 2"]);
  act(() => root.unmount());
  container.remove();
});

test("unknown first delivery discards remounted input 2 and leaves terminal blocked", async () => {
  const identity = JSON.stringify(["server", "cwd", "session", "terminal-remount-timeout"]);
  const calls: string[] = [];
  let rejectFirst!: (error: Error) => void;
  const firstResponse = new Promise<void>((_, reject) => (rejectFirst = reject));
  const queue = new ShellInputQueue(identity, async (item) => {
    calls.push(item.text);
    if (calls.length === 1) await firstResponse;
  });
  const container = document.createElement("div");
  document.body.append(container);
  let root = controls(container, queue, identity);
  act(() => assert.equal(queue.enqueue("input 1"), true));
  act(() => root.unmount());
  root = controls(container, queue, identity);
  act(() => container.querySelector("button")?.dispatchEvent(new MouseEvent("click", { bubbles: true })));
  await act(async () => {
    rejectFirst(Object.assign(new Error("timed out"), { status: 0 }));
    await firstResponse.catch(() => undefined);
    await new Promise((resolve) => setImmediate(resolve));
  });

  const notice = container.querySelector('[role="alert"]')?.textContent || "";
  assert.deepEqual(calls, ["input 1"]);
  assert.equal(unknownDeliveryLedger().get(identity)?.queuedDiscarded, true);
  assert.match(notice, /may have executed/);
  assert.match(notice, /Additional queued input was discarded/);
  assert.equal((container.querySelector("textarea") as HTMLTextAreaElement).disabled, true);
  act(() => root.unmount());
  container.remove();
});

test("a pending Shell delivery ID survives app remount without persisting command text", async () => {
  const identity = JSON.stringify(["http://127.0.0.1:8090", "cwd", "session", "terminal-restart"]);
  const command = "private command text must stay in memory";
  let rejectRequest!: (error: Error) => void;
  const request = new Promise<void>((_, reject) => { rejectRequest = reject; });
  const queue = new ShellInputQueue(identity, () => request);
  window.localStorage.removeItem("createcode.shell-delivery.v1");
  assert.equal(queue.enqueue(command), true);
  await new Promise((resolve) => setImmediate(resolve));
  const stored = window.localStorage.getItem("createcode.shell-delivery.v1") || "";
  assert.match(stored, /terminal-restart/);
  assert.doesNotMatch(stored, /private command text/);
  const operations = unknownDeliveryLedger().operationIDs(identity);
  assert.equal(operations.length, 1);
  restoreUnknownDeliveries();
  assert.equal(unknownDeliveryLedger().has(identity), true);
  assert.deepEqual(unknownDeliveryLedger().operationIDs(identity), operations);
  await act(async () => {
    rejectRequest(Object.assign(new Error("connection lost"), { status: 0 }));
    await request.catch(() => undefined);
    await new Promise((resolve) => setImmediate(resolve));
  });
  assert.equal(unknownDeliveryLedger().has(identity), true);
  unknownDeliveryLedger().acknowledge(identity);
});

test("a restored Shell delivery queries the server record without unlocking input", async () => {
  const identity = JSON.stringify(["http://127.0.0.1:8090", "cwd", "session", "terminal-status"]);
  window.localStorage.setItem("createcode.shell-delivery.v1", JSON.stringify([{ identity, operationIDs: ["123e4567-e89b-12d3-a456-426614174000"], queuedDiscarded: false }]));
  restoreUnknownDeliveries();
  const originalFetch = globalThis.fetch;
  let requestedPath = "";
  globalThis.fetch = (async (_input: RequestInfo | URL, init?: RequestInit) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    requestedPath = request.path;
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ state: "response-stored", httpStatus: 200 }), headers: {} }), { status: 200 });
  }) as typeof fetch;
  try {
    shellInputQueue(identity, "terminal-status");
    await new Promise((resolve) => setImmediate(resolve));
    assert.match(requestedPath, /input-status\/123e4567-e89b-12d3-a456-426614174000$/);
    assert.equal(unknownDeliveryLedger().get(identity)?.serverState, "response-stored (200)");
    assert.equal(unknownDeliveryLedger().has(identity), true);
  } finally {
    globalThis.fetch = originalFetch;
    unknownDeliveryLedger().acknowledge(identity);
  }
});

test("changing servers while input is pending quarantines the old terminal and drops its queue", async () => {
  const identity = JSON.stringify(["server-old", "cwd", "session", "terminal-switch"]);
  let release!: () => void;
  const first = new Promise<void>((resolve) => (release = resolve));
  const sent: string[] = [];
  const queue = new ShellInputQueue(identity, async (item) => {
    sent.push(item.text);
    if (sent.length === 1) await first;
  });
  const container = document.createElement("div"); document.body.append(container);
  let root = controls(container, queue, identity);
  act(() => queue.enqueue("old server input 1"));
  act(() => container.querySelector("button")?.dispatchEvent(new MouseEvent("click", { bubbles: true })));
  await act(async () => {
    queue.connectionChanging();
    release();
    await first;
    await new Promise((resolve) => setImmediate(resolve));
  });
  assert.deepEqual(sent, ["old server input 1"]);
  assert.equal(unknownDeliveryLedger().get(identity)?.queuedDiscarded, true);
  assert.match(container.querySelector('[role="alert"]')?.textContent || "", /may have executed/);
  act(() => root.unmount()); container.remove();
});

test("queued Shell input expires after five minutes and the discard remains visible", async () => {
  const identity = JSON.stringify(["server", "cwd", "session", "terminal-expiry"]);
  let now = 1_000;
  let release!: () => void;
  const first = new Promise<void>((resolve) => (release = resolve));
  const sent: string[] = [];
  const queue = new ShellInputQueue(identity, async (item) => {
    sent.push(item.text);
    if (sent.length === 1) await first;
  }, () => now);
  const container = document.createElement("div"); document.body.append(container);
  const root = controls(container, queue, identity);
  act(() => { queue.enqueue("input 1"); queue.enqueue("input 2"); });
  now += 5 * 60_000 + 1;
  await act(async () => {
    release();
    await first;
    await new Promise((resolve) => setImmediate(resolve));
  });
  assert.deepEqual(sent, ["input 1"]);
  assert.match(container.querySelector('[role="status"]')?.textContent || "", /discarded after waiting more than 5 minutes/);
  act(() => root.unmount()); container.remove();
});

test("corrupt restored delivery data keeps Shell input fail closed", async () => {
  const identity = JSON.stringify(["server", "cwd", "session", "terminal-corrupt-storage"]);
  const sent: string[] = [];
  window.localStorage.setItem("createcode.shell-delivery.v1", "not-json");
  restoreUnknownDeliveries();
  const queue = new ShellInputQueue(identity, async (item) => { sent.push(item.text); });
  assert.equal(queue.enqueue("must not execute"), true);
  await new Promise((resolve) => setImmediate(resolve));
  assert.deepEqual(sent, []);
  assert.match(queue.snapshot().error, /safety record could not be saved/);
  assert.doesNotMatch(window.localStorage.getItem("createcode.shell-delivery.v1") || "", /must not execute/);
});
