import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { FolderModes } from "./FolderModes.tsx";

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

function setSelectValue(select: HTMLSelectElement, value: string) {
  const key = Object.keys(select).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (select as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ target: { value } } as never);
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

test("folder modes add a row, save the folder-to-mode map, and explain the composer override", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path === "/api/v1/projects") return bridgeResponse(200, { items: [{ path: "/work/a", name: "A", sessions: 2 }] });
    if (call.path.startsWith("/api/v1/settings") && call.method === "GET") return bridgeResponse(200, settingsBody());
    if (call.path.startsWith("/api/v1/settings") && call.method === "PUT") {
      return bridgeResponse(200, settingsBody({ folderModes: { "/work/a": "plan" } }), { ETag: '"settings-v2"' });
    }
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(FolderModes)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /A mode you pick in the composer always wins/);
    const add = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Add folder")!;
    await act(async () => { add.click(); });
    const folderInput = view.container.querySelector<HTMLInputElement>('input[aria-label="Folder 1"]')!;
    const modeSelect = view.container.querySelector<HTMLSelectElement>('select[aria-label="Mode for folder 1"]')!;
    await act(async () => { setInputValue(folderInput, "/work/a"); setSelectValue(modeSelect, "plan"); });
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save folder modes")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const put = calls.find((call) => call.method === "PUT")!;
    assert.deepEqual(JSON.parse(String(put.body)), { folderModes: { "/work/a": "plan" } });
    assert.match(view.container.textContent || "", /Folder modes saved\./);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("folder modes refuse an empty folder row before saving", async () => {
  const originalFetch = globalThis.fetch;
  let puts = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    if (call.method === "PUT") puts++;
    if (call.path === "/api/v1/projects") return bridgeResponse(200, { items: [] });
    if (call.path.startsWith("/api/v1/settings")) return bridgeResponse(200, settingsBody());
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(FolderModes)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const add = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Add folder")!;
    await act(async () => { add.click(); });
    assert.match(view.container.textContent || "", /Each row needs a folder path\./);
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save folder modes") as HTMLButtonElement;
    assert.equal(save.disabled, true);
    assert.equal(puts, 0);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("folder modes render the existing map and remove a row", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    if (call.path === "/api/v1/projects") return bridgeResponse(200, { items: [] });
    if (call.path.startsWith("/api/v1/settings")) return bridgeResponse(200, settingsBody({ folderModes: { "/work/b": "architect" } }));
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(FolderModes)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const folderInput = view.container.querySelector<HTMLInputElement>('input[aria-label="Folder 1"]')!;
    const modeSelect = view.container.querySelector<HTMLSelectElement>('select[aria-label="Mode for folder 1"]')!;
    assert.equal(folderInput.value, "/work/b");
    assert.equal(modeSelect.value, "architect");
    const remove = view.container.querySelector<HTMLButtonElement>('button[aria-label="Remove folder 1"]')!;
    await act(async () => { remove.click(); });
    assert.match(view.container.textContent || "", /No folder has a default mode yet/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
