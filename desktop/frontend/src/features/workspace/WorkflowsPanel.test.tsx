import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import WorkflowsPanel from "./WorkflowsPanel.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
const response = (payload: unknown) => new Response(JSON.stringify(payload), { status: 200 });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }

test("workflows list their steps and a run reports status, run id and opens the session", async () => {
  const originalFetch = globalThis.fetch;
  const posts: Array<{ path: string; body?: string }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    if (request.method === "POST" && request.path.includes("/workflows/check/run")) {
      posts.push(request);
      return response({ status: 200, body: JSON.stringify({ name: "check", ran: 2, runID: "run-42", sessionID: "sess-9" }), headers: {} });
    }
    if (request.path.startsWith("/api/v1/templates")) return response({ status: 200, body: JSON.stringify({ items: ["review"] }), headers: {} });
    if (request.path.startsWith("/api/v1/workflows/")) return response({ status: 200, body: JSON.stringify({ name: "check", steps: ["npm run lint", "npm test"] }), headers: {} });
    if (request.path.startsWith("/api/v1/workflows")) return response({ status: 200, body: JSON.stringify({ items: ["check"] }), headers: {} });
    return response({ status: 200, body: "{}", headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const opened: string[] = [];
  try {
    await act(async () => root.render(createElement(WorkflowsPanel, {
      cwd: "C:/work", sessionID: "s1", version: 0, visible: true, onOpenSession: (id: string) => opened.push(id),
    })));
    await flush();
    assert.match(container.textContent || "", /review/);
    assert.match(container.textContent || "", /npm run lint/);
    const runButton = [...container.querySelectorAll<HTMLButtonElement>("button")].find((node) => node.textContent?.trim() === "Run");
    assert.ok(runButton);
    await act(async () => runButton!.click());
    await flush();
    assert.equal(posts.length, 1);
    assert.deepEqual(JSON.parse(posts[0].body || "{}"), { confirm: true });
    assert.match(container.textContent || "", /All 2 step\(s\) passed/);
    assert.match(container.textContent || "", /Run run-42/);
    const open = [...container.querySelectorAll<HTMLButtonElement>("button")].find((node) => node.textContent?.includes("Open session"));
    assert.ok(open);
    await act(async () => open!.click());
    assert.deepEqual(opened, ["sess-9"]);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("a failing workflow marks the failing step without inventing output", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (request.method === "POST" && request.path.includes("/run")) {
      return new Response(JSON.stringify({ detail: "step 2 (npm test) failed: boom" }), { status: 502 });
    }
    if (request.path.startsWith("/api/v1/templates")) return response({ status: 200, body: JSON.stringify({ items: [] }), headers: {} });
    if (request.path.startsWith("/api/v1/workflows/")) return response({ status: 200, body: JSON.stringify({ name: "check", steps: ["npm run lint", "npm test"] }), headers: {} });
    if (request.path.startsWith("/api/v1/workflows")) return response({ status: 200, body: JSON.stringify({ items: ["check"] }), headers: {} });
    return response({ status: 200, body: "{}", headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(WorkflowsPanel, { cwd: "C:/work", sessionID: "s1", version: 0, visible: true })));
    await flush();
    const runButton = [...container.querySelectorAll<HTMLButtonElement>("button")].find((node) => node.textContent?.trim() === "Run");
    await act(async () => runButton!.click());
    await flush();
    assert.match(container.textContent || "", /Failed/);
    assert.equal(container.querySelectorAll(".work-pane-steps li.is-failed").length, 1);
    assert.equal(container.querySelectorAll(".work-pane-steps li.is-passed").length, 1);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("workflows show templates and saved workflows once visible with a cwd", async () => {
  const originalFetch = globalThis.fetch;
  const requested: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    requested.push(request.path.split("?", 1)[0]);
    if (request.path.startsWith("/api/v1/templates")) return response({ status: 200, body: JSON.stringify({ items: ["review"] }), headers: {} });
    if (request.path.startsWith("/api/v1/workflows/")) return response({ status: 200, body: JSON.stringify({ name: "check", steps: ["npm test"] }), headers: {} });
    if (request.path.startsWith("/api/v1/workflows")) return response({ status: 200, body: JSON.stringify({ items: ["check"] }), headers: {} });
    return response({ status: 200, body: "{}", headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(WorkflowsPanel, { cwd: "C:/work", sessionID: "s1", version: 0, visible: true })));
    await flush();
    assert.ok(requested.includes("/api/v1/templates"), "template request is sent");
    assert.ok(requested.includes("/api/v1/workflows"), "workflow request is sent");
    assert.match(container.textContent || "", /review/);
    assert.match(container.textContent || "", /npm test/);
    assert.doesNotMatch(container.textContent || "", /Loading templates/);
    assert.doesNotMatch(container.textContent || "", /Loading workflows/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("workflows show an explanatory empty state instead of loading when there is no workspace", async () => {
  const originalFetch = globalThis.fetch;
  const requested: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    requested.push(request.path.split("?", 1)[0]);
    return response({ status: 200, body: JSON.stringify({ items: [] }), headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(WorkflowsPanel, { cwd: "", sessionID: "", version: 0, visible: true })));
    await flush();
    assert.equal(requested.length, 0, "no request is sent without a workspace");
    assert.doesNotMatch(container.textContent || "", /Loading templates/);
    assert.doesNotMatch(container.textContent || "", /Loading workflows/);
    assert.match(container.textContent || "", /Choose a workspace to view its templates and workflows/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
