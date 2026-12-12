import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { MemorySettings } from "./MemorySettings.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type Call = { method: string; path: string; body?: string };

function bridgeResponse(status: number, body: unknown) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

test("memory shows suggestions and adds one only when Add to memory is pressed", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  let memory = "# existing\n";
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path === "/api/v1/sessions/s-1/memory-suggestions") {
      return bridgeResponse(200, { items: [{ text: "Always run the tests before committing.", seq: 4 }] });
    }
    if (call.path.startsWith("/api/v1/memory") && call.method === "GET") return bridgeResponse(200, { text: memory });
    if (call.path.startsWith("/api/v1/memory") && call.method === "POST") {
      memory += JSON.parse(String(call.body)).text + "\n";
      return bridgeResponse(204, {});
    }
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(MemorySettings, { cwd: "/work/a", sessionId: "s-1" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Always run the tests before committing\./);
    assert.match(view.container.textContent || "", /# existing/);
    assert.equal(calls.some((call) => call.method === "POST"), false);

    const add = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Add to memory")!;
    await act(async () => { add.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const post = calls.find((call) => call.method === "POST")!;
    assert.deepEqual(JSON.parse(String(post.body)), { text: "Always run the tests before committing." });
    assert.match(view.container.textContent || "", /Added to project memory\./);
    assert.match(view.container.textContent || "", /No new suggestions from this conversation\./);
    const memoryListText = [...view.container.querySelectorAll(".phase4-list")].at(-1)?.textContent || "";
    assert.match(memoryListText, /Always run the tests before committing\./);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("memory dismissal removes a suggestion without saving", async () => {
  const originalFetch = globalThis.fetch;
  let posts = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    if (call.method === "POST") posts++;
    if (call.path === "/api/v1/sessions/s-1/memory-suggestions") return bridgeResponse(200, { items: [{ text: "Never force-push.", seq: 1 }] });
    if (call.path.startsWith("/api/v1/memory")) return bridgeResponse(200, { text: "" });
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(MemorySettings, { cwd: "/work/a", sessionId: "s-1" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const dismiss = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Dismiss")!;
    await act(async () => { dismiss.click(); });
    assert.doesNotMatch(view.container.textContent || "", /Never force-push\./);
    assert.match(view.container.textContent || "", /No new suggestions from this conversation\./);
    assert.equal(posts, 0);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("memory explains an empty state when no session is open", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => { throw new Error("network should not be called"); };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(MemorySettings, { cwd: "", sessionId: "" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Open a conversation to see memory suggestions\./);
    assert.match(view.container.textContent || "", /Open a conversation or project to read its memory\./);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
