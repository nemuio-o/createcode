import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import WorktreesPanel from "./WorktreesPanel.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  IS_REACT_ACT_ENVIRONMENT: true,
});
const response = (payload: unknown) => new Response(JSON.stringify(payload), { status: 200 });
const envelope = (value: unknown) => response({ status: 200, body: JSON.stringify(value), headers: {} });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }

test("Worktrees lists the repository worktrees when visible with a cwd", async () => {
  const originalFetch = globalThis.fetch;
  const requested: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    requested.push(request.path.split("?", 1)[0]);
    if (request.path.startsWith("/api/v1/worktrees"))
      return envelope({ items: [
        { path: "/repo", branch: "main", detached: false, current: true },
        { path: "/repo/.createcode/worktrees/fix-login", branch: "cc/fix-login", detached: false, current: false },
      ] });
    return envelope({ items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(WorktreesPanel, { cwd: "/repo", sessionID: "s1", version: 0, visible: true })));
    await flush();
    assert.ok(requested.includes("/api/v1/worktrees"), "worktree request is sent");
    assert.match(container.textContent || "", /cc\/fix-login/);
    assert.match(container.textContent || "", /main checkout/);
    assert.doesNotMatch(container.textContent || "", /Loading worktrees/);
  } finally { await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch; }
});

test("Worktrees shows an explanatory empty state instead of loading when there is no workspace", async () => {
  const originalFetch = globalThis.fetch;
  const requested: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    requested.push(request.path.split("?", 1)[0]);
    return envelope({ items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(WorktreesPanel, { cwd: "", sessionID: "", version: 0, visible: true })));
    await flush();
    assert.equal(requested.length, 0, "no request is sent without a workspace");
    assert.doesNotMatch(container.textContent || "", /Loading worktrees/);
    assert.match(container.textContent || "", /Choose a workspace to manage its worktrees/);
  } finally { await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch; }
});

test("Worktrees offers a retry and does not stay on loading when the request fails", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => new Response(JSON.stringify({ detail: "boom" }), { status: 502 });
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(WorktreesPanel, { cwd: "/repo", sessionID: "s1", version: 0, visible: true })));
    await flush();
    assert.doesNotMatch(container.textContent || "", /Loading worktrees/);
    assert.match(container.textContent || "", /Retry/);
  } finally { await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch; }
});
