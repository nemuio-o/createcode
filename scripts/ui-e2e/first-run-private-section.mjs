import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { spawn, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { deflateRawSync } from "node:zlib";
import { isolatedGoEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const token = "local-ui-validation-only";
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const evidenceDir = fs.mkdtempSync(path.join(os.tmpdir(), "cc-first-run-private-"));
const logsDir = path.join(evidenceDir, "logs");
fs.mkdirSync(logsDir);
const profileEnv = isolatedProfileEnv(evidenceDir);
const goTestEnv = isolatedGoEnv(evidenceDir);
if (!fs.existsSync(chrome)) throw new Error(`missing Chromium executable: ${chrome}`);
const { chromium } = createRequire(path.join(pwDir, "index.js"))("playwright-core");
const children = new Set();
const proxyRequests = [];
const apiRequests = [];
const pageErrors = [];
let browser;
let page;
let test;
let completionSent = false;
let revealBackendState = false;
let providerSetupSaved = false;
let providerModelCheckFailuresRemaining = 1;
let teamAccessDenied = false;
let teamProfilesFixture = false;
let extensionsFixtureActive = false;
let extensionInstalled = false;
let extensionEnabled = false;
let extensionCatalogVersion = "1.0.0";
let extensionInstalledVersion = "";
let extensionDropNextMutationResponse = "";
const extensionFixtureOperations = [];
let scheduleRecoveryFixture = false;
let scheduleRecoveryItems = [];

function log(message) {
  const line = `[${new Date().toISOString()}] ${message}`;
  console.log(line);
  fs.appendFileSync(path.join(logsDir, "scenario.log"), `${line}\n`);
}

function startChild(name, command, args, options = {}) {
  const out = fs.createWriteStream(path.join(logsDir, `${name}.out.log`), { flags: "a" });
  const err = fs.createWriteStream(path.join(logsDir, `${name}.err.log`), { flags: "a" });
  const child = spawn(command, args, { ...options, stdio: ["ignore", "pipe", "pipe"], windowsHide: true });
  child.stdout.pipe(out);
  child.stderr.pipe(err);
  child.finished = new Promise((resolve) => {
    child.once("error", (error) => resolve({ error }));
    child.once("close", (code, signal) => {
      out.end();
      err.end();
      resolve({ code, signal });
    });
  });
  children.add(child);
  return child;
}

async function waitChild(child, label, timeoutMs = 15000) {
  let timer;
  const result = await Promise.race([
    child.finished,
    new Promise((resolve) => { timer = setTimeout(() => resolve({ timeout: true }), timeoutMs); }),
  ]);
  clearTimeout(timer);
  if (result.timeout) throw new Error(`${label} did not exit in ${timeoutMs}ms`);
  if (result.error) throw new Error(`${label} failed to start: ${result.error.message}`);
  return result;
}

async function stopChild(child, label) {
  if (!child || child.exitCode !== null || child.signalCode !== null) return;
  const killed = spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { encoding: "utf8", windowsHide: true, timeout: 15000 });
  if (killed.error) throw new Error(`could not stop ${label}: ${killed.error.message}`);
  await waitChild(child, label);
}

async function freePort() {
  const server = net.createServer();
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  const port = server.address().port;
  await new Promise((resolve, reject) => server.close((error) => error ? reject(error) : resolve()));
  return port;
}

async function waitFor(label, url, predicate, timeoutMs = 60000) {
  const deadline = Date.now() + timeoutMs;
  let last = "not attempted";
  while (Date.now() < deadline) {
    try {
      const response = await fetch(url, {
        headers: url.includes("/api/v1/") ? { Authorization: `Bearer ${token}` } : {},
        signal: AbortSignal.timeout(2000),
      });
      const body = await response.text();
      last = `${response.status} ${body.slice(0, 120)}`;
      if (predicate(response, body)) return;
    } catch (error) { last = String(error); }
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  throw new Error(`${label} did not become ready: ${last}`);
}

async function api(apiBase, pathname, init = {}) {
  const response = await fetch(`${apiBase}/api/v1${pathname}`, {
    ...init,
    headers: { Authorization: `Bearer ${token}`, ...(init.body ? { "Content-Type": "application/json" } : {}), ...(init.headers || {}) },
  });
  const body = await response.text();
  let parsed;
  try { parsed = body ? JSON.parse(body) : null; } catch { parsed = body; }
  return { status: response.status, body: parsed };
}

function syntheticPDF(text) {
  const escaped = Buffer.from(text, "utf8").toString("hex").toUpperCase();
  const stream = `BT /F1 16 Tf 20 100 Td <${escaped}> Tj ET`;
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 240 180] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
    "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
    `<< /Length ${Buffer.byteLength(stream)} >>\nstream\n${stream}\nendstream`,
  ];
  let document = "%PDF-1.4\n";
  const offsets = [0];
  for (let index = 0; index < objects.length; index++) {
    offsets.push(Buffer.byteLength(document));
    document += `${index + 1} 0 obj\n${objects[index]}\nendobj\n`;
  }
  const xrefOffset = Buffer.byteLength(document);
  document += `xref\n0 ${offsets.length}\n0000000000 65535 f \n`;
  document += offsets.slice(1).map((offset) => `${String(offset).padStart(10, "0")} 00000 n \n`).join("");
  document += `trailer\n<< /Size ${offsets.length} /Root 1 0 R >>\nstartxref\n${xrefOffset}\n%%EOF\n`;
  return Buffer.from(document, "utf8");
}

function syntheticDocx(text) {
  const table = new Uint32Array(256);
  for (let index = 0; index < table.length; index++) {
    let value = index;
    for (let bit = 0; bit < 8; bit++) value = (value & 1) ? (0xedb88320 ^ (value >>> 1)) : (value >>> 1);
    table[index] = value >>> 0;
  }
  const crc32 = (buffer) => {
    let crc = 0xffffffff;
    for (const byte of buffer) crc = table[(crc ^ byte) & 0xff] ^ (crc >>> 8);
    return (crc ^ 0xffffffff) >>> 0;
  };
  const entries = [
    ["[Content_Types].xml", `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`],
    ["word/document.xml", `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>${text}</w:t></w:r></w:p></w:body></w:document>`],
  ];
  const locals = [];
  const centrals = [];
  let offset = 0;
  for (const [fileName, content] of entries) {
    const name = Buffer.from(fileName, "utf8");
    const data = Buffer.from(content, "utf8");
    const compressed = deflateRawSync(data);
    const crc = crc32(data);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0); local.writeUInt16LE(20, 4); local.writeUInt16LE(8, 8);
    local.writeUInt32LE(crc, 14); local.writeUInt32LE(compressed.length, 18); local.writeUInt32LE(data.length, 22);
    local.writeUInt16LE(name.length, 26);
    locals.push(local, name, compressed);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0); central.writeUInt16LE(20, 4); central.writeUInt16LE(20, 6); central.writeUInt16LE(8, 10);
    central.writeUInt32LE(crc, 16); central.writeUInt32LE(compressed.length, 20); central.writeUInt32LE(data.length, 24);
    central.writeUInt16LE(name.length, 28); central.writeUInt32LE(offset, 42);
    centrals.push(central, name);
    offset += local.length + name.length + compressed.length;
  }
  const centralDirectory = Buffer.concat(centrals);
  const end = Buffer.alloc(22);
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(entries.length, 8); end.writeUInt16LE(entries.length, 10);
  end.writeUInt32LE(centralDirectory.length, 12); end.writeUInt32LE(offset, 16);
  return Buffer.concat([...locals, centralDirectory, end]);
}

