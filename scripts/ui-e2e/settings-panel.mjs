import { spawn, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { assertProfileEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const httpPort = Number(process.env.CC_HTTP_PORT || 8099);
const bridgePort = Number(process.env.CC_BRIDGE_PORT || 9147);
const vitePort = Number(process.env.CC_VITE_PORT || 5173);
const token = process.env.CC_TOKEN || "uitest";
const binary = process.env.CC_BINARY || path.join(os.tmpdir(), "opencode", "createcode-ui.exe");
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const shot = process.env.CC_SHOT || path.join(os.tmpdir(), "opencode", "p1e-extensions.png");
const shellShot = process.env.CC_SHELL_SHOT || path.join(os.tmpdir(), "opencode", "p1e-shell.png");
const connectionShot = process.env.CC_CONNECTION_SHOT || path.join(os.tmpdir(), "opencode", "p1e-connection.png");

if (!fs.existsSync(binary)) {
  console.error(`missing binary: ${binary} (build with: go build -o <path> ./cmd/createcode)`);
  process.exit(2);
}
if (!fs.existsSync(chrome)) {
  console.error(`missing chromium: ${chrome}`);
  process.exit(2);
}
const { chromium } = createRequire(path.join(pwDir, "index.js"))("playwright-core");

const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "cc-ui-e2e-"));
const profileEnv = isolatedProfileEnv(workspace);
const children = [];
const logDir = path.join(workspace, "logs");
fs.mkdirSync(logDir);

function writeFile(relative, content) {
  const file = path.join(workspace, relative);
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content, "utf8");
}

writeFile(".claude/plugins/demo/.claude-plugin/plugin.json", JSON.stringify({ name: "demo", description: "Demo plugin for UI check", version: "0.1.0" }));
writeFile(".claude/plugins/demo/commands/hello.md", "---\ndescription: Demo hello\n---\nSay hello.");
writeFile(".claude/plugins/demo/skills/s1/SKILL.md", "---\ndescription: Demo skill\n---\nbody");
writeFile(".claude/plugins/demo/agents/rev.md", "---\ndescription: Demo reviewer\nmode: plan\n---\nReview carefully.");
writeFile(".claude/plugins/demo/hooks/hooks.json", JSON.stringify({
  hooks: {
    PreToolUse: [{ matcher: "Bash", hooks: [{ type: "command", command: "echo ok", timeout: 5 }] }],
    Stop: [{ matcher: "*", hooks: [{ type: "command", command: "echo done" }] }],
  },
}));
writeFile(".mcp.json", JSON.stringify({ mcpServers: { "local-echo": { command: process.execPath, args: ["-e", "console.log(1)"], env: { TOKEN: "secret-value" } } } }));

function start(name, file, args, options) {
  const out = fs.openSync(path.join(logDir, `${name}.out.log`), "a");
  const err = fs.openSync(path.join(logDir, `${name}.err.log`), "a");
  const child = spawn(file, args, { ...options, stdio: ["ignore", out, err], windowsHide: true });
  children.push(child);
  return child;
}

async function waitFor(label, url, check, timeoutMs = 90000) {
  const deadline = Date.now() + timeoutMs;
  let last = "";
  while (Date.now() < deadline) {
    try {
      const response = await fetch(url, {
        headers: url.includes(`:${httpPort}/`) ? { Authorization: `Bearer ${token}` } : {},
        signal: AbortSignal.timeout(3000),
      });
      const text = await response.text();
      last = `${response.status} ${text.slice(0, 200)}`;
      if (check(response, text)) return;
    } catch (error) {
      last = String(error && error.message ? error.message : error);
    }
    await new Promise((resolve) => setTimeout(resolve, 700));
  }
  throw new Error(`${label} not ready: ${last}`);
}

async function api(pathname, init = {}) {
  const response = await fetch(`http://127.0.0.1:${httpPort}/api/v1${pathname}`, {
    ...init,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(init.body ? { "Content-Type": "application/json" } : {}),
      ...(init.headers || {}),
    },
  });
  return { status: response.status, body: await response.json() };
}

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

async function until(predicate, message, timeoutMs = 8000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 400));
  }
  throw new Error(message);
}

function cleanup() {
  for (const child of children) {
    if (!child.pid) continue;
    spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
  }
}

