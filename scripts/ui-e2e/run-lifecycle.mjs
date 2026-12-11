import { spawn, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { isolatedGoEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const apiPort = Number(process.env.CC_HTTP_PORT || 18092);
const bridgePort = Number(process.env.CC_BRIDGE_PORT || 19155);
const vitePort = Number(process.env.CC_VITE_PORT || 15180);
const token = "local-ui-validation-only";
const recoveryRunID = "synthetic-interrupted-unknown";
const smokeDuration = process.env.CREATECODE_UI_SMOKE_DURATION || "10m";
const goTestTimeout = process.env.CREATECODE_UI_SMOKE_GO_TIMEOUT || "11m";
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "cc-run-ui-e2e-"));
const profileEnv = isolatedProfileEnv(workspace);
const goTestEnv = isolatedGoEnv(workspace);
const logDir = path.join(workspace, "logs");
const children = [];
let stopChildrenPromise;
fs.mkdirSync(logDir);

if (!fs.existsSync(chrome)) throw new Error(`missing Chromium: ${chrome}`);
const { chromium } = createRequire(path.join(pwDir, "index.js"))("playwright-core");

function start(name, command, args, options) {
  const out = fs.openSync(path.join(logDir, `${name}.out.log`), "a");
  const err = fs.openSync(path.join(logDir, `${name}.err.log`), "a");
  const child = spawn(command, args, { ...options, stdio: ["ignore", out, err], windowsHide: true });
  child.finished = new Promise((resolve) => {
    child.once("error", (error) => resolve({ error }));
    child.once("close", (code, signal) => resolve({ code, signal }));
  });
  children.push(child);
  return child;
}

async function waitForChild(child, label, timeoutMs = 30000) {
  let timer;
  const result = await Promise.race([
    child.finished,
    new Promise((resolve) => {
      timer = setTimeout(() => resolve({ timeout: true }), timeoutMs);
    }),
  ]);
  clearTimeout(timer);
  if (result.timeout) throw new Error(`${label} did not exit within ${timeoutMs}ms`);
  if (result.error) throw new Error(`${label} failed to start: ${result.error.message}`, { cause: result.error });
  return result;
}

async function waitFor(label, url, predicate, timeoutMs = 60000) {
  const deadline = Date.now() + timeoutMs;
  let last = "not attempted";
  while (Date.now() < deadline) {
    assertNotShuttingDown();
    try {
      const response = await fetch(url, {
        headers: url.startsWith(`http://127.0.0.1:${apiPort}/`) ? { Authorization: `Bearer ${token}` } : {},
        signal: AbortSignal.timeout(2000),
      });
      const body = await response.text();
      last = `${response.status} ${body.slice(0, 160)}`;
      if (predicate(response, body)) return;
    } catch (error) {
      last = String(error);
    }
    await new Promise((resolve) => setTimeout(resolve, 300));
  }
  throw new Error(`${label} did not become ready: ${last}`);
}

async function api(pathname, init = {}) {
  const response = await fetch(`http://127.0.0.1:${apiPort}/api/v1${pathname}`, {
    ...init,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(init.body ? { "Content-Type": "application/json" } : {}),
      ...(init.headers || {}),
    },
  });
  return { status: response.status, body: await response.json() };
}

async function smoke(pathname, init = {}) {
  const response = await fetch(`http://127.0.0.1:${apiPort}${pathname}`, {
    ...init,
    headers: { Authorization: `Bearer ${token}`, ...(init.headers || {}) },
  });
  const text = await response.text();
  let body = text;
  try { body = text ? JSON.parse(text) : null; } catch {}
  return { status: response.status, body };
}

async function bridgeTest(pathname, init = {}) {
  const response = await fetch(`http://127.0.0.1:${bridgePort}${pathname}`, init);
  return { status: response.status, body: await response.json() };
}

