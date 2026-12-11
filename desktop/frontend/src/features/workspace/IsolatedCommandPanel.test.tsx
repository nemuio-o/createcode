import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import IsolatedCommandPanel from "./IsolatedCommandPanel.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  sessionStorage: dom.window.sessionStorage,
  HTMLElement: dom.window.HTMLElement,
  IS_REACT_ACT_ENVIRONMENT: true,
});

type BridgeRequest = { method: string; path: string; body?: string; headers?: Record<string, string> };
const bridgeResponse = (status: number, payload: unknown) => new Response(JSON.stringify({ status, body: JSON.stringify(payload), headers: {} }), { status: 200 });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }
function mount(container: HTMLElement): Root {
  return createRoot(container);
}
async function show(root: Root) {
  await act(async () => {
    root.render(createElement(IsolatedCommandPanel, { cwd: "C:\\work\\repo", sessionID: "session-a", server: "http://server.test" }));
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}
function enterCommand(container: HTMLElement, command: string) {
  const textarea = container.querySelector<HTMLTextAreaElement>("textarea[aria-label='Isolated command']")!;
  textarea.value = command;
  const key = Object.keys(textarea).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (textarea as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ target: { value: command } } as never);
}
function buttonWithText(container: HTMLElement, text: string): HTMLButtonElement {
  const button = [...container.querySelectorAll("button")].find((item) => item.textContent === text);
  assert.ok(button, `button not found: ${text}`);
  return button;
}
function successfulResult() {
  return { isError: false, output: "ok", stdout: "ok", stderr: "", exitCode: 0, timedOut: false, appContainerEnforced: true, allowReadDirs: [], worktree: "C:\\cache\\isolates\\repo\\desktop-run", isolationPath: "C:\\cache\\isolates\\repo\\desktop-run", created: true, cleaned: true };
}

test("runs only after an explicit click and shows strict isolation result", async () => {
  const originalFetch = globalThis.fetch;
  sessionStorage.clear();
  const calls: BridgeRequest[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as BridgeRequest;
    calls.push(request);
    if (request.method === "GET") return bridgeResponse(200, { available: true, adminScope: true, platform: "windows", managedDir: "C:\\cache\\isolates", networkAccess: false, appContainerNeeded: true });
    return bridgeResponse(200, successfulResult());
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await show(root);
    assert.equal(calls.length, 1);
    assert.equal(calls[0].method, "GET");
    const capability = new URL(calls[0].path, "http://server.test");
    assert.equal(capability.pathname, "/api/v1/isolate");
    assert.equal(capability.searchParams.get("cwd"), "C:\\work\\repo");
    assert.equal(capability.searchParams.get("sessionID"), "session-a");
    await act(async () => enterCommand(container, "echo isolated"));
    assert.equal(buttonWithText(container, "Run in isolation").disabled, false);
    await act(async () => {
      const run = buttonWithText(container, "Run in isolation");
      run.click();
      run.click();
    });
    await flush();
    assert.equal(calls.filter((call) => call.method === "POST").length, 1);
    const post = calls.find((call) => call.method === "POST")!;
    const body = JSON.parse(post.body || "{}") as Record<string, unknown>;
    assert.equal(post.path, "/api/v1/isolate");
    assert.equal(body.cwd, "C:\\work\\repo");
    assert.equal(body.sessionID, "session-a");
    assert.equal(body.command, "echo isolated");
    assert.equal(body.keep, false);
    assert.match(String(body.name), /^desktop-[a-f0-9]{12}$/);
    assert.match(post.headers?.["Idempotency-Key"] || "", /^[0-9a-f-]{36}$/i);
    assert.match(container.textContent || "", /AppContainer enforced/);
    assert.match(container.textContent || "", /No additional read paths were granted/);
    assert.match(container.textContent || "", /C:\\cache\\isolates\\repo\\desktop-run/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("a lost response is checked with the persisted same key and same body", async () => {
  const originalFetch = globalThis.fetch;
  sessionStorage.clear();
  const calls: BridgeRequest[] = [];
  let loseFirstResponse = true;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as BridgeRequest;
    calls.push(request);
    if (request.method === "GET") return bridgeResponse(200, { available: true, adminScope: true, platform: "windows" });
    if (loseFirstResponse) {
      loseFirstResponse = false;
      throw new TypeError("response lost");
    }
    return bridgeResponse(200, successfulResult());
  };
  const container = document.createElement("div"); document.body.append(container);
  let root = mount(container);
  try {
    await show(root);
    await act(async () => enterCommand(container, "echo once"));
    await act(async () => buttonWithText(container, "Run in isolation").click());
    await flush();
    assert.match(container.textContent || "", /Result not confirmed/);
    assert.equal(calls.filter((call) => call.method === "POST").length, 1);
    const first = calls.find((call) => call.method === "POST")!;
    await act(async () => root.unmount());
    root = mount(container);
    await show(root);
    const check = [...container.querySelectorAll("button")].find((button) => button.textContent === "Check this run");
    assert.ok(check);
    await act(async () => check.click());
    await flush();
    const posts = calls.filter((call) => call.method === "POST");
    assert.equal(posts.length, 2);
    assert.equal(posts[1].headers?.["Idempotency-Key"], first.headers?.["Idempotency-Key"]);
    assert.equal(posts[1].body, first.body);
    assert.match(container.textContent || "", /Exit code 0/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("a 5xx result blocks replay because the server does not retain failed idempotency records", async () => {
  const originalFetch = globalThis.fetch;
  sessionStorage.clear();
  const calls: BridgeRequest[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as BridgeRequest;
    calls.push(request);
    return request.method === "GET"
      ? bridgeResponse(200, { available: true, adminScope: true, platform: "windows" })
      : bridgeResponse(500, { title: "isolate failed", detail: "cleanup failed" });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await show(root);
    await act(async () => enterCommand(container, "echo possibly-ran"));
    await act(async () => buttonWithText(container, "Run in isolation").click());
    await flush();
    assert.match(container.textContent || "", /unsafe-to-retry/);
    assert.equal([...container.querySelectorAll("button")].some((button) => /Run/.test(button.textContent || "")), false);
    assert.equal(calls.filter((call) => call.method === "POST").length, 1);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("unsupported platforms fail closed without posting a command", async () => {
  const originalFetch = globalThis.fetch;
  sessionStorage.clear();
  const calls: BridgeRequest[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as BridgeRequest;
    calls.push(request);
    return bridgeResponse(200, { available: false, adminScope: true, platform: "linux", appContainerNeeded: true });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await show(root);
    assert.match(container.textContent || "", /No normal-privilege fallback/);
    assert.equal(calls.filter((call) => call.method === "POST").length, 0);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("an uncertain request older than the server idempotency window cannot be replayed", async () => {
  const originalFetch = globalThis.fetch;
  sessionStorage.clear();
  const requestKey = `createcode.isolated-command:${encodeURIComponent(JSON.stringify(["http://server.test", "C:\\work\\repo", "session-a"]))}`;
  sessionStorage.setItem(requestKey, JSON.stringify({
    key: "request-key",
    createdAt: Date.now() - 24 * 60 * 60 * 1000,
    body: { sessionID: "session-a", cwd: "C:\\work\\repo", name: "desktop-old", command: "echo once", keep: false },
    phase: "unknown",
    error: "response lost",
  }));
  const calls: BridgeRequest[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as BridgeRequest;
    calls.push(request);
    return bridgeResponse(200, { available: true, adminScope: true, platform: "windows" });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await show(root);
    assert.match(container.textContent || "", /server may have expired its idempotency record/);
    assert.equal([...container.querySelectorAll("button")].some((button) => /Run|Check this run/.test(button.textContent || "")), false);
    assert.equal(calls.filter((call) => call.method === "POST").length, 0);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("an unreadable prior request record blocks another isolated command", async () => {
  const originalFetch = globalThis.fetch;
  sessionStorage.clear();
  const requestKey = `createcode.isolated-command:${encodeURIComponent(JSON.stringify(["http://server.test", "C:\\work\\repo", "session-a"]))}`;
  sessionStorage.setItem(requestKey, "not-json");
  const calls: BridgeRequest[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as BridgeRequest;
    calls.push(request);
    return bridgeResponse(200, { available: true, adminScope: true, platform: "windows" });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await show(root);
    assert.match(container.textContent || "", /saved request record is unreadable/);
    assert.equal([...container.querySelectorAll("button")].some((button) => /Run|Check this run/.test(button.textContent || "")), false);
    assert.equal(calls.filter((call) => call.method === "POST").length, 0);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
