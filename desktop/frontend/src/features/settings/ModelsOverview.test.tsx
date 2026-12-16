import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { ModelsOverview } from "./ModelsOverview.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type Call = { method: string; path: string; headers?: Record<string, string>; body?: string };
type Reply = { status?: number; body: unknown } | undefined;

const COMMANDCODE = "https://api.commandcode.ai/provider/v1";
const DEEPSEEK = "https://api.deepseek.com";
const catalog = [
  { id: "deepseek/deepseek-v4.1-flash", name: "V4.1 Flash", group: "deepseek", free: false, vision: false, provider: "commandcode", providerName: "CreateCode" },
  { id: "poolside/laguna-s-2.1-free", name: "Laguna S 2.1", group: "free", free: true, vision: false, provider: "commandcode", providerName: "CreateCode" },
  { id: "deepseek::deepseek-flash", name: "DeepSeek V4.1 Flash", group: "DeepSeek", free: false, vision: true, provider: "deepseek", providerName: "DeepSeek" },
];

/** A small stand-in for the server: keys, settings with an ETag, and one scripted override. */
function fakeServer(options: { keys?: string[]; settings?: Record<string, unknown>; ids?: string[]; override?: (call: Call) => Reply } = {}) {
  const calls: Call[] = [];
  const keys = new Set(options.keys ?? []);
  let version = 1;
  let settings: Record<string, unknown> & { baseURL: string; model: string } = { baseURL: COMMANDCODE, model: "deepseek/deepseek-v4.1-flash", profile: "", userConfig: {}, canEditUserConfig: true, configSources: {}, ...options.settings };
  const presets: Array<Record<string, unknown> & { id: string; baseURL: string }> = [
    { id: "commandcode", name: "CreateCode", baseURL: COMMANDCODE, model: "deepseek/deepseek-v4.1-flash", modelName: "V4.1 Flash", keyURL: "https://commandcode.ai/studio/" },
    { id: "deepseek", name: "DeepSeek", baseURL: DEEPSEEK, model: "deepseek-flash", modelName: "DeepSeek V4.1 Flash", keyURL: "https://platform.deepseek.com/api_keys" },
    { id: "groq", name: "Groq", baseURL: "https://api.groq.com/openai/v1", model: "", modelName: "", keyURL: "https://console.groq.com/keys" },
  ];
  const respond = (call: Call): Reply => {
    const scripted = options.override?.(call);
    if (scripted) return scripted;
    const path = call.path.replace("/api/v1", "");
    if (path === "/models") return { body: { items: catalog } };
    if (path === "/providers" && call.method === "GET") return { body: { items: presets.map((item) => ({ ...item, keyConfigured: keys.has(item.id) })) } };
    if (path.startsWith("/providers") && path.split("/").length <= 3 && call.method !== "GET") {
      const id = path.split("/")[2] || "my-server";
      const at = presets.findIndex((item) => item.id === id);
      if (call.method === "DELETE") { presets.splice(at, 1); return { body: {} }; }
      const { apiKey, ...rest } = JSON.parse(call.body || "{}");
      if (apiKey) keys.add(id);
      const item = { id, model: "", modelName: "", custom: true, connected: true, ...rest };
      if (at < 0) presets.push(item); else presets[at] = item;
      return { status: at < 0 ? 201 : 200, body: { ...item, keyConfigured: keys.has(id) } };
    }
    if (path === "/settings") {
      if (call.method === "PUT") {
        version += 1;
        settings = { ...settings, ...JSON.parse(call.body || "{}") };
      }
      const used = presets.find((item) => item.baseURL === settings.baseURL);
      return { body: { apiKeySet: !!used && keys.has(used.id), ...settings } };
    }
    const [, , id, action] = path.split("/");
    if (action === "key") {
      if (call.method === "PUT") keys.add(id);
      else keys.delete(id);
      return { body: { provider: id, keyConfigured: keys.has(id) } };
    }
    if (action === "check" || path === "/models/refresh") return { body: { ok: true, ids: options.ids ?? ["deepseek-flash", "deepseek-new"] } };
    throw new Error(`Unexpected API request: ${call.method} ${call.path}`);
  };
  const original = globalThis.fetch;
  globalThis.fetch = (async (_input: unknown, init?: RequestInit) => {
    const call = JSON.parse(String(init?.body)) as Call;
    calls.push(call);
    const reply = respond(call)!;
    return new Response(JSON.stringify({ status: reply.status ?? 200, body: JSON.stringify(reply.body), headers: { ETag: `"v${version}"` } }), { status: 200 });
  }) as typeof fetch;
  return { calls, sent: (method: string, path: string) => calls.filter((call) => call.method === method && call.path === `/api/v1${path}`), restore: () => { globalThis.fetch = original; } };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 5));

