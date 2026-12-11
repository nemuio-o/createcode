import { spawn, spawnSync, execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { assertProfileEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const token = "isolated-runtime-settings-ui-validation";
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const evidenceDir = fs.mkdtempSync(path.join(os.tmpdir(), "cc-runtime-settings-ui-"));
const logsDir = path.join(evidenceDir, "logs");
const dataDir = path.join(evidenceDir, "synthetic-workspace");
const configPath = path.join(evidenceDir, "synthetic-user-config");
fs.mkdirSync(logsDir);
fs.mkdirSync(dataDir);
const profileEnv = isolatedProfileEnv(evidenceDir);
fs.writeFileSync(configPath, "# preserve this comment\nmodel = synthetic-model\nbudget.tokens = 1200\napi_key_env = CREATECODE_API_KEY\n", "utf8");

if (!fs.existsSync(chrome)) throw new Error(`missing Chromium executable: ${chrome}`);
const { chromium } = createRequire(path.join(pwDir, "index.js"))("playwright-core");
const children = new Set();
const pageErrors = [];
const desktopRequests = [];
let browser;
let page;
let failure;
const startedAt = Date.now();

function log(message) {
  const line = `[${new Date().toISOString()}] ${message}`;
  console.log(line);
  fs.appendFileSync(path.join(logsDir, "scenario.log"), `${line}\n`);
}

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

async function freePort() {
  const server = net.createServer();
  await new Promise((resolve, reject) => server.listen(0, "127.0.0.1", resolve).once("error", reject));
  const port = server.address().port;
  await new Promise((resolve, reject) => server.close((error) => error ? reject(error) : resolve()));
  return port;
}

function startChild(name, command, args, options = {}) {
  const out = fs.createWriteStream(path.join(logsDir, `${name}.out.log`), { flags: "a" });
  const err = fs.createWriteStream(path.join(logsDir, `${name}.err.log`), { flags: "a" });
  const child = spawn(command, args, { ...options, stdio: ["ignore", "pipe", "pipe"], windowsHide: true });
  child.stdout.pipe(out);
  child.stderr.pipe(err);
  child.finished = new Promise((resolve) => {
    child.once("error", (error) => resolve({ error }));
    child.once("close", (code, signal) => { out.end(); err.end(); resolve({ code, signal }); });
  });
  children.add(child);
  return child;
}

async function waitFor(label, url, check, timeoutMs = 90000) {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    try {
      const response = await fetch(url, { headers: url.includes("/api/v1/") ? { Authorization: `Bearer ${token}` } : {}, signal: AbortSignal.timeout(2500) });
      const body = await response.text();
      last = `${response.status} ${body.slice(0, 160)}`;
      if (check(response, body)) return;
    } catch (error) { last = String(error?.message || error); }
    await new Promise((resolve) => setTimeout(resolve, 350));
  }
  throw new Error(`${label} not ready: ${last}`);
}

async function api(base, pathname, init = {}) {
  const response = await fetch(`${base}/api/v1${pathname}`, {
    ...init,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(init.body ? { "Content-Type": "application/json" } : {}),
      ...(init.headers || {}),
    },
  });
  const body = await response.text();
  if (!response.ok) throw new Error(`API ${init.method || "GET"} ${pathname} = ${response.status}: ${body.slice(0, 400)}`);
  return { body: body ? JSON.parse(body) : undefined, headers: response.headers };
}

function stopChild(child) {
  if (child?.pid) spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
}

