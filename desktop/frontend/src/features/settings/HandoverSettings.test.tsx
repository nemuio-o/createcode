import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { HandoverSettings } from "./HandoverSettings.tsx";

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

function setInputValue(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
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

test("handover screens show file contents and load a session draft without writing it", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path.startsWith("/api/v1/settings") && call.method === "GET") return bridgeResponse(200, settingsBody());
    if (call.path === "/api/v1/handover?cwd=%2Fwork%2Fa" && call.method === "GET") {
      return bridgeResponse(200, { items: [{ path: "HANDOFF.md", exists: true, text: "# Old handover", bytes: 14 }] });
    }
    if (call.path === "/api/v1/sessions/s-1/handover" && call.method === "GET") {
      return bridgeResponse(200, { markdown: "# Handover: Test\n\nDraft body", title: "Test" });
    }
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(HandoverSettings, { cwd: "/work/a", sessionId: "s-1" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const area = view.container.querySelector<HTMLTextAreaElement>("textarea")!;
    assert.equal(area.value, "# Old handover");

    const draftButton = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Draft from current session")!;
    await act(async () => { draftButton.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(area.value, /Draft body/);
    assert.match(view.container.textContent || "", /Review it before saving; nothing was written/);
    // No PUT was issued by drafting.
    assert.equal(calls.some((call) => call.method === "PUT" && call.path.startsWith("/api/v1/handover")), false);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("handover content saves and surfaces the secret guard error inline", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    if (call.path.startsWith("/api/v1/settings") && call.method === "GET") return bridgeResponse(200, settingsBody());
    if (call.path === "/api/v1/handover?cwd=%2Fwork%2Fa" && call.method === "GET") {
      return bridgeResponse(200, { items: [{ path: "HANDOFF.md", exists: true, text: "old", bytes: 3 }] });
    }
    if (call.path === "/api/v1/handover?cwd=%2Fwork%2Fa" && call.method === "PUT") {
      return bridgeResponse(400, { detail: "the new content contains a secret value" }, {});
    }
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(HandoverSettings, { cwd: "/work/a", sessionId: "s-1" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const area = view.container.querySelector<HTMLTextAreaElement>("textarea")!;
    await act(async () => { setInputValue(area, "api_key = super-secret"); });
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save file content")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const put = calls.find((call) => call.method === "PUT")!;
    assert.deepEqual(JSON.parse(String(put.body)), { path: "HANDOFF.md", content: "api_key = super-secret" });
    assert.match(view.container.textContent || "", /contains a secret value/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("handover rejects an absolute path row before saving the list", async () => {
  const originalFetch = globalThis.fetch;
  let puts = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as Call;
    if (call.method === "PUT") puts++;
    if (call.path.startsWith("/api/v1/settings") && call.method === "GET") return bridgeResponse(200, settingsBody());
    if (call.path.startsWith("/api/v1/handover")) return bridgeResponse(200, { items: [] });
    throw new Error(`Unexpected request ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(HandoverSettings, { cwd: "/work/a", sessionId: "" })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const rowInput = view.container.querySelector<HTMLInputElement>('input[aria-label="Handover file 1"]')!;
    await act(async () => { setInputValue(rowInput, "/etc/passwd"); });
    assert.match(view.container.textContent || "", /must be relative to the workspace/);
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save file list") as HTMLButtonElement;
    assert.equal(save.disabled, true);
    assert.equal(puts, 0);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
