import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { Extensions } from "./Extensions.tsx";
import { fullCommandLine, quoteArg } from "./MCPTrustConsentDialog.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });

dom.window.HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) { this.removeAttribute("open"); };
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function bridgeResponse(status: number, body: unknown) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

test("full command line quotes every argument that needs it", () => {
  assert.equal(quoteArg("--port"), "--port");
  assert.equal(quoteArg("a b"), "'a b'");
  assert.equal(quoteArg(""), "''");
  assert.equal(quoteArg("it's"), "'it'\\''s'");
  assert.equal(fullCommandLine({ command: "npx", args: ["-y", "@scope/server", "--root", "C:\\src\\demo folder"] }), "npx -y @scope/server --root 'C:\\src\\demo folder'");
});

test("trusting a local MCP server shows the full command first and binds the grant to the digest", async () => {
  const originalFetch = globalThis.fetch;
  const puts: unknown[] = [];
  const server = { name: "local-tool", source: "claude-project", transport: "stdio", enabled: true, trusted: false, needsTrust: true, envKeys: ["API_TOKEN"], headerKeys: [], native: false, digest: "d1", command: "node", args: ["server.js", "--root", "a b"] };
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: true });
    if (request.path === "/api/v1/mcp" && request.method === "GET") return bridgeResponse(200, { servers: { "local-tool": server } });
    if (request.path === "/api/v1/mcp" && request.method === "PUT") { puts.push(JSON.parse(request.body || "{}")); return bridgeResponse(200, { ...server, trusted: true, needsTrust: false }); }
    if (request.path === "/api/v1/mcp/check") return bridgeResponse(200, { ok: true, needsSignIn: false, message: "", tools: [] });
    if (request.path === "/api/v1/plugins") return bridgeResponse(200, { items: [], claude: [] });
    if (request.path === "/api/v1/hooks") return bridgeResponse(200, { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [], events: [], warnings: [] });
    if (request.path === "/api/v1/skills") return bridgeResponse(200, { items: [] });
    if (request.path === "/api/v1/plugins/sources") return bridgeResponse(200, { sources: [] });
    if (request.path === "/api/v1/plugins/marketplace?q=") return bridgeResponse(200, { items: [], catalogConfigured: false });
    if (request.path === "/api/v1/notify/webhook") return bridgeResponse(200, { configured: false, source: "none" });
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(Extensions)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[data-ext-id="server:local-tool"]')!.click(); });
    const trusted = container.querySelector<HTMLInputElement>('input[aria-label="Use local-tool"]');
    assert.ok(trusted && !trusted.disabled && !trusted.checked);
    await act(async () => { trusted.click(); });
    assert.equal(puts.length, 0, "nothing is trusted before consent");
    const command = container.querySelector(".mcp-consent-command");
    assert.equal(command?.textContent, "node server.js --root 'a b'");
    assert.match(container.textContent || "", /API_TOKEN/);
    const allow = [...container.querySelectorAll("button")].find((button) => button.textContent === "Allow to run");
    assert.ok(allow);
    await act(async () => { allow.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.deepEqual(puts, [{ name: "local-tool", source: "claude-project", trusted: true, digest: "d1" }]);
    assert.equal(container.querySelector(".mcp-consent-command"), null);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("cancelling consent leaves the server untrusted", async () => {
  const originalFetch = globalThis.fetch;
  let putCount = 0;
  const server = { name: "local-tool", source: "user", transport: "stdio", enabled: true, trusted: false, needsTrust: true, envKeys: [], headerKeys: [], native: true, digest: "d1", command: "node", args: [] };
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (request.method === "PUT") putCount++;
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: true });
    if (request.path === "/api/v1/mcp") return bridgeResponse(200, { servers: { "local-tool": server } });
    if (request.path === "/api/v1/mcp/check") return bridgeResponse(200, { ok: true, needsSignIn: false, message: "", tools: [] });
    if (request.path === "/api/v1/plugins") return bridgeResponse(200, { items: [], claude: [] });
    if (request.path === "/api/v1/hooks") return bridgeResponse(200, { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [], events: [], warnings: [] });
    if (request.path === "/api/v1/skills") return bridgeResponse(200, { items: [] });
    if (request.path === "/api/v1/plugins/sources") return bridgeResponse(200, { sources: [] });
    if (request.path === "/api/v1/plugins/marketplace?q=") return bridgeResponse(200, { items: [], catalogConfigured: false });
    if (request.path === "/api/v1/notify/webhook") return bridgeResponse(200, { configured: false, source: "none" });
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(Extensions)); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[data-ext-id="server:local-tool"]')!.click(); });
    await act(async () => { container.querySelector<HTMLInputElement>('input[aria-label="Use local-tool"]')!.click(); });
    const cancel = [...container.querySelectorAll("button")].find((button) => button.textContent === "Cancel");
    await act(async () => { cancel!.click(); });
    assert.equal(putCount, 0);
    assert.equal(container.querySelector(".mcp-consent-command"), null);
    assert.equal(container.querySelector<HTMLInputElement>('input[aria-label="Use local-tool"]')!.checked, false);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("Esc in the consent dialog closes only that dialog", async () => {
  const { MCPTrustConsentDialog } = await import("./MCPTrustConsentDialog.tsx");
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let outer = 0;
  let inner = 0;
  const server = { name: "s", source: "user", transport: "stdio", command: "node", args: [], envKeys: [], headerKeys: [] };
  await act(async () => {
    root.render(createElement("dialog", { onCancel: () => { outer++; } },
      createElement(MCPTrustConsentDialog, { server, busy: false, onConfirm: () => {}, onCancel: () => { inner++; } })));
  });
  const dialog = container.querySelector(".mcp-consent-dialog")!;
  await act(async () => { dialog.dispatchEvent(new dom.window.Event("cancel", { cancelable: true })); });
  assert.equal(inner, 1);
  assert.equal(outer, 0);
  await act(async () => root.unmount());
  container.remove();
});

test("a definition with ${NAME} values says the command is filled in at start", async () => {
  const { MCPTrustConsentDialog } = await import("./MCPTrustConsentDialog.tsx");
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const server = { name: "docs index", source: "user", transport: "stdio", command: "${TOOL_BIN}", args: ["--root", "${HOME}/docs"], envKeys: [], headerKeys: [] };
  await act(async () => { root.render(createElement(MCPTrustConsentDialog, { server, busy: false, onConfirm: () => {}, onCancel: () => {} })); });
  assert.match(container.textContent || "", /filled in from the environment when the server starts/);
  const dialog = container.querySelector(".mcp-consent-dialog")!;
  const labelled = dialog.getAttribute("aria-labelledby") || "";
  assert.doesNotMatch(labelled, /\s/, "the title id must not contain spaces");
  assert.equal(document.getElementById(labelled)?.textContent, "Allow docs index to run?");
  await act(async () => root.unmount());
  container.remove();
});

