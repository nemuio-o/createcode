import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { SearchSettings } from "./SearchSettings.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type Call = { method: string; path: string; body?: unknown; headers?: Record<string, string> };

function bridgeResponse(status: number, body: unknown, headers: Record<string, string> = { ETag: '"settings-v1"' }) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers }), { status: 200 });
}

function settingsBody(overrides: Record<string, unknown> = {}) {
  return {
    canEditUserConfig: true,
    desktopControl: false,
    desktopAllowedApps: [],
    keepAwake: false,
    editorCommand: "",
    handoverFiles: ["HANDOFF.md"],
    folderModes: {},
    searxngURL: "",
    ...overrides,
  };
}

function setInputValue(input: HTMLInputElement, value: string) {
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ target: { value } } as never);
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

test("search settings save the URL and report a successful connection check inline", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, settingsBody({ searxngURL: "http://old.example" }));
    if (call.path === "/api/v1/settings" && call.method === "PUT") {
      assert.equal(call.headers?.["If-Match"], '"settings-v1"');
      return bridgeResponse(200, settingsBody({ searxngURL: "http://127.0.0.1:8080" }), { ETag: '"settings-v2"' });
    }
    if (call.path === "/api/v1/search/check" && call.method === "POST") {
      return bridgeResponse(200, { ok: true, status: 200, results: 3, message: "", url: "http://127.0.0.1:8080" });
    }
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchSettings)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const input = view.container.querySelector<HTMLInputElement>('input[type="url"]')!;
    assert.equal(input.value, "http://old.example");

    await act(async () => { setInputValue(input, "http://127.0.0.1:8080"); });
    const checkButton = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Check connection")!;
    await act(async () => { checkButton.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const checkCall = calls.find((call) => call.path === "/api/v1/search/check")!;
    assert.deepEqual(JSON.parse(String(checkCall.body)), { url: "http://127.0.0.1:8080" });
    const status = view.container.querySelector('[role="status"].is-ok')!;
    assert.match(status.textContent || "", /3 results came back/);

    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const put = calls.find((call) => call.path === "/api/v1/settings" && call.method === "PUT")!;
    assert.deepEqual(JSON.parse(String(put.body)), { searxngURL: "http://127.0.0.1:8080" });
    assert.match(view.container.textContent || "", /Saved\./);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("search settings warn when the environment variable overrides the saved URL", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    if (call.path === "/api/v1/settings") return bridgeResponse(200, settingsBody({ searxngURL: "http://saved.example", configSources: { searxngURL: "environment" } }));
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchSettings)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /SEARXNG_URL environment variable is set and takes priority/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("search settings reject an invalid URL before checking or saving", async () => {
  const originalFetch = globalThis.fetch;
  let writes = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    if (call.method === "PUT" || call.path === "/api/v1/search/check") writes++;
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, settingsBody());
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(SearchSettings)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const input = view.container.querySelector<HTMLInputElement>('input[type="url"]')!;
    await act(async () => { setInputValue(input, "ftp://example.com"); });
    assert.match(view.container.textContent || "", /Enter an http or https URL/);
    const checkButton = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Check connection") as HTMLButtonElement;
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save") as HTMLButtonElement;
    assert.equal(checkButton.disabled, true);
    assert.equal(save.disabled, true);
    assert.equal(writes, 0);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
