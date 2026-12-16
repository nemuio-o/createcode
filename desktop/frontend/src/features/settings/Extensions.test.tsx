import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import type { ComponentType } from "react";
import { createRoot } from "react-dom/client";
import { Extensions } from "./Extensions.tsx";
import { NotifyWebhook } from "./NotifyWebhook.tsx";
import { authorizationValue, inFolder, isInside, knownService, splitCommand } from "./extensionsModel.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
dom.window.HTMLDialogElement.prototype.showModal = function showModal(this: HTMLDialogElement) { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function close(this: HTMLDialogElement) { this.removeAttribute("open"); };
const opened: string[] = [];
dom.window.open = ((url: string) => { opened.push(url); return null; }) as never;
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type Call = { method: string; path: string; body?: Record<string, unknown> };
type Answer = unknown | { status: number; body: unknown };
const server = (name: string, rest: object = {}) => ({ name, source: "createcode-user", transport: "http", enabled: true, trusted: true, needsTrust: false, envKeys: [], headerKeys: [], native: true, digest: "d1", url: `https://${name}.example/mcp`, disabledTools: [], ...rest });
const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

/** The page against a small stand-in server; `answer` wins over the defaults. */
async function open(answer: (call: Call) => Answer | undefined = () => undefined, page: ComponentType<{ cwd?: string; onTry?: (text: string) => void }> = Extensions, props: { cwd?: string; onTry?: (text: string) => void } = {}) {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const raw = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    const call: Call = { method: raw.method, path: raw.path.replace("/api/v1", ""), body: raw.body ? JSON.parse(raw.body) : undefined };
    calls.push(call);
    let body = answer(call);
    let status = 200;
    if (body && typeof body === "object" && "status" in body && "body" in body) ({ status, body } = body as { status: number; body: unknown });
    const defaults: Record<string, unknown> = {
      "/settings": { canEditUserConfig: true }, "/mcp": { servers: {} }, "/plugins": { items: [], claude: [] }, "/skills": { items: [] },
      "/hooks": { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [] }, "/plugins/sources": { sources: [] }, "/plugins/marketplace?q=": { items: [], catalogConfigured: false },
    };
    body ??= call.method === "GET" ? defaults[call.path] : {};
    return new Response(JSON.stringify({ status, body: JSON.stringify(body ?? {}), headers: {} }), { status: 200 });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  await act(async () => { root.render(createElement(page, props)); await flush(); await flush(); });
  const find = (label: string) => [...container.querySelectorAll<HTMLElement>("button, input")].find((item) => item.getAttribute("aria-label") === label || (!item.getAttribute("aria-label") && item.textContent === label));
  return {
    container,
    calls,
    sent: (method: string, path: string) => calls.filter((call) => call.method === method && call.path === path),
    has: (label: string) => !!find(label),
    disabled: (label: string) => (find(label) as HTMLButtonElement).disabled,
    click: (label: string) => act(async () => { const item = find(label); assert.ok(item, `no control "${label}"`); item.click(); await flush(); await flush(); await flush(); }),
    type: (label: string, value: string) => act(async () => {
      const input = [...container.querySelectorAll<HTMLInputElement>("input:not([type=radio])")].find((item) => item.getAttribute("aria-label") === label || item.closest("label")?.textContent === label);
      assert.ok(input, `no field "${label}"`);
      const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"))!;
      (input as unknown as Record<string, { onChange: (event: never) => void }>)[key].onChange({ target: { value }, currentTarget: { value } } as never);
    }),
    /** Opens the page of one thing in the list. */
    open: (id: string) => act(async () => { const item = container.querySelector<HTMLButtonElement>(`[data-ext-id="${id}"]`); assert.ok(item, `no item "${id}"`); item.click(); await flush(); await flush(); await flush(); }),
    text: () => container.textContent || "",
    close: async () => { globalThis.fetch = originalFetch; await act(async () => root.unmount()); container.remove(); },
  };
}

test("a command line splits at spaces and keeps quoted parts and Windows paths", () => {
  assert.deepEqual(splitCommand(`npx -y "@scope/a b" --root 'C:\\src\\demo folder' C:\\tools\\x.exe ""`), ["npx", "-y", "@scope/a b", "--root", "C:\\src\\demo folder", "C:\\tools\\x.exe", ""]);
  assert.equal(authorizationValue(" abc "), "Bearer abc");
  assert.equal(authorizationValue("Basic abc"), "Basic abc");
});

test("a service is known by its address, never by its name", () => {
  assert.equal(knownService({ url: "https://api.githubcopilot.com/mcp" })?.name, "GitHub");
  assert.equal(knownService({ command: "npx", args: ["-y", "@playwright/mcp@latest"] })?.name, "Playwright");
  assert.equal(knownService({ url: "https://github.example/mcp" }), undefined);
});

test("folders compare whole names, and Windows paths without case", () => {
  assert.equal(isInside("C:\\Src\\App\\.claude\\skills\\a", "c:/src/app/"), true);
  assert.equal(isInside("/src/app-two/a", "/src/app"), false);
  assert.equal(isInside("/src/app/a", ""), false);
  assert.equal(inFolder("/mcp/x?source=a", "/src/my app"), "/mcp/x?source=a&cwd=%2Fsrc%2Fmy%20app");
});

test("a recommended service is added after one confirmation and goes straight to sign-in", async () => {
  let added = false;
  const view = await open((call) => {
    if (call.path === "/mcp" && call.method === "POST") { added = true; return server("Notion"); }
    if (call.path === "/mcp") return { servers: added ? { Notion: server("Notion", { url: "https://mcp.notion.com/mcp" }) } : {} };
    if (call.path === "/mcp/auth") return { status: "pending", url: "https://mcp.notion.com/authorize" };
    return undefined;
  });
  try {
    assert.match(view.text(), /Nothing yet/);
    await view.click("Add Notion");
    assert.equal(view.sent("POST", "/mcp").length, 0, "nothing is added before consent");
    assert.equal(view.container.querySelector(".mcp-consent-command")?.textContent, "https://mcp.notion.com/mcp");
    await view.click("Trust server");
    assert.deepEqual(view.sent("POST", "/mcp")[0].body, { name: "Notion", url: "https://mcp.notion.com/mcp" });
    assert.deepEqual(view.sent("POST", "/mcp/auth")[0].body, { name: "Notion", action: "start" });
    assert.deepEqual(opened, ["https://mcp.notion.com/authorize"]);
    assert.equal(view.has("Use Notion"), true, "its page opens");
    await view.click("Back to the list");
    assert.equal(view.has("Add Notion"), false, "it is no longer offered");
  } finally { await view.close(); }
});

test("opening a server shows its tools, each with its own switch; removing asks first", async () => {
  let there = true;
  let off: string[] = [];
  const view = await open((call) => {
    if (call.path === "/mcp" && call.method === "PUT") { off = call.body!.disabledTools as string[]; return server("docs", { disabledTools: off }); }
    if (call.path === "/mcp") return { servers: there ? { docs: server("docs", { disabledTools: off }) } : {} };
    if (call.path === "/mcp/check") return { ok: true, needsSignIn: false, message: "", tools: [{ name: "search", description: "Find pages", enabled: true }, { name: "delete", description: "", enabled: true }] };
    if (call.method === "DELETE") { there = false; return { removed: true }; }
    return undefined;
  });
  try {
    await view.open("server:docs");
    assert.match(view.container.textContent || "", /2 tools/);
    await view.click("Use delete");
    assert.deepEqual(view.sent("PUT", "/mcp")[0].body, { name: "docs", source: "createcode-user", disabledTools: ["delete"] });
    assert.match(view.container.textContent || "", /1 tool/);
    await view.click("Remove…");
    assert.equal(view.calls.some((call) => call.method === "DELETE"), false);
    await view.click("Remove");
    assert.equal(view.sent("DELETE", "/mcp/docs?source=createcode-user").length, 1);
    assert.match(view.text(), /Nothing yet/);
  } finally { await view.close(); }
});

test("your own command is added with its arguments and variables, and a refusal is shown", async () => {
  const view = await open((call) => call.path === "/mcp" && call.method === "POST" ? { status: 409, body: { title: "already exists", detail: "a server named Files exists" } } : undefined);
  try {
    await view.click("Add your own");
    await view.type("Name", "Files");
    await act(async () => { view.container.querySelectorAll<HTMLInputElement>('input[type="radio"]')[1].click(); });
    await view.type("Command", 'npx -y @example/files "C:\\my docs"');
    await view.click("Add an environment variable");
    await view.type("Variable name", "API_KEY");
    await view.type("Value of API_KEY", "sample");
    await view.click("Add and allow to run");
    assert.deepEqual(view.sent("POST", "/mcp")[0].body, { name: "Files", command: "npx", args: ["-y", "@example/files", "C:\\my docs"], env: { API_KEY: "sample" } });
    assert.match(view.container.querySelector("form [role=alert]")?.textContent || "", /a server named Files exists/);
  } finally { await view.close(); }
});

test("a plugin that can run commands shows them before it is turned on", async () => {
  const plugin = { name: "guard", description: "Checks", version: "1.0.0", dir: "/p/guard", trusted: false, digest: "p1", commands: 0, skills: 1, agents: 0, warnings: [], hasHooks: true, hasMCPServers: false, source: "o~r", skillNames: ["review"], hookCommands: ["node guard.js"] };
  const view = await open((call) => call.path === "/plugins" && call.method === "GET" ? { claude: [plugin] } : undefined);
  try {
    await view.click("Actions for guard");
    await view.click("Turn on");
    assert.equal(view.sent("PUT", "/plugins").length, 0, "the first press only shows what it runs");
    assert.match(view.container.textContent || "", /node guard\.js/);
    await view.click("Use guard");
    assert.deepEqual(view.sent("PUT", "/plugins")[0].body, { name: "guard", trusted: true, digest: "p1" });
  } finally { await view.close(); }
});

test("a marketplace is read only when asked; an install whose answer was lost is not an error", async () => {
  let known = false;
  let installed = false;
  const source = () => ({ id: "anthropics~claude-plugins-official", repo: "anthropics/claude-plugins-official", name: "official", owner: "Anthropic", updatedAt: "", plugins: [{ name: "review", description: "Reviews", category: "", author: "", version: "1", homepage: "", installable: true, reason: "", installed }] });
  const view = await open((call) => {
    if (call.path === "/plugins/sources" && call.method === "POST") { known = true; return source(); }
    if (call.path === "/plugins/sources") return { sources: known ? [source()] : [] };
    if (call.path.endsWith("/install")) { installed = true; return { status: 502, body: { title: "lost" } }; }
    return undefined;
  });
  try {
    assert.equal(view.sent("POST", "/plugins/sources").length, 0);
    await view.click("Show the official list");
    assert.deepEqual(view.sent("POST", "/plugins/sources")[0].body, { repo: "anthropics/claude-plugins-official" });
    await view.click("Add review");
    assert.equal(view.sent("POST", "/plugins/sources/anthropics~claude-plugins-official/plugins/review/install").length, 1);
    assert.equal(view.container.querySelector('[role="alert"]'), null);
    assert.equal(view.has("Add review"), false);
  } finally { await view.close(); }
});

test("updating a plugin in use says it is off again", async () => {
  let digest = "p1";
  const plugin = () => ({ name: "guard", description: "", version: "1", dir: "/p/guard", trusted: digest === "p1", digest, commands: 1, skills: 0, agents: 0, warnings: [], hasHooks: false, hasMCPServers: false, source: "o~r" });
  const view = await open((call) => {
    if (call.path === "/plugins") return { claude: [plugin()] };
    if (call.path === "/plugins/sources") return { sources: [{ id: "o~r", repo: "o/r", name: "r", owner: "", updatedAt: "", plugins: [] }] };
    if (call.path.endsWith("/install")) { digest = "p2"; return plugin(); }
    return undefined;
  });
  try {
    await view.open("plugin:guard");
    await view.click("Check for an update");
    assert.equal(view.sent("POST", "/plugins/sources/o~r/refresh").length, 1);
    assert.match(view.container.textContent || "", /was updated and is off/);
    assert.equal(view.container.querySelector<HTMLInputElement>('[aria-label="Use guard"]')!.checked, false);
  } finally { await view.close(); }
});

test("without admin access nothing can be changed", async () => {
  const view = await open((call) => call.path === "/settings" ? { canEditUserConfig: false } : call.path === "/mcp" ? { servers: { docs: server("docs") } } : undefined);
  try {
    assert.match(view.container.textContent || "", /Only an administrator/);
    assert.equal(view.has("Add your own"), false);
    assert.equal(view.has("Add Notion"), false);
    assert.equal(view.has("Actions for docs"), false);
    await view.open("server:docs");
    assert.equal(view.disabled("Use docs"), true);
  } finally { await view.close(); }
});

test("reads and changes name the folder that is open, and its own things come first", async () => {
  const view = await open((call) => {
    const path = call.path.split("?")[0];
    if (path === "/mcp" && call.method === "GET") return { servers: { team: server("team", { source: "claude-project" }), docs: server("docs") } };
    if (path === "/skills") return { items: [{ Name: "release", Description: "Ship it", Body: "", Path: "/src/app/.claude/skills/release/SKILL.md", origin: "claude", plugin: "" }] };
    if (path === "/plugins" && call.method === "GET") return { claude: [] };
    if (path === "/hooks") return { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [] };
    return undefined;
  }, Extensions, { cwd: "/src/app" });
  try {
    const project = [...view.container.querySelectorAll('[aria-labelledby="ext-project"] [data-ext-id]')].map((item) => item.getAttribute("data-ext-id"));
    assert.deepEqual(project, ["server:team", "skill:/src/app/.claude/skills/release/SKILL.md"]);
    await view.click("Actions for docs");
    await view.click("Turn off");
    assert.deepEqual(view.sent("PUT", "/mcp?cwd=%2Fsrc%2Fapp")[0].body, { name: "docs", source: "createcode-user", enabled: false });
    assert.equal(view.calls.some((call) => call.path === "/mcp"), false, "nothing is read or changed for another folder");
  } finally { await view.close(); }
});

test("only the official list gives a plugin its maker's logo; search looks through every kind", async () => {
  const plugin = { name: "github", description: "Issues", category: "", author: "", version: "", homepage: "", installable: true, reason: "", installed: false };
  const view = await open((call) => call.path === "/plugins/sources" ? { sources: [{ id: "anthropics~claude-plugins-official", repo: "a/b", name: "", owner: "", updatedAt: "", plugins: [plugin] }, { id: "o~r", repo: "o/r", name: "", owner: "", updatedAt: "", plugins: [plugin] }] } : undefined);
  try {
    const logo = (id: string) => view.container.querySelector(`[data-ext-id="${id}"] .ext-logo`)!.getAttribute("data-logo");
    assert.equal(logo("offer:anthropics~claude-plugins-official/github"), "github");
    assert.equal(logo("offer:o~r/github"), null);
    await view.type("Search connections, plugins, and skills", "github");
    assert.deepEqual([...view.container.querySelectorAll("[data-ext-id]")].map((item) => item.getAttribute("data-ext-id")).filter((id) => id !== "sources"), ["known:GitHub", "known:DeepWiki", "offer:anthropics~claude-plugins-official/github", "offer:o~r/github"]);
  } finally { await view.close(); }
});

test("an example is handed over for a new thread", async () => {
  const tried: string[] = [];
  const view = await open((call) => call.path === "/mcp" ? { servers: { Notion: server("Notion", { url: "https://mcp.notion.com/mcp" }) } } : call.path === "/mcp/check" ? { ok: true, needsSignIn: false, message: "", tools: [] } : undefined, Extensions, { onTry: (text) => { tried.push(text); } });
  try {
    await view.open("server:Notion");
    await act(async () => { view.container.querySelector<HTMLButtonElement>(".ext-examples button")!.click(); });
    assert.deepEqual(tried, ["Find the latest meeting notes in Notion and list the open tasks."]);
  } finally { await view.close(); }
});

test("the webhook is saved without being shown again, and can be removed", async () => {
  const secret = "https://hooks.slack.com/services/synthetic-secret";
  let saved = false;
  const view = await open((call) => {
    if (call.path !== "/notify/webhook") return undefined;
    if (call.method === "PUT") saved = true;
    if (call.method === "DELETE") saved = false;
    return { configured: saved, source: saved ? "secret-store" : "none" };
  }, NotifyWebhook);
  try {
    await view.type("Webhook URL", secret);
    await view.click("Save webhook");
    assert.deepEqual(view.sent("PUT", "/notify/webhook")[0].body, { webhookSecret: secret });
    assert.doesNotMatch(view.container.innerHTML, /synthetic-secret/);
    await view.click("Remove saved webhook");
    assert.equal(view.sent("DELETE", "/notify/webhook").length, 1);
  } finally { await view.close(); }
});
