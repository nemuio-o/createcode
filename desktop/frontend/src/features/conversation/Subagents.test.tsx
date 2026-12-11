import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { RunDetail } from "../../api";
import { Subagents } from "./Subagents.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
const response = (payload: unknown) => new Response(JSON.stringify(payload), { status: 200 });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }

const child = {
  ID: "child-1", SessionID: "s1", ParentRunID: "parent-1", AgentName: "reviewer", Status: "completed",
  Prompt: "look at the diff", CWD: "C:/work", Error: "", CreatedAt: 1000, UpdatedAt: 5500, EndedAt: 5500,
};

test("subagents list the child runs with agent, status and duration", async () => {
  const originalFetch = globalThis.fetch;
  const seen: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    seen.push(request.path);
    return response({ status: 200, body: JSON.stringify({ items: [child] }), headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(Subagents, { runID: "parent-1", parentStatus: "completed" })));
    await flush();
    assert.match(container.textContent || "", /1 subagent/);
    assert.match(container.textContent || "", /reviewer/);
    assert.match(container.textContent || "", /Completed/);
    assert.match(container.textContent || "", /4\.5 s/);
    assert.equal(seen.some((path) => path.includes("parent=parent-1")), true);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("a child run opens the shared run detail on demand", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => response({ status: 200, body: JSON.stringify({ items: [child] }), headers: {} });
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const detail: RunDetail = {
    run: { ID: "child-1", SessionID: "s1", ParentRunID: "parent-1", Status: "completed", Prompt: "look at the diff", CWD: "C:/work", Error: "", UpdatedAt: 5500, CreatedAt: 1000, EndedAt: 5500 },
    intents: null, duration_ms: 4500, pending: 0, tool_counts: {},
  };
  let requested = "";
  try {
    await act(async () => root.render(createElement(Subagents, {
      runID: "parent-1",
      parentStatus: "completed",
      onLoadRunDetail: async (id: string) => { requested = id; return detail; },
    })));
    await flush();
    const toggle = container.querySelector<HTMLButtonElement>("button[aria-expanded]");
    assert.ok(toggle);
    await act(async () => toggle!.click());
    await flush();
    assert.equal(requested, "child-1");
    assert.match(container.textContent || "", /Tool operations/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("no child runs renders nothing", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => response({ status: 200, body: JSON.stringify({ items: [] }), headers: {} });
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(Subagents, { runID: "parent-1", parentStatus: "completed" })));
    await flush();
    assert.equal(container.querySelector(".subagents"), null);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
