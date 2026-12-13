import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { ModelsOverview } from "./ModelsOverview.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function bridgeResponse(status: number, body: unknown, headers: Record<string, string> = { ETag: '"settings-v1"' }) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers }), { status: 200 });
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

function setInputValue(input: HTMLInputElement, value: string) {
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ currentTarget: { value } } as never);
}

test("provider setup applies preset model and stores only the typed API key without prompt submission", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string; headers?: Record<string, string>; body?: string }> = [];
  let connected = false;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string; headers?: Record<string, string>; body?: string };
    calls.push(call);
    if (call.path === "/api/v1/models") return bridgeResponse(200, { items: [{ id: "deepseek-flash", name: "DeepSeek V4.1 Flash", group: "deepseek", free: false, vision: true }] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, { baseURL: connected ? "https://api.deepseek.com" : "https://api.commandcode.ai/provider/v1", model: connected ? "deepseek-flash" : "deepseek/deepseek-v4.1-flash", profile: "", apiKeySet: connected, userConfig: {}, canEditUserConfig: true }, { ETag: connected ? '"settings-v2"' : '"settings-v1"' });
    if (call.path === "/api/v1/providers" && call.method === "GET") return bridgeResponse(200, { items: [
      { id: "commandcode", name: "CreateCode", baseURL: "https://api.commandcode.ai/provider/v1", model: "deepseek/deepseek-v4.1-flash", modelName: "V4.1 Flash", keyURL: "https://commandcode.ai/studio/", keyConfigured: false },
      { id: "deepseek", name: "DeepSeek", baseURL: "https://api.deepseek.com", model: "deepseek-flash", modelName: "DeepSeek V4.1 Flash", keyURL: "https://platform.deepseek.com/api_keys", keyConfigured: connected },
    ] });
    if (call.path === "/api/v1/providers/setup" && call.method === "PUT") {
      connected = true;
      return bridgeResponse(200, { provider: "deepseek", keyConfigured: true }, { ETag: '"settings-v2"' });
    }
    if (call.path === "/api/v1/models/refresh" && call.method === "POST") return bridgeResponse(200, { ids: ["deepseek-flash"] });
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview, { activeConversationModel: { model: "workspace/model-current", source: "session" } })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal((view.container.querySelector(".models-overview-provider-setup") as HTMLDetailsElement).open, true);
    assert.match(view.container.textContent || "", /Current conversation: workspace\/model-current · from conversation setting/);
    assert.match(view.container.textContent || "", /do not validate that conversation's endpoint or credential/);
    const provider = view.container.querySelector<HTMLSelectElement>('select[aria-label="Provider"]')!;
    assert.equal(provider.value, "commandcode", "the current default endpoint should select its matching provider preset");
    assert.equal(view.container.querySelector<HTMLAnchorElement>(".models-overview-provider-key-help a")?.href, "https://commandcode.ai/studio/");
    await act(async () => { provider.value = "deepseek"; provider.dispatchEvent(new dom.window.Event("change", { bubbles: true })); });
    const keyInput = view.container.querySelector<HTMLInputElement>('input[aria-label="API key"]')!;
    await act(async () => setInputValue(keyInput, "sample-key-value"));
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save provider and key")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const setupCall = calls.find((call) => call.path === "/api/v1/providers/setup" && call.method === "PUT");
    assert.ok(setupCall);
    assert.deepEqual(JSON.parse(setupCall.body || "{}"), { provider: "deepseek", apiKey: "sample-key-value" });
    assert.equal(setupCall.headers?.["If-Match"], '"settings-v1"');
    assert.match(view.container.textContent || "", /Server default provider access confirmed/);
    assert.match(view.container.textContent || "", /DeepSeek V4\.1 Flash/);
    assert.match(view.container.textContent || "", /Available/);
    assert.equal(view.container.querySelector<HTMLAnchorElement>('.models-overview-provider-key-help a')?.href, "https://platform.deepseek.com/api_keys");
    assert.equal(calls.some((call) => call.path === "/api/v1/models/refresh"), true);
    assert.equal(calls.some((call) => call.path === "/api/v1/prompt"), false);
    assert.equal(keyInput.value, "");
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("provider setup distinguishes a reachable model list from an unavailable preset model", async () => {
  const originalFetch = globalThis.fetch;
  let connected = false;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (call.path === "/api/v1/models") return bridgeResponse(200, { items: [{ id: "deepseek-flash", name: "DeepSeek V4.1 Flash", group: "deepseek", free: false, vision: true }] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, { baseURL: connected ? "https://api.deepseek.com" : "https://api.commandcode.ai/provider/v1", model: connected ? "deepseek-flash" : "deepseek/deepseek-v4.1-flash", profile: "", apiKeySet: connected, userConfig: {}, canEditUserConfig: true }, { ETag: connected ? '"settings-v2"' : '"settings-v1"' });
    if (call.path === "/api/v1/providers" && call.method === "GET") return bridgeResponse(200, { items: [{ id: "deepseek", name: "DeepSeek", baseURL: "https://api.deepseek.com", model: "deepseek-flash", modelName: "DeepSeek V4.1 Flash", keyConfigured: connected }] });
    if (call.path === "/api/v1/providers/setup" && call.method === "PUT") { connected = true; return bridgeResponse(200, { provider: "deepseek", keyConfigured: true }, { ETag: '"settings-v2"' }); }
    if (call.path === "/api/v1/models/refresh" && call.method === "POST") return bridgeResponse(200, { ids: ["deepseek-other-model"] });
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const provider = view.container.querySelector<HTMLSelectElement>('select[aria-label="Provider"]')!;
    await act(async () => { provider.value = "deepseek"; provider.dispatchEvent(new dom.window.Event("change", { bubbles: true })); });
    await act(async () => setInputValue(view.container.querySelector<HTMLInputElement>('input[aria-label="API key"]')!, "sample-key-value"));
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save provider and key")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /model list was reached, but the default model deepseek-flash is not available/i);
    assert.match(view.container.textContent || "", /Not listed/);
    assert.doesNotMatch(view.container.textContent || "", /Server default provider access confirmed/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("provider key remains saved when model-list connection check fails and does not auto-retry setup", async () => {
  const originalFetch = globalThis.fetch;
  let setupRequests = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (call.path === "/api/v1/models") return bridgeResponse(200, { items: [] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, { baseURL: "https://api.commandcode.ai/provider/v1", model: "deepseek/deepseek-v4.1-flash", profile: "", apiKeySet: false, userConfig: {}, canEditUserConfig: true }, { ETag: '"settings-v1"' });
    if (call.path === "/api/v1/providers" && call.method === "GET") return bridgeResponse(200, { items: [{ id: "deepseek", name: "DeepSeek", baseURL: "https://api.deepseek.com", model: "deepseek-flash", modelName: "DeepSeek V4.1 Flash", keyConfigured: false }] });
    if (call.path === "/api/v1/providers/setup" && call.method === "PUT") { setupRequests += 1; return bridgeResponse(200, { provider: "deepseek", keyConfigured: true }, { ETag: '"settings-v2"' }); }
    if (call.path === "/api/v1/settings" && call.method === "PUT") return bridgeResponse(200, { baseURL: "https://api.deepseek.com", model: "deepseek-flash", profile: "", apiKeySet: true, userConfig: {}, canEditUserConfig: true }, { ETag: '"settings-v2"' });
    if (call.path === "/api/v1/models/refresh" && call.method === "POST") return bridgeResponse(502, { title: "model refresh failed", detail: "models endpoint returned 401" });
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const provider = view.container.querySelector<HTMLSelectElement>('select[aria-label="Provider"]')!;
    await act(async () => { provider.value = "deepseek"; provider.dispatchEvent(new dom.window.Event("change", { bubbles: true })); });
    const keyInput = view.container.querySelector<HTMLInputElement>('input[aria-label="API key"]')!;
    await act(async () => setInputValue(keyInput, "sample-key-value"));
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save provider and key")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(setupRequests, 1);
    assert.match(view.container.textContent || "", /The key was saved, but the connection check failed/);
    assert.equal(view.container.querySelector('[role="alert"]') !== null, true);
    assert.equal(keyInput.value, "");
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("loads the configured catalog without exposing credentials and reports live availability only after manual refresh", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    calls.push(request);
    if (request.method === "GET" && request.path === "/api/v1/models") return bridgeResponse(200, { items: [
      { id: "model-a", name: "Model A", group: "Example", free: false, vision: true },
      { id: "model-b", name: "Model B", group: "Example", free: true, vision: false },
    ] });
    if (request.method === "GET" && request.path === "/api/v1/settings") return bridgeResponse(200, { baseURL: "https://redacted@provider.example/v1?redacted", model: "model-a", profile: "test", apiKeySet: true, budgetTokens: 1200, budgetSteps: 9, userConfig: { model: "model-a", baseURL: "https://redacted@provider.example/v1?redacted", budgetTokens: "1200", budgetSteps: "9", maxConcurrency: "2" }, canEditUserConfig: true, configSources: { baseURL: "user", model: "project profile", profile: "environment", budgetTokens: "environment", budgetSteps: "default" } });
    if (request.method === "POST" && request.path === "/api/v1/models/refresh") return bridgeResponse(200, { ids: ["model-a"] });
    throw new Error(`Unexpected API request: ${request.method} ${request.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /provider\.example/);
    assert.match(view.container.textContent || "", /Source: User config/);
    assert.match(view.container.textContent || "", /Source: Server launch folder profile/);
    assert.match(view.container.textContent || "", /Source: Environment variable/);
    assert.match(view.container.textContent || "", /\.createcode\/config/);
    assert.match(view.container.textContent || "", /profile\.<active profile>\.model/);
    assert.match(view.container.textContent || "", /Configured on server/);
    assert.match(view.container.textContent || "", /1,200 tokens/);
    assert.match(view.container.textContent || "", /Tool and turn limit/);
    assert.match(view.container.textContent || "", /admitted below the token threshold may exceed it/);
    assert.match(view.container.textContent || "", /Model A/);
    assert.match(view.container.textContent || "", /Not checked/);
    assert.doesNotMatch(view.container.textContent || "", /secret|hidden/);
    assert.equal(calls.some((call) => call.method === "POST"), false);
    const refresh = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Refresh availability")!;
    await act(async () => { refresh.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Available/);
    assert.match(view.container.textContent || "", /Not listed/);
    assert.match(view.container.textContent || "", /does not send a prompt/);
    assert.equal(calls.filter((call) => call.path === "/api/v1/models/refresh").length, 1);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("lets the user choose and save a provider-listed model missing from the catalog", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string; headers?: Record<string, string>; body?: string }> = [];
  let currentModel = "catalog-default";
  let selected: { id: string; name: string; group: string; free: boolean; vision: boolean } | undefined;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string; headers?: Record<string, string>; body?: string };
    calls.push(call);
    if (call.path === "/api/v1/models" && call.method === "GET") return bridgeResponse(200, { items: [{ id: "catalog-default", name: "Catalog default", group: "Example", free: false, vision: true }] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, { baseURL: "https://provider.example/v1", model: currentModel, profile: "", apiKeySet: true, userConfig: {}, canEditUserConfig: true, configSources: { model: "default" } }, { ETag: '"settings-v1"' });
    if (call.path === "/api/v1/models/refresh" && call.method === "POST") return bridgeResponse(200, { ids: ["catalog-default", "provider-model-not-in-catalog"] });
    if (call.path === "/api/v1/settings" && call.method === "PUT") {
      currentModel = JSON.parse(call.body || "{}").model;
      return bridgeResponse(200, { baseURL: "https://provider.example/v1", model: currentModel, profile: "", apiKeySet: true, userConfig: { model: currentModel }, canEditUserConfig: true, configSources: { model: "user" } }, { ETag: '"settings-v2"' });
    }
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview, { onModelSelected: (model) => { selected = model; } })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const refresh = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Refresh availability")!;
    await act(async () => { refresh.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Capabilities unknown/);
    const choose = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Use as default")!;
    await act(async () => { choose.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const save = calls.find((call) => call.path === "/api/v1/settings" && call.method === "PUT");
    assert.ok(save);
    assert.deepEqual(JSON.parse(save.body || "{}"), { model: "provider-model-not-in-catalog" });
    assert.equal(save.headers?.["If-Match"], '"settings-v1"');
    assert.deepEqual(selected, { id: "provider-model-not-in-catalog", name: "provider-model-not-in-catalog", group: "provider.example", free: false, vision: false });
    assert.match(view.container.textContent || "", /Default model saved/);
    assert.equal(calls.some((call) => call.path === "/api/v1/prompt"), false);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("requires a settings reload after an uncertain live-model save and does not retry automatically", async () => {
  const originalFetch = globalThis.fetch;
  let saveAttempts = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (call.path === "/api/v1/models" && call.method === "GET") return bridgeResponse(200, { items: [] });
    if (call.path === "/api/v1/providers" && call.method === "GET") return bridgeResponse(200, { items: [] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, { baseURL: "https://provider.example/v1", model: "existing-model", profile: "", apiKeySet: true, userConfig: {}, canEditUserConfig: true }, { ETag: '"settings-v1"' });
    if (call.path === "/api/v1/models/refresh" && call.method === "POST") return bridgeResponse(200, { ids: ["live-model"] });
    if (call.path === "/api/v1/settings" && call.method === "PUT") { saveAttempts += 1; return bridgeResponse(502, { detail: "connection lost" }); }
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await act(async () => { [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Refresh availability")!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const choose = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Use as default")!;
    await act(async () => { choose.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(saveAttempts, 1);
    assert.match(view.container.textContent || "", /Reload settings before trying again/);
    assert.equal(choose.disabled, true);
    const reload = [...view.container.querySelectorAll<HTMLButtonElement>(".models-overview-live-models button")].find((button) => button.textContent === "Reload settings")!;
    await act(async () => { reload.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Settings reloaded/);
    assert.equal(saveAttempts, 1);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("reports provider authentication failures without retrying or starting a model request", async () => {
  const originalFetch = globalThis.fetch;
  let refreshCalls = 0;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (request.path === "/api/v1/models") return bridgeResponse(200, { items: [{ id: "model-a", name: "Model A", group: "Example", free: false, vision: false }] });
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { baseURL: "https://provider.example", model: "model-a", profile: "", apiKeySet: false, userConfig: {}, canEditUserConfig: true });
    if (request.path === "/api/v1/models/refresh") { refreshCalls++; return bridgeResponse(502, { detail: "models endpoint returned 401" }); }
    throw new Error(`Unexpected API request: ${request.method} ${request.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const refresh = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Refresh availability")!;
    await act(async () => { refresh.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /provider rejected authentication \(HTTP 401\)/i);
    assert.match(view.container.textContent || "", /Not checked/);
    assert.equal(refreshCalls, 1);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("keeps catalog loading failure distinct from an empty provider catalog", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    return request.path === "/api/v1/models"
      ? bridgeResponse(503, { detail: "isolated catalog failure" })
      : bridgeResponse(200, { baseURL: "", model: "", profile: "", apiKeySet: false, userConfig: {}, canEditUserConfig: true });
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Could not load all model settings/);
    assert.doesNotMatch(view.container.textContent || "", /No models are available/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("saves typed user settings with the current ETag and surfaces runtime overrides", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string; headers?: Record<string, string>; body?: string }> = [];
  const current = { baseURL: "https://provider.example/v1", model: "env-model", profile: "", apiKeySet: false, maxConcurrency: 2, budgetTokens: 0, budgetSteps: 0, userConfig: { model: "user-model", baseURL: "https://provider.example/v1", budgetTokens: "0", budgetSteps: "0", maxConcurrency: "2" }, canEditUserConfig: true, configSources: { model: "environment", baseURL: "default", budgetTokens: "default", budgetSteps: "default", maxConcurrency: "user" } };
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string; headers?: Record<string, string>; body?: string };
    calls.push(call);
    if (call.path === "/api/v1/models") return bridgeResponse(200, { items: [] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, current);
    if (call.path === "/api/v1/settings" && call.method === "PUT") return bridgeResponse(200, { ...current, userConfig: { ...current.userConfig, model: "new-user-model" } }, { ETag: '"settings-v2"' });
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /Source: Environment variable \(takes precedence; saving here does not change it\)/);
    assert.match(view.container.textContent || "", /server startup context currently overrides model \(Environment variable\)/);
    assert.match(view.container.textContent || "", /CREATECODE_MODEL/);
    assert.match(view.container.textContent || "", /restart the CreateCode server/i);
    const details = view.container.querySelector(".models-overview-editor")! as HTMLDetailsElement;
    details.open = true;
    const model = view.container.querySelector<HTMLInputElement>('input[aria-label="Default model"]')!;
    await act(async () => setInputValue(model, "new-user-model"));
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save settings")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const put = calls.find((call) => call.path === "/api/v1/settings" && call.method === "PUT");
    assert.ok(put);
    assert.equal(put.headers?.["If-Match"], '"settings-v1"');
    assert.deepEqual(JSON.parse(put.body || "{}"), { model: "new-user-model" });
    assert.equal(calls.filter((call) => call.path === "/api/v1/settings" && call.method === "PUT").length, 1);
    assert.match(view.container.textContent || "", /User settings saved/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("does not retry a stale settings write and requires an explicit reload", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string }> = [];
  let puts = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string };
    calls.push(call);
    if (call.path === "/api/v1/models") return bridgeResponse(200, { items: [] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, { baseURL: "https://provider.example", model: "model-a", profile: "", apiKeySet: false, userConfig: { model: "model-a" }, canEditUserConfig: true });
    if (call.path === "/api/v1/settings" && call.method === "PUT") { puts++; return bridgeResponse(412, { detail: "Reload settings before saving again." }); }
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    (view.container.querySelector(".models-overview-editor") as HTMLDetailsElement).open = true;
    const model = view.container.querySelector<HTMLInputElement>('input[aria-label="Default model"]')!;
    await act(async () => setInputValue(model, "new-model"));
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save settings")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /config file changed elsewhere/i);
    assert.equal(puts, 1);
    assert.equal(save.disabled, true);
    const reload = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Reload settings")!;
    await act(async () => { reload.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(puts, 1);
    assert.match(view.container.textContent || "", /Settings reloaded/);
    assert.ok(calls.some((call) => call.method === "GET" && call.path === "/api/v1/settings"));
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("requires explicit confirmation before changing the provider endpoint", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string; headers?: Record<string, string>; body?: string }> = [];
  const current = { baseURL: "https://old.example/v1", model: "model-a", profile: "", apiKeySet: false, userConfig: { baseURL: "https://old.example/v1" }, canEditUserConfig: true };
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string; headers?: Record<string, string>; body?: string };
    calls.push(call);
    if (call.path === "/api/v1/models") return bridgeResponse(200, { items: [] });
    if (call.path === "/api/v1/settings" && call.method === "GET") return bridgeResponse(200, current);
    if (call.path === "/api/v1/settings" && call.method === "PUT") return bridgeResponse(200, { ...current, userConfig: { baseURL: "https://new.example/v1" } }, { ETag: '"settings-v2"' });
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    (view.container.querySelector(".models-overview-editor") as HTMLDetailsElement).open = true;
    const endpoint = view.container.querySelector<HTMLInputElement>('input[aria-label="Provider endpoint"]')!;
    await act(async () => setInputValue(endpoint, "https://new.example/v1"));
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save settings")!;
    assert.equal(save.disabled, true);
    assert.equal(calls.some((call) => call.method === "PUT"), false);
    const confirm = view.container.querySelector<HTMLInputElement>(".models-overview-confirm-endpoint input")!;
    await act(async () => { confirm.click(); });
    assert.equal(save.disabled, false);
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const put = calls.find((call) => call.path === "/api/v1/settings" && call.method === "PUT");
    assert.ok(put);
    assert.deepEqual(JSON.parse(put.body || "{}"), { baseURL: "https://new.example/v1" });
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("requires state reload after a lost save response and never retries automatically", async () => {
  const originalFetch = globalThis.fetch;
  let settingsReads = 0;
  let puts = 0;
  globalThis.fetch = async (_input, init) => {
    const call = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (call.path === "/api/v1/models") return bridgeResponse(200, { items: [] });
    if (call.path === "/api/v1/settings" && call.method === "GET") {
      settingsReads++;
      return bridgeResponse(200, { baseURL: "https://provider.example", model: "model-a", profile: "", apiKeySet: false, userConfig: { model: "model-a" }, canEditUserConfig: true });
    }
    if (call.path === "/api/v1/settings" && call.method === "PUT") { puts++; throw new TypeError("isolated response loss"); }
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const view = setup();
  try {
    await act(async () => { view.root.render(createElement(ModelsOverview)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    (view.container.querySelector(".models-overview-editor") as HTMLDetailsElement).open = true;
    const model = view.container.querySelector<HTMLInputElement>('input[aria-label="Default model"]')!;
    await act(async () => setInputValue(model, "new-model"));
    const save = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Save settings")!;
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(view.container.textContent || "", /save outcome is unknown/i);
    assert.equal(puts, 1);
    assert.equal(save.disabled, true);
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(puts, 1);
    const reload = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Reload settings")!;
    await act(async () => { reload.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(settingsReads, 2);
    assert.equal(puts, 1);
    assert.match(view.container.textContent || "", /Settings reloaded/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