async function open(server: ReturnType<typeof fakeServer>, props: Parameters<typeof ModelsOverview>[0] = {}) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  await act(async () => { root.render(createElement(ModelsOverview, props)); await settle(); });
  const button = (label: string, scope: ParentNode = container) => {
    const found = [...scope.querySelectorAll("button")].find((item) => item.getAttribute("aria-label") === label || (item.querySelector("small") ? item.textContent?.startsWith(label) : item.textContent === label));
    assert.ok(found, `button ${label}`);
    return found;
  };
  return {
    container,
    button,
    text: () => container.textContent || "",
    row: (id: string) => container.querySelector(`[data-provider="${id}"]`)!,
    click: (label: string, scope?: ParentNode) => act(async () => { button(label, scope).click(); await settle(); }),
    add: async (name: string) => {
      const opener = [...container.querySelectorAll("button")].find((item) => item.textContent === "Add provider");
      if (opener) await act(async () => { opener.click(); await settle(); });
      await act(async () => { button(name, container.querySelector(".pv-catalog")!).click(); await settle(); });
    },
    toggle: (id: string) => act(async () => { container.querySelector<HTMLButtonElement>(`[data-provider="${id}"] .pv-toggle`)!.click(); await settle(); }),
    type: (label: string, value: string) => act(async () => {
      const input = container.querySelector<HTMLInputElement>(`input[aria-label="${label}"]`)!;
      assert.ok(input, `input ${label}`);
      const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"))!;
      (input as unknown as Record<string, { onChange: (event: never) => void }>)[key].onChange({ currentTarget: { value } } as never);
    }),
    submit: () => act(async () => { container.querySelector("form")!.dispatchEvent(new dom.window.Event("submit", { bubbles: true, cancelable: true })); await settle(); }),
    close: () => { act(() => root.unmount()); container.remove(); server.restore(); },
  };
}

test("the first key is saved, checked, and becomes the default in one step", async () => {
  const server = fakeServer();
  let selected = "";
  const view = await open(server, { onModelSelected: (model) => { selected = model.id; } });
  try {
    assert.match(view.text(), /Not set\. Connect a provider first/);
    assert.equal(view.container.querySelector(".pv-row"), null, "nothing is listed before it is connected");
    await view.add("DeepSeek");
    assert.equal(document.activeElement?.getAttribute("aria-label"), "DeepSeek API key");
    await view.type("DeepSeek API key", "sample-key-value");
    await view.submit();
    assert.equal(document.activeElement, view.button("Check"), "focus moves on when the form is gone");
    assert.deepEqual(JSON.parse(server.sent("PUT", "/providers/deepseek/key")[0].body || "{}"), { apiKey: "sample-key-value" });
    const saved = server.sent("PUT", "/settings");
    assert.equal(saved.length, 1);
    assert.deepEqual(JSON.parse(saved[0].body || "{}"), { baseURL: DEEPSEEK, model: "deepseek-flash" });
    assert.equal(saved[0].headers?.["If-Match"], '"v1"');
    assert.equal(selected, "deepseek-flash");
    assert.match(view.row("deepseek").textContent || "", /Connected.*In use/);
    assert.doesNotMatch(view.container.innerHTML, /sample-key-value/);
    assert.equal(server.calls.some((call) => call.path.includes("/prompt")), false);
  } finally { view.close(); }
});

test("saving another provider's key leaves the default model alone", async () => {
  const server = fakeServer({ keys: ["commandcode"] });
  const view = await open(server);
  try {
    await view.add("DeepSeek");
    await view.type("DeepSeek API key", "sample-key-value");
    await view.submit();
    assert.equal(server.sent("PUT", "/settings").length, 0);
    assert.match(view.row("commandcode").textContent || "", /In use/);
    assert.match(view.row("deepseek").textContent || "", /Connected/);
    await view.click("Use DeepSeek");
    assert.deepEqual(JSON.parse(server.sent("PUT", "/settings")[0].body || "{}"), { baseURL: DEEPSEEK, model: "deepseek-flash" });
    assert.match(view.row("deepseek").textContent || "", /In use/);
    assert.match(view.text(), /Default model is now DeepSeek V4\.1 Flash/);
    assert.notEqual(document.activeElement, document.body);
  } finally { view.close(); }
});

