import { spawn, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { isolatedGoEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const apiPort = 18092;
const bridgePort = Number(process.env.CC_BRIDGE_PORT || 19168);
const vitePort = Number(process.env.CC_VITE_PORT || 15193);
const token = "local-ui-validation-only";
const smokeDuration = process.env.CREATECODE_UI_SMOKE_DURATION || "10m";
const goTestTimeout = process.env.CREATECODE_UI_SMOKE_GO_TIMEOUT || "11m";
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const workspace = fs.mkdtempSync(path.join(os.tmpdir(), "cc-notice-ui-e2e-"));
const profileEnv = isolatedProfileEnv(workspace);
const goTestEnv = isolatedGoEnv(workspace);
const logDir = path.join(workspace, "logs");
const workspacePath = path.join(workspace, "project");
const children = [];
let stopChildrenPromise;
fs.mkdirSync(logDir);
fs.mkdirSync(workspacePath);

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
    } catch (error) { last = String(error); }
    await new Promise((resolve) => setTimeout(resolve, 300));
  }
  throw new Error(`${label} did not become ready: ${last}`);
}

async function api(pathname, init = {}) {
  const response = await fetch(`http://127.0.0.1:${apiPort}/api/v1${pathname}`, {
    ...init,
    headers: { Authorization: `Bearer ${token}`, ...(init.body ? { "Content-Type": "application/json" } : {}), ...(init.headers || {}) },
  });
  return { status: response.status, body: await response.json() };
}

async function waitUntil(predicate, label, timeoutMs = 15000) {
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
        if (child.pid && child.exitCode === null && child.signalCode === null) spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
      }
      await Promise.all(children.map((child) => waitForChild(child, `child process ${child.pid}`, 10000)));
    })();
  }
  return stopChildrenPromise;
}