async function waitUntil(predicate, label, timeoutMs = 10000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    assertNotShuttingDown();
    if (await predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  throw new Error(`${label} timed out`);
}

function stopChildren() {
  if (!stopChildrenPromise) {
    stopChildrenPromise = (async () => {
      for (const child of children) {
        if (child.pid && child.exitCode === null && child.signalCode === null) {
          spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
        }
      }
      await Promise.all(children.map((child) => waitForChild(child, `child process ${child.pid}`, 10000)));
    })();
  }
  return stopChildrenPromise;
}

const test = start("go-test", "go", ["test", "./internal/server", "-run", "^TestDesktopBrowserHarness$", "-v", "-timeout", goTestTimeout, "-count=1"], {
  cwd: root,
  env: {
    ...process.env,
    ...goTestEnv,
    CREATECODE_UI_SMOKE: "1",
    CREATECODE_UI_SMOKE_ADDR: `127.0.0.1:${apiPort}`,
    CREATECODE_UI_SMOKE_DELAY: "45s",
    CREATECODE_UI_SMOKE_DURATION: smokeDuration,
  },
});
start("bridge", process.execPath, [path.join(import.meta.dirname, "bridge-stub.mjs")], {
  cwd: workspace,
  env: { ...process.env, ...profileEnv, CC_BASE_URL: `http://127.0.0.1:${apiPort}`, CC_TOKEN: token, CC_BRIDGE_PORT: String(bridgePort) },
});
start("vite", process.env.ComSpec || "C:\\Windows\\System32\\cmd.exe", ["/c", "npm", "run", "dev"], {
  cwd: frontend,
  env: { ...process.env, ...profileEnv, CC_VITE_PORT: String(vitePort), CC_BRIDGE_PORT: String(bridgePort) },
});

let browser;
let failure;
let shutdownSignal;
function assertNotShuttingDown() {
  if (shutdownSignal) throw new Error(`received ${shutdownSignal}`);
}
function handleShutdownSignal(signal) {
  if (shutdownSignal) return;
  shutdownSignal = signal;
  failure ||= new Error(`received ${signal}`);
  if (browser) void browser.close().catch(() => {});
  void stopChildren().catch((error) => {
    console.error(`Cleanup after ${signal} failed: ${error.message}`);
    failure ||= error;
  });
}
process.on("SIGINT", () => handleShutdownSignal("SIGINT"));
process.on("SIGTERM", () => handleShutdownSignal("SIGTERM"));
let completionAttempted = false;
let testWaitAttempted = false;
const pageErrors = [];
try {
  await waitFor("smoke API", `http://127.0.0.1:${apiPort}/api/v1/version`, (response) => response.ok);
  await waitFor("bridge", `http://127.0.0.1:${bridgePort}/desktop-api/connection`, (response) => response.ok);
  await waitFor("Vite", `http://127.0.0.1:${vitePort}`, (response) => response.ok);

  const sessionPage = await api("/sessions?limit=200");
  const session = sessionPage.body.items?.find((item) => item.title === "Production Build approval acceptance");
  if (!session?.id || !session.cwd) throw new Error("production Build session was not present in the smoke workspace");
  const sessionTitle = session.title;
  const recoveryFixture = await bridgeTest("/__test/set-recovery-fixture", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ sessionID: session.id }),
  });
  if (recoveryFixture.status !== 200 || !recoveryFixture.body?.configured) throw new Error("could not configure the synthetic RecoveryPanel fixture");

  browser = await chromium.launch({ executablePath: chrome, headless: true, args: ["--no-sandbox", "--disable-gpu"] });
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  await page.addInitScript(() => {
    window.__ccSseEvents = [];
    const add = EventSource.prototype.addEventListener;
    EventSource.prototype.addEventListener = function (type, listener, options) {
      const wrapped = function (event) {
        window.__ccSseEvents.push({ type: String(type), id: event.lastEventId || "" });
        if (typeof listener === "function") return listener.call(this, event);
        if (listener && typeof listener.handleEvent === "function") return listener.handleEvent(event);
      };
      return add.call(this, type, wrapped, options);
    };
  });
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  await page.goto(`http://127.0.0.1:${vitePort}`, { waitUntil: "domcontentloaded" });
  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });
  await page.locator(".home-recovery-panel").waitFor({ timeout: 15000 });
  await page.getByText("Recorded tools: bash", { exact: true }).waitFor({ timeout: 10000 });
  if (await page.getByText(/Synthetic local recovery request/).count()) {
    throw new Error("saved recovery details were exposed before the user requested them");
  }
  await page.getByRole("button", { name: "Review details", exact: true }).click();
  await page.getByText(/Synthetic local recovery request/).waitFor({ timeout: 10000 });
  await page.getByText(/synthetic response loss/).waitFor({ timeout: 10000 });
  await page.getByRole("button", { name: "Open session", exact: true }).click();
  await page.waitForFunction((title) => [...document.querySelectorAll("[role='tab'][data-tab-id]")].some((tab) => tab.title === title && tab.getAttribute("aria-selected") === "true"), sessionTitle);
  const recoveryTrace = await bridgeTest("/__test/recovery-trace");
  const recoveryRequests = recoveryTrace.body?.requests || [];
  if (!recoveryRequests.some((request) => request.path === "/api/v1/recovery" && request.method === "GET")
    || !recoveryRequests.some((request) => request.path === `/api/v1/runs/${recoveryRunID}/detail` && request.method === "GET")
    || recoveryRequests.some((request) => request.method !== "GET")) {
    throw new Error(`RecoveryPanel must only read the recovery list and saved details: ${JSON.stringify(recoveryRequests)}`);
  }
  await page.getByText(sessionTitle, { exact: true }).first().click();
  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });
  await waitUntil(async () => {
    const state = await bridgeTest("/__test/event-status");
    return state.body.streams?.some((stream) => stream.session === session.id && stream.upstream);
  }, "bridge did not establish the real session SSE stream");
  const submitted = await api("/prompt", {
    method: "POST",
    headers: { "Idempotency-Key": "sse-gap-browser-e2e" },
    body: JSON.stringify({ sessionID: session.id, cwd: session.cwd, prompt: "Wait for the local test controller to cancel this synthetic run after SSE recovery.", mode: "build", async: true }),
  });
  if (submitted.status !== 202 || !submitted.body.runID) throw new Error(`synthetic Run admission failed: ${submitted.status}`);

  let run = { ID: submitted.body.runID };
  await waitUntil(async () => {
    const state = await api(`/runs/${encodeURIComponent(run.ID)}`);
    return state.body.metadata?.status === "running";
  }, "server Run did not enter running state");

  let acceptedEvent;
  await waitUntil(async () => {
    const history = await api(`/events/history?session=${encodeURIComponent(session.id)}&since=0&limit=100`);
    acceptedEvent = history.body.items?.find((event) => event.type === "prompt" && JSON.parse(event.payload).status === "accepted");
    return !!acceptedEvent;
  }, "server did not persist the accepted prompt event during SSE outage");
  await page.getByText("Show execution records", { exact: true }).click();
  await page.locator(`.activity-row[data-event-id="${acceptedEvent.id}"]`).waitFor({ timeout: 15000 });
  const acceptedRows = await page.locator(`.activity-row[data-event-id="${acceptedEvent.id}"]`).count();
  if (acceptedRows !== 1) throw new Error(`expected one live accepted event, got ${acceptedRows}`);
  await waitUntil(async () => page.evaluate((id) =>
    window.__ccSseEvents.some((event) => event.type === "prompt" && event.id === id),
  String(acceptedEvent.id)), "accepted prompt event was not observed on the browser SSE stream");
  const lastDeliveredEventId = await page.evaluate(() => window.__ccSseEvents.at(-1)?.id || "");
  if (!lastDeliveredEventId) throw new Error("browser SSE stream has no delivered event ID to resume from");

  const runningShot = process.env.CC_RUN_RUNNING_SHOT || path.join(workspace, "run-running.png");
  await page.screenshot({ path: runningShot, fullPage: true });

  const pausedHistory = await bridgeTest("/__test/pause-history", { method: "POST" });
  if (!pausedHistory.body.paused) throw new Error("could not pause event-history proxy");
  const interrupted = await bridgeTest(`/__test/interrupt-events?session=${encodeURIComponent(session.id)}`, { method: "POST" });
  if (!interrupted.body.paused || interrupted.body.dropped < 1) throw new Error(`could not interrupt the active SSE stream: ${JSON.stringify(interrupted.body)}`);

  const cancellation = await api("/cancel", {
    method: "POST",
    body: JSON.stringify({ session: session.id }),
  });
  if (cancellation.status !== 200 && cancellation.status !== 202) throw new Error(`session cancellation failed: ${cancellation.status}`);
  let cancelEvent;
  await waitUntil(async () => {
    const history = await api(`/events/history?session=${encodeURIComponent(session.id)}&since=0&limit=100`);
    cancelEvent = history.body.items?.find((event) => event.type === "cancel");
    const state = await api(`/runs/${encodeURIComponent(run.ID)}`);
    return !!cancelEvent && state.body.metadata?.status === "cancelled";
  }, "server did not record the session cancellation event while SSE was down");

  await waitUntil(async () => {
    const state = await bridgeTest("/__test/event-status");
    return state.body.paused && state.body.streams?.some((stream) => stream.session === session.id && !stream.upstream && stream.lastEventID === lastDeliveredEventId);
  }, "browser did not retry into the paused SSE proxy", 30000);
  if (await page.locator(`.activity-row[data-event-id="${cancelEvent.id}"]`).count()) {
    throw new Error("cancel event became visible before the interrupted SSE stream resumed");
  }
  const resumed = await bridgeTest("/__test/resume-events", { method: "POST" });
  if (resumed.body.paused) throw new Error("SSE proxy remained paused");
  await page.locator(`.activity-row[data-event-id="${cancelEvent.id}"]`).waitFor({ timeout: 15000 });
  const replayedRows = await page.locator(`.activity-row[data-event-id="${cancelEvent.id}"]`).count();
  if (replayedRows !== 1) throw new Error(`expected exactly one recovered cancel event row, got ${replayedRows}`);
  await bridgeTest("/__test/resume-history", { method: "POST" });

  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });
  await page.locator(".run-state").getByText("Cancelled", { exact: true }).waitFor({ timeout: 15000 });
  const cancelledShot = process.env.CC_RUN_CANCELLED_SHOT || path.join(workspace, "run-cancelled.png");
  await page.screenshot({ path: cancelledShot, fullPage: true });

  // Start another Run through the UI and verify navigation does not stop it.
  const prompt = page.getByRole("textbox", { name: "Message", exact: true });
  await prompt.fill("Wait for the local test controller to verify navigation safety.");
  await page.getByLabel("Send message").click();
  let navigationRun;
  await waitUntil(async () => {
    const logs = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=10`);
    navigationRun = logs.body.runs?.find((item) => item.Status === "running");
    return !!navigationRun;
  }, "UI did not start the navigation safety Run");

  // Closing a session tab or the workspace pane is navigation only. The server
  // Run and its process must remain active until the explicit Stop action.
  await page.getByRole("button", { name: "Hide workspace" }).click();
  let state = await api(`/runs/${encodeURIComponent(navigationRun.ID)}`);
  if (state.body.metadata?.status !== "running") throw new Error("hiding the workspace cancelled the active Run");
  await page.getByRole("button", { name: "Show workspace" }).click();
  await page.getByRole("button", { name: `Close ${sessionTitle} tab` }).click();
  await page.getByText(sessionTitle, { exact: true }).first().waitFor({ state: "visible", timeout: 10000 });
  state = await api(`/runs/${encodeURIComponent(navigationRun.ID)}`);
  if (state.body.metadata?.status !== "running") throw new Error("closing the session tab cancelled the active Run");
  await page.getByText(sessionTitle, { exact: true }).first().click();
  await page.locator(".run-state").getByText("Running", { exact: true }).waitFor({ timeout: 15000 });

  await page.getByRole("button", { name: "Stop current run" }).click();
  await waitUntil(async () => {
    const state = await api(`/runs/${encodeURIComponent(navigationRun.ID)}`);
    return state.body.metadata?.status === "cancelled";
  }, "server Run did not become cancelled");
  await page.locator(".run-state").getByText("Cancelled", { exact: true }).waitFor({ timeout: 15000 });

  await page.reload({ waitUntil: "domcontentloaded" });
  await page.getByText(sessionTitle, { exact: true }).first().click();
  await page.locator(".run-state").getByText("Cancelled", { exact: true }).waitFor({ timeout: 15000 });
  const logs = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=10`);
  if (logs.body.runs?.length !== 2 || logs.body.runs.some((item) => item.Status !== "cancelled")) {
    throw new Error(`expected two durable cancelled Runs, got ${JSON.stringify(logs.body.runs)}`);
  }

  // Exercise the real Build handler, approval backend, and ApprovalDock rather
  // than seeding a pending approval through the test-only fixture endpoint.
  const productionRunner = await smoke("/__smoke/use-production-runner", { method: "POST" });
  if (productionRunner.status !== 200 || productionRunner.body?.runner !== "production core with loopback fake provider") {
    throw new Error(`could not select the production runner: ${productionRunner.status}`);
  }
  await page.getByText(sessionTitle, { exact: true }).first().click();
  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });
  await page.getByLabel("Execution mode").selectOption("build");
  await waitUntil(async () => {
    const state = await bridgeTest("/__test/event-status");
    return state.body.streams?.some((stream) => stream.session === session.id && stream.upstream);
  }, "bridge did not establish the production approval session SSE stream");

  const completedRunIDs = new Set();
  async function sendProductionApprovalPrompt(kind, decision, expectedStatus, markerName, expectedProviderRequests) {
    const runPage = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
    const priorRunIDs = new Set((runPage.body.runs || []).map((item) => item.ID));
    const prompt = page.getByRole("textbox", { name: "Message", exact: true });
    await prompt.fill(`[production approval ${kind}] Exercise the local shell approval flow.`);
    await page.getByLabel("Send message").click();
    const decisionButton = page.getByRole("button", { name: decision, exact: true });
    await decisionButton.waitFor({ timeout: 20000 });
    const pending = await api("/approvals?status=pending&limit=100");
    const approval = pending.body.items?.find((item) => item.session === session.id && item.args?.includes(markerName));
    if (!approval?.id) throw new Error(`production ${kind} approval was not persisted for the expected marker`);

    const argsPanel = page.getByLabel("Requested arguments", { exact: true });
    await argsPanel.waitFor({ state: "visible", timeout: 10000 });
    let formattedArgs;
    try { formattedArgs = JSON.stringify(JSON.parse(approval.args), null, 2); } catch { formattedArgs = approval.args; }
    if (await argsPanel.textContent() !== formattedArgs) {
      throw new Error(`production ${kind} approval arguments were not rendered in a reviewable form`);
    }
    await page.screenshot({ path: path.join(workspace, `approval-${kind}.png`), fullPage: true });

    await decisionButton.click();
    let run;
    await waitUntil(async () => {
      const latest = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
      run = latest.body.runs?.find((item) => !priorRunIDs.has(item.ID));
      if (!run || run.Status !== "completed") return false;
      const decided = await api(`/approvals?status=${expectedStatus}&limit=100`);
      return decided.body.items?.some((item) => item.id === approval.id && item.status === expectedStatus);
    }, `production ${kind} approval did not reach terminal state`);
    if (!run?.ID) throw new Error(`production ${kind} Run ID was not recorded`);
    completedRunIDs.add(run.ID);

    const provider = await smoke("/__smoke/production-approval-provider");
    if (provider.status !== 200 || provider.body?.requests !== expectedProviderRequests) {
      throw new Error(`production ${kind} provider request count = ${provider.body?.requests}, want ${expectedProviderRequests}`);
    }
    return approval;
  }

  const allowMarker = "production-approval-allow-marker.txt";
  const allowApproval = await sendProductionApprovalPrompt("allow", "Allow once", "approved", allowMarker, 2);
  await page.getByText("The local approval decision was applied.", { exact: true }).waitFor({ state: "visible", timeout: 15000 });
  await page.locator(".run-state").getByText("Completed", { exact: true }).waitFor({ timeout: 15000 });
  const allowContents = fs.readFileSync(path.join(session.cwd, allowMarker), "utf8").trim().split(/\r?\n/).filter(Boolean);
  if (allowContents.length !== 1 || allowContents[0] !== "approved") {
    throw new Error(`Allow once expected exactly one approved side effect, got ${JSON.stringify(allowContents)}`);
  }

  const diffTab = page.locator('.workspace-tabs [role="tab"][data-panel-tab-id="Diff:*"]');
  await diffTab.waitFor({ state: "visible", timeout: 15000 });
  await diffTab.click();
  await page.getByRole("heading", { name: "Working changes", exact: true }).waitFor({ timeout: 15000 });
  const allowPreview = page.getByRole("region", { name: `Untracked file ${allowMarker}`, exact: true });
  await allowPreview.waitFor({ timeout: 15000 });
  await waitUntil(async () => allowPreview.locator("pre.git-output").evaluate((node) =>
    node.textContent?.trim() === "approved" || false,
  ), `approved Build marker was not visible in the diff preview at ${path.join(session.cwd, allowMarker)}`);

  const denyMarker = "production-approval-deny-marker.txt";
  const denyApproval = await sendProductionApprovalPrompt("deny", "Deny", "denied", denyMarker, 4);
  if (fs.existsSync(path.join(session.cwd, denyMarker))) {
    throw new Error("production deny created the denied side-effect marker");
  }
  if (!completedRunIDs.has(allowApproval.run_id) || !completedRunIDs.has(denyApproval.run_id)) {
    throw new Error("production approval decisions were not linked to both completed Runs");
  }

  // Drop one accepted prompt response at the browser bridge boundary, then
  // prove the retained draft can be reconciled by an explicit same-key retry.
  const runsBeforeDroppedPrompt = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=10`);
  const runIDsBeforeDroppedPrompt = new Set((runsBeforeDroppedPrompt.body.runs || []).map((item) => item.ID));
  const providerBeforeDroppedPrompt = await smoke("/__smoke/production-approval-provider");
  if (providerBeforeDroppedPrompt.status !== 200 || providerBeforeDroppedPrompt.body?.requests !== 4) {
    throw new Error(`provider request count before response-loss check = ${providerBeforeDroppedPrompt.body?.requests}, want 4`);
  }
  const droppedPromptText = "Response loss UI check: do not submit this twice.";
  let matchingPromptRequests = 0;
  let acceptedPromptStatus = 0;
  const dropAcceptedPromptResponse = async (route) => {
    const request = route.request().postDataJSON();
    if (request?.path === "/api/v1/prompt" && JSON.parse(request.body).prompt === droppedPromptText) {
      matchingPromptRequests++;
      if (matchingPromptRequests === 1) {
        const upstream = await route.fetch();
        const envelope = await upstream.json();
        acceptedPromptStatus = envelope.status;
        await route.abort("failed");
        return;
      }
    }
    await route.continue();
  };
  await page.route("**/desktop-api/request", dropAcceptedPromptResponse);
  const responseLossComposer = page.getByRole("textbox", { name: "Message", exact: true });
  await responseLossComposer.fill(droppedPromptText);
  await page.getByLabel("Send message").click();
  await page.getByRole("alert").filter({ hasText: /Send failed; your draft is retained/i }).waitFor({ timeout: 15000 });
  await page.unroute("**/desktop-api/request", dropAcceptedPromptResponse);
  if (acceptedPromptStatus !== 202 || matchingPromptRequests !== 1) {
    throw new Error(`response-loss bridge observed upstream status ${acceptedPromptStatus} across ${matchingPromptRequests} matching prompt requests`);
  }
  let responseLossRun;
  await waitUntil(async () => {
    const latest = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=10`);
    const newRuns = (latest.body.runs || []).filter((item) => !runIDsBeforeDroppedPrompt.has(item.ID));
    if (newRuns.length > 1) throw new Error(`response-loss prompt created ${newRuns.length} Runs before user retry`);
    responseLossRun = newRuns[0];
    return responseLossRun?.Status === "completed";
  }, "accepted response-loss Run did not complete", 20000);
  const expectedProviderRequestsAfterDroppedPrompt = providerBeforeDroppedPrompt.body.requests + 1;
  await new Promise((resolve) => setTimeout(resolve, 1000));
  const providerBeforeManualRetry = await smoke("/__smoke/production-approval-provider");
  if (matchingPromptRequests !== 1 || providerBeforeManualRetry.body?.requests !== expectedProviderRequestsAfterDroppedPrompt) {
    throw new Error("the browser retried the accepted prompt automatically after its response was dropped");
  }
  if ((await responseLossComposer.inputValue()) !== droppedPromptText) {
    throw new Error("the browser did not retain the exact prompt draft after its accepted response was dropped");
  }
  await page.getByLabel("Send message").click();
  await waitUntil(async () => (await responseLossComposer.inputValue()) === "", "explicit idempotent retry did not clear the accepted prompt draft");
  const runsAfterManualRetry = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=10`);
  const responseLossRuns = (runsAfterManualRetry.body.runs || []).filter((item) => !runIDsBeforeDroppedPrompt.has(item.ID));
  if (responseLossRuns.length !== 1 || responseLossRuns[0].ID !== responseLossRun.ID) {
    throw new Error(`manual response-loss retry resulted in ${responseLossRuns.length} Runs instead of the original single Run`);
  }
  const providerAfterManualRetry = await smoke("/__smoke/production-approval-provider");
  if (providerAfterManualRetry.body?.requests !== expectedProviderRequestsAfterDroppedPrompt) {
    throw new Error(`manual idempotent retry changed provider request count to ${providerAfterManualRetry.body?.requests}`);
  }

  // Cancel a production Build while its shell approval is still pending. The
  // run must become terminal without deciding the approval or causing a write.
  const cancelMarker = "production-approval-cancel-marker.txt";
  const runsBeforeApprovalCancel = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
  const runIDsBeforeApprovalCancel = new Set((runsBeforeApprovalCancel.body.runs || []).map((item) => item.ID));
  const providerBeforeApprovalCancel = await smoke("/__smoke/production-approval-provider");
  await page.getByRole("textbox", { name: "Message", exact: true }).fill("[production approval cancel] Cancel while the tool approval is pending.");
  await page.getByLabel("Send message").click();
  await page.getByRole("button", { name: "Allow once", exact: true }).waitFor({ timeout: 20000 });
  const cancelPending = await api("/approvals?status=pending&limit=100");
  const cancelApproval = cancelPending.body.items?.find((item) => item.session === session.id && item.args?.includes(cancelMarker));
  if (!cancelApproval?.id) throw new Error("pending approval for the cancellation flow was not persisted");
  let cancelledApprovalRun;
  await waitUntil(async () => {
    const latest = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
    cancelledApprovalRun = latest.body.runs?.find((item) => !runIDsBeforeApprovalCancel.has(item.ID));
    return cancelledApprovalRun?.Status === "running";
  }, "Run did not remain active while awaiting its shell approval");
  const providerWhileApprovalPending = await smoke("/__smoke/production-approval-provider");
  if (providerWhileApprovalPending.body?.requests !== providerBeforeApprovalCancel.body?.requests + 1) {
    throw new Error("pending approval unexpectedly triggered extra provider requests");
  }
  const approvalCancelResponse = page.waitForResponse((response) => {
    if (!response.url().endsWith("/desktop-api/request")) return false;
    try {
      return response.request().postDataJSON()?.path === `/api/v1/runs/${cancelledApprovalRun.ID}/cancel`;
    } catch { return false; }
  });
  await page.getByRole("button", { name: "Stop current run", exact: true }).click();
  const cancelEnvelope = await (await approvalCancelResponse).json();
  let cancelBody = cancelEnvelope.body;
  try { cancelBody = typeof cancelBody === "string" ? JSON.parse(cancelBody) : cancelBody; } catch {}
  if (cancelEnvelope.status !== 200 || (cancelBody?.cancelled !== cancelledApprovalRun.ID && cancelBody?.stopRequested !== cancelledApprovalRun.ID)) {
    throw new Error(`Stop current run was not accepted for the pending-approval Run: ${JSON.stringify(cancelEnvelope)}`);
  }
  let lastApprovalCancelRunState;
  try {
    await waitUntil(async () => {
      const state = await api(`/runs/${encodeURIComponent(cancelledApprovalRun.ID)}`);
      lastApprovalCancelRunState = state.body;
      return state.body.metadata?.status === "cancelled";
    }, "Run did not become cancelled while waiting for approval", 20000);
  } catch (error) {
    throw new Error(`${error.message}; cancel response=${JSON.stringify(cancelEnvelope)}; last Run state=${JSON.stringify(lastApprovalCancelRunState)}`);
  }
  if (fs.existsSync(path.join(session.cwd, cancelMarker))) {
    throw new Error("cancelling a Run with pending approval created its shell side-effect marker");
  }
  const cancelledApprovalState = await api(`/approvals/${encodeURIComponent(cancelApproval.id)}`);
  if (cancelledApprovalState.body.status !== "expired") {
    throw new Error(`cancelling the Run left its approval actionable: ${cancelledApprovalState.body.status}`);
  }
  const pendingAfterApprovalCancel = await api("/approvals?status=pending&limit=100");
  if (pendingAfterApprovalCancel.body.items?.some((item) => item.id === cancelApproval.id)) {
    throw new Error("cancelled Run approval remained in the pending queue");
  }
  const providerAfterApprovalCancel = await smoke("/__smoke/production-approval-provider");
  if (providerAfterApprovalCancel.body?.requests !== providerWhileApprovalPending.body?.requests) {
    throw new Error("provider continued after cancelling a Run with pending approval");
  }

  // Accept the approval server-side but lose both the action response and the
  // first status read. The user must be able to verify state with GET only.
  const unknownMarker = "production-approval-unknown-marker.txt";
  const runsBeforeUnknownApproval = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
  const runIDsBeforeUnknownApproval = new Set((runsBeforeUnknownApproval.body.runs || []).map((item) => item.ID));
  const providerBeforeUnknownApproval = await smoke("/__smoke/production-approval-provider");
  await page.getByRole("textbox", { name: "Message", exact: true }).fill("[production approval unknown] Verify a lost approval response without resending it.");
  await page.getByLabel("Send message").click();
  await page.getByRole("button", { name: "Allow once", exact: true }).waitFor({ timeout: 20000 });
  const unknownPending = await api("/approvals?status=pending&limit=100");
  const unknownApproval = unknownPending.body.items?.find((item) => item.session === session.id && item.args?.includes(unknownMarker));
  if (!unknownApproval?.id) throw new Error("pending approval for the unknown-response flow was not persisted");
  let decisionPosts = 0;
  let statusReads = 0;
  let acceptedDecisionStatus = 0;
  const loseApprovalResponseAndFirstRead = async (route) => {
    const request = route.request().postDataJSON();
    if (request?.path === `/api/v1/approvals/${unknownApproval.id}/allow` && request.method === "POST") {
      decisionPosts++;
      const upstream = await route.fetch();
      const envelope = await upstream.json();
      acceptedDecisionStatus = envelope.status;
      await route.abort("failed");
      return;
    }
    if (request?.path === `/api/v1/approvals/${unknownApproval.id}` && request.method === "GET") {
      statusReads++;
      if (statusReads === 1) {
        await route.abort("failed");
        return;
      }
    }
    await route.continue();
  };
  await page.route("**/desktop-api/request", loseApprovalResponseAndFirstRead);
  await page.getByRole("button", { name: "Allow once", exact: true }).click();
  await page.getByRole("alert").filter({ hasText: /Approval outcome is unknown/i }).waitFor({ timeout: 15000 });
  await page.getByRole("button", { name: "Verify status", exact: true }).waitFor({ timeout: 15000 });
  if (acceptedDecisionStatus !== 200 || decisionPosts !== 1 || statusReads !== 1) {
    throw new Error(`lost approval response expected one accepted decision and one failed status read; status=${acceptedDecisionStatus}, posts=${decisionPosts}, reads=${statusReads}`);
  }
  await page.getByRole("button", { name: "Verify status", exact: true }).click();
  await waitUntil(async () => {
    const state = await api(`/approvals/${encodeURIComponent(unknownApproval.id)}`);
    return state.body.status === "approved";
  }, "explicit Verify status did not observe the accepted approval");
  await page.unroute("**/desktop-api/request", loseApprovalResponseAndFirstRead);
  if (decisionPosts !== 1 || statusReads !== 2) {
    throw new Error(`Verify status resent the decision or did not make exactly one status read; posts=${decisionPosts}, reads=${statusReads}`);
  }
  let unknownApprovalRun;
  await waitUntil(async () => {
    const latest = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
    const added = (latest.body.runs || []).filter((item) => !runIDsBeforeUnknownApproval.has(item.ID));
    if (added.length !== 1) throw new Error(`unknown approval flow created ${added.length} Runs`);
    unknownApprovalRun = added[0];
    return unknownApprovalRun.Status === "completed";
  }, "accepted unknown-response approval Run did not complete", 20000);
  const unknownMarkerContents = fs.readFileSync(path.join(session.cwd, unknownMarker), "utf8").trim().split(/\r?\n/).filter(Boolean);
  if (unknownMarkerContents.length !== 1 || unknownMarkerContents[0] !== "verified") {
    throw new Error(`unknown-response approval expected exactly one verified side effect, got ${JSON.stringify(unknownMarkerContents)}`);
  }
  const providerAfterUnknownApproval = await smoke("/__smoke/production-approval-provider");
  if (providerAfterUnknownApproval.body?.requests !== providerBeforeUnknownApproval.body?.requests + 2) {
    throw new Error("unknown approval recovery caused a duplicate or missing provider request");
  }

  // Persist the project grant, then exercise the same tool again. The later
  // tool call must run once without creating another pending approval.
  const alwaysMarker = "production-approval-always-marker.txt";
  const runsBeforeAlways = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
  const runIDsBeforeAlways = new Set((runsBeforeAlways.body.runs || []).map((item) => item.ID));
  const providerBeforeAlways = await smoke("/__smoke/production-approval-provider");
  await page.getByRole("textbox", { name: "Message", exact: true }).fill("[production approval always] Persist a project-scoped bash grant.");
  await page.getByLabel("Send message").click();
  await page.getByRole("button", { name: "Always allow this tool in this project", exact: true }).waitFor({ timeout: 20000 });
  const alwaysPending = await api("/approvals?status=pending&limit=100");
  const alwaysApproval = alwaysPending.body.items?.find((item) => item.session === session.id && item.args?.includes(alwaysMarker));
  if (!alwaysApproval?.id) throw new Error("pending approval for the Always allow flow was not persisted");
  await page.getByRole("button", { name: "Always allow this tool in this project", exact: true }).click();
  await waitUntil(async () => {
    const latest = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
    const added = (latest.body.runs || []).filter((item) => !runIDsBeforeAlways.has(item.ID));
    return added.length === 1 && added[0].Status === "completed";
  }, "Always allow Run did not complete", 20000);
  const alwaysApproved = await api(`/approvals/${encodeURIComponent(alwaysApproval.id)}`);
  if (alwaysApproved.body.status !== "approved") throw new Error("Always allow did not record an approved decision");
  const linesBeforeRepeat = fs.readFileSync(path.join(session.cwd, alwaysMarker), "utf8").trim().split(/\r?\n/).filter(Boolean);
  if (linesBeforeRepeat.length !== 1 || linesBeforeRepeat[0] !== "always") {
    throw new Error(`Always allow expected one initial side effect, got ${JSON.stringify(linesBeforeRepeat)}`);
  }
  const runsBeforeRepeat = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
  const runIDsBeforeRepeat = new Set((runsBeforeRepeat.body.runs || []).map((item) => item.ID));
  await page.getByRole("textbox", { name: "Message", exact: true }).fill("[production approval always repeat] Reuse the saved project grant.");
  await page.getByLabel("Send message").click();
  await waitUntil(async () => {
    const latest = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=50`);
    const added = (latest.body.runs || []).filter((item) => !runIDsBeforeRepeat.has(item.ID));
    return added.length === 1 && added[0].Status === "completed";
  }, "later same-tool Run did not complete under the persisted project grant", 20000);
  const repeatApprovals = await api("/approvals?status=pending&limit=100");
  if (repeatApprovals.body.items?.some((item) => item.session === session.id && item.args?.includes(alwaysMarker))) {
    throw new Error("a later same-project bash tool call requested approval despite the persisted grant");
  }
  const alwaysContentsAfterRepeat = fs.readFileSync(path.join(session.cwd, alwaysMarker), "utf8").trim().split(/\r?\n/).filter(Boolean);
  if (alwaysContentsAfterRepeat.length !== 2 || alwaysContentsAfterRepeat[1] !== "always") {
    throw new Error(`persisted grant expected one additional side effect, got ${JSON.stringify(alwaysContentsAfterRepeat)}`);
  }
  const providerAfterAlways = await smoke("/__smoke/production-approval-provider");
  if (providerAfterAlways.body?.requests !== providerBeforeAlways.body?.requests + 4) {
    throw new Error("Always allow and its later same-tool call did not each use exactly one tool roundtrip");
  }

  // Restore one file from this isolated session through the actual Workspace
  // dialog before the later fault-injection scenarios consume the smoke
  // server's per-subject request budget. This is a synthetic project fixture
  // whose checkpoint and current file state are created by the Go harness.
  const checkpointSession = sessionPage.body.items?.find((item) => item.title === "DC-01 and GT-01 native validation");
  if (!checkpointSession?.id || !checkpointSession.cwd) throw new Error("checkpoint restore fixture session was not present");
  const checkpointPreview = await api(
    `/sessions/${encodeURIComponent(checkpointSession.id)}/checkpoints?cwd=${encodeURIComponent(checkpointSession.cwd)}`,
  );
  if (checkpointPreview.status !== 200) {
    throw new Error(`checkpoint preview returned HTTP ${checkpointPreview.status}`);
  }
  const exampleCheckpoint = checkpointPreview.body.items?.find((item) => item.path === "example.go");
  if (!exampleCheckpoint || exampleCheckpoint.action !== "modified") {
    throw new Error(`modified fixture was not listed for restore: ${JSON.stringify(exampleCheckpoint)}`);
  }
  await page.getByText(checkpointSession.title, { exact: true }).first().click();
  const showWorkspace = page.getByRole("button", { name: "Show workspace" });
  if (await showWorkspace.count()) await showWorkspace.click();
  await page.getByRole("button", { name: "Restore files to before this session" }).click();
  const restoreDialog = page.getByRole("dialog", { name: "Restore session files" });
  await restoreDialog.waitFor({ timeout: 10000 });
  await restoreDialog.getByText("Restore files to before this session", { exact: true }).waitFor({ timeout: 10000 });
  const exampleRow = restoreDialog.locator(".checkpoint-restore-file").filter({ hasText: "example.go" });
  const exampleCheckbox = exampleRow.getByRole("checkbox");
  await exampleCheckbox.waitFor({ timeout: 10000 });
  if (!(await exampleCheckbox.isChecked())) throw new Error("checkpoint preview did not select the modified fixture by default");
  await restoreDialog.getByRole("button", { name: "Clear selection", exact: true }).click();
  await exampleCheckbox.check();
  await restoreDialog.getByRole("button", { name: "Restore 1 selected file(s)", exact: true }).waitFor({ timeout: 10000 });
  let restorePostCount = 0;
  const restoreResponse = page.waitForResponse((response) => {
    if (!response.url().endsWith("/desktop-api/request")) return false;
    try {
      const request = response.request().postDataJSON();
      if (request?.path !== `/api/v1/sessions/${checkpointSession.id}/revert` || request.method !== "POST") return false;
      restorePostCount++;
      const body = JSON.parse(request.body);
      if (body.selectedPaths?.length !== 1 || body.selectedPaths[0] !== "example.go" || body.expectedRevision !== checkpointPreview.body.revision) {
        throw new Error(`restore request did not carry the reviewed single-file selection and revision: ${JSON.stringify(body)}`);
      }
      return true;
    } catch (error) {
      if (error instanceof Error && error.message.startsWith("restore request did not")) throw error;
      return false;
    }
  });
  await restoreDialog.getByRole("button", { name: "Restore 1 selected file(s)", exact: true }).click();
  const restoreEnvelope = await (await restoreResponse).json();
  if (restoreEnvelope.status !== 200 || restorePostCount !== 1) {
    throw new Error(`checkpoint restore expected exactly one accepted POST, got HTTP ${restoreEnvelope.status} across ${restorePostCount} POSTs`);
  }
  await restoreDialog.getByRole("status").filter({ hasText: "Restore completed" }).waitFor({ timeout: 15000 });
  const restoredExample = fs.readFileSync(path.join(checkpointSession.cwd, "example.go"));
  const expectedExample = Buffer.from('package example\n\nfunc Message() string {\n\treturn "original"\n}\n');
  if (!restoredExample.equals(expectedExample)) throw new Error("checkpoint restore did not restore the selected file's exact before-session bytes");
  const restoreResult = await restoreDialog.getByRole("status").textContent();
  if (!restoreResult?.includes("1 file(s) restored; 0 created file(s) deleted.")) {
    throw new Error(`checkpoint restore reported an unexpected result: ${restoreResult}`);
  }
  await restoreDialog.getByRole("button", { name: "Done", exact: true }).click();

  // Exercise a real server-side workspace/session mismatch through the UI.
  // The browser bridge request is changed only for this one prompt so the API
  // rejects it before creating a Run or contacting the local fake provider.
  const runsBeforeRejections = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=10`);
  const runIDsBeforeRejections = new Set((runsBeforeRejections.body.runs || []).map((item) => item.ID));
  const providerRequestsBeforeBrowserFailures = await smoke("/__smoke/production-approval-provider");
  const ownerWorkspace = await api("/sessions", {
    method: "POST",
    headers: { "Idempotency-Key": "ui-e2e-workspace-owner" },
    body: JSON.stringify({ title: "UI E2E workspace owner", model: "synthetic-approval-model", workspaceType: "temporary" }),
  });
  const foreignWorkspace = await api("/sessions", {
    method: "POST",
    headers: { "Idempotency-Key": "ui-e2e-workspace-foreign" },
    body: JSON.stringify({ title: "UI E2E foreign workspace", model: "synthetic-approval-model", workspaceType: "temporary" }),
  });
  if (ownerWorkspace.status !== 201 || foreignWorkspace.status !== 201 || ownerWorkspace.body.id === foreignWorkspace.body.id) {
    throw new Error("could not create distinct temporary workspaces for the boundary check");
  }
  const mismatchRoute = async (route) => {
    const request = route.request().postDataJSON();
    if (request?.path === "/api/v1/prompt") {
      const body = JSON.parse(request.body);
      body.sessionID = ownerWorkspace.body.id;
      body.cwd = foreignWorkspace.body.cwd;
      request.body = JSON.stringify(body);
      await route.continue({ postData: JSON.stringify(request) });
      return;
    }
    await route.continue();
  };
  await page.route("**/desktop-api/request", mismatchRoute);
  const mismatchResponse = page.waitForResponse((response) =>
    response.url().endsWith("/desktop-api/request") && (response.request().postData() || "").includes("/api/v1/prompt"),
  );
  await page.getByRole("textbox", { name: "Message", exact: true }).fill("Verify the server rejects a mismatched workspace.");
  await page.getByLabel("Send message").click();
  const mismatchEnvelope = await (await mismatchResponse).json();
  if (mismatchEnvelope.status !== 409) throw new Error(`workspace/session mismatch returned ${mismatchEnvelope.status}, want 409`);
  await page.getByRole("alert").filter({ hasText: /temporary workspace can only be used by its owning session/i }).waitFor({ timeout: 10000 });
  await page.unroute("**/desktop-api/request", mismatchRoute);

  async function verifyBrowserRouteFailure(status, expectedState) {
    const failApprovalsRoute = async (route) => {
      const request = route.request().postDataJSON();
      if (request?.path === "/api/v1/approvals") {
        await route.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({
            status,
            body: JSON.stringify({ type: "about:blank", title: "isolated route failure", status, detail: `Injected approval route failure ${status}` }),
            headers: {},
          }),
        });
        return;
      }
      await route.continue();
    };
    await page.route("**/desktop-api/request", failApprovalsRoute);
    await page.reload({ waitUntil: "domcontentloaded" });
    if (status === 401) {
      await page.getByText("Authentication failed. Check your server token, then reconnect.", { exact: true }).waitFor({ timeout: 15000 });
      await page.getByRole("button", { name: "Connect a server" }).waitFor({ timeout: 10000 });
    } else {
      await page.getByRole("status", { name: expectedState }).waitFor({ timeout: 15000 });
      await page.getByRole("textbox", { name: "Message", exact: true }).waitFor({ state: "visible", timeout: 10000 });
    }
    const runs = await api(`/logs?session=${encodeURIComponent(session.id)}&limit=10`);
    if (runs.body.runs?.length !== runIDsBeforeRejections.size || runs.body.runs.some((item) => !runIDsBeforeRejections.has(item.ID))) {
      throw new Error(`HTTP ${status} route failure changed Run history`);
    }
    const provider = await smoke("/__smoke/production-approval-provider");
    if (provider.status !== 200 || provider.body?.requests !== providerRequestsBeforeBrowserFailures.body?.requests) {
      throw new Error(`HTTP ${status} route failure changed fake provider request count to ${provider.body?.requests}`);
    }
    await page.unroute("**/desktop-api/request", failApprovalsRoute);
    await page.reload({ waitUntil: "domcontentloaded" });
    await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });
    await page.getByText(sessionTitle, { exact: true }).first().waitFor({ state: "visible", timeout: 10000 });
  }
  await verifyBrowserRouteFailure(401, "Authentication required");
  await verifyBrowserRouteFailure(403, "Some API functions unavailable");
  await verifyBrowserRouteFailure(503, "Some API functions unavailable");

  if (pageErrors.length) throw new Error(`browser errors: ${pageErrors.join(" | ")}`);

  completionAttempted = true;
  const complete = await fetch(`http://127.0.0.1:${apiPort}/__smoke/complete`, {
    method: "POST",
    headers: { Authorization: `Bearer ${token}` },
  });
  if (complete.status !== 204) throw new Error(`smoke harness completion expected HTTP 204, got ${complete.status}`);
  console.log(`Smoke completion acknowledged with HTTP ${complete.status}`);
  testWaitAttempted = true;
  const testResult = await waitForChild(test, "Go test", 30000);
  if (testResult.code !== 0) throw new Error(`Go test exited ${testResult.code ?? testResult.signal}`);
  console.log(`Go test exited ${testResult.code}; harness cleanup can proceed`);
  console.log(`RecoveryPanel read-only browser flow + single-session lifecycle + SSE replay + Build/ApprovalDock/diff + pending-approval cancellation + unknown approval response verification + persisted Always allow + dropped-response idempotent retry + 409 workspace rejection + browser 401/403/503 recovery + selective checkpoint restore E2E passed; synthetic interrupted Run details loaded on demand and owning session opened with GET-only recovery requests; recovered cancel event ${cancelEvent.id} after Last-Event-ID ${lastDeliveredEventId} exactly once; allow created one Diff-visible marker, deny created none, pending approval cancellation caused no write and expired its approval, unknown decision used one POST and Verify GET only, Always allow suppressed the later same-project prompt, checkpoint restore wrote the reviewed file's exact before-session bytes with one POST; rejected flows added no Runs or provider requests; screenshots: ${runningShot}, ${cancelledShot}`);
} catch (error) {
  failure = error;
  console.error(`Run lifecycle browser E2E failed: ${error.message}`);
  console.error(`isolated workspace and logs: ${workspace}`);
  const page = browser?.contexts()[0]?.pages()[0];
  if (page) {
    console.error(`page: ${page.url()}`);
    await page.screenshot({ path: path.join(workspace, "failure.png"), fullPage: true }).catch(() => {});
  }
} finally {
  if (browser) await browser.close().catch(() => {});
  if (test.exitCode === null && !completionAttempted) {
    await bridgeTest("/__test/resume-events", { method: "POST" }).catch(() => {});
    completionAttempted = true;
    const complete = await fetch(`http://127.0.0.1:${apiPort}/__smoke/complete`, {
      method: "POST",
      headers: { Authorization: `Bearer ${token}` },
    }).catch((error) => {
      console.error(`Cleanup completion POST failed: ${error.message}`);
      failure ||= error;
      return null;
    });
    if (complete) {
      console.log(`Cleanup completion POST returned HTTP ${complete.status}`);
      if (complete.status !== 204) failure ||= new Error(`cleanup completion expected HTTP 204, got ${complete.status}`);
    }
    await bridgeTest("/__test/resume-history", { method: "POST" }).catch(() => {});
  }
  if (test.exitCode === null && !testWaitAttempted) {
    testWaitAttempted = true;
    try {
      const testResult = await waitForChild(test, "Go test after completion", 30000);
      console.log(`Go test exited ${testResult.code ?? testResult.signal} after cleanup completion`);
      if (testResult.code !== 0) failure ||= new Error(`Go test exited ${testResult.code ?? testResult.signal} after cleanup completion`);
    } catch (error) {
      console.error(`Go test did not exit after completion: ${error.message}`);
      failure ||= error;
    }
  }
  try {
    await stopChildren();
    console.log("Harness child processes exited after cleanup");
  } catch (error) {
    console.error(`Harness cleanup failed: ${error.message}`);
    failure ||= error;
  }
}

if (failure) process.exit(1);