test("a rejected first key stays saved but never becomes the default", async () => {
  const server = fakeServer({ override: (call) => (call.path.endsWith("/check") ? { body: { ok: false, ids: [], providerStatus: 401 } } : undefined) });
  const view = await open(server);
  try {
    await view.add("DeepSeek");
    await view.type("DeepSeek API key", "sample-key-value");
    await view.submit();
    assert.match(view.row("deepseek").textContent || "", /Key rejected/);
    assert.match(view.text(), /rejected authentication \(HTTP 401\)/);
    assert.equal(server.sent("PUT", "/settings").length, 0);
    assert.equal(server.sent("PUT", "/providers/deepseek/key").length, 1);
  } finally { view.close(); }
});

test("a first key whose account lacks the usual model asks for a model instead", async () => {
  const server = fakeServer({ ids: ["deepseek-new"] });
  const view = await open(server);
  try {
    await view.add("DeepSeek");
    await view.type("DeepSeek API key", "sample-key-value");
    await view.submit();
    assert.equal(server.sent("PUT", "/settings").length, 0);
    assert.match(view.text(), /is not offered to this account/);
    assert.ok(view.container.querySelector("#default-model-picker"));
  } finally { view.close(); }
});

test("removing a key asks first, and the one in use is kept while another provider is connected", async () => {
  const server = fakeServer({ keys: ["commandcode", "deepseek"] });
  const view = await open(server);
  try {
    await view.toggle("commandcode");
    await view.click("Remove key");
    assert.match(view.text(), /Choose a default model from another provider first/);
    await view.toggle("deepseek");
    await view.click("Remove key");
    assert.match(view.text(), /cannot be restored/);
    assert.equal(server.calls.some((call) => call.method === "DELETE"), false);
    await view.click("Remove key", view.container.querySelector(".pv-confirm")!);
    assert.equal(server.sent("DELETE", "/providers/deepseek/key").length, 1);
    assert.equal(view.row("deepseek"), null);
  } finally { view.close(); }
});

test("nothing is asked of a provider until a check or a list is requested", async () => {
  const server = fakeServer({ keys: ["commandcode", "deepseek"] });
  const view = await open(server);
  try {
    assert.equal(server.calls.some((call) => call.method === "POST"), false);
    assert.match(view.row("deepseek").textContent || "", /Key saved/);
    await view.toggle("deepseek");
    await view.click("Check");
    assert.equal(server.sent("POST", "/providers/deepseek/check").length, 1);
    assert.match(view.text(), /Models listed: 2.*No prompt was sent/);
  } finally { view.close(); }
});

test("the picker lists connected providers only, searches, and saves the chosen model", async () => {
  const server = fakeServer({ keys: ["commandcode"] });
  let selected = "";
  const view = await open(server, { onModelSelected: (model) => { selected = model.id; } });
  try {
    await view.click("Change");
    const names = () => [...view.container.querySelectorAll(".pv-models li")].map((item) => item.textContent);
    assert.equal(names().length, 2, "the direct DeepSeek model needs a DeepSeek key");
    assert.equal(view.container.querySelector("[aria-current]")?.textContent?.includes("V4.1 Flash"), true);
    await view.type("Find a model", "laguna");
    assert.equal(names().length, 1);
    assert.match(names()[0] || "", /Free tier/);
    await act(async () => { view.container.querySelector<HTMLButtonElement>(".pv-models li button")!.click(); await settle(); });
    assert.deepEqual(JSON.parse(server.sent("PUT", "/settings")[0].body || "{}"), { model: "poolside/laguna-s-2.1-free" });
    assert.equal(selected, "poolside/laguna-s-2.1-free");
    assert.equal(view.container.querySelector("#default-model-picker"), null);
    assert.equal(document.activeElement, view.button("Change"));
  } finally { view.close(); }
});

