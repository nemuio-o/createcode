import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { SearchSettings } from "./SearchSettings.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type Call = { method: string; path: string; body?: string; headers?: Record<string, string> };
type Box = Partial<{ method: string; canSetUp: boolean; runtime: string; runtimeReady: boolean; managed: boolean; running: boolean; state: string; step: string; error: string }>;

const settle = () => new Promise((resolve) => setTimeout(resolve, 5));
const status = (provider: string, box: Box = {}) => ({ provider, problem: "", searxng: { method: "container", canSetUp: true, runtime: "docker", runtimeReady: true, managed: false, running: false, state: "idle", ...box } });

async function open(options: { setup: (call: Call) => unknown; searxngURL?: string; sources?: Record<string, string> }) {
  const calls: Call[] = [];
  let searxngURL = options.searxngURL ?? "";
  const original = globalThis.fetch;
  globalThis.fetch = (async (_input: unknown, init?: RequestInit) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    let body: unknown;
    if (call.path === "/api/v1/search/setup") body = options.setup(call);
    else if (call.path === "/api/v1/search/check") body = { ok: true, status: 200, results: 3, message: "", url: "" };
    else if (call.path === "/api/v1/settings") {
      if (call.method === "PUT") searxngURL = (JSON.parse(String(call.body)) as { searxngURL: string | null }).searxngURL ?? "";
      body = { canEditUserConfig: true, desktopControl: false, desktopAllowedApps: [], keepAwake: false, editorCommand: "", handoverFiles: ["HANDOFF.md"], folderModes: {}, searxngURL, configSources: options.sources };
    } else throw new Error(`Unexpected request ${call.method} ${call.path}`);
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify(body), headers: { ETag: '"settings-v1"' } }), { status: 200 });
  }) as typeof fetch;
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  await act(async () => { root.render(createElement(SearchSettings)); await settle(); });
  const button = (label: string) => {
    const found = [...container.querySelectorAll("button")].find((item) => item.textContent === label);
    assert.ok(found, `button ${label}`);
    return found;
  };
  return {
    calls, container, button,
    text: () => container.textContent || "",
    sent: (method: string, path: string) => calls.filter((call) => call.method === method && call.path === `/api/v1${path}`),
    click: (label: string) => act(async () => { button(label).click(); await settle(); }),
    type: (value: string) => act(async () => {
      const input = container.querySelector<HTMLInputElement>('input[type="url"]')!;
      const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"))!;
      (input as unknown as Record<string, { onChange: (event: never) => void }>)[key].onChange({ target: { value } } as never);
    }),
    close: () => { act(() => root.unmount()); container.remove(); globalThis.fetch = original; },
  };
}

test("one press agrees and starts; nothing starts before it", async () => {
  let started = false;
  const view = await open({ setup: (call) => { if (call.method === "POST") started = true; return started ? status("", { state: "working", step: "download" }) : status(""); } });
  try {
    assert.equal(view.sent("POST", "/search/setup").length, 0);
    assert.match(view.text(), /Search terms go from SearXNG to outside search sites/);
    await view.click("Agree and turn on");
    assert.equal(view.sent("POST", "/search/setup").length, 1);
    assert.match(view.text(), /Downloading SearXNG… \(1 of 3\)/);
    assert.equal([...view.container.querySelectorAll("button")].some((item) => item.textContent === "Agree and turn on"), false);
  } finally { view.close(); }
});

test("without Docker it runs SearXNG itself, and says what it downloads", async () => {
  const view = await open({ setup: () => status("", { method: "native", runtime: "", runtimeReady: false }) });
  try {
    assert.match(view.text(), /the Python it needs \(about 170 MB\)/);
    assert.doesNotMatch(view.text(), /Docker|container/);
    view.button("Agree and turn on");
  } finally { view.close(); }
});

test("where it cannot run, no button is offered that cannot work", async () => {
  const view = await open({ setup: () => status("", { method: "", canSetUp: false, runtime: "", runtimeReady: false }) });
  try {
    assert.match(view.text(), /cannot be set up automatically/);
    assert.equal([...view.container.querySelectorAll("button")].some((item) => item.textContent === "Agree and turn on"), false);
  } finally { view.close(); }
});

test("a failed setup says why and can be tried again", async () => {
  const view = await open({ setup: () => status("", { state: "failed", error: "no space left on device" }) });
  try {
    assert.match(view.container.querySelector('[role="alert"]')?.textContent || "", /did not finish.*no space left on device/);
    view.button("Try again");
  } finally { view.close(); }
});

test("the running service can be checked, and removal asks first", async () => {
  let removed = false;
  const view = await open({ searxngURL: "http://127.0.0.1:8890", setup: (call) => { if (call.method === "DELETE") removed = true; return removed ? status("") : status("searxng", { managed: true, running: true }); } });
  try {
    assert.match(view.text(), /SearXNG.*In use/);
    await view.click("Check");
    assert.match(view.text(), /Results from a test search: 3/);
    await view.click("Stop using it");
    assert.equal(document.activeElement, view.button("Cancel"));
    assert.equal(view.sent("DELETE", "/search/setup").length, 0);
    await view.click("Delete");
    assert.match(view.text(), /Web search is off/);
  } finally { view.close(); }
});

test("another service is named, without SearXNG controls", async () => {
  const view = await open({ setup: () => status("brave") });
  try {
    assert.match(view.text(), /Brave Search.*In use/);
    assert.doesNotMatch(view.container.querySelector(".pv-default")!.textContent || "", /SearXNG/);
  } finally { view.close(); }
});

test("an own server is checked and saved, and an invalid address is not", async () => {
  const view = await open({ setup: () => status("") });
  try {
    await view.type("ftp://example.com");
    assert.match(view.text(), /Enter an http or https URL/);
    assert.equal((view.button("Save") as HTMLButtonElement).disabled, true);
    assert.equal((view.button("Check connection") as HTMLButtonElement).disabled, true);
    await view.type("http://127.0.0.1:8080");
    await view.click("Check connection");
    assert.deepEqual(JSON.parse(String(view.sent("POST", "/search/check")[0].body)), { url: "http://127.0.0.1:8080" });
    await view.click("Save");
    const put = view.sent("PUT", "/settings")[0];
    assert.equal(put.headers?.["If-Match"], '"settings-v1"');
    assert.deepEqual(JSON.parse(String(put.body)), { searxngURL: "http://127.0.0.1:8080" });
    assert.match(view.text(), /Saved\./);
    assert.equal(view.sent("GET", "/search/setup").length, 2, "the status above is read again");
  } finally { view.close(); }
});

test("an environment address is shown as taking priority", async () => {
  const view = await open({ setup: () => status("searxng"), searxngURL: "http://saved.example", sources: { searxngURL: "environment" } });
  try {
    assert.match(view.text(), /SEARXNG_URL environment variable is set and takes priority/);
  } finally { view.close(); }
});
