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
const keyed = (saved: string[] = []) => ["brave", "tavily", "exa", "serper"].map((id) => ({ id, name: id, keyURL: `https://${id}.example/keys`, keySource: saved.includes(id) ? "saved" : "" }));
const status = (provider: string, box: Box = {}, rest: Record<string, unknown> = {}) => ({ provider, selected: provider, fixedBy: "", services: keyed(), ...rest, problem: "", searxng: { method: "container", canSetUp: true, runtime: "docker", runtimeReady: true, managed: false, running: false, state: "idle", ...box } });

async function open(options: { setup: (call: Call) => unknown; searxngURL?: string; sources?: Record<string, string>; check?: Record<string, unknown> }) {
  const calls: Call[] = [];
  let searxngURL = options.searxngURL ?? "";
  const original = globalThis.fetch;
  globalThis.fetch = (async (_input: unknown, init?: RequestInit) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    let body: unknown;
    if (call.path === "/api/v1/search/setup") body = options.setup(call);
    else if (call.path.startsWith("/api/v1/search/services/") || call.path.startsWith("/api/v1/search/custom")) body = options.setup(call);
    else if (call.path === "/api/v1/search/check") body = options.check ?? { ok: true, status: 200, results: 3, message: "", url: "" };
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
    const found = [...container.querySelectorAll("button")].find((item) => (item.getAttribute("aria-label") ?? item.textContent) === label);
    assert.ok(found, `button ${label}`);
    return found;
  };
  return {
    calls, container, button,
    text: () => container.textContent || "",
    sent: (method: string, path: string) => calls.filter((call) => call.method === method && call.path === `/api/v1${path}`),
    click: (label: string) => act(async () => { button(label).click(); await settle(); }),
    type: (value: string, kind = "url") => act(async () => {
      const input = container.querySelector<HTMLInputElement>(`input[type="${kind}"]`)!;
      const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"))!;
      (input as unknown as Record<string, { onChange: (event: never) => void }>)[key].onChange({ target: { value }, currentTarget: { value } } as never);
    }),
    close: () => { act(() => root.unmount()); container.remove(); globalThis.fetch = original; },
  };
}

test("one press agrees and starts; nothing starts before it", async () => {
  let started = false;
  const view = await open({ setup: (call) => { if (call.method === "POST") started = true; return started ? status("", { state: "working", step: "download" }) : status(""); } });
  try {
    assert.match(view.text(), /Web search is off/);
    assert.equal(view.container.querySelector('[data-service="searxng"] .pv-toggle')!.getAttribute("aria-expanded"), "true", "the standard service is open when nothing is chosen");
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
    assert.match(view.text(), /Setup failed/);
    assert.match(view.container.querySelector('[role="alert"]')?.textContent || "", /did not finish.*no space left on device/);
    view.button("Try again");
  } finally { view.close(); }
});

test("the running service can be checked, and removal asks first", async () => {
  let removed = false;
  const view = await open({ searxngURL: "http://127.0.0.1:8890", setup: (call) => { if (call.method === "DELETE") removed = true; return removed ? status("") : status("searxng", { managed: true, running: true }); } });
  try {
    const row = view.container.querySelector<HTMLElement>('[data-service="searxng"]')!;
    assert.match(row.textContent || "", /SearXNG.*In use/);
    await act(async () => { row.querySelector<HTMLButtonElement>(".pv-toggle")!.click(); await settle(); });
    await view.click("Check");
    assert.match(view.text(), /Results from a test search: 3/);
    await view.click("Delete SearXNG");
    assert.equal(document.activeElement, view.button("Cancel"));
    assert.equal(view.sent("DELETE", "/search/setup").length, 0);
    await view.click("Delete");
    assert.match(view.text(), /Web search is off/);
  } finally { view.close(); }
});

test("a service with a key is saved, chosen, and tried once", async () => {
  let saved = false;
  const view = await open({ setup: (call) => { if (call.method === "PUT") saved = true; return saved ? status("brave", {}, { services: keyed(["brave"]) }) : status(""); } });
  try {
    await view.click("Set up Brave Search");
    assert.equal(document.activeElement?.getAttribute("aria-label"), "Brave Search API key");
    await view.type(" sample-key ", "password");
    await view.click("Save and use");
    assert.deepEqual(JSON.parse(String(view.sent("PUT", "/search/services/brave")[0].body)), { apiKey: "sample-key" });
    assert.deepEqual(JSON.parse(String(view.sent("POST", "/search/check")[0].body)), { service: "brave" });
    assert.match(view.container.querySelector('[data-service="brave"]')!.textContent || "", /Key saved.*In use.*Results from a test search: 3/);
    assert.equal(view.container.querySelector('input[type="password"]'), null);
  } finally { view.close(); }
});