test("an uncertain model save is read back, never repeated", async () => {
  const server = fakeServer({ keys: ["commandcode", "deepseek"], override: (call) => (call.path.endsWith("/settings") && call.method === "PUT" ? { status: 502, body: { detail: "connection lost" } } : undefined) });
  let selected = "";
  const view = await open(server, { onModelSelected: (model) => { selected = model.id; } });
  try {
    await view.click("Use DeepSeek");
    assert.equal(server.sent("PUT", "/settings").length, 1);
    assert.equal(server.sent("GET", "/settings").length, 2);
    assert.match(view.text(), /The default model was not changed/);
    assert.equal(selected, "");
  } finally { view.close(); }
});

test("values fixed outside the screen say where, and block choices that would do nothing", async () => {
  const server = fakeServer({ keys: ["commandcode", "deepseek"], settings: { configSources: { model: "environment", baseURL: "project profile" } } });
  const view = await open(server);
  try {
    assert.match(view.text(), /CREATECODE_MODEL/);
    assert.match(view.text(), /profile\.<active profile>\.base_url/);
    assert.equal((view.button("Use DeepSeek") as HTMLButtonElement).disabled, true);
    await view.click("Change");
    assert.equal([...view.container.querySelectorAll<HTMLButtonElement>(".pv-models li button")].every((item) => item.disabled), true);
  } finally { view.close(); }
});

test("a custom endpoint is its own row and is checked with the server's settings", async () => {
  const server = fakeServer({ keys: ["deepseek"], settings: { baseURL: "https://redacted@provider.example/v1?redacted", model: "model-a", apiKeySet: true } });
  const view = await open(server);
  try {
    assert.match(view.row("custom").textContent || "", /provider\.example.*Key set on the server.*In use/);
    assert.doesNotMatch(view.row("custom").textContent || "", /redacted/);
    await view.toggle("custom");
    await view.click("Check");
    assert.equal(server.sent("POST", "/models/refresh").length, 1);
  } finally { view.close(); }
});

test("without admin access keys cannot be edited", async () => {
  const server = fakeServer({ settings: { canEditUserConfig: false } });
  const view = await open(server);
  try {
    assert.equal(view.container.querySelector('input[type="password"]'), null);
    assert.match(view.text(), /Admin access is required to change provider keys/);
  } finally { view.close(); }
});

test("the open conversation's model is shown only when it differs", async () => {
  const same = await open(fakeServer(), { activeConversationModel: { model: "deepseek/deepseek-v4.1-flash", source: "config" } });
  assert.doesNotMatch(same.text(), /open conversation uses/);
  same.close();
  const other = await open(fakeServer(), { activeConversationModel: { model: "model-b", source: "session" } });
  assert.match(other.text(), /open conversation uses model-b \(chosen for that conversation\)/);
  other.close();
});

test("a failed catalog is reported while the rest of the page works", async () => {
  const server = fakeServer({ override: (call) => (call.path === "/api/v1/models" ? { status: 503, body: { detail: "isolated catalog failure" } } : undefined) });
  const view = await open(server);
  try {
    assert.match(view.text(), /Could not load all model settings/);
    assert.ok(view.button("DeepSeek"));
  } finally { view.close(); }
});

test("saves typed user settings with the current ETag and shows where each value comes from", async () => {
  const server = fakeServer({ settings: { budgetTokens: 1200, userConfig: { model: "user-model", budgetTokens: "1200" }, configSources: { model: "environment", budgetTokens: "user" } } });
  const view = await open(server);
  try {
    assert.match(view.text(), /Source: Environment variable \(takes precedence; saving here does not change it\)/);
    assert.match(view.text(), /1,200 tokens/);
    await view.type("Model ID", "new-user-model");
    await view.click("Save settings");
    const put = server.sent("PUT", "/settings");
    assert.equal(put.length, 1);
    assert.equal(put[0].headers?.["If-Match"], '"v1"');
    assert.deepEqual(JSON.parse(put[0].body || "{}"), { model: "new-user-model" });
    assert.match(view.text(), /User settings saved/);
  } finally { view.close(); }
});

