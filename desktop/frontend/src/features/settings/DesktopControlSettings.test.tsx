import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { DesktopControlSettings } from "./DesktopControlSettings.tsx";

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

function setChecked(input: HTMLInputElement, checked: boolean) {
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ target: { checked } } as never);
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

test("desktop control defaults off, warns clearly, and saves keep-awake plus the allow-list", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path.startsWith("/api/v1/settings") && call.method === "GET") return bridgeResponse(200, settingsBody());
    if (call.path.startsWith("/api/v1/settings") && call.method === "PUT") {
      return bridgeResponse(200, settingsBody({ keepAwake: true, desktopControl: true, desktopAllowedApps: ["notepad"] }), { ETag: '"settings-v2"' });
    }
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(DesktopControlSettings)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Every action still asks for your approval/);
    const boxes = [...view.container.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];
    assert.equal(boxes[0].checked, false);
    assert.equal(boxes[1].checked, false);

    await act(async () => { setChecked(boxes[0], true); });
    await act(async () => { setChecked(boxes[1], true); });
    assert.match(view.container.textContent || "", /No apps are listed yet/);
    const add = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Add app")!;
    await act(async () => { add.click(); });
    const appInput = view.container.querySelector<HTMLInputElement>('input[aria-label="Allowed app 1"]')!;
    await act(async () => { setInputValue(appInput, "notepad"); });
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const put = calls.find((call) => call.method === "PUT")!;
    assert.deepEqual(JSON.parse(String(put.body)), { keepAwake: true, desktopControl: true, desktopAllowedApps: ["notepad"] });
    assert.match(view.container.textContent || "", /Saved\./);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("desktop control sends only the changed field", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path.startsWith("/api/v1/settings") && call.method === "GET") {
      return bridgeResponse(200, settingsBody({ keepAwake: false, desktopControl: false, desktopAllowedApps: ["calc"] }));
    }
    if (call.path.startsWith("/api/v1/settings") && call.method === "PUT") return bridgeResponse(200, settingsBody({ keepAwake: true }), { ETag: '"settings-v2"' });
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(DesktopControlSettings)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const boxes = [...view.container.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];
    await act(async () => { setChecked(boxes[0], true); });
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const put = calls.find((call) => call.method === "PUT")!;
    assert.deepEqual(JSON.parse(String(put.body)), { keepAwake: true });
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