try {
  const ports = { api: await freePort(), bridge: await freePort(), vite: await freePort() };
  const apiBase = `http://127.0.0.1:${ports.api}`;
  const bridgeBase = `http://127.0.0.1:${ports.bridge}`;
  const viteBase = `http://127.0.0.1:${ports.vite}`;
  let binary = process.env.CC_BINARY;
  if (!binary) {
    binary = path.join(evidenceDir, "createcode-ui.exe");
    log("building disposable createcode serve binary");
    execFileSync("go", ["build", "-o", binary, "./cmd/createcode"], { cwd: root, stdio: "inherit", timeout: 180000 });
  }

  const serverEnv = { ...process.env };
  for (const name of ["CREATECODE_BUDGET", "CREATECODE_STEPS", "CREATECODE_MODEL", "CREATECODE_BASE_URL", "CREATECODE_API_KEY", "CREATECODE_API_KEYS", "CREATECODE_PROFILE"]) delete serverEnv[name];
  Object.assign(serverEnv, profileEnv, {
    CREATECODE_TOKEN: token,
    CREATECODE_DB: path.join(dataDir, "settings.db"),
    CREATECODE_USER_CONFIG: configPath,
    CREATECODE_RETRIES: "0",
    CREATECODE_COMPACT: "0",
  });
  const server = startChild("api", binary, ["serve", "--addr", `127.0.0.1:${ports.api}`], { cwd: dataDir, env: assertProfileEnv(serverEnv) });
  await waitFor("API server", `${apiBase}/api/v1/settings`, (response) => response.ok);
  const initial = await api(apiBase, "/settings");
  assert(initial.body.userConfig?.budgetTokens === "1200", `initial user value = ${initial.body.userConfig?.budgetTokens}`);
  assert(initial.body.configSources?.budgetTokens === "user", `budget token source = ${initial.body.configSources?.budgetTokens}`);
  const initialETag = initial.headers.get("ETag");
  assert(initialETag, "initial settings response must contain ETag");

  startChild("bridge", process.execPath, [path.join(import.meta.dirname, "bridge-stub.mjs")], {
    cwd: dataDir,
    env: { ...process.env, ...profileEnv, CC_BASE_URL: apiBase, CC_TOKEN: token, CC_BRIDGE_PORT: String(ports.bridge) },
  });
  startChild("vite", process.env.ComSpec || "C:\\Windows\\System32\\cmd.exe", ["/c", "npm", "run", "dev", "--", "--port", String(ports.vite)], {
    cwd: frontend,
    env: { ...process.env, ...profileEnv, CC_VITE_PORT: String(ports.vite), CC_BRIDGE_PORT: String(ports.bridge) },
  });
  await waitFor("bridge", `${bridgeBase}/desktop-api/connection`, (response) => response.ok);
  await waitFor("Vite", viteBase, (response) => response.ok);

  browser = await chromium.launch({ executablePath: chrome, headless: true, args: ["--no-sandbox", "--disable-gpu"] });
  const context = await browser.newContext();
  page = await context.newPage({ viewport: { width: 1280, height: 900 } });
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  page.on("console", (message) => { if (message.type() === "error") log(`browser console error: ${message.text()}`); });
  page.on("request", (request) => {
    if (new URL(request.url()).pathname !== "/desktop-api/request" || request.method() !== "POST") return;
    try { desktopRequests.push(request.postDataJSON()); } catch { desktopRequests.push({ raw: request.postData() }); }
  });

  await page.goto(viteBase, { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("tab", { name: "Models", exact: true }).click();
  await page.getByRole("heading", { name: "Models and providers" }).waitFor();
  const editor = page.locator("details.models-overview-editor");
  await editor.locator("summary").click();
  const tokenInput = page.getByLabel("Token stop threshold");
  assert(await tokenInput.inputValue() === "1200", `UI did not show initial user value: ${await tokenInput.inputValue()}`);
  const tokenSummary = page.getByText("Token usage stop threshold", { exact: true }).locator("..");
  assert((await tokenSummary.innerText()).includes("Source: User config"), "UI did not identify the user config as the setting source");

  await tokenInput.fill("1600");
  const save = editor.getByRole("button", { name: "Save settings" });
  assert(await save.isEnabled(), "Save button should enable for a dirty editable setting");
  await save.click();
  await editor.getByRole("status").filter({ hasText: "User settings saved." }).waitFor();
  await page.waitForTimeout(400);

  const putRequests = desktopRequests.filter((request) => request.method === "PUT" && request.path === "/api/v1/settings");
  assert(putRequests.length === 1, `expected one settings PUT, got ${JSON.stringify(putRequests)}`);
  const putHeaders = putRequests[0].headers || {};
  const actualIfMatch = Object.entries(putHeaders).find(([name]) => name.toLowerCase() === "if-match")?.[1];
  assert(actualIfMatch === initialETag, `If-Match ${actualIfMatch} does not match initial ETag ${initialETag}`);
  const actualBody = typeof putRequests[0].body === "string" ? JSON.parse(putRequests[0].body) : putRequests[0].body;
  assert(JSON.stringify(actualBody) === JSON.stringify({ budgetTokens: 1600 }), `unexpected PUT body: ${JSON.stringify(putRequests[0].body)}`);

  const saved = await api(apiBase, "/settings");
  const updatedETag = saved.headers.get("ETag");
  assert(updatedETag && updatedETag !== initialETag, "ETag did not advance after write");
  assert(saved.body.userConfig?.budgetTokens === "1600", `saved user value = ${saved.body.userConfig?.budgetTokens}`);
  assert(saved.body.configSources?.budgetTokens === "user", "saved value must remain identified as user config");
  const configText = fs.readFileSync(configPath, "utf8");
  for (const expected of ["# preserve this comment", "model = synthetic-model", "budget.tokens = 1600", "api_key_env = CREATECODE_API_KEY"]) {
    assert(configText.includes(expected), `user config lost or missed ${JSON.stringify(expected)}: ${configText}`);
  }

  await tokenInput.fill("1700");
  await editor.getByRole("button", { name: "Reload settings" }).click();
  await editor.getByRole("status").filter({ hasText: "Settings reloaded." }).waitFor();
  assert(await tokenInput.inputValue() === "1600", "browser reload did not preserve the saved settings value");
  await page.waitForTimeout(400);
  const finalPuts = desktopRequests.filter((request) => request.method === "PUT" && request.path === "/api/v1/settings");
  assert(finalPuts.length === 1, `reload caused a duplicate PUT: ${JSON.stringify(finalPuts)}`);
  assert(!desktopRequests.some((request) => request.path === "/api/v1/models/refresh"), "model availability refresh unexpectedly contacted the configured provider");
  assert(pageErrors.length === 0, `page errors: ${pageErrors.join(" | ")}`);

  const summary = {
    result: "PASS",
    elapsedSeconds: Number(((Date.now() - startedAt) / 1000).toFixed(1)),
    evidenceDir,
    apiPid: server.pid,
    initialETag,
    updatedETag,
    valueBefore: "1200",
    valueAfter: saved.body.userConfig.budgetTokens,
    putCount: finalPuts.length,
    requestTrace: desktopRequests,
    configAfter: configText,
    pageErrors,
  };
  await page.screenshot({ path: path.join(evidenceDir, "runtime-settings-saved.png"), fullPage: true });
  fs.writeFileSync(path.join(evidenceDir, "summary.json"), JSON.stringify(summary, null, 2));
  log(`PASS runtime setting saved/reloaded; value=1200->1600; ETag=${initialETag}->${updatedETag}; PUTs=1`);
  log(`evidence=${evidenceDir}`);
} catch (error) {
  failure = error;
  log(`FAIL ${error?.stack || error}`);
  if (page) {
    log(`page url=${page.url()}`);
    log(`page text=${(await page.locator("body").innerText().catch(() => "(unavailable)")).slice(0, 5000)}`);
    await page.screenshot({ path: path.join(evidenceDir, "failure.png"), fullPage: true }).catch(() => {});
  }
  log(`evidence=${evidenceDir}`);
} finally {
  if (browser) await browser.close().catch(() => {});
  for (const child of children) stopChild(child);
}

process.exit(failure ? 1 : 0);