test("the limits form follows a default chosen above it", async () => {
  const server = fakeServer({ keys: ["commandcode", "deepseek"], settings: { userConfig: { model: "old" } }, override: (call) => (call.path.endsWith("/settings") && call.method === "PUT" ? { body: { baseURL: DEEPSEEK, model: "deepseek-flash", profile: "", apiKeySet: true, userConfig: { model: "deepseek-flash" }, canEditUserConfig: true } } : undefined) });
  const view = await open(server);
  try {
    const value = () => view.container.querySelector<HTMLInputElement>('input[aria-label="Model ID"]')!.value;
    assert.equal(value(), "old");
    await view.click("Use DeepSeek");
    assert.equal(value(), "deepseek-flash");
  } finally { view.close(); }
});

test("does not retry a stale or lost settings write and requires an explicit reload", async () => {
  for (const [reply, message] of [
    [() => ({ status: 412, body: { detail: "Reload settings before saving again." } }), /config file changed elsewhere/i],
    [() => { throw new TypeError("isolated response loss"); }, /save outcome is unknown/i],
  ] as Array<[() => Reply, RegExp]>) {
    const server = fakeServer({ override: (call) => (call.path.endsWith("/settings") && call.method === "PUT" ? reply() : undefined) });
    const view = await open(server);
    try {
      await view.type("Model ID", "new-model");
      const save = view.button("Save settings") as HTMLButtonElement;
      await view.click("Save settings");
      assert.match(view.text(), message);
      assert.equal(save.disabled, true);
      await view.click("Reload settings");
      assert.equal(server.sent("PUT", "/settings").length, 1);
      assert.match(view.text(), /Settings reloaded/);
    } finally { view.close(); }
  }
});

test("requires explicit confirmation before changing the provider endpoint", async () => {
  const server = fakeServer();
  const view = await open(server);
  try {
    await view.type("Provider endpoint", "https://new.example/v1");
    const save = view.button("Save settings") as HTMLButtonElement;
    assert.equal(save.disabled, true);
    await act(async () => { view.container.querySelector<HTMLInputElement>(".models-overview-confirm-endpoint input")!.click(); });
    assert.equal(save.disabled, false);
    await view.click("Save settings");
    assert.deepEqual(JSON.parse(server.sent("PUT", "/settings")[0].body || "{}"), { baseURL: "https://new.example/v1" });
  } finally { view.close(); }
});

test("only connected providers are listed; the rest are found by name", async () => {
  const server = fakeServer({ keys: ["commandcode"] });
  const view = await open(server);
  try {
    assert.equal(view.container.querySelectorAll(".pv-row").length, 1);
    assert.match(view.container.querySelector(".pv-default")!.textContent || "", /Provider.*CreateCode.*Model.*V4\.1 Flash/);
    await view.click("Add provider");
    assert.equal(document.activeElement?.getAttribute("aria-label"), "Find a provider");
    await view.type("Find a provider", "gro");
    assert.deepEqual([...view.container.querySelectorAll("[data-add]")].map((item) => item.getAttribute("data-add")), ["other", "groq"]);
    await view.click("Not in the list");
    assert.equal(view.container.querySelector<HTMLInputElement>('input[aria-label="Provider name"]')!.value, "gro", "what was searched for is kept");
  } finally { view.close(); }
});

test("cancelling a new provider returns to the list without saving", async () => {
  const server = fakeServer({ keys: ["commandcode"] });
  const view = await open(server);
  try {
    await view.add("Groq");
    assert.ok(view.row("groq"));
    await view.click("Cancel");
    assert.equal(view.row("groq"), null);
    assert.ok(view.container.querySelector(".pv-catalog"));
    assert.equal(server.calls.some((call) => call.method === "PUT"), false);
  } finally { view.close(); }
});

test("a provider without a usual model asks for one from its own list", async () => {
  const server = fakeServer({ ids: ["fast-model"] });
  const view = await open(server);
  try {
    await view.add("Groq");
    await view.type("Groq API key", "sample-key-value");
    await view.submit();
    assert.equal(server.sent("PUT", "/settings").length, 0, "no model is guessed");
    assert.match(view.text(), /Choose a default model to start/);
    await act(async () => { view.container.querySelector<HTMLButtonElement>(".pv-models li button")!.click(); await settle(); });
    assert.deepEqual(JSON.parse(server.sent("PUT", "/settings")[0].body || "{}"), { baseURL: "https://api.groq.com/openai/v1", model: "fast-model" });
  } finally { view.close(); }
});

