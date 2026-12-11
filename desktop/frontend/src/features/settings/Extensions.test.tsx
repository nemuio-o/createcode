import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { Extensions } from "./Extensions.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function bridgeResponse(status: number, body: unknown) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

function setInputValue(input: HTMLInputElement, value: string) {
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ target: { value } } as never);
}

test("webhook setting saves through admin API without echoing or sending the secret", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string; body?: unknown }> = [];
  const secret = "https://hooks.slack.com/services/synthetic-secret";
  let configured: "none" | "secret-store" = "none";
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    calls.push({ ...request, body: request.body ? JSON.parse(request.body) : undefined });
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: true });
    if (request.path === "/api/v1/mcp") return bridgeResponse(200, { servers: {} });
    if (request.path === "/api/v1/plugins") return bridgeResponse(200, { items: [], claude: [] });
    if (request.path === "/api/v1/hooks") return bridgeResponse(200, { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [], events: [], warnings: [] });
    if (request.path === "/api/v1/notify/webhook") {
      if (request.method === "GET") return bridgeResponse(200, { configured: configured === "secret-store", source: configured });
      if (request.method === "PUT") {
        assert.deepEqual(JSON.parse(request.body || "{}"), { webhookSecret: secret });
        configured = "secret-store";
        return bridgeResponse(200, { configured: true, source: configured });
      }
      if (request.method === "DELETE") {
        configured = "none";
        return bridgeResponse(200, { configured: false, source: configured });
      }
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(Extensions)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const input = container.querySelector<HTMLInputElement>('input[type="password"]');
    assert.ok(input);
    await act(async () => {
      setInputValue(input, secret);
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const save = [...container.querySelectorAll("button")].find((button) => button.textContent === "Save webhook");
    assert.ok(save);
    await act(async () => { save.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.match(container.textContent || "", /saved in the current user's secret store/i);
    assert.doesNotMatch(container.textContent || "", /synthetic-secret/);
    assert.equal(calls.filter((call) => call.path === "/api/v1/notify/webhook" && call.method === "PUT").length, 1);
    assert.equal(calls.some((call) => /notify|webhook/i.test(call.path) && call.method === "POST"), false);

    const remove = [...container.querySelectorAll("button")].find((button) => button.textContent === "Remove saved webhook");
    assert.ok(remove);
    await act(async () => { remove.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(calls.filter((call) => call.path === "/api/v1/notify/webhook" && call.method === "DELETE").length, 1);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("explains missing admin access and disables extension management before mutations", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    calls.push(request);
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: false });
    if (request.path === "/api/v1/mcp") return bridgeResponse(200, { servers: { "local-tool": { name: "local-tool", source: "user", transport: "stdio", enabled: false, trusted: false, needsTrust: true, envKeys: [], headerKeys: [], native: true } } });
    if (request.path === "/api/v1/plugins") return bridgeResponse(200, { items: [], claude: [{ name: "sample", description: "sample plugin", version: "1", dir: "sample", trusted: false, commands: 0, skills: 0, agents: 0, warnings: [], hasHooks: false, hasMCPServers: false }] });
    if (request.path === "/api/v1/hooks") return bridgeResponse(200, { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [], events: [], warnings: [] });
    if (request.path === "/api/v1/plugins/marketplace?q=") return bridgeResponse(200, { items: [{ id: "sample", name: "Sample", version: "2", description: "sample", installed: false, enabled: false, updateAvailable: false }], catalogConfigured: true });
    if (request.path === "/api/v1/notify/webhook") return bridgeResponse(200, { configured: false, source: "none" });
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(Extensions)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /requires admin access/i);
    assert.match(container.textContent || "", /catalog entries do not declare plugin permissions or capabilities/i);
    const install = [...container.querySelectorAll("button")].find((button) => button.textContent === "Install");
    assert.ok(install?.disabled);
    const trustedServer = container.querySelector<HTMLInputElement>('input[aria-label="Trusted local-tool"]');
    assert.ok(trustedServer?.disabled);
    const trustedPlugin = container.querySelector<HTMLInputElement>('input[aria-label="Trusted plugin sample"]');
    assert.ok(trustedPlugin?.disabled);
    const saveWebhook = [...container.querySelectorAll("button")].find((button) => button.textContent === "Save webhook");
    assert.ok(saveWebhook?.disabled);
    install.click();
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(calls.some((call) => call.method === "POST"), false);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("confirms an install whose POST response was lost without resending it", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string }> = [];
  let installed = false;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    calls.push(request);
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: true });
    if (request.path === "/api/v1/mcp") return bridgeResponse(200, { servers: {} });
    if (request.path === "/api/v1/plugins") return bridgeResponse(200, { items: [], claude: [] });
    if (request.path === "/api/v1/hooks") return bridgeResponse(200, { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [], events: [], warnings: [] });
    if (request.path === "/api/v1/notify/webhook") return bridgeResponse(200, { configured: false, source: "none" });
    if (request.path === "/api/v1/plugins/marketplace?q=") return bridgeResponse(200, {
      catalogConfigured: true,
      items: [{ id: "sample", name: "Sample", version: "2", description: "sample", installed, enabled: false, installedVersion: installed ? "2" : undefined, updateAvailable: false }],
    });
    if (request.path === "/api/v1/plugins/marketplace/sample/install" && request.method === "POST") {
      installed = true;
      throw new Error("synthetic response interruption");
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(Extensions)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const install = [...container.querySelectorAll("button")].find((button) => button.textContent === "Install");
    assert.ok(install);
    await act(async () => { install.click(); await new Promise((resolve) => setTimeout(resolve, 0)); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.match(container.textContent || "", /server reports it as installed/i);
    assert.doesNotMatch(container.textContent || "", /could not be installed/i);
    assert.equal(calls.filter((call) => call.method === "POST" && call.path.endsWith("/sample/install")).length, 1);
    assert.equal([...container.querySelectorAll("button")].some((button) => button.textContent === "Install"), false);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});
