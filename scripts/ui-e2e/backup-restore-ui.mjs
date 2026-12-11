import { spawn, spawnSync, execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { createHash } from "node:crypto";
import { assertProfileEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const token = "isolated-backup-ui-validation";
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const evidenceDir = fs.mkdtempSync(path.join(os.tmpdir(), "cc-backup-restore-ui-"));
const startedAt = Date.now();
const logsDir = path.join(evidenceDir, "logs");
const dataDir = path.join(evidenceDir, "synthetic-workspace");
fs.mkdirSync(logsDir);
fs.mkdirSync(dataDir);
const profileEnv = isolatedProfileEnv(evidenceDir);

if (!fs.existsSync(chrome)) throw new Error(`missing Chromium executable: ${chrome}`);
const { chromium } = createRequire(path.join(pwDir, "index.js"))("playwright-core");
const children = new Set();
const pageErrors = [];
let browser;
let page;

function log(message) {
  const line = `[${new Date().toISOString()}] ${message}`;
  console.log(line);
  fs.appendFileSync(path.join(logsDir, "scenario.log"), `${line}\n`);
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
      const response = await fetch(url, { headers: url.includes(`/api/v1/`) ? { Authorization: `Bearer ${token}` } : {}, signal: AbortSignal.timeout(2500) });
      const body = await response.arrayBuffer();
      last = `${response.status} ${body.byteLength} bytes`;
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
  if (!response.ok) throw new Error(`API ${init.method || "GET"} ${pathname} = ${response.status}: ${body.slice(0, 500)}`);
  return body ? JSON.parse(body) : undefined;
}

async function launchServer(name, binary, port, dbPath) {
  const child = startChild(name, binary, ["serve", "--addr", `127.0.0.1:${port}`], {
    cwd: dataDir,
    env: assertProfileEnv({
      ...process.env,
      ...profileEnv,
      CREATECODE_TOKEN: token,
      CREATECODE_DB: dbPath,
      CREATECODE_USER_CONFIG: path.join(evidenceDir, "missing-user-config"),
      CREATECODE_PROFILE: "",
      CREATECODE_RETRIES: "0",
      CREATECODE_COMPACT: "0",
    }),
  });
  const base = `http://127.0.0.1:${port}`;
  await waitFor(`${name} health`, `${base}/api/v1/version`, (response) => response.ok);
  log(`${name} started pid=${child.pid} db=${dbPath}`);
  return { child, base };
}

function hashFile(file) {
  return createHash("sha256").update(fs.readFileSync(file)).digest("hex");
}

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

function stopChild(child) {
  if (child?.pid) spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
}

let failure;
const ports = { api: await freePort(), restored: await freePort(), bridge: await freePort(), vite: await freePort() };
const apiBase = `http://127.0.0.1:${ports.api}`;
let binary = process.env.CC_BINARY;
if (!binary) {
  binary = path.join(evidenceDir, "createcode-ui.exe");
  log("building disposable createcode serve binary");
  execFileSync("go", ["build", "-o", binary, "./cmd/createcode"], { cwd: root, stdio: "inherit", timeout: 180000 });
}

try {
  const source = await launchServer("source-server", binary, ports.api, path.join(dataDir, "active.db"));
  const bridge = startChild("bridge", process.execPath, [path.join(import.meta.dirname, "bridge-stub.mjs")], {
    cwd: dataDir,
    env: { ...process.env, ...profileEnv, CC_BASE_URL: apiBase, CC_TOKEN: token, CC_BRIDGE_PORT: String(ports.bridge) },
  });
  const vite = startChild("vite", process.env.ComSpec || "C:\\Windows\\System32\\cmd.exe", ["/c", "npm", "run", "dev", "--", "--port", String(ports.vite)], {
    cwd: frontend,
    env: { ...process.env, ...profileEnv, CC_VITE_PORT: String(ports.vite), CC_BRIDGE_PORT: String(ports.bridge) },
  });
  const bridgeBase = `http://127.0.0.1:${ports.bridge}`;
  const viteBase = `http://127.0.0.1:${ports.vite}`;
  await waitFor("bridge", `${bridgeBase}/desktop-api/connection`, (response) => response.ok);
  await waitFor("vite", viteBase, (response) => response.ok);

  const title = "Synthetic backup restore sentinel";
  const session = await api(apiBase, "/sessions", {
    method: "POST",
    headers: { "Idempotency-Key": "backup-ui-seed-session-v1" },
    body: JSON.stringify({ title, cwd: dataDir, model: "local-synthetic" }),
  });
  const marker = "BACKUP_UI_SENTINEL_9c8a5e";
  await api(apiBase, `/sessions/${encodeURIComponent(session.id)}/messages`, {
    method: "POST",
    headers: { "Idempotency-Key": "backup-ui-seed-message-v1" },
    body: JSON.stringify({ messages: [{ role: "user", content: marker }] }),
  });
  const initialMessages = await api(apiBase, `/sessions/${encodeURIComponent(session.id)}/messages`);
  assert(JSON.stringify(initialMessages).includes(marker), "synthetic sentinel message was not seeded");
  const initialSessionCount = (await api(apiBase, "/sessions")).items.length;

  browser = await chromium.launch({ executablePath: chrome, headless: true, args: ["--no-sandbox", "--disable-gpu"] });
  const context = await browser.newContext({ acceptDownloads: true });
  page = await context.newPage({ viewport: { width: 1280, height: 900 } });
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  page.on("console", (message) => {
    if (message.type() !== "error") return;
    const location = message.location();
    const args = message.args().map((arg) => arg.jsonValue().catch(() => "<unserializable>"));
    void Promise.all(args).then((values) => log(`browser console error: ${message.text()} args=${JSON.stringify(values)} location=${JSON.stringify(location)}`));
  });
  await page.goto(viteBase, { waitUntil: "domcontentloaded" });
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("tab", { name: "Sessions and data" }).click();
  await page.getByRole("heading", { name: "Full database backup" }).waitFor();

  const [download] = await Promise.all([
    page.waitForEvent("download"),
    page.getByRole("link", { name: "Download full database backup" }).click(),
  ]);
  const downloadPath = path.join(evidenceDir, "downloaded-backup.db");
  await download.saveAs(downloadPath);
  const downloadFailure = await download.failure();
  assert(!downloadFailure, `backup download failed: ${downloadFailure}`);
  const backupBytes = fs.statSync(downloadPath).size;
  assert(backupBytes > 0, "downloaded backup is empty");
  const backupSHA = hashFile(downloadPath);
  const backupSizeLabel = backupBytes < 1024 ? `${backupBytes} B` : `${(backupBytes / 1024).toFixed(1)} KiB`;
  log(`downloaded backup bytes=${backupBytes} sha256=${backupSHA} suggested=${download.suggestedFilename()}`);

  const restorePath = "restored-copy.db";
  assert(!fs.existsSync(path.join(dataDir, restorePath)), "restore target must not exist before the flow");
  const fileInput = page.getByLabel("Select a SQLite backup file");
  await fileInput.setInputFiles(downloadPath);
  const verify = page.getByRole("button", { name: "Verify selected backup" });
  const restore = page.getByRole("button", { name: "Restore to a new database file" });
  assert(await restore.isDisabled(), "restore must remain disabled until backup verification and explicit confirmation");
  const traceBeforeVerify = await (await fetch(`${bridgeBase}/__test/backup-trace`)).json();
  assert(traceBeforeVerify.requests.filter((item) => item.path.includes("verify-upload")).length === 0, "selecting a file must not upload it automatically");

  await verify.click();
  const verificationStatus = page.getByRole("status").filter({ hasText: "SQLite integrity check passed:" });
  await verificationStatus.waitFor();
  const verificationText = await verificationStatus.innerText();
  assert(verificationText.includes(backupSHA), "verified digest differs from downloaded file SHA-256");
  assert(verificationText.includes(backupSizeLabel), "verification byte count differs from downloaded file");
  assert(!fs.existsSync(path.join(dataDir, restorePath)), "verification must not create a restore destination");
  const destination = page.getByLabel("New database destination");
  await destination.fill(restorePath);
  assert(await restore.isDisabled(), "restore must remain disabled before explicit confirmation");
  const consent = page.locator(".session-management-backup-confirm input");
  await consent.check();
  assert(await restore.isEnabled(), "restore should enable only after verification and explicit confirmation");
  await restore.click();
  await page.getByRole("status").filter({ hasText: "A separate database was created:" }).waitFor();

  const restoredPath = path.join(dataDir, restorePath);
  assert(fs.existsSync(restoredPath), "restore destination was not created");
  const restoredBytes = fs.statSync(restoredPath).size;
  const restoredSHA = hashFile(restoredPath);
  assert(restoredBytes === backupBytes, `restored byte count ${restoredBytes} differs from backup ${backupBytes}`);
  assert(restoredSHA === backupSHA, "restored database bytes differ from the downloaded snapshot");
  const restoredStatus = await page.getByRole("status").filter({ hasText: "A separate database was created:" }).innerText();
  assert(restoredStatus.includes(backupSHA), "restore result digest differs from the file digest");
  assert(JSON.stringify(await api(apiBase, `/sessions/${encodeURIComponent(session.id)}/messages`)).includes(marker), "active DB sentinel changed after restore");
  assert((await api(apiBase, "/sessions")).items.length === initialSessionCount, "active DB session count changed after restore");

  const restoredServer = await launchServer("restored-server", binary, ports.restored, restoredPath);
  const restoredSessions = await api(restoredServer.base, "/sessions");
  assert(restoredSessions.items.some((item) => item.id === session.id && item.title === title), "restored DB did not open with the seeded session");
  const restoredMessages = await api(restoredServer.base, `/sessions/${encodeURIComponent(session.id)}/messages`);
  assert(JSON.stringify(restoredMessages).includes(marker), "restored DB did not preserve the sentinel message");

  const trace = await (await fetch(`${bridgeBase}/__test/backup-trace`)).json();
  const exportCalls = trace.requests.filter((item) => item.path === "/api/v1/backup/export");
  const verifyCalls = trace.requests.filter((item) => item.path === "/api/v1/backup/verify-upload");
  const restoreCalls = trace.requests.filter((item) => item.path.startsWith("/api/v1/restore?"));
  assert(exportCalls.length === 1 && exportCalls[0].method === "GET", `expected one export GET, got ${JSON.stringify(exportCalls)}`);
  assert(verifyCalls.length === 1 && verifyCalls[0].method === "POST", `expected one explicit verify POST, got ${JSON.stringify(verifyCalls)}`);
  assert(restoreCalls.length === 1 && restoreCalls[0].method === "POST" && restoreCalls[0].idempotencyKey, `expected one idempotent restore POST, got ${JSON.stringify(restoreCalls)}`);
  assert(pageErrors.length === 0, `browser page errors: ${pageErrors.join(" | ")}`);
  await page.screenshot({ path: path.join(evidenceDir, "backup-restore-complete.png"), fullPage: true });
  const summary = {
    result: "PASS",
    elapsedSeconds: Number(((Date.now() - startedAt) / 1000).toFixed(1)),
    evidenceDir,
    apiPid: source.child.pid,
    restoredApiPid: restoredServer.child.pid,
    sessionId: session.id,
    activeSessionCount: initialSessionCount,
    backupBytes,
    backupSHA,
    restoredBytes,
    restoredSHA,
    restoreDestination: restorePath,
    requestTrace: trace.requests,
    pageErrors,
  };
  fs.writeFileSync(path.join(evidenceDir, "summary.json"), JSON.stringify(summary, null, 2));
  log(`PASS backup export -> explicit verify -> confirmed separate restore; bytes=${backupBytes}, sha256=${backupSHA}, requests=${JSON.stringify(trace.requests)}`);
  log(`evidence=${evidenceDir}`);
  stopChild(restoredServer.child);
  stopChild(source.child);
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