test("a provider that does not answer is not called a rejected key", async () => {
  const server = fakeServer({ keys: ["commandcode"], override: (call) => (call.path.endsWith("/check") ? { body: { ok: false, ids: [], providerStatus: 0 } } : undefined) });
  const view = await open(server);
  try {
    await view.toggle("commandcode");
    await view.click("Check");
    assert.match(view.row("commandcode").textContent || "", /Check failed.*did not answer/);
  } finally { view.close(); }
});

test("a server on the user's own machine is added without a key and can start right away", async () => {
  const server = fakeServer({ ids: ["qwen3-coder:30b"] });
  let changed = 0;
  const view = await open(server, { onProvidersChanged: () => { changed += 1; } });
  try {
    await view.add("Ollama");
    assert.equal(view.container.querySelector<HTMLInputElement>('input[aria-label="Provider API URL"]')!.value, "http://localhost:11434/v1");
    await view.submit();
    assert.deepEqual(JSON.parse(server.sent("POST", "/providers")[0].body || "{}"), { name: "Ollama", baseURL: "http://localhost:11434/v1", protocol: "openai" });
    assert.match(view.row("my-server").textContent || "", /Ollama.*localhost:11434.*Connected/);
    assert.ok(changed > 0, "model lists elsewhere are told");
    await act(async () => { view.container.querySelector<HTMLButtonElement>(".pv-models li button")!.click(); await settle(); });
    assert.deepEqual(JSON.parse(server.sent("PUT", "/settings")[0].body || "{}"), { baseURL: "http://localhost:11434/v1", model: "qwen3-coder:30b" });
  } finally { view.close(); }
});

test("a refused address keeps the form and what was typed", async () => {
  const server = fakeServer({ keys: ["commandcode"], override: (call) => (call.method === "POST" && call.path.endsWith("/providers") ? { status: 409, body: { title: "already listed", detail: "This address is already listed as Groq." } } : undefined) });
  const view = await open(server);
  try {
    await view.click("Add provider");
    await view.click("Not in the list");
    await view.type("Provider name", "Mine");
    await view.type("Provider API URL", "https://api.groq.com/openai/v1");
    await view.type("Provider API key", "sample-key-value");
    await view.submit();
    assert.match(view.container.querySelector('.pv-catalog [role="alert"]')?.textContent || "", /already listed as Groq/);
    assert.equal(view.container.querySelector<HTMLInputElement>('input[aria-label="Provider name"]')!.value, "Mine");
  } finally { view.close(); }
});

test("an added provider can be edited and removed, and says that its key goes with the address", async () => {
  const server = fakeServer({ keys: ["commandcode"] });
  const view = await open(server);
  try {
    await view.click("Add provider");
    await view.click("Not in the list");
    await view.type("Provider name", "Mine");
    await view.type("Provider API URL", "https://llm.example/v1");
    await view.submit();
    assert.equal(server.sent("PUT", "/settings").length, 0, "the default stays");
    const row = view.row("my-server");
    await view.click("Edit", row);
    await view.type("Provider API URL", "https://other.example/v1");
    assert.match(view.text(), /belongs to the old URL and will be removed/);
    await view.submit();
    assert.deepEqual(JSON.parse(server.sent("PUT", "/providers/my-server")[0].body || "{}"), { name: "Mine", baseURL: "https://other.example/v1", protocol: "openai" });
    await view.click("Remove provider");
    assert.equal(server.sent("DELETE", "/providers/my-server").length, 0);
    await view.click("Remove provider", view.container.querySelector(".pv-confirm")!);
    assert.equal(server.sent("DELETE", "/providers/my-server").length, 1);
    assert.equal(view.row("my-server"), null);
  } finally { view.close(); }
});

test("a list anyone can read does not prove the key", async () => {
  const server = fakeServer({ keys: ["commandcode"], override: (call) => (call.path.endsWith("/check") ? { body: { ok: true, ids: ["a"], keyVerified: false } } : undefined) });
  const view = await open(server);
  try {
    await view.toggle("commandcode");
    await view.click("Check");
    assert.match(view.row("commandcode").textContent || "", /Key saved.*only proven by the first message/);
    assert.doesNotMatch(view.row("commandcode").textContent || "", /Connected/);
  } finally { view.close(); }
});