let browser = null;
let failure = null;
const diagnostics = [];
const pageErrors = [];
try {
  start("server", binary, ["serve", "--addr", `127.0.0.1:${httpPort}`], {
    cwd: workspace,
    env: assertProfileEnv({
      ...process.env,
      ...profileEnv,
      CREATECODE_TOKEN: token,
      CREATECODE_DB: path.join(workspace, "createcode.db"),
      CREATECODE_USER_CONFIG: path.join(workspace, "user-config"),
    }),
  });
  start("bridge", process.execPath, [path.join(import.meta.dirname, "bridge-stub.mjs")], {
    cwd: workspace,
    env: { ...process.env, ...profileEnv, CC_BASE_URL: `http://127.0.0.1:${httpPort}`, CC_TOKEN: token, CC_BRIDGE_PORT: String(bridgePort) },
  });
  start("vite", process.env.ComSpec || "C:\\Windows\\System32\\cmd.exe", ["/c", "npm", "run", "dev"], { cwd: frontend, env: { ...process.env, ...profileEnv } });

  await waitFor("server", `http://127.0.0.1:${httpPort}/api/v1/plugins`, (response) => response.ok);
  await waitFor("bridge", `http://127.0.0.1:${bridgePort}/desktop-api/connection`, (response) => response.ok);
  await waitFor("vite", `http://127.0.0.1:${vitePort}`, (response) => response.ok);

  const trustDemo = await api("/plugins", { method: "PUT", body: JSON.stringify({ name: "demo", trusted: true }) });
  assert(trustDemo.status === 200, `demo trust PUT failed: ${trustDemo.status}`);
  const plugins = await api("/plugins");
  const demo = (plugins.body.claude || []).find((item) => item.name === "demo");
  assert(demo, "demo plugin not discovered by the server");
  assert(demo.trusted === true, "demo plugin should start trusted");
  const mcp = await api("/mcp");
  const echo = mcp.body.servers["local-echo"];
  assert(echo, "local-echo MCP server missing");
  assert(echo.trusted === false, "local-echo should start untrusted");
  assert(echo.native === false, "local-echo should not be native");

  browser = await chromium.launch({ executablePath: chrome, headless: true, args: ["--no-sandbox", "--disable-gpu"] });
  const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  page.on("console", (message) => diagnostics.push(`console.${message.type()}: ${message.text()}`));
  page.on("requestfailed", (request) => diagnostics.push(`requestfailed ${request.url()} ${request.failure()?.errorText || ""}`));
  page.on("response", (response) => {
    if (response.url().includes("/desktop-api/")) diagnostics.push(`response ${response.status()} ${response.url()}`);
  });

  await page.goto(`http://127.0.0.1:${vitePort}`, { waitUntil: "domcontentloaded" });
  await page.locator('button[aria-label="Settings"]').click();
  await page.getByRole("tab", { name: "Connection", exact: true }).click();
  await page.getByRole("heading", { name: "Server connection", exact: true }).waitFor();
  const connectionText = await page.locator(".settings-dialog").innerText();
  assert(connectionText.includes("Only numeric loopback URLs are accepted; direct remote addresses are blocked"), "connection form must explain its loopback-only URL contract");
  assert(connectionText.includes("The token is kept only in desktop memory, not saved to settings. Enter it again after restarting the app."), "connection form must explain token re-entry after restart");
  const tokenHelp = page.getByText("Where do I get the access token?", { exact: true });
  await tokenHelp.click();
  const expandedConnectionText = await page.locator(".settings-dialog").innerText();
  for (const expected of ["server operator configures CREATECODE_SERVE_TOKEN", "CreateCode cannot issue or recover a server token", "this screen does not create the tunnel"]) {
    assert(expandedConnectionText.toLowerCase().includes(expected.toLowerCase()), `connection help missing: ${expected}`);
  }
  await page.screenshot({ path: connectionShot, fullPage: true });
  console.log(`connection screenshot: ${connectionShot}`);
  await page.getByRole("tab", { name: "MCP and plugins" }).click();
  await page.getByRole("heading", { name: "MCP servers" }).waitFor();
  await page.waitForTimeout(1500);
  await page.getByText("local-echo").first().waitFor();

  const panelText = await page.locator("section.extensions").innerText();
  for (const expected of ["MCP servers", "local-echo", "Claude plugins", "demo", "Hooks", "Bash"]) {
    assert(panelText.includes(expected), `panel text missing: ${expected}`);
  }
  assert(await page.getByLabel("Enabled local-echo").isDisabled(), "non-native MCP enable toggle must be disabled");
  assert(await page.getByLabel("Trusted local-echo").isChecked() === false, "local-echo should start untrusted in UI");
  assert(await page.getByLabel("Trusted plugin demo").isChecked(), "demo should start trusted in UI");
  assert(panelText.includes("Hooks"), "hooks section should render");

  await page.screenshot({ path: shot, fullPage: true });
  console.log(`screenshot: ${shot}`);

  await page.getByLabel("Trusted plugin demo").click();
  await until(async () => (await api("/plugins")).body.claude.find((item) => item.name === "demo").trusted === false, "plugin untrust did not persist");
  await until(async () => (await page.getByLabel("Trusted plugin demo").isChecked()) === false, "plugin trust checkbox did not update");
  await page.getByLabel("Trusted plugin demo").click();
  await until(async () => (await api("/plugins")).body.claude.find((item) => item.name === "demo").trusted === true, "plugin re-trust did not persist");
  await until(async () => (await page.getByLabel("Trusted plugin demo").isChecked()) === true, "plugin trust checkbox did not revert");

  await page.getByLabel("Trusted local-echo").click();
  await until(async () => (await api("/mcp")).body.servers["local-echo"].trusted === true, "MCP trust did not persist");
  await until(async () => (await page.getByLabel("Trusted local-echo").isChecked()) === true, "MCP trust checkbox did not update");
  await page.getByLabel("Trusted local-echo").click();
  await until(async () => (await api("/mcp")).body.servers["local-echo"].trusted === false, "MCP untrust did not persist");
  await until(async () => (await page.getByLabel("Trusted local-echo").isChecked()) === false, "MCP trust checkbox did not revert");

  const sessionTitle = "Shell browser verification";
  const session = await api("/sessions", {
    method: "POST",
    headers: { "Idempotency-Key": "settings-panel-shell-e2e" },
    body: JSON.stringify({ title: sessionTitle, cwd: workspace, model: "local-test" }),
  });
  assert(session.status === 201 && session.body.id, `shell session creation failed: ${session.status}`);
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.getByText(sessionTitle, { exact: true }).first().click();
  const showWorkspace = page.getByRole("button", { name: "Show workspace" });
  if (await showWorkspace.count()) await showWorkspace.click();
  else await page.getByRole("button", { name: "Hide workspace" }).waitFor();
  await page.getByRole("tab", { name: "Shell", exact: true }).click();
  await page.getByRole("button", { name: "New shell" }).click();
  await page.getByLabel("Interactive shell").waitFor();

  const shellMarker = `CREATECODE_SHELL_UI_${Date.now()}`;
  await page.getByLabel("Shell input").fill(`echo ${shellMarker} > shell-ui-marker.txt`);
  await page.getByRole("button", { name: "Send input" }).click();
  await until(async () => {
    try {
      const contents = fs.readFileSync(path.join(workspace, "shell-ui-marker.txt"), "utf8");
      return contents.includes(shellMarker) && contents.indexOf(shellMarker) === contents.lastIndexOf(shellMarker);
    } catch {
      return false;
    }
  }, "Shell UI command did not write exactly one marker", 15000);
  let shellState;
  await until(async () => {
    const rows = (await api(`/terminals?cwd=${encodeURIComponent(workspace)}&session=${encodeURIComponent(session.body.id)}`)).body.items || [];
    shellState = rows.find((item) => item.status === "running");
    return shellState?.output?.includes(shellMarker);
  }, "Shell output did not record the marker", 15000);
  await page.waitForTimeout(1500);
  await page.screenshot({ path: shellShot, fullPage: true });
  console.log(`shell screenshot: ${shellShot}`);

  await page.getByRole("tab", { name: "Files", exact: true }).click();
  await page.getByRole("tab", { name: "Shell", exact: true }).click();
  const persistedShell = await api(`/terminals/${encodeURIComponent(shellState.id)}`);
  assert(persistedShell.body.status === "running" && persistedShell.body.output.includes(shellMarker), "Shell process or output did not persist after panel switch");
  const markerContents = fs.readFileSync(path.join(workspace, "shell-ui-marker.txt"), "utf8");
  assert(markerContents.indexOf(shellMarker) === markerContents.lastIndexOf(shellMarker), "Shell marker was duplicated after panel switch");

  await page.getByLabel("Stop shell").click();
  const stopConfirmation = page.getByRole("region", { name: "Confirm shell stop" });
  await stopConfirmation.getByRole("button", { name: "Stop shell" }).click();
  await until(async () => (await api(`/terminals/${encodeURIComponent(shellState.id)}`)).body.status !== "running", "Shell process did not stop during test cleanup");

  assert(pageErrors.length === 0, `page errors: ${pageErrors.join(" | ")}`);
  console.log("settings panel and shell E2E passed");
} catch (error) {
  failure = error;
  console.error(`settings panel E2E failed: ${error.message}`);
  console.error(`logs: ${logDir}`);
  const page = browser && browser.contexts()[0] && browser.contexts()[0].pages()[0];
  if (page) {
    console.error(`--- page url: ${page.url()}`);
    console.error(`--- page text ---\n${await page.innerText("body").catch(() => "(unavailable)")}`);
    await page.screenshot({ path: path.join(workspace, "failure.png"), fullPage: true }).catch(() => {});
    console.error(`--- diagnostics ---\n${diagnostics.join("\n")}`);
  }
} finally {
  if (browser) await browser.close().catch(() => {});
  cleanup();
}

process.exit(failure ? 1 : 0);
