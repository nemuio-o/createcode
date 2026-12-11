import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { EditorSettings } from "./EditorSettings.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type Call = { method: string; path: string; body?: string; headers?: Record<string, string> };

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

test("editor command saves with If-Match and shows the server's validation error inline", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path.startsWith("/api/v1/settings") && call.method === "GET") return bridgeResponse(200, settingsBody({ editorCommand: "code" }));
    if (call.path.startsWith("/api/v1/settings") && call.method === "PUT") {
      assert.equal(call.headers?.["If-Match"], '"settings-v1"');
      return bridgeResponse(400, { detail: "editorCommand must not contain shell metacharacters" }, {});
    }
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(EditorSettings, { cwd: "/work/a" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Editor command/);
    assert.match(view.container.textContent || "", /notepad\+\+/);
    const input = view.container.querySelector<HTMLInputElement>('input[type="text"]')!;
    assert.equal(input.value, "code");
    await act(async () => { setInputValue(input, "cursor --new-window"); });
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /must not contain shell metacharacters/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("editor rejects its own invalid command before sending", async () => {
  const originalFetch = globalThis.fetch;
  let puts = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    if (call.method === "PUT") puts++;
    if (call.path.startsWith("/api/v1/settings")) return bridgeResponse(200, settingsBody());
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(EditorSettings, { cwd: "/work/a" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const input = view.container.querySelector<HTMLInputElement>('input[type="text"]')!;
    await act(async () => { setInputValue(input, "code && rm -rf /"); });
    assert.match(view.container.textContent || "", /must not contain ; & \| > or </);
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save") as HTMLButtonElement;
    assert.equal(save.disabled, true);
    assert.equal(puts, 0);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("editor Test opens a workspace file through the server with the typed path", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path.startsWith("/api/v1/settings")) return bridgeResponse(200, settingsBody({ editorCommand: "code" }));
    if (call.path === "/api/v1/open-in-editor") return bridgeResponse(200, { path: "/work/a/README.md", line: 0 }, {});
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(EditorSettings, { cwd: "/work/a" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const inputs = [...view.container.querySelectorAll<HTMLInputElement>('input[type="text"]')];
    await act(async () => { setInputValue(inputs[1], "README.md"); });
    const testButton = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Test")!;
    await act(async () => { testButton.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const open = calls.find((call) => call.path === "/api/v1/open-in-editor")!;
    assert.deepEqual(JSON.parse(String(open.body)), { path: "README.md" });
    assert.match(view.container.textContent || "", /Asked the editor to open \/work\/a\/README\.md/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