async function finishHarness(apiBase) {
  if (completionSent || !test || test.exitCode !== null) return;
  completionSent = true;
  const response = await fetch(`${apiBase}/__smoke/complete`, { method: "POST", headers: { Authorization: `Bearer ${token}` } });
  if (response.status !== 204) throw new Error(`smoke completion status=${response.status}`);
}

const ports = { api: await freePort(), bridge: await freePort(), vite: await freePort() };
const apiBase = `http://127.0.0.1:${ports.api}`;
const bridgeBase = `http://127.0.0.1:${ports.bridge}`;
const viteBase = `http://127.0.0.1:${ports.vite}`;

try {
  test = startChild("go-test", "go", ["test", "./internal/server", "-run", "^TestDesktopBrowserHarness$", "-v", "-timeout", "3m", "-count=1"], {
    cwd: root,
    env: {
      ...process.env,
      ...goTestEnv,
      npm_config_offline: "true",
      CREATECODE_SECRETS: path.join(evidenceDir, "provider-secrets.json"),
      CREATECODE_SECRETS_LOG: path.join(evidenceDir, "logs", "provider-secrets.log"),
      CREATECODE_UI_SMOKE: "1",
      CREATECODE_UI_SMOKE_MODEL: "deepseek-flash",
      CREATECODE_UI_SMOKE_ADDR: `127.0.0.1:${ports.api}`,
      CREATECODE_UI_SMOKE_DELAY: "100ms",
      CREATECODE_UI_SMOKE_DURATION: "2m",
      CREATECODE_UI_SMOKE_GO_TIMEOUT: "3m",
    },
  });
  startChild("bridge", process.execPath, [path.join(import.meta.dirname, "bridge-stub.mjs")], {
    cwd: evidenceDir,
    env: { ...process.env, ...profileEnv, CC_BASE_URL: apiBase, CC_TOKEN: token, CC_BRIDGE_PORT: String(ports.bridge) },
  });
  startChild("vite", process.env.ComSpec || "C:\\Windows\\System32\\cmd.exe", ["/c", "npm", "run", "dev", "--", "--port", String(ports.vite)], {
    cwd: frontend,
    env: { ...process.env, ...profileEnv, CC_VITE_PORT: String(ports.vite), CC_BRIDGE_PORT: String(ports.bridge) },
  });
  await waitFor("smoke API", `${apiBase}/api/v1/version`, (response) => response.ok);
  await waitFor("bridge", `${bridgeBase}/desktop-api/connection`, (response) => response.ok);
  await waitFor("Vite", viteBase, (response) => response.ok);
  const provider = await fetch(`${apiBase}/__smoke/use-production-runner`, { method: "POST", headers: { Authorization: `Bearer ${token}` } });
  assert.equal(provider.status, 200, "test server must select its local fake provider before the prompt is sent");

  browser = await chromium.launch({ executablePath: chrome, headless: true, args: ["--no-sandbox", "--disable-gpu"] });
  page = await browser.newPage({ viewport: { width: 1440, height: 940 } });
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  page.on("request", (request) => {
    if (new URL(request.url()).pathname !== "/desktop-api/request" || request.method() !== "POST") return;
    try {
      const requestData = request.postDataJSON();
      proxyRequests.push(requestData);
      apiRequests.push({ method: requestData.method || "GET", path: requestData.path || "", body: requestData.body || "", headers: requestData.headers || {} });
    } catch {}
  });
  await page.route("**/desktop-api/request", async (route) => {
    const input = route.request().postDataJSON();
    const method = input.method || "GET";
    const pathname = new URL(input.path || "/api/v1/health", "http://desktop.invalid").pathname;
    if (method === "GET" && pathname === "/api/v1/models") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ items: [
        { id: "deepseek-flash", name: "Synthetic default vision model", group: "Local fixture", free: false, vision: true },
        { id: "deepseek-live-only", name: "Synthetic live vision model", group: "Local fixture", free: false, vision: true },
      ] }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (method === "POST" && pathname === "/api/v1/models/refresh") {
      if (providerModelCheckFailuresRemaining > 0) {
        providerModelCheckFailuresRemaining--;
        await route.fulfill({ status: 502, contentType: "application/json", body: JSON.stringify({ status: 502, body: JSON.stringify({ title: "model refresh failed", detail: "models endpoint returned 401" }), headers: { "Content-Type": "application/json" } }) });
        return;
      }
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ ids: ["deepseek-live-only"] }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (scheduleRecoveryFixture && method === "GET" && pathname === "/api/v1/schedules") {
      const items = scheduleRecoveryItems;
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ items }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (scheduleRecoveryFixture && method === "POST" && /^\/api\/v1\/schedules\/sch-unknown-fixture\/cancel$/.test(pathname)) {
      scheduleRecoveryItems = scheduleRecoveryItems.filter((item) => item.ID !== "sch-unknown-fixture");
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ id: "sch-unknown-fixture", status: "cancelled" }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (method === "GET" && pathname === "/api/v1/agents" && teamProfilesFixture) {
      const items = Array.from({ length: 9 }, (_, index) => ({ id: `team-agent-${index + 1}`, name: `Team agent ${index + 1}` }));
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ items }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (extensionsFixtureActive && method === "GET" && pathname === "/api/v1/settings") {
      const response = await route.fetch();
      const envelope = await response.json();
      const settings = JSON.parse(envelope.body);
      settings.canEditUserConfig = true;
      await route.fulfill({ response, body: JSON.stringify({ ...envelope, body: JSON.stringify(settings) }) });
      return;
    }
    if (extensionsFixtureActive && method === "GET" && pathname === "/api/v1/mcp") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ servers: {} }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (extensionsFixtureActive && method === "GET" && pathname === "/api/v1/plugins") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ items: [], claude: [] }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (extensionsFixtureActive && method === "GET" && pathname === "/api/v1/hooks") {
      const hooks = { pre_tool: [], post_tool: [], pre_tool_hooks: [], post_tool_hooks: [], events: [], warnings: [] };
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify(hooks), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (extensionsFixtureActive && method === "GET" && pathname === "/api/v1/notify/webhook") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ configured: false, source: "none" }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (extensionsFixtureActive && method === "GET" && pathname === "/api/v1/plugins/marketplace") {
      const installed = extensionInstalled;
      const item = { id: "sample-extension", name: "Sample extension", version: extensionCatalogVersion, description: "Synthetic catalog item", installed, enabled: extensionEnabled, ...(installed ? { installedVersion: extensionInstalledVersion } : {}), updateAvailable: installed && extensionInstalledVersion !== extensionCatalogVersion };
      const query = new URL(input.path, "http://desktop.invalid").searchParams.get("q")?.trim().toLowerCase() || "";
      const matches = !query || [item.id, item.name, item.version, item.description].some((value) => value.toLowerCase().includes(query));
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ items: matches ? [item] : [], catalogConfigured: true }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (extensionsFixtureActive && method === "POST" && /^\/api\/v1\/plugins\/marketplace\/sample-extension\/(install|update|enable|disable)$/.test(pathname)) {
      const operation = pathname.split("/").at(-1);
      extensionFixtureOperations.push(operation);
      if (operation === "install") { extensionInstalled = true; extensionInstalledVersion = extensionCatalogVersion; extensionEnabled = false; }
      if (operation === "update") extensionInstalledVersion = extensionCatalogVersion;
      if (operation === "enable") extensionEnabled = true;
      if (operation === "disable") extensionEnabled = false;
      if (extensionDropNextMutationResponse === operation) {
        extensionDropNextMutationResponse = "";
        await route.abort("connectionreset");
        return;
      }
      const result = { id: "sample-extension", name: "Sample extension", version: extensionInstalledVersion || extensionCatalogVersion, installed: extensionInstalled, enabled: extensionEnabled };
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify(result), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (!revealBackendState && method === "GET" && ["/api/v1/sessions", "/api/v1/projects", "/api/v1/notifications", "/api/v1/approvals"].includes(pathname)) {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ items: [] }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (!revealBackendState && method === "GET" && pathname === "/api/v1/status") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ status: 200, body: JSON.stringify({ runs: [] }), headers: { "Content-Type": "application/json" } }) });
      return;
    }
    if (method === "GET" && pathname === "/api/v1/settings" && !providerSetupSaved) {
      const response = await route.fetch();
      const envelope = await response.json();
      const settings = JSON.parse(envelope.body);
      settings.apiKeySet = false;
      await route.fulfill({ response, body: JSON.stringify({ ...envelope, body: JSON.stringify(settings) }) });
      return;
    }
    if (method === "GET" && pathname === "/api/v1/settings" && teamAccessDenied) {
      const response = await route.fetch();
      const envelope = await response.json();
      const settings = JSON.parse(envelope.body);
      settings.canEditUserConfig = false;
      await route.fulfill({ response, body: JSON.stringify({ ...envelope, body: JSON.stringify(settings) }) });
      return;
    }
    if (method === "GET" && pathname === "/api/v1/settings") {
      const response = await route.fetch();
      const envelope = await response.json();
      const settings = JSON.parse(envelope.body);
      settings.configSources = { ...(settings.configSources || {}), model: "default" };
      await route.fulfill({ response, body: JSON.stringify({ ...envelope, body: JSON.stringify(settings) }) });
      return;
    }
    const response = await route.fetch();
    let envelope;
    try { envelope = await response.json(); } catch { await route.fulfill({ response }); return; }
    if (method === "PUT" && pathname === "/api/v1/providers/setup" && envelope.status === 200) providerSetupSaved = true;
    if (method === "POST" && pathname === "/api/v1/sessions" && envelope.status === 201) revealBackendState = true;
    await route.fulfill({ response, body: JSON.stringify(envelope) });
  });

  await page.goto(viteBase, { waitUntil: "domcontentloaded" });
  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });
  await page.getByRole("heading", { name: "Choose where to work" }).waitFor({ timeout: 15000 });
  assert.equal(await page.getByText("Register an existing folder to browse it, or start a private section. Its workspace is created when you send your first task.").count(), 1);
  await page.getByRole("button", { name: "Add existing project" }).click();
  const projectDialog = page.getByRole("dialog", { name: "Add project" });
  await projectDialog.waitFor({ timeout: 10000 });
  await projectDialog.getByRole("button", { name: "Browse server" }).click();
  const folderBrowser = projectDialog.locator(".server-folder-browser");
  await folderBrowser.waitFor({ timeout: 10000 });
  const expectedStart = path.join(root, "cmd", "createcode");
  await page.getByText(profileEnv.USERPROFILE, { exact: true }).waitFor({ timeout: 10000 });
  await folderBrowser.getByLabel("Server folder path").fill(expectedStart);
  await folderBrowser.getByRole("button", { name: "Go", exact: true }).click();
  await page.getByText(expectedStart, { exact: true }).waitFor({ timeout: 10000 });
  await folderBrowser.getByRole("button", { name: "Go up one folder" }).click();
  await folderBrowser.getByRole("option", { name: "createcode" }).waitFor({ timeout: 10000 });
  await folderBrowser.getByRole("option", { name: "createcode" }).click();
  await page.getByText(expectedStart, { exact: true }).waitFor({ timeout: 10000 });
  await folderBrowser.getByRole("button", { name: "Use this folder" }).click();
  assert.equal(await projectDialog.getByLabel("Folder path on connected server").inputValue(), expectedStart);
  assert.equal(await projectDialog.locator(".project-name-details summary").textContent().then((value) => value?.includes("createcode")), true);
  await projectDialog.getByRole("button", { name: "Cancel" }).click();
  assert.equal(apiRequests.filter((request) => request.path.startsWith("/api/v1/fs/tree")).length, 4, "server folder browsing should request server home, the path jump, its parent, and the selected child");
  await page.getByRole("button", { name: "Connect an AI provider" }).click();
  await page.getByRole("dialog", { name: "Settings" }).waitFor({ timeout: 10000 });
  const providerSetup = page.locator(".models-overview-provider-setup");
  assert.equal(await providerSetup.evaluate((node) => node.open), true, "provider setup should be expanded when no key is configured");
  assert.equal(await providerSetup.locator(".models-overview-provider-key-help a").getAttribute("href"), "https://commandcode.ai/studio/", "the default provider should link to its API-key portal");
  await providerSetup.getByLabel("Provider").selectOption("deepseek");
  const invalidProviderKey = "synthetic-browser-key-invalid-never-real";
  await providerSetup.getByLabel("API key").fill(invalidProviderKey);
  await providerSetup.getByRole("button", { name: "Save provider and key" }).click();
  await providerSetup.getByRole("alert").filter({ hasText: "The key was saved, but the connection check failed" }).waitFor({ timeout: 15000 });
  assert.equal(await providerSetup.getByLabel("API key").inputValue(), "", "the field should clear even when model access is rejected");
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/prompt").length, 0, "failed connection check must not start a prompt");
  const providerKey = "synthetic-browser-key-corrected-never-real";
  await providerSetup.getByLabel("API key").fill(providerKey);
  await providerSetup.getByRole("button", { name: "Save provider and key" }).click();
  await providerSetup.getByRole("status").filter({ hasText: "provider model list was reached" }).waitFor({ timeout: 15000 });
  assert.equal(await providerSetup.getByLabel("API key").inputValue(), "", "the key field should clear after save");
  await page.getByText("deepseek-flash", { exact: true }).first().waitFor({ timeout: 10000 });
  const modelSettingsCalls = apiRequests.filter((item) => item.method === "PUT" && item.path === "/api/v1/settings");
  assert.equal(modelSettingsCalls.length, 0, "the provider preset model should work without a manual model selection");
  const providerSetupCalls = apiRequests.filter((item) => item.method === "PUT" && item.path === "/api/v1/providers/setup");
  assert.equal(providerSetupCalls.length, 2, `provider setup PUT count=${providerSetupCalls.length}`);
  assert.deepEqual(providerSetupCalls.map((call) => JSON.parse(call.body)), [
    { provider: "deepseek", apiKey: invalidProviderKey },
    { provider: "deepseek", apiKey: providerKey },
  ]);
  await page.getByRole("button", { name: "Close dialog" }).click();
  await page.getByRole("heading", { name: "Choose where to work" }).waitFor({ timeout: 10000 });
  await page.getByRole("button", { name: "Create a private section" }).click();
  const composer = page.locator(".new-section-composer");
  await composer.waitFor({ timeout: 10000 });
  const imageBytes = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
  const initialDocxText = "Synthetic first-message DOCX marker";
  const initialDocxBytes = syntheticDocx(initialDocxText);
  const initialVideoBytes = fs.readFileSync(path.join(import.meta.dirname, "fixtures/synthetic-video-3s-vp8.webm"));
  const initialFileInput = composer.locator('input[aria-label="Choose files for the first message"]');
  await initialFileInput.setInputFiles([
    { name: "synthetic-reference.png", mimeType: "image/png", buffer: imageBytes },
    { name: "synthetic-first-message.docx", mimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", buffer: initialDocxBytes },
    { name: "synthetic-first-message.webm", mimeType: "video/webm", buffer: initialVideoBytes },
  ]);
  await composer.getByLabel("Local files attached").getByText("synthetic-reference.png", { exact: true }).waitFor({ timeout: 10000 });
  await composer.getByLabel("Local files attached").getByText("synthetic-first-message.docx", { exact: true }).waitFor({ timeout: 10000 });
  await composer.getByLabel("Local files attached").getByText("synthetic-first-message.webm · four-frame preview", { exact: true }).waitFor({ timeout: 10000 });
  const firstPromptImagePreview = composer.locator('.new-section-uploaded-attachments img[alt="synthetic-first-message.webm · four-frame preview"]');
  await firstPromptImagePreview.waitFor({ timeout: 10000 });
  await page.screenshot({ path: path.join(evidenceDir, "first-message-attachments.png"), fullPage: true });
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/attachments/render").length, 0, "attaching Office/video files must not upload them before explicit first-message send");
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/prompt").length, 0, "first-message attachments must not send a prompt by themselves");
  const prompt = "Please reply with a short local validation message.";
  await composer.getByRole("textbox", { name: "New task" }).fill(prompt);
  await composer.getByRole("button", { name: "Start task" }).click();
  const promptRequestDeadline = Date.now() + 15000;
  while (!apiRequests.some((item) => item.method === "POST" && item.path === "/api/v1/prompt")) {
    if (Date.now() >= promptRequestDeadline) throw new Error("first prompt request was not observed after submit");
    await new Promise((resolve) => setTimeout(resolve, 50));
  }

  const createRequests = apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/sessions");
  const promptRequests = apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/prompt");
  assert.equal(createRequests.length, 1, `temporary session POST count=${createRequests.length}`);
  assert.equal(promptRequests.length, 1, `first prompt POST count=${promptRequests.length}`);
  const createBody = JSON.parse(createRequests[0].body);
  const promptBody = JSON.parse(promptRequests[0].body);
  assert.equal(createBody.model, "deepseek-flash", "the app should use the provider preset model by default");
  const createKey = createRequests[0].headers["Idempotency-Key"] || createRequests[0].headers["idempotency-key"];
  const promptKey = promptRequests[0].headers["Idempotency-Key"] || promptRequests[0].headers["idempotency-key"];
  assert.equal(createBody.workspaceType, "temporary");
  assert.equal(promptBody.inlineImages?.length, 2, "the first prompt must contain the image and local video contact sheet");
  assert.equal(promptBody.inlineImages[0].name, "synthetic-reference.png");
  assert.equal(promptBody.inlineImages[0].data, imageBytes.toString("base64"));
  assert.equal(promptBody.inlineImages[1].name, "synthetic-first-message.webm · four-frame preview");
  assert.match(promptBody.prompt, /Raw video was not uploaded\./);
  assert.match(promptBody.prompt, /Synthetic first-message DOCX marker/);
  assert.equal(JSON.stringify(promptBody).includes(initialVideoBytes.toString("base64")), false, "the raw video bytes must not be sent with the first prompt");
  const firstOfficeRender = apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/attachments/render");
  assert.equal(firstOfficeRender.length, 1, `first-message Office render request count=${firstOfficeRender.length}`);
  const firstOfficeBody = JSON.parse(firstOfficeRender[0].body);
  assert.equal(firstOfficeBody.officeFiles.length, 1);
  assert.equal(firstOfficeBody.officeFiles[0].name, "synthetic-first-message.docx");
  assert.equal(firstOfficeBody.officeFiles[0].data, initialDocxBytes.toString("base64"), "the Office bytes should go to the connected server's extractor");
  assert.ok(createKey, "temporary session reservation must have an idempotency key");
  assert.ok(promptKey, "first prompt must have an idempotency key");
  const session = (await api(apiBase, `/sessions/${encodeURIComponent(promptBody.sessionID)}`));
  assert.equal(session.status, 200);
  const sessionData = session.body;
  assert.equal(sessionData.id, promptBody.sessionID);
  assert.equal(sessionData.cwd, promptBody.cwd);
  assert.equal(path.basename(path.dirname(sessionData.cwd)), "private-workspaces");
  assert.equal(path.basename(sessionData.cwd), sessionData.id);
  assert.ok(fs.statSync(sessionData.cwd).isDirectory(), "server-owned private workspace must exist");
  const runListPath = `/runs?session=${encodeURIComponent(sessionData.id)}&limit=20`;
  const runDeadline = Date.now() + 30000;
  let runList;
  let firstRun;
  while (Date.now() < runDeadline) {
    runList = await api(apiBase, runListPath);
    assert.equal(runList.status, 200, `first Run query status=${runList.status}`);
    firstRun = runList.body.items?.find((item) => item.SessionID === sessionData.id);
    if (firstRun && ["completed", "succeeded", "failed", "cancelled"].includes(firstRun.Status)) break;
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  assert.ok(firstRun, "first task should persist a Run for the reserved session");
  assert.ok(["completed", "succeeded"].includes(firstRun.Status), `first Run status=${firstRun.Status}; run=${JSON.stringify(firstRun)}`);

  const manifest = JSON.stringify({
    name: "synthetic-first-run",
    version: "1.0.0",
    private: true,
    dependencies: { "createcode-local-fixture": "file:./fixture-package" },
  });
  const fileQuery = new URLSearchParams({ cwd: sessionData.cwd, sessionID: sessionData.id, path: "package.json" });
  const writeManifest = await api(apiBase, `/fs?${fileQuery}`, { method: "PUT", headers: { "If-Match": "*", "Content-Type": "application/json" }, body: manifest });
  assert.equal(writeManifest.status, 200, `synthetic setup fixture write=${writeManifest.status}`);
  assert.equal(fs.readFileSync(path.join(sessionData.cwd, "package.json"), "utf8"), manifest);
  const fixtureDir = path.join(sessionData.cwd, "fixture-package");
  fs.mkdirSync(fixtureDir);
  fs.writeFileSync(path.join(fixtureDir, "package.json"), JSON.stringify({ name: "createcode-local-fixture", version: "1.0.0", main: "index.js" }), "utf8");
  fs.writeFileSync(path.join(fixtureDir, "index.js"), "module.exports = 'offline-local-fixture';\n", "utf8");
  const sourceStatusBeforeSetup = spawnSync("git", ["status", "--porcelain=v1", "-uall"], { cwd: root, encoding: "utf8" });
  assert.equal(sourceStatusBeforeSetup.status, 0, `source repository status failed: ${sourceStatusBeforeSetup.stderr}`);

  const sessionTab = page.getByRole("tab", { name: /Synthetic first task|Please reply/i }).last();
  await sessionTab.waitFor({ timeout: 10000 });
  await sessionTab.click();
  const shellTab = page.getByRole("tab", { name: "Shell" });
  await shellTab.waitFor({ timeout: 10000 });
  await shellTab.click();
  const setupSection = page.getByRole("region", { name: "Environment setup" });
  await setupSection.getByText("npm install", { exact: true }).waitFor({ timeout: 15000 });
  const setupGets = apiRequests.filter((item) => item.method === "GET" && item.path.startsWith("/api/v1/setup?"));
  assert.ok(setupGets.some((item) => item.path.includes(encodeURIComponent(sessionData.cwd)) && item.path.includes(encodeURIComponent(sessionData.id))), "setup detection must be scoped to the new session and its temporary CWD");

  const shellInput = page.getByRole("textbox", { name: "Shell input" });
  const existingShells = await page.getByRole("combobox", { name: "Select shell" }).count();
  if (existingShells === 0) {
    await page.getByRole("button", { name: "New shell" }).click();
    await shellInput.waitFor({ timeout: 15000 });
  }
  const terminalCreates = apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/terminals");
  assert.equal(terminalCreates.length, 1, `explicit shell start count=${terminalCreates.length}`);
  const terminal = await page.getByRole("combobox", { name: "Select shell" }).inputValue();
  assert.ok(terminal);
  const suggested = setupSection.getByRole("button", { name: "Use in shell" });
  await suggested.click();
  assert.equal(await shellInput.inputValue(), "npm install");
  await page.getByText("Command placed in the shell input. Review it and send it yourself; it has not been run.").waitFor();
  assert.equal(apiRequests.filter((item) => item.method === "POST" && /\/api\/v1\/terminals\/[^/]+\/input$/.test(item.path)).length, 0, "staging a command must not send it to the shell");
  assert.equal(fs.existsSync(path.join(sessionData.cwd, "node_modules")), false, "dependency install must not have run");

  await page.getByRole("button", { name: "Send input" }).click();
  const inputDeadline = Date.now() + 15000;
  while (!apiRequests.some((item) => item.method === "POST" && /\/api\/v1\/terminals\/[^/]+\/input$/.test(item.path))) {
    if (Date.now() >= inputDeadline) throw new Error("explicit shell submission was not observed");
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  const shellInputPosts = apiRequests.filter((item) => item.method === "POST" && /\/api\/v1\/terminals\/[^/]+\/input$/.test(item.path));
  assert.equal(shellInputPosts.length, 1, `explicit shell input POST count=${shellInputPosts.length}`);
  const shellInputBody = JSON.parse(shellInputPosts[0].body);
  assert.equal(shellInputBody.text, "npm install\r");
  const shellInputKey = shellInputPosts[0].headers["Idempotency-Key"] || shellInputPosts[0].headers["idempotency-key"];
  assert.ok(shellInputKey, "explicit shell input must have an idempotency key");

  const packageLock = path.join(sessionData.cwd, "package-lock.json");
  const installedFixture = path.join(sessionData.cwd, "node_modules", "createcode-local-fixture", "index.js");
  const installDeadline = Date.now() + 45000;
  while ((!fs.existsSync(packageLock) || !fs.existsSync(installedFixture)) && Date.now() < installDeadline) {
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  assert.ok(fs.existsSync(packageLock), "explicit npm install must create a package lock in the temporary workspace");
  assert.equal(fs.readFileSync(installedFixture, "utf8"), "module.exports = 'offline-local-fixture';\n");
  assert.equal(fs.existsSync(path.join(root, "node_modules")), false, "install artifacts must remain inside the temporary workspace");
  const packageLockBytes = fs.readFileSync(packageLock);
  const packageLockData = JSON.parse(packageLockBytes.toString("utf8"));
  const installedFixtureBytes = fs.readFileSync(installedFixture);
  const installedPackage = packageLockData.packages?.["node_modules/createcode-local-fixture"];
  assert.ok(installedPackage, "offline package lock must record the local fixture dependency");
  assert.equal(installedPackage.resolved, "fixture-package", "installed dependency must resolve from the local fixture folder");
  const sourceStatusAfterSetup = spawnSync("git", ["status", "--porcelain=v1", "-uall"], { cwd: root, encoding: "utf8" });
  assert.equal(sourceStatusAfterSetup.status, 0, `source repository status failed after install: ${sourceStatusAfterSetup.stderr}`);
  assert.equal(sourceStatusAfterSetup.stdout, sourceStatusBeforeSetup.stdout, "setup install must not change the source repository");

  await sessionTab.click();
  const existingConversationComposer = page.locator(".conversation .composer");
  await existingConversationComposer.waitFor({ timeout: 10000 });
  const followUpImageBytes = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==", "base64");
  await existingConversationComposer.locator('input[aria-label="Choose files to attach"]').setInputFiles({ name: "existing-message.png", mimeType: "image/png", buffer: followUpImageBytes });
  const imagePreview = existingConversationComposer.locator('.composer-image-preview:has(img[alt="existing-message.png"])');
  await imagePreview.waitFor({ timeout: 10000 });
  assert.equal(await imagePreview.locator("img").getAttribute("src"), `data:image/png;base64,${followUpImageBytes.toString("base64")}`, "the existing-conversation preview must show the exact selected image bytes");
  assert.equal(await existingConversationComposer.getByRole("button", { name: "Send message" }).isEnabled(), true, "an image-only follow-up should be sendable after preview");
  await imagePreview.getByRole("button", { name: /Remove browser-upload\/.+existing-message\.png/ }).click();
  await imagePreview.waitFor({ state: "detached", timeout: 10000 });
  assert.equal(await existingConversationComposer.getByRole("button", { name: "Send message" }).isDisabled(), true, "removing the only attachment should disable an empty follow-up");
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/prompt").length, 1, "preview and removal must not send a follow-up prompt");

  const messageDraft = existingConversationComposer.getByRole("textbox", { name: "Message" });
  const pdfBytes = syntheticPDF("Synthetic PDF extraction marker");
  await existingConversationComposer.locator('input[aria-label="Choose files to attach"]').setInputFiles({ name: "synthetic-readable.pdf", mimeType: "application/pdf", buffer: pdfBytes });
  const pdfPreview = existingConversationComposer.locator('.composer-pdf-preview:has(img[alt*="synthetic-readable.pdf"])');
  await pdfPreview.waitFor({ timeout: 15000 });
  await page.waitForFunction(() => document.querySelector('textarea[aria-label="Message"]')?.value.includes("Synthetic PDF extraction"));
  assert.match(await pdfPreview.locator("figcaption").innerText(), /1 pages.*text added to draft/);
  assert.equal((await pdfPreview.locator("img").getAttribute("src"))?.startsWith("data:image/png;base64,"), true, "PDF page one should have a local image preview");
  await pdfPreview.getByRole("button", { name: "Remove synthetic-readable.pdf" }).click();
  await pdfPreview.waitFor({ state: "detached", timeout: 10000 });
  assert.equal((await messageDraft.inputValue()).includes("Synthetic PDF extraction"), false, "removing an unchanged PDF preview should also remove its extracted text");

  const docxText = "Synthetic DOCX extraction marker";
  const docxBytes = syntheticDocx(docxText);
  await existingConversationComposer.locator('input[aria-label="Choose files to attach"]').setInputFiles({ name: "synthetic-brief.docx", mimeType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", buffer: docxBytes });
  await page.waitForFunction((marker) => document.querySelector('textarea[aria-label="Message"]')?.value.includes(marker), docxText, { timeout: 15000 });
  const officeRequests = apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/attachments/render")
    .map((item) => JSON.parse(item.body))
    .filter((body) => body.officeFiles?.some((file) => file.name === "synthetic-brief.docx"));
  assert.equal(officeRequests.length, 1, `existing-conversation Office extraction request count=${officeRequests.length}`);
  const officeBody = officeRequests[0];
  assert.equal(officeBody.officeFiles.length, 1);
  assert.equal(officeBody.officeFiles[0].name, "synthetic-brief.docx");
  assert.equal(officeBody.officeFiles[0].data, docxBytes.toString("base64"), "the selected synthetic DOCX bytes must be sent only to the local extractor");
  await messageDraft.fill("");

  // Three-second 64x36 VP8 WebM fixture; stable duration metadata across Chromium builds.
  const videoBytes = fs.readFileSync(path.join(import.meta.dirname, "fixtures/synthetic-video-3s-vp8.webm"));
  assert.ok(videoBytes.length > 100, "synthetic WebM fixture should contain video data");
  await existingConversationComposer.locator('input[aria-label="Choose an MP4 or WebM video"]').setInputFiles({ name: "synthetic-preview.webm", mimeType: "video/webm", buffer: videoBytes });
  const videoPreview = existingConversationComposer.locator('.composer-image-preview:has(img[alt$="synthetic-preview.webm.frames.jpg"])');
  await videoPreview.waitFor({ timeout: 20000 });
  await page.waitForFunction(() => document.querySelector('textarea[aria-label="Message"]')?.value.includes("Raw video was not uploaded."));
  assert.deepEqual(await videoPreview.locator("img").evaluate((image) => [image.naturalWidth, image.naturalHeight]), [1280, 720], "video should become a 2x2 contact sheet");
  const allAttachmentRenderBodies = apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/attachments/render").map((item) => item.body);
  assert.equal(allAttachmentRenderBodies.length, 2, "only the initial Office document and existing-conversation DOCX should use the server extractor");
  assert.equal(allAttachmentRenderBodies.some((body) => body.includes(videoBytes.toString("base64"))), false, "video preview should not upload the raw video to the server extractor");
  await videoPreview.getByRole("button", { name: /Remove browser-upload\/.+synthetic-preview\.webm\.frames\.jpg/ }).click();
  await videoPreview.waitFor({ state: "detached", timeout: 10000 });
  await messageDraft.fill("");
  const schedulePrompt = "Synthetic recurring workflow marker";
  await messageDraft.fill(schedulePrompt);
  await existingConversationComposer.getByRole("button", { name: "Schedule this prompt" }).click();
  const scheduleDialog = page.getByRole("dialog", { name: "Schedule a task" });
  await scheduleDialog.waitFor({ timeout: 10000 });
  assert.match(await scheduleDialog.innerText(), /Time is entered in your local timezone/);
  assert.match(await scheduleDialog.innerText(), /Model: deepseek-flash/);
  assert.match(await scheduleDialog.innerText(), /Agent: None/);
  assert.match(await scheduleDialog.innerText(), new RegExp(schedulePrompt));
  const cadence = scheduleDialog.locator(".schedule-prompt-repeat select");
  await cadence.selectOption("weekly");
  const scheduleNumbers = scheduleDialog.locator('.schedule-prompt-repeat input[type="number"]');
  assert.equal(await scheduleNumbers.nth(0).inputValue(), "1", "the app supplies a one-week interval by default");
  assert.equal(await scheduleNumbers.nth(1).inputValue(), "5", "recurring schedules default to a finite five-run stop condition");
  await scheduleDialog.getByRole("button", { name: "Schedule recurring" }).click();
  await scheduleDialog.getByRole("status").filter({ hasText: "Recurring task scheduled" }).waitFor({ timeout: 15000 });
  const scheduleRequest = apiRequests.find((item) => item.method === "POST" && item.path === "/api/v1/schedules");
  assert.ok(scheduleRequest, "the schedule should be saved through the local API");
  const scheduleBody = JSON.parse(scheduleRequest.body);
  assert.equal(scheduleBody.prompt, schedulePrompt);
  assert.equal(scheduleBody.recurrence, "weekly");
  assert.equal(scheduleBody.every, 1);
  assert.equal(scheduleBody.stopAfter, 5);
  assert.equal(scheduleBody.model, "deepseek-flash", "the selected conversation model should be inherited");
  assert.equal(scheduleBody.session, sessionData.id, "the existing conversation should be inherited");
  assert.equal(scheduleBody.cwd, sessionData.cwd, "the existing workspace should be inherited");
  assert.equal(scheduleBody.timezone, await page.evaluate(() => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"), "timezone should be inferred instead of requested from the user");
  assert.ok(scheduleRequest.headers["Idempotency-Key"], "schedule creation should include an idempotency key");
  await scheduleDialog.getByRole("button", { name: "Close" }).click();
  scheduleRecoveryFixture = true;
  scheduleRecoveryItems = [
    { ID: "sch-unknown-fixture", SessionID: sessionData.id, Prompt: "Possibly completed before the app stopped", RunAt: Date.now() - 60000, Status: "interrupted_unknown", Mode: "plan" },
    { ID: "sch-running-fixture", SessionID: sessionData.id, Prompt: "Still running in another worker", RunAt: Date.now() - 30000, Status: "running", Mode: "build" },
  ];
  await existingConversationComposer.getByRole("button", { name: "Schedule this prompt" }).click();
  await scheduleDialog.getByText("Outcome unknown", { exact: true }).waitFor({ timeout: 10000 });
  assert.match(await scheduleDialog.innerText(), /It may still be running, may have completed, or may have changed files/);
  assert.match(await scheduleDialog.innerText(), /This task is running and cannot be cancelled here/);
  assert.equal(await scheduleDialog.getByRole("button", { name: "Dismiss", exact: true }).count(), 1);
  assert.equal(await scheduleDialog.getByRole("button", { name: "Cancel", exact: true }).count(), 0, "running work must not expose a cancel action");
  await scheduleDialog.getByRole("button", { name: "Dismiss", exact: true }).click();
  await scheduleDialog.getByText("Outcome unknown", { exact: true }).waitFor({ state: "detached", timeout: 10000 });
  const dismissRequest = apiRequests.find((item) => item.method === "POST" && item.path === "/api/v1/schedules/sch-unknown-fixture/cancel");
  assert.ok(dismissRequest?.headers["Idempotency-Key"], "dismissing an uncertain schedule should be an explicit keyed request");
  await scheduleDialog.getByRole("button", { name: "Close" }).click();
  scheduleRecoveryFixture = false;
  await messageDraft.fill("");
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  const settingsDialog = page.getByRole("dialog", { name: "Settings" });
  await settingsDialog.waitFor({ timeout: 10000 });
  await settingsDialog.getByRole("tab", { name: "Agents" }).click();
  const agentManagement = settingsDialog.locator(".agent-management");
  await agentManagement.waitFor({ timeout: 10000 });
  await agentManagement.getByRole("button", { name: "New agent" }).click();
  const createAgentForm = agentManagement.getByRole("form", { name: "Create agent" });
  await createAgentForm.waitFor({ timeout: 10000 });
  assert.match(await createAgentForm.innerText(), /Only an agent name is required/);
  assert.equal(await createAgentForm.locator("details.agent-management-advanced").first().evaluate((node) => node.open), false, "optional Agent settings should be collapsed on create");
  await createAgentForm.getByRole("textbox", { name: "Agent name" }).fill("Workflow helper");
  await createAgentForm.getByRole("button", { name: "Create agent" }).click();
  await agentManagement.getByRole("status").filter({ hasText: "Agent created." }).waitFor({ timeout: 15000 });
  const createAgentRequest = apiRequests.find((item) => item.method === "POST" && item.path === "/api/v1/agents");
  assert.ok(createAgentRequest, "creating the named Agent should save through the local API");
  assert.deepEqual(JSON.parse(createAgentRequest.body), { name: "Workflow helper", model: "", cwd: "", mode: "plan", system: "" });
  await settingsDialog.getByRole("button", { name: "Close dialog" }).click();
  const agentProfile = existingConversationComposer.getByLabel("Agent profile");
  const agentOptions = await agentProfile.locator("option").allTextContents();
  assert.ok(agentOptions.includes("Workflow helper"), `the newly created Agent should immediately appear in this conversation's selector; got: ${agentOptions.join(", ")}`);
  await agentProfile.selectOption("Workflow helper");
  assert.equal(await agentProfile.inputValue(), "Workflow helper");
  const agentPrompt = "Use the named helper for this synthetic request.";
  await messageDraft.fill(agentPrompt);
  await existingConversationComposer.getByRole("button", { name: "Send message" }).click();
  const agentPromptDeadline = Date.now() + 15000;
  while (apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/prompt").length < 2) {
    if (Date.now() >= agentPromptDeadline) throw new Error("Agent prompt request was not observed after explicit send");
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  const agentPromptRequest = apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/prompt")[1];
  assert.equal(JSON.parse(agentPromptRequest.body).agentName, "Workflow helper", "the selected Agent should be included only after explicit send");
  assert.equal(JSON.parse(agentPromptRequest.body).model, undefined, "the Agent does not require a separate model selection in the prompt request");
  let agentRun;
  const agentRunDeadline = Date.now() + 20000;
  while (Date.now() < agentRunDeadline) {
    const runs = await api(apiBase, "/runs?limit=200");
    agentRun = runs.body?.items?.find((run) => run.SessionID === sessionData.id && run.Prompt === agentPrompt);
    if (agentRun && ["completed", "succeeded", "failed"].includes(agentRun.Status)) break;
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  assert.ok(agentRun && ["completed", "succeeded"].includes(agentRun.Status), `the explicitly submitted Agent Run should finish; got ${JSON.stringify(agentRun)}`);
  teamAccessDenied = true;
  await messageDraft.fill("Check whether team execution is available to this user.");
  await existingConversationComposer.getByRole("button", { name: "Run with agent team" }).click();
  const teamDialog = page.getByRole("dialog", { name: "Agent team" });
  await teamDialog.getByText(/requires admin access to run an agent team/i).waitFor({ timeout: 10000 });
  const teamRunButton = teamDialog.getByRole("button", { name: "Run team in Plan mode" });
  assert.equal(await teamRunButton.isDisabled(), true, "the Team run should be blocked before submitting when admin access is absent");
  assert.equal(apiRequests.some((item) => item.method === "POST" && item.path === "/api/v1/teams/run"), false, "the non-admin browser flow must not reach the Team run endpoint");
  await teamDialog.getByRole("button", { name: "Close" }).click();
  await messageDraft.fill("");
  teamAccessDenied = false;
  teamProfilesFixture = true;
  await messageDraft.fill("Review this with a bounded team.");
  await existingConversationComposer.getByRole("button", { name: "Run with agent team" }).click();
  const authorizedTeamDialog = page.getByRole("dialog", { name: "Agent team" });
  const teamProfileChecks = authorizedTeamDialog.locator('input[type="checkbox"]');
  await teamProfileChecks.nth(8).waitFor({ timeout: 10000 });
  assert.equal(await teamProfileChecks.count(), 9);
  for (let index = 0; index < 8; index++) await teamProfileChecks.nth(index).check();
  assert.equal(await teamProfileChecks.nth(8).isDisabled(), true, "the ninth profile should be blocked before the server rejects the request");
  assert.match(await authorizedTeamDialog.innerText(), /8 of 8 selected/);
  assert.equal(await authorizedTeamDialog.getByRole("button", { name: "Run team in Plan mode" }).isDisabled(), false);
  assert.equal(apiRequests.some((item) => item.method === "POST" && item.path === "/api/v1/teams/run"), false, "reviewing the Team selection must not launch it");
  await authorizedTeamDialog.getByRole("button", { name: "Close" }).click();
  await messageDraft.fill("");
  const triggerPrompt = "TRIGGER_FLOW_FIXTURE_20261108: inspect the changed file without editing it.";
  await existingConversationComposer.getByRole("button", { name: "Manage file triggers" }).click();
  const triggerDialog = page.getByRole("dialog", { name: "File triggers" });
  await triggerDialog.waitFor({ timeout: 10000 });
  assert.match(await triggerDialog.innerText(), /\*\* matches zero or more folders/);
  assert.match(await triggerDialog.innerText(), /changes made by a triggered task can match again/);
  await triggerDialog.getByLabel("Name", { exact: true }).fill("ux-trigger-fixture");
  await triggerDialog.getByLabel("File pattern").fill("ux-trigger-fixture/**/*.txt");
  await triggerDialog.getByLabel("Plan prompt", { exact: true }).fill(triggerPrompt);
  await triggerDialog.getByRole("button", { name: "Add and save" }).click();
  await triggerDialog.getByRole("status").filter({ hasText: "File triggers saved" }).waitFor({ timeout: 15000 });
  const triggerSave = apiRequests.find((item) => item.method === "PUT" && item.path.startsWith("/api/v1/triggers?"));
  assert.ok(triggerSave, "trigger rule should be saved through the scoped API");
  const triggerScope = new URL(triggerSave.path, "http://desktop.invalid").searchParams;
  assert.equal(triggerScope.get("sessionID"), sessionData.id, "the current conversation should supply the session");
  assert.equal(triggerScope.get("cwd"), sessionData.cwd, "the current workspace should supply the watch root");
  assert.deepEqual(JSON.parse(triggerSave.body).triggers, [{ Name: "ux-trigger-fixture", Glob: "ux-trigger-fixture/**/*.txt", Prompt: triggerPrompt }]);
  await new Promise((resolve) => setTimeout(resolve, 2200)); // Let the watcher take its initial snapshot; older changes are not replayed.
  const triggerFixture = path.join(sessionData.cwd, "ux-trigger-fixture", "nested", "change.txt");
  fs.mkdirSync(path.dirname(triggerFixture), { recursive: true });
  fs.writeFileSync(triggerFixture, "synthetic nested file change\n", "utf8");
  let triggerRun;
  const triggerDeadline = Date.now() + 20000;
  while (Date.now() < triggerDeadline) {
    const queue = await api(apiBase, "/queue");
    assert.equal(queue.status, 200, `trigger queue query status=${queue.status}`);
    triggerRun = queue.body?.items?.find((item) => item.session_id === sessionData.id && item.prompt === triggerPrompt);
    if (triggerRun) break;
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  assert.ok(triggerRun, "a nested matching file change should enqueue a Plan task");
  await triggerDialog.locator(".trigger-control-list article").getByRole("button", { name: "Remove" }).click();
  await triggerDialog.getByRole("status").filter({ hasText: "File triggers saved" }).waitFor({ timeout: 15000 });
  await triggerDialog.getByRole("button", { name: "Done" }).click();
  extensionsFixtureActive = true;
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  const extensionsSettings = page.getByRole("dialog", { name: "Settings" });
  await extensionsSettings.getByRole("tab", { name: "MCP and plugins" }).click();
  const extensionsView = extensionsSettings.locator(".extensions");
  await extensionsView.getByRole("heading", { name: "Extension marketplace" }).waitFor({ timeout: 10000 });
  await extensionsView.getByRole("textbox", { name: "Search extensions" }).fill("Sample");
  await extensionsView.getByRole("button", { name: "Search", exact: true }).click();
  const marketplaceList = extensionsView.locator(".extensions-marketplace-list");
  const extensionRow = marketplaceList.locator("article").filter({ hasText: "Sample extension" });
  await extensionRow.getByRole("button", { name: "Install" }).waitFor({ timeout: 10000 });
  assert.match(await extensionRow.innerText(), /1\.0\.0/);
  extensionDropNextMutationResponse = "install";
  await extensionRow.getByRole("button", { name: "Install" }).click();
  await extensionsView.getByText(/server reports it as installed/i).waitFor({ timeout: 10000 });
  const enableExtension = extensionRow.getByRole("checkbox", { name: "Enable Sample extension" });
  await enableExtension.waitFor({ timeout: 10000 });
  assert.equal(await enableExtension.isChecked(), false, "installing must leave the plugin disabled");
  await enableExtension.click();
  try {
    await extensionsView.getByText(/was enabled/i).waitFor({ timeout: 10000 });
  } catch (error) {
    throw new Error(`Synthetic extension enable did not complete; fixture=${JSON.stringify({ extensionFixtureOperations, extensionInstalled, extensionEnabled, extensionInstalledVersion, extensionCatalogVersion })}; UI=${await extensionsView.innerText()}; cause=${error}`);
  }
  await extensionsView.getByText(/catalog does not declare its permissions/i).waitFor({ timeout: 10000 });
  extensionCatalogVersion = "2.0.0";
  await extensionsView.getByRole("button", { name: "Search", exact: true }).click();
  await extensionRow.getByRole("button", { name: "Update" }).waitFor({ timeout: 10000 });
  assert.match(await extensionRow.innerText(), /Installed: 1\.0\.0/);
  await extensionRow.getByRole("button", { name: "Update" }).click();
  await extensionsView.getByText(/Sample extension was updated/i).waitFor({ timeout: 10000 });
  await extensionRow.getByText("Up to date").waitFor({ timeout: 10000 });
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/plugins/marketplace/sample-extension/install").length, 1);
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/plugins/marketplace/sample-extension/enable").length, 1);
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/plugins/marketplace/sample-extension/update").length, 1);
  await extensionsSettings.getByRole("button", { name: "Close dialog" }).click();
  assert.equal(apiRequests.filter((item) => item.method === "POST" && item.path === "/api/v1/prompt").length, 2, "attachment review, scheduling, and Agent setup must not send prompts before the explicit send");
  assert.equal(pageErrors.length, 0, `page errors: ${pageErrors.join(" | ")}`);

  log(`first-run private section, provider credential correction, initial-message image/Office/video attachments, existing-conversation image/PDF/Office/video review, recurring schedule and interrupted-outcome handling, named Agent, Team permission/profile limits, nested file trigger, Extensions install-enable-update recovery, and explicit offline setup passed: session=${sessionData.id} run=${firstRun.ID} triggerJob=${triggerRun.id} cwd=${sessionData.cwd}; createSession=1 prompt=2 shellCreate=1 shellInputBeforeExplicitSend=0 shellInputAfterExplicitSend=1 initialOfficeVideoNoSendOnSelect=1 initialDocxExtracted=1 initialVideoContactSheet=1 initialRawVideoNotUploaded=1 imagePreviewRemoved=1 pdfTextPreview=1 officeTextExtraction=1 videoContactSheet=1 rawVideoNotUploaded=1 providerInvalidKeyRecovered=1 providerSetupCalls=2 noPromptAfterFailedProviderCheck=1 recurringSchedule=1 inheritedModelWorkspaceTimezone=1 scheduleUnknownState=1 scheduleRunningProtected=1 scheduleUnknownDismissed=1 agentNameOnlyCreation=1 immediateAgentSelection=1 followupPrompts=1 teamAdminPreflight=1 teamPostWithoutAdmin=0 teamMaxProfiles=8 teamNinthBlocked=1 triggerRecursiveGlob=1 triggerWorkspaceInherited=1 extensionSearch=1 extensionInstallResponseRecovered=1 disabledUntilEnable=1 extensionEnable=1 updateAvailable=1 extensionUpdate=1 setupGET=${setupGets.length}; local fixtures only; source repo unchanged; pageErrors=0`);
  fs.writeFileSync(path.join(evidenceDir, "summary.json"), JSON.stringify({ session: sessionData, run: firstRun, triggerRun, createRequests, promptRequests, setupGets, terminalCreates, stagedWithoutSendInputPosts: [], shellInputPosts, shellInputKey, setupInstall: { packageLockExists: fs.existsSync(packageLock), packageLockSHA256: createHash("sha256").update(packageLockBytes).digest("hex"), localDependencyResolved: installedPackage.resolved, installedFixtureExists: fs.existsSync(installedFixture), installedFixtureSHA256: createHash("sha256").update(installedFixtureBytes).digest("hex"), installedFixtureContent: installedFixtureBytes.toString("utf8"), externalRegistryRequired: false, offlineMode: true }, sourceStatusBefore: sourceStatusBeforeSetup.stdout, sourceStatusAfter: sourceStatusAfterSetup.stdout, pageErrors, proxyRequests }, null, 2));
  const terminalID = terminal.id || terminal;
  if (terminalID) await api(apiBase, `/terminals/${encodeURIComponent(terminalID)}`, { method: "DELETE" });
  await page.unrouteAll({ behavior: "ignoreErrors" });
  await browser.close();
  browser = undefined;
  page = undefined;
  await finishHarness(apiBase);
  const goResult = await waitChild(test, "Go browser harness", 30000);
  assert.equal(goResult.code, 0, `Go browser harness exit=${goResult.code}`);
  log(`Go browser harness exit=0 evidence=${evidenceDir}`);
} catch (error) {
  fs.writeFileSync(path.join(evidenceDir, "failure-trace.json"), JSON.stringify({ apiRequests, proxyRequests, pageErrors, extensionFixture: { extensionFixtureOperations, extensionInstalled, extensionEnabled, extensionInstalledVersion, extensionCatalogVersion } }, null, 2));
  if (browser) {
    const page = browser.contexts().flatMap((context) => context.pages())[0];
    if (page) {
      await page.locator("body").innerText({ timeout: 2000 }).then((body) => fs.writeFileSync(path.join(evidenceDir, "failure-page.txt"), body)).catch(() => {});
      await page.screenshot({ path: path.join(evidenceDir, "failure-page.png"), fullPage: true }).catch(() => {});
    }
  }
  log(`FAIL ${error.stack || error}`);
  throw error;
} finally {
  if (browser) {
    if (page) await page.unrouteAll({ behavior: "ignoreErrors" }).catch(() => {});
    await browser.close().catch(() => {});
  }
  if (test && test.exitCode === null && !completionSent) {
    try {
      if (apiBase) await finishHarness(apiBase);
    } catch (error) { log(`harness completion during cleanup failed: ${error.message}`); }
  }
  for (const child of children) {
    if (child.exitCode === null && child.signalCode === null) await stopChild(child, `pid ${child.pid}`).catch((error) => log(`cleanup failed: ${error.message}`));
  }
}
