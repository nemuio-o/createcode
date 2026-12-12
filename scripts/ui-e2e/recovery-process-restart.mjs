import { spawn, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { performance } from "node:perf_hooks";
import { assertProfileEnv, isolatedGoEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const token = "isolated-recovery-ui-validation";
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const evidenceDir = fs.mkdtempSync(path.join(os.tmpdir(), "cc-recovery-restart-e2e-"));
const logsDir = path.join(evidenceDir, "logs");
const dataDir = path.join(evidenceDir, "synthetic-data");
fs.mkdirSync(logsDir);
fs.mkdirSync(dataDir);
const profileEnv = isolatedProfileEnv(evidenceDir);
const goEnv = isolatedGoEnv(evidenceDir);

if (!fs.existsSync(chrome)) throw new Error(`missing Chromium executable: ${chrome}`);
const { chromium } = createRequire(path.join(pwDir, "index.js"))("playwright-core");
const elapsedStart = performance.now();
const children = new Set();
let browser;
let page;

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

async function waitChild(child, label, timeoutMs = 10000) {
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
  const result = await waitChild(child, label, 15000);
  log(`${label} stopped pid=${child.pid} exit=${result.code} signal=${result.signal || "none"}`);
}

async function freePorts(count) {
  const reservations = [];
  try {
    for (let index = 0; index < count; index++) {
      const server = net.createServer();
      await new Promise((resolve, reject) => {
        server.once("error", reject);
        server.listen(0, "127.0.0.1", resolve);
      });
      reservations.push(server);
    }
    return reservations.map((server) => server.address().port);
  } finally {
    await Promise.all(reservations.map((server) => new Promise((resolve, reject) => server.close((error) => error ? reject(error) : resolve()))));
  }
}

async function waitFor(label, url, predicate, timeoutMs = 30000) {
  const deadline = Date.now() + timeoutMs;
  let last = "not attempted";
  while (Date.now() < deadline) {
    try {
      const response = await fetch(url, {
        headers: url.startsWith("http://127.0.0.1") ? { Authorization: `Bearer ${token}` } : {},
        signal: AbortSignal.timeout(1500),
      });
      const body = await response.text();
      last = `${response.status} ${body.slice(0, 160)}`;
      if (predicate(response, body)) return;
    } catch (error) {
      last = String(error);
    }
    await new Promise((resolve) => setTimeout(resolve, 200));
  }
  throw new Error(`${label} did not become ready: ${last}`);
}

async function api(baseURL, pathname, init = {}) {
  const response = await fetch(`${baseURL}/api/v1${pathname}`, {
    ...init,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(init.body ? { "Content-Type": "application/json" } : {}),
      ...(init.headers || {}),
    },
    signal: AbortSignal.timeout(10000),
  });
  const text = await response.text();
  let body = text;
  try { body = text ? JSON.parse(text) : null; } catch {}
  return { status: response.status, headers: response.headers, body };
}

async function bridgeRequest(port, pathname, init = {}) {
  const response = await fetch(`http://127.0.0.1:${port}${pathname}`, init);
  return { status: response.status, body: await response.json() };
}

async function waitForMarker(markerPath) {
  const deadline = Date.now() + 15000;
  let last = "";
  while (Date.now() < deadline) {
    try { last = fs.readFileSync(markerPath, "utf8"); } catch {}
    if ((last.match(/prompt-side-effect/g) || []).length === 1) return;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  throw new Error(`the first process did not write exactly one marker: ${JSON.stringify(last)}`);
}

function startRecoveryServer(name, options) {
  const readyPath = path.join(dataDir, `${name}.ready`);
  try { fs.unlinkSync(readyPath); } catch {}
  const child = startChild(name, path.join(dataDir, "createcode.test.exe"), ["-test.run=^TestOperationProcessRestartHelperProcess$"], {
    cwd: root,
    env: assertProfileEnv({
      ...process.env,
      ...profileEnv,
      CREATECODE_TEST_OPERATION_RESTART_HELPER: "1",
      CREATECODE_TEST_OPERATION_DB: path.join(dataDir, "recovery.db"),
      CREATECODE_TEST_OPERATION_WORKSPACES: path.join(dataDir, "workspaces"),
      CREATECODE_TEST_OPERATION_MARKER: path.join(dataDir, "side-effects.txt"),
      CREATECODE_TEST_OPERATION_READY: readyPath,
      CREATECODE_TEST_OPERATION_BLOCK_PROMPT: options.blockPrompt ? "1" : "0",
      CREATECODE_TEST_OPERATION_TOKEN: token,
      CREATECODE_TEST_OPERATION_ADDR: `127.0.0.1:${options.port}`,
    }),
  });
  return { child, readyPath };
}

async function waitForRuns(baseURL) {
  const deadline = Date.now() + 10000;
  while (Date.now() < deadline) {
    const result = await api(baseURL, "/runs?limit=200");
    if (result.status === 200 && Array.isArray(result.body?.items)) return result.body.items;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error("could not read the current Run ledger");
}

let processA;
let processB;
let bridge;
let vite;
let summary = { result: "running", evidenceDir, startedAt: new Date().toISOString() };
try {
  log(`evidence=${evidenceDir}`);
  const compile = spawnSync("go", ["test", "-c", "-o", path.join(dataDir, "createcode.test.exe"), "./cmd/createcode"], {
    cwd: root,
    encoding: "utf8",
    windowsHide: true,
    timeout: 180000,
    maxBuffer: 40 * 1024 * 1024,
    env: { ...process.env, ...goEnv },
  });
  fs.writeFileSync(path.join(logsDir, "compile.log"), `${compile.stdout || ""}${compile.stderr || ""}`);
  if (compile.error) throw new Error(`test binary compilation failed: ${compile.error.message}`);
  if (compile.status !== 0) throw new Error(`test binary compilation exited ${compile.status}; see compile.log`);
  log("compiled isolated Go helper test binary");

  const [apiPort, bridgePort, vitePort] = await freePorts(3);
  const baseURL = `http://127.0.0.1:${apiPort}`;
  const markerPath = path.join(dataDir, "side-effects.txt");
  const dbPath = path.join(dataDir, "recovery.db");

  processA = startRecoveryServer("process-a", { blockPrompt: true, port: apiPort });
  const readyA = await waitFor("process A version API", `${baseURL}/api/v1/version`, (response) => response.ok, 30000);
  log(`process A ready pid=${processA.child.pid} base=${baseURL}`);
  const create = await api(baseURL, "/sessions", {
    method: "POST",
    headers: { "Idempotency-Key": "recovery-process-restart-session-v1" },
    body: JSON.stringify({ title: "Synthetic process restart recovery", model: "local-fake", workspaceType: "temporary" }),
  });
  if (create.status !== 201 || !create.body?.id || !create.body?.cwd) {
    throw new Error(`synthetic session create failed: HTTP ${create.status} ${JSON.stringify(create.body)}`);
  }
  const session = create.body;
  const prompt = await api(baseURL, "/prompt", {
    method: "POST",
    headers: { "Idempotency-Key": "recovery-process-restart-prompt-v1" },
    body: JSON.stringify({ sessionID: session.id, cwd: session.cwd, prompt: "Run one local fake side effect before process restart.", mode: "ask", async: true }),
  });
  if (prompt.status !== 202 || !prompt.body?.runID) throw new Error(`synthetic async prompt failed: HTTP ${prompt.status} ${JSON.stringify(prompt.body)}`);
  const runID = prompt.body.runID;
  log(`synthetic session=${session.id} run=${runID} async admission=202`);
  await waitForMarker(markerPath);
  const markerBeforeKill = fs.readFileSync(markerPath, "utf8");
  await stopChild(processA.child, "process A");
  processA = null;
  if ((markerBeforeKill.match(/prompt-side-effect/g) || []).length !== 1) throw new Error("process A marker count was not exactly one before kill");
  log(`process A hard-killed after one side effect; markerCount=1`);

  processB = startRecoveryServer("process-b", { blockPrompt: false, port: apiPort });
  await waitFor("process B recovery API", `${baseURL}/api/v1/recovery`, async (response, body) => response.ok && (() => { try { return Array.isArray(JSON.parse(body).items); } catch { return false; } })(), 30000);
  const recovered = await api(baseURL, "/recovery");
  const recoveredItem = recovered.body?.items?.find((item) => item.RunID === runID);
  if (recovered.status !== 200 || !recoveredItem || recoveredItem.SessionID !== session.id || recoveredItem.Status !== "interrupted_unknown") {
    throw new Error(`process B recovery mismatch: ${JSON.stringify(recovered.body)}`);
  }
  const pidA = Number(fs.readFileSync(path.join(logsDir, "scenario.log"), "utf8").match(/process A ready pid=(\d+)/)?.[1]);
  if (!pidA || pidA === processB.child.pid) throw new Error(`process restart did not use two distinct processes: pidA=${pidA} pidB=${processB.child.pid}`);
  if ((fs.readFileSync(markerPath, "utf8").match(/prompt-side-effect/g) || []).length !== 1) throw new Error("side-effect marker changed during process B recovery");
  const runsBeforeUI = await waitForRuns(baseURL);
  if (runsBeforeUI.length !== 1 || runsBeforeUI[0].ID !== runID) throw new Error(`unexpected Run ledger after process restart: ${JSON.stringify(runsBeforeUI)}`);
  log(`process B recovered run=${runID} status=${recoveredItem.Status}; markerCount=1; runCount=${runsBeforeUI.length}`);

  bridge = startChild("bridge", process.execPath, [path.join(root, "scripts", "ui-e2e", "bridge-stub.mjs")], {
    cwd: evidenceDir,
    env: { ...process.env, ...profileEnv, CC_BASE_URL: baseURL, CC_TOKEN: token, CC_BRIDGE_PORT: String(bridgePort) },
  });
  const viteCommand = process.env.ComSpec || "C:\\Windows\\System32\\cmd.exe";
  vite = startChild("vite", viteCommand, ["/d", "/s", "/c", `npm run dev -- --host 127.0.0.1 --port ${vitePort}`], {
    cwd: frontend,
    env: { ...process.env, ...profileEnv, CC_VITE_PORT: String(vitePort), CC_BRIDGE_PORT: String(bridgePort) },
  });
  await waitFor("bridge", `http://127.0.0.1:${bridgePort}/desktop-api/connection`, (response) => response.ok);
  await waitFor("Vite", `http://127.0.0.1:${vitePort}`, (response) => response.ok);
  await waitFor("session list", `${baseURL}/api/v1/sessions?limit=200`, (response) => response.ok);

  browser = await chromium.launch({ executablePath: chrome, headless: true, args: ["--no-sandbox", "--disable-gpu"] });
  page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  const pageErrors = [];
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  await page.goto(`http://127.0.0.1:${vitePort}`, { waitUntil: "domcontentloaded" });
  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 20000 });
  const panel = page.locator(".home-recovery-panel");
  await panel.waitFor({ timeout: 20000 });
  await panel.getByText(`Run ${runID}`, { exact: true }).waitFor({ timeout: 10000 });
  await panel.getByText("No tool operations were recorded.", { exact: true }).waitFor({ timeout: 10000 });
  const beforeReviewText = await panel.innerText();
  if (beforeReviewText.includes("Run one local fake side effect") || beforeReviewText.includes("unknown tool intent")) {
    throw new Error("the saved prompt or detail appeared before explicit review");
  }
  await page.screenshot({ path: path.join(evidenceDir, "01-recovery-before-review.png"), fullPage: true });
  log("RecoveryPanel displayed the real process-B unknown Run without exposing saved prompt details");

  await panel.getByRole("button", { name: "Review details", exact: true }).click();
  await panel.getByText(/Original request: Run one local fake side effect before process restart\./).waitFor({ timeout: 10000 });
  await panel.getByText(/Tool operations: 0 · outcomes still pending: 0/).waitFor({ timeout: 10000 });
  await page.screenshot({ path: path.join(evidenceDir, "02-recovery-reviewed.png"), fullPage: true });
  log("Review details loaded the original request through the real process-B API");

  await panel.getByRole("button", { name: "Open session", exact: true }).click();
  const openedSessionHeading = page.locator("main h1");
  await openedSessionHeading.waitFor({ timeout: 15000 });
  if (!(await openedSessionHeading.innerText()).startsWith("Synthetic process restart recovery")) {
    throw new Error(`Open session selected an unexpected view: ${await openedSessionHeading.innerText()}`);
  }
  await page.screenshot({ path: path.join(evidenceDir, "03-open-session.png"), fullPage: true });
  const trace = await bridgeRequest(bridgePort, "/__test/recovery-trace");
  const recoveryRequests = trace.body?.requests || [];
  const runDetailPath = `/api/v1/runs/${runID}/detail`;
  if (!recoveryRequests.some((request) => request.path === "/api/v1/recovery" && request.method === "GET")
    || !recoveryRequests.some((request) => request.path === runDetailPath && request.method === "GET")
    || recoveryRequests.some((request) => request.method !== "GET")) {
    throw new Error(`RecoveryPanel made a non-GET recovery request or missed the expected reads: ${JSON.stringify(recoveryRequests)}`);
  }

  const runsAfterUI = await waitForRuns(baseURL);
  const markerAfterUI = fs.readFileSync(markerPath, "utf8");
  const recoveryAfterUI = await api(baseURL, "/recovery");
  if (runsAfterUI.length !== runsBeforeUI.length || runsAfterUI[0]?.ID !== runID) throw new Error(`Run count changed while reviewing recovery: before=${runsBeforeUI.length} after=${runsAfterUI.length}`);
  if ((markerAfterUI.match(/prompt-side-effect/g) || []).length !== 1) throw new Error(`side-effect count changed while reviewing recovery: ${JSON.stringify(markerAfterUI)}`);
  if (recoveryAfterUI.status !== 200 || recoveryAfterUI.body?.items?.length !== 1 || recoveryAfterUI.body.items[0].RunID !== runID) {
    throw new Error(`recovery state changed while reviewing it: ${JSON.stringify(recoveryAfterUI.body)}`);
  }
  if (pageErrors.length) throw new Error(`browser page errors: ${pageErrors.join(" | ")}`);
  summary = {
    result: "PASS",
    evidenceDir,
    startedAt: summary.startedAt,
    completedAt: new Date().toISOString(),
    elapsedSeconds: Math.round((performance.now() - elapsedStart) / 100) / 10,
    processA: { pid: pidA, killedAfterSideEffect: true },
    processB: { pid: processB.child.pid, baseURL },
    database: path.basename(dbPath),
    sessionID: session.id,
    runID,
    runStatus: recoveredItem.Status,
    markerCountBeforeKill: 1,
    markerCountAfterUI: 1,
    runCountBeforeUI: runsBeforeUI.length,
    runCountAfterUI: runsAfterUI.length,
    recoveryTrace: recoveryRequests,
    appWasConnected: true,
    promptHiddenUntilReview: true,
    openSessionSelected: true,
    pageErrors,
    apiPort,
  };
  log(`PASS run=${runID} session=${session.id} pidA=${summary.processA.pid} pidB=${summary.processB.pid} elapsed=${summary.elapsedSeconds}s`);
} catch (error) {
  summary = { ...summary, result: "FAIL", error: String(error?.stack || error), completedAt: new Date().toISOString() };
  if (page) {
    try { await page.screenshot({ path: path.join(evidenceDir, "failure.png"), fullPage: true }); } catch {}
  }
  log(`FAIL ${error?.stack || error}`);
  throw error;
} finally {
  summary.elapsedSeconds ??= Math.round((performance.now() - elapsedStart) / 100) / 10;
  fs.writeFileSync(path.join(evidenceDir, "summary.json"), `${JSON.stringify(summary, null, 2)}\n`);
  if (browser) await browser.close().catch(() => {});
  for (const [name, child] of [["Vite", vite], ["bridge", bridge], ["process B", processB?.child], ["process A", processA?.child]]) {
    if (!child) continue;
    try { await stopChild(child, name); } catch (error) { log(`cleanup failure ${name}: ${error.message}`); }
    children.delete(child);
  }
  log(`evidence retained at ${evidenceDir}`);
}