const test = start("go-test", "go", ["test", "./internal/server", "-run", "^TestDesktopBrowserHarness$", "-v", "-timeout", goTestTimeout, "-count=1"], {
  cwd: root,
  env: { ...process.env, ...goTestEnv, CREATECODE_UI_SMOKE: "1", CREATECODE_UI_SMOKE_DELAY: "30s", CREATECODE_UI_SMOKE_DURATION: smokeDuration },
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
let activeRun;
const pageErrors = [];
const screenshotUnread = process.env.CC_NOTICE_UNREAD_SHOT || path.join(workspace, "notice-unread-during-run.png");
const screenshotRead = process.env.CC_NOTICE_READ_SHOT || path.join(workspace, "notice-read-during-run.png");
try {
  await waitFor("smoke API", `http://127.0.0.1:${apiPort}/api/v1/version`, (response) => response.ok);
  await waitFor("bridge", `http://127.0.0.1:${bridgePort}/desktop-api/connection`, (response) => response.ok);
  await waitFor("Vite", `http://127.0.0.1:${vitePort}`, (response) => response.ok);

  const sessionTitle = "Notification isolation browser verification";
  const session = await api("/sessions", { method: "POST", headers: { "Idempotency-Key": "notice-during-run-session" }, body: JSON.stringify({ title: sessionTitle, cwd: workspacePath, model: "local-test" }) });
  if (session.status !== 201 || !session.body.id) throw new Error(`session creation failed: ${session.status} ${JSON.stringify(session.body)}`);

  const seed = await api("/prompt", {
    method: "POST",
    headers: { "Idempotency-Key": "notice-during-run-seed" },
    body: JSON.stringify({ sessionID: session.body.id, cwd: workspacePath, prompt: "Complete once to create a real unread completion notice.", mode: "build", async: true }),
  });
  if (seed.status !== 202 || !seed.body.runID) throw new Error(`notification seed Run admission failed: ${seed.status}`);
  await waitUntil(async () => (await api(`/runs/${encodeURIComponent(seed.body.runID)}`)).body.metadata?.status === "completed", "seed Run did not complete", 45000);
  let notice;
  await waitUntil(async () => {
    const list = await api("/notifications?limit=500");
    notice = list.body.items?.find((item) => item.session === session.body.id && item.type === "completed" && !item.read_at);
    return !!notice;
  }, "seed completion notification was not created");

  browser = await chromium.launch({ executablePath: chrome, headless: true, args: ["--no-sandbox", "--disable-gpu"] });
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  await page.goto(`http://127.0.0.1:${vitePort}`, { waitUntil: "domcontentloaded" });
  await page.getByText(sessionTitle, { exact: true }).first().click();
  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });

  const prompt = page.getByRole("textbox", { name: "Message", exact: true });
  await prompt.fill("Keep this run active while I read the earlier completion notification.");
  await page.getByLabel("Send message").click();
  await waitUntil(async () => {
    const logs = await api(`/logs?session=${encodeURIComponent(session.body.id)}&limit=10`);
    activeRun = logs.body.runs?.find((item) => item.Prompt.includes("Keep this run active") && item.Status === "running");
    return !!activeRun;
  }, "UI did not start the test Run");
  await page.locator(".run-state").getByText("Running", { exact: true }).waitFor({ timeout: 10000 });

  await page.locator(".header-notifications").click();
  const unreadNotice = page.locator(".notification-popover-item[data-unread]").first();
  await unreadNotice.waitFor({ timeout: 10000 });
  const activeBefore = await api(`/runs/${encodeURIComponent(activeRun.ID)}`);
  if (activeBefore.body.metadata?.status !== "running") throw new Error("background Run stopped before the notification was read");
  await page.screenshot({ path: screenshotUnread, fullPage: true });

  const markReadRequest = page.waitForRequest((request) => {
    if (request.method() !== "POST" || !request.url().endsWith("/desktop-api/request")) return false;
    try {
      const payload = JSON.parse(request.postData() || "{}");
      return payload.method === "POST" && payload.path === `/api/v1/notifications/${notice.id}/read`;
    } catch { return false; }
  }, { timeout: 10000 });
  await unreadNotice.click();
  const readRequest = await markReadRequest;
  const readPayload = JSON.parse(readRequest.postData() || "{}");
  if (readPayload.path !== `/api/v1/notifications/${notice.id}/read`) throw new Error(`notification click sent unexpected request ${readPayload.method} ${readPayload.path}`);
  const readEnvelope = await (await readRequest.response())?.json();
  if (readEnvelope?.status !== 200) throw new Error(`mark-read API returned ${readEnvelope?.status ?? "no response"}: ${readEnvelope?.body ?? ""}`);
  await page.locator(".run-state").getByText("Running", { exact: true }).waitFor({ timeout: 10000 });
  await waitUntil(async () => {
    const list = await api("/notifications?limit=500");
    notice = list.body.items?.find((item) => item.id === notice.id);
    return !!notice?.read_at;
  }, "reading the notification did not mark it read");
  const activeAfterRead = await api(`/runs/${encodeURIComponent(activeRun.ID)}`);
  if (activeAfterRead.body.metadata?.status !== "running") throw new Error(`reading the notification changed active Run state to ${activeAfterRead.body.metadata?.status || "unknown"}`);
  await page.screenshot({ path: screenshotRead, fullPage: true });

  await page.getByRole("button", { name: "Stop current run" }).click();
  await waitUntil(async () => (await api(`/runs/${encodeURIComponent(activeRun.ID)}`)).body.metadata?.status === "cancelled", "test Run did not cancel cleanly");
  if (pageErrors.length) throw new Error(`browser errors: ${pageErrors.join(" | ")}`);

  completionAttempted = true;
  const complete = await fetch(`http://127.0.0.1:${apiPort}/__smoke/complete`, { method: "POST", headers: { Authorization: `Bearer ${token}` } });
  if (complete.status !== 204) throw new Error(`smoke harness completion expected HTTP 204, got ${complete.status}`);
  testWaitAttempted = true;
  const testResult = await waitForChild(test, "Go test", 30000);
  if (testResult.code !== 0) throw new Error(`Go test exited ${testResult.code ?? testResult.signal}`);
  console.log(`Notification-during-Run browser E2E passed; unread notice ${notice.id} became read while Run ${activeRun.ID} remained running; screenshots: ${screenshotUnread}, ${screenshotRead}`);
} catch (error) {
  failure = error;
  console.error(`Notification-during-Run browser E2E failed: ${error.message}`);
  console.error(`isolated workspace and logs: ${workspace}`);
  const page = browser?.contexts()[0]?.pages()[0];
  if (page) { console.error(`page: ${page.url()}`); await page.screenshot({ path: path.join(workspace, "failure.png"), fullPage: true }).catch(() => {}); }
} finally {
  if (activeRun?.ID && !completionAttempted) {
    try {
      const runPath = `/runs/${encodeURIComponent(activeRun.ID)}`;
      let current = await api(runPath);
      if (current.status !== 200) throw new Error(`Run lookup returned HTTP ${current.status}`);
      let status = current.body.metadata?.status;
      if (status === "pending" || status === "running") {
        const cancel = await api(`${runPath}/cancel`, { method: "POST", body: "{}" });
        if (cancel.status !== 200) throw new Error(`Run cancellation returned HTTP ${cancel.status}`);
        await waitUntil(async () => {
          current = await api(runPath);
          if (current.status !== 200) throw new Error(`Run lookup returned HTTP ${current.status}`);
          status = current.body.metadata?.status;
          return status !== "pending" && status !== "running";
        }, `test Run ${activeRun.ID} did not stop during cleanup`);
      }
      if (!["completed", "failed", "cancelled", "interrupted_unknown"].includes(status)) {
        throw new Error(`test Run ${activeRun.ID} ended cleanup in unexpected status ${status || "unknown"}`);
      }
      console.log(`Cleanup verified test Run ${activeRun.ID} ended as ${status}`);
    } catch (error) {
      console.error(`Run cleanup failed: ${error.message}`);
      failure ||= error;
    }
  }
  if (browser) await browser.close().catch(() => {});
  if (test.exitCode === null && test.signalCode === null && !completionAttempted) {
    completionAttempted = true;
    const complete = await fetch(`http://127.0.0.1:${apiPort}/__smoke/complete`, { method: "POST", headers: { Authorization: `Bearer ${token}` } }).catch((error) => {
      console.error(`Cleanup completion POST failed: ${error.message}`);
      failure ||= error;
      return null;
    });
    if (complete) {
      console.log(`Cleanup completion POST returned HTTP ${complete.status}`);
      if (complete.status !== 204) failure ||= new Error(`cleanup completion expected HTTP 204, got ${complete.status}`);
    }
  }
  if (test.exitCode === null && test.signalCode === null && !testWaitAttempted) {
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