test("any other service is added by its API URL, then edited and deleted", async () => {
  const custom = { url: "https://find.example/v2/search", format: "json", method: "GET", queryParam: "q", keyIn: "header", keyName: "Authorization", resultsPath: "data.items", titleField: "title", urlField: "url", snippetField: "snippet" };
  let there = false;
  const view = await open({ setup: (call) => {
    if (call.method === "POST") there = true;
    if (call.method === "DELETE") there = false;
    return { id: "custom-find", ...(there ? status("custom-find", {}, { services: [...keyed(), { id: "custom-find", name: "Find", keyURL: "", keySource: "saved", custom }] }) : status("")) };
  } });
  const set = (label: string, value: string) => act(async () => {
    const input = [...view.container.querySelectorAll<HTMLInputElement>("label.pv-field")].find((item) => item.querySelector("[aria-label]")?.getAttribute("aria-label") === label || item.textContent === label)!.querySelector("input")!;
    const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"))!;
    (input as unknown as Record<string, { onChange: (event: never) => void }>)[key].onChange({ currentTarget: { value } } as never);
  });
  const row = () => view.container.querySelector<HTMLElement>('[data-service="custom-find"]')!;
  try {
    await view.click("Add a service");
    await set("Service name", "Find");
    await set("Service API URL", custom.url);
    await set("List of results", "data.items");
    await set("Service API key", "sample-key");
    await view.click("Save and use");
    assert.deepEqual(JSON.parse(String(view.sent("POST", "/search/custom")[0].body)), { name: "Find", ...custom, apiKey: "sample-key" });
    assert.match(view.container.textContent || "", /Brave Search/, "known services keep their own spelling");
    assert.match(row().textContent || "", /Find.*find\.example.*Key saved.*In use/);
    assert.equal(view.container.querySelector('input[type="password"]'), null, "the form closes and the new service is open");

    await view.click("Edit");
    await set("Service API URL", "https://other.example/search");
    assert.match(row().textContent || "", /belongs to the old URL and will be removed/);
    await view.click("Save");
    assert.deepEqual(JSON.parse(String(view.sent("PUT", "/search/custom/custom-find")[0].body)), { name: "Find", ...custom, url: "https://other.example/search" });

    await view.click("Delete service");
    assert.equal(view.sent("DELETE", "/search/custom/custom-find").length, 0);
    await view.click("Delete");
    assert.equal(view.sent("DELETE", "/search/custom/custom-find").length, 1);
    assert.equal(row(), null);
  } finally { view.close(); }
});

test("a refused key is named as the reason", async () => {
  let saved = false;
  const view = await open({ check: { ok: false, status: 401, results: 0, message: "", url: "" }, setup: (call) => { if (call.method === "PUT") saved = true; return saved ? status("exa", {}, { services: keyed(["exa"]) }) : status(""); } });
  try {
    await view.click("Set up Exa");
    await view.type("wrong", "password");
    await view.click("Save and use");
    assert.equal(view.container.querySelector('[role="alert"]')?.textContent, "Exa rejected the API key.");
  } finally { view.close(); }
});

test("a service with a saved key is chosen with one press, and its key is removed after asking", async () => {
  let chosen = "searxng";
  let keys = ["brave"];
  const view = await open({ searxngURL: "http://127.0.0.1:8890", setup: (call) => {
    if (call.method === "PUT") chosen = "brave";
    if (call.method === "DELETE") { chosen = "searxng"; keys = []; }
    return status(chosen, { managed: true, running: true }, { services: keyed(keys) });
  } });
  try {
    await view.click("Use Brave Search");
    assert.deepEqual(JSON.parse(String(view.sent("PUT", "/search/services/brave")[0].body)), {});
    const row = view.container.querySelector<HTMLElement>('[data-service="brave"]')!;
    assert.match(row.textContent || "", /In use/);
    view.button("Use SearXNG");
    await act(async () => { row.querySelector<HTMLButtonElement>(".pv-toggle")!.click(); await settle(); });
    await view.click("Remove key");
    assert.equal(view.sent("DELETE", "/search/services/brave").length, 0);
    await view.click("Remove key");
    assert.equal(view.sent("DELETE", "/search/services/brave").length, 1);
    assert.match(row.textContent || "", /Needs an API key/);
  } finally { view.close(); }
});

test("a choice made on the server is shown and cannot be changed here", async () => {
  const view = await open({ searxngURL: "http://127.0.0.1:8890", setup: () => status("brave", {}, { selected: "searxng", fixedBy: "environment" }) });
  try {
    assert.match(view.text(), /CREATECODE_SEARCH_PROVIDER environment variable decides/);
    assert.match(view.container.querySelector('[data-service="brave"]')!.textContent || "", /In use/);
    assert.equal((view.button("Use SearXNG") as HTMLButtonElement).disabled, true);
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
    await act(async () => { view.container.querySelector<HTMLButtonElement>('[data-service="searxng"] .pv-toggle')!.click(); await settle(); });
    assert.match(view.text(), /SEARXNG_URL environment variable is set and takes priority/);
  } finally { view.close(); }
});
