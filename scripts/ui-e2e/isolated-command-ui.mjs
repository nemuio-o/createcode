import { spawn, spawnSync, execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import fs from "node:fs";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { assertProfileEnv, isolatedProfileEnv } from "./isolation.mjs";

const root = path.resolve(import.meta.dirname, "../..");
const frontend = path.join(root, "desktop", "frontend");
const token = "isolated-shell-ui-validation";
const chrome = process.env.CC_CHROME || path.join(process.env.LOCALAPPDATA || "", "ms-playwright", "chromium-1248", "chrome-win64", "chrome.exe");
const pwDir = process.env.CC_PLAYWRIGHT_DIR || path.join(os.tmpdir(), "opencode", "ui-e2e");
const evidenceDir = fs.mkdtempSync(path.join(os.tmpdir(), "cc-isolated-shell-ui-"));
const logsDir = path.join(evidenceDir, "logs");
const dataDir = path.join(evidenceDir, "synthetic-server-data");
const sourceRepo = path.join(evidenceDir, "synthetic-source-repo");
const isolateRoot = path.join(evidenceDir, "managed-isolates");
fs.mkdirSync(logsDir);
fs.mkdirSync(dataDir);
fs.mkdirSync(sourceRepo);
fs.mkdirSync(isolateRoot);
const profileEnv = isolatedProfileEnv(evidenceDir);
fs.writeFileSync(path.join(sourceRepo, "README.md"), "Synthetic source repository for isolated command acceptance.\n", "utf8");

if (!fs.existsSync(chrome)) throw new Error(`missing Chromium executable: ${chrome}`);
const { chromium } = createRequire(path.join(pwDir, "index.js"))("playwright-core");
const children = new Set();
const pageErrors = [];
const desktopRequests = [];
const consoleErrors = [];
const startedAt = Date.now();
let browser;
let page;
let failure;
let firstIsolateResponse;
let secondIsolateResponse;
let droppedIsolateResponse = false;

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
  child.once("close", () => { out.end(); err.end(); });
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
  let parsed;
  try { parsed = body ? JSON.parse(body) : undefined; } catch { parsed = body; }
  if (!response.ok) throw new Error(`API ${init.method || "GET"} ${pathname} = ${response.status}: ${body.slice(0, 500)}`);
  return { body: parsed, headers: response.headers, status: response.status };
}

function stopChild(child) {
  if (child?.pid) spawnSync("taskkill", ["/pid", String(child.pid), "/T", "/F"], { stdio: "ignore", windowsHide: true });
}

try {
  execFileSync("git", ["init", "--quiet"], { cwd: sourceRepo, stdio: "pipe" });
  execFileSync("git", ["config", "user.name", "Synthetic CreateCode"], { cwd: sourceRepo, stdio: "pipe" });
  execFileSync("git", ["config", "user.email", "synthetic@example.invalid"], { cwd: sourceRepo, stdio: "pipe" });
  execFileSync("git", ["add", "README.md"], { cwd: sourceRepo, stdio: "pipe" });
  execFileSync("git", ["-c", "user.name=Synthetic CreateCode", "-c", "user.email=synthetic@example.invalid", "commit", "--quiet", "-m", "synthetic baseline"], { cwd: sourceRepo, stdio: "pipe" });
  const sourceHead = execFileSync("git", ["rev-parse", "HEAD"], { cwd: sourceRepo, encoding: "utf8" }).trim();
  const sourceGitStatus = () => execFileSync("git", ["status", "--short"], { cwd: sourceRepo, encoding: "utf8" }).trim();
  assert(sourceGitStatus() === "", "synthetic source repo must start clean");

  const ports = { api: await freePort(), bridge: await freePort(), vite: await freePort() };
  const apiBase = `http://127.0.0.1:${ports.api}`;
  const bridgeBase = `http://127.0.0.1:${ports.bridge}`;
  const viteBase = `http://127.0.0.1:${ports.vite}`;
  const binary = path.join(evidenceDir, "createcode-ui.exe");
  log("building disposable createcode serve binary");
  execFileSync("go", ["build", "-o", binary, "./cmd/createcode"], { cwd: root, stdio: "inherit", timeout: 180000 });

  const serverEnv = { ...process.env };
  for (const name of ["CREATECODE_BUDGET", "CREATECODE_STEPS", "CREATECODE_MODEL", "CREATECODE_BASE_URL", "CREATECODE_API_KEY", "CREATECODE_API_KEYS", "CREATECODE_PROFILE"]) delete serverEnv[name];
  Object.assign(serverEnv, profileEnv, {
    CREATECODE_TOKEN: token,
    CREATECODE_DB: path.join(dataDir, "settings.db"),
    CREATECODE_USER_CONFIG: path.join(dataDir, "synthetic-user-config"),
    CREATECODE_ISOLATE_ROOT: isolateRoot,
    CREATECODE_RETRIES: "0",
    CREATECODE_COMPACT: "0",
  });
  const server = startChild("api", binary, ["serve", "--addr", `127.0.0.1:${ports.api}`], { cwd: dataDir, env: assertProfileEnv(serverEnv) });
  await waitFor("API server", `${apiBase}/api/v1/settings`, (response) => response.ok);

  const sessionCreated = await api(apiBase, "/sessions", {
    method: "POST",
    headers: { "Idempotency-Key": "synthetic-isolated-shell-session" },
    body: JSON.stringify({ title: "Synthetic isolated shell session", cwd: sourceRepo, model: "synthetic-local-model" }),
  });
  assert(sessionCreated.status === 201 && sessionCreated.body?.id, `synthetic project session creation failed: ${JSON.stringify(sessionCreated)}`);
  const sessionID = sessionCreated.body.id;
  const availability = await api(apiBase, `/isolate?cwd=${encodeURIComponent(sourceRepo)}&sessionID=${encodeURIComponent(sessionID)}`);
  assert(availability.body.adminScope === true, `synthetic connection did not have admin scope: ${JSON.stringify(availability.body)}`);
  assert(availability.body.platform === "windows", `expected Windows host, got ${availability.body.platform}`);
  assert(availability.body.available === true, `strict isolation unavailable: ${JSON.stringify(availability.body)}`);
  assert(availability.body.networkAccess === false && availability.body.appContainerNeeded === true, "availability response did not require network-disabled AppContainer");
  assert(path.resolve(availability.body.managedDir) === path.resolve(isolateRoot), `server ignored synthetic isolate root: ${availability.body.managedDir}`);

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
  page = await context.newPage({ viewport: { width: 1440, height: 1000 } });
  page.on("pageerror", (error) => pageErrors.push(String(error)));
  page.on("console", (message) => { if (message.type() === "error") { consoleErrors.push(message.text()); log(`browser console error: ${message.text()}`); } });
  page.on("request", (request) => {
    if (new URL(request.url()).pathname !== "/desktop-api/request" || request.method() !== "POST") return;
    try { desktopRequests.push(request.postDataJSON()); } catch { desktopRequests.push({ raw: request.postData() }); }
  });
  await page.route("**/desktop-api/request", async (route) => {
    const request = route.request();
    let envelope;
    try { envelope = request.postDataJSON(); } catch {}
    if (envelope?.method !== "POST" || envelope?.path !== "/api/v1/isolate") {
      await route.continue();
      return;
    }
    if (!droppedIsolateResponse) {
      droppedIsolateResponse = true;
      const response = await route.fetch({ timeout: 120000 });
      firstIsolateResponse = await response.json();
      log(`dropped UI response after API completed: status=${firstIsolateResponse.status}`);
      await route.abort("failed");
      return;
    }
    const response = await route.fetch({ timeout: 120000 });
    secondIsolateResponse = await response.json();
    await route.fulfill({ response, body: JSON.stringify(secondIsolateResponse) });
  });

  await page.goto(viteBase, { waitUntil: "domcontentloaded" });
  await page.getByRole("status", { name: "Server connected" }).waitFor({ timeout: 15000 });
  const sessionEntry = page.locator("button.session-link").filter({ hasText: "Synthetic isolated shell session" });
  await sessionEntry.waitFor({ timeout: 20000 });
  await sessionEntry.click();
  await page.waitForFunction((title) => [...document.querySelectorAll("[role='tab'][data-tab-id]")].some((tab) => tab.title === title && tab.getAttribute("aria-selected") === "true"), "Synthetic isolated shell session");
  await page.getByRole("tab", { name: "Shell", exact: true }).click();
  await page.getByRole("heading", { name: "Strictly isolated command" }).waitFor();
  const commandInput = page.getByRole("textbox", { name: "Isolated command", exact: true });
  const command = "if exist .cc-isolation-marker.txt (echo duplicate) else (echo first>.cc-isolation-marker.txt & echo first)";
  await commandInput.fill(command);
  await page.getByRole("checkbox", { name: "Keep the clone after it finishes" }).check();
  await page.getByRole("button", { name: "Run in isolation", exact: true }).click();
  await page.getByRole("status").filter({ hasText: "Result not confirmed." }).waitFor({ timeout: 120000 });
  const unknownAttempt = await page.evaluate(() => Object.entries(sessionStorage).filter(([key]) => key.startsWith("createcode.isolated-command:")));
  assert(unknownAttempt.length === 1, `expected one persisted UI request before verification, got ${unknownAttempt.length}`);
  const savedAttempt = JSON.parse(unknownAttempt[0][1]);
  assert(savedAttempt.phase === "unknown", `lost-response state was not persisted as unknown: ${savedAttempt.phase}`);

  await page.getByRole("button", { name: "Check this run", exact: true }).click();
  await page.getByRole("button", { name: "New isolated command", exact: true }).waitFor({ timeout: 120000 });
  assert(firstIsolateResponse?.status === 200 && secondIsolateResponse?.status === 200, "both initial execution and explicit verification must receive HTTP 200 from the API");
  assert(firstIsolateResponse.status === secondIsolateResponse.status && firstIsolateResponse.body === secondIsolateResponse.body, "same-key verification did not return the saved API status/body");
  const result = JSON.parse(secondIsolateResponse.body);
  assert(result.appContainerEnforced === true, "server did not confirm AppContainer enforcement");
  assert(result.exitCode === 0 && result.timedOut === false, `isolated command failed: ${JSON.stringify(result)}`);
  assert(result.stdout.trim() === "first", `idempotent result was not the original single execution: ${JSON.stringify(result.stdout)}`);
  assert((result.allowReadDirs ?? []).length === 0, `unexpected additional read roots: ${JSON.stringify(result.allowReadDirs)}`);
  assert(result.cleaned === false && result.created === true, `expected a newly created retained synthetic clone: ${JSON.stringify(result)}`);
  assert(path.resolve(result.isolationPath) === path.resolve(result.worktree), "returned isolationPath/worktree differ");
  const cloneRelative = path.relative(isolateRoot, result.isolationPath);
  assert(cloneRelative && !cloneRelative.startsWith("..") && !path.isAbsolute(cloneRelative), `clone escaped synthetic managed root: ${result.isolationPath}`);
  const marker = fs.readFileSync(path.join(result.isolationPath, ".cc-isolation-marker.txt"), "utf8").trim();
  assert(marker === "first", `command side effect occurred more than once or changed unexpectedly: ${JSON.stringify(marker)}`);
  assert(sourceGitStatus() === "" && !fs.existsSync(path.join(sourceRepo, ".cc-isolation-marker.txt")), "isolated command changed the source repository");
  assert(execFileSync("git", ["rev-parse", "HEAD"], { cwd: sourceRepo, encoding: "utf8" }).trim() === sourceHead, "source repository HEAD changed");

  const isolatePosts = desktopRequests.filter((request) => request.method === "POST" && request.path === "/api/v1/isolate");
  assert(isolatePosts.length === 2, `expected the initial call plus one explicit verification, got ${isolatePosts.length}`);
  const firstPost = isolatePosts[0];
  const secondPost = isolatePosts[1];
  const firstKey = Object.entries(firstPost.headers || {}).find(([name]) => name.toLowerCase() === "idempotency-key")?.[1];
  const secondKey = Object.entries(secondPost.headers || {}).find(([name]) => name.toLowerCase() === "idempotency-key")?.[1];
  assert(firstKey && firstKey === savedAttempt.key && secondKey === firstKey, "verification did not reuse the persisted Idempotency-Key");
  assert(firstPost.body === secondPost.body && JSON.parse(firstPost.body).command === command, "verification did not reuse the exact command body");
  assert(!desktopRequests.some((request) => request.path === "/api/v1/models/refresh"), "provider availability refresh unexpectedly ran");
  assert(pageErrors.length === 0, `page errors: ${pageErrors.join(" | ")}`);
  const renderedResult = await page.locator(".isolated-command-result").innerText();
  assert(renderedResult.includes("AppContainer enforced. Network access disabled."), "UI did not render the confirmed isolation boundary");
  assert(renderedResult.includes("No additional read paths were granted."), "UI did not render the default deny of extra read roots");
  assert(renderedResult.includes("first"), "UI did not render the isolated command output");

  const gitChange = "Synthetic file chosen for Git UI review.\n";
  fs.writeFileSync(path.join(sourceRepo, "CHANGE.md"), gitChange, "utf8");
  await page.getByRole("tab", { name: "Git", exact: true }).click();
  await page.getByRole("heading", { name: "Working tree", exact: true }).waitFor({ timeout: 20000 });
  const changedFile = page.locator(".git-file-entry").filter({ hasText: "CHANGE.md" });
  await changedFile.getByRole("checkbox").check();
  await page.getByRole("button", { name: "Stage selected", exact: true }).click();
  await changedFile.getByText(/Staged added/).waitFor({ timeout: 20000 });
  await page.getByRole("button", { name: "Commit staged (1)", exact: true }).waitFor({ timeout: 20000 });

  const commitMessage = "synthetic UI-reviewed commit";
  await page.getByRole("textbox", { name: "Commit message", exact: true }).fill(commitMessage);
  await page.getByRole("button", { name: "Commit staged (1)", exact: true }).click();
  await page.getByText("Working tree is clean.", { exact: true }).waitFor({ timeout: 20000 });
  assert(await page.getByRole("region", { name: "Confirm Git operation" }).count() === 0, "a staged-only commit should use the explicit scoped button without an extra confirmation step");
  const committedSubject = execFileSync("git", ["show", "-s", "--format=%s", "HEAD"], { cwd: sourceRepo, encoding: "utf8" }).trim();
  assert(committedSubject === commitMessage, "GitPanel did not create the selected commit message");
  assert(execFileSync("git", ["show", "HEAD:CHANGE.md"], { cwd: sourceRepo, encoding: "utf8" }) === gitChange, "the exact selected file was not committed");
  assert(sourceGitStatus() === "", "synthetic repository should be clean after the UI-reviewed commit");
  const sourceHeadAfterGitUI = execFileSync("git", ["rev-parse", "HEAD"], { cwd: sourceRepo, encoding: "utf8" }).trim();

  const summary = {
    result: "PASS",
    elapsedSeconds: Number(((Date.now() - startedAt) / 1000).toFixed(1)),
    evidenceDir,
    apiPid: server.pid,
    sessionID,
    sourceRepo,
    sourceHead,
    sourceHeadAfterGitUI,
    sourceGitStatusAfter: sourceGitStatus(),
    isolateRoot,
    clonePath: result.isolationPath,
    availability: availability.body,
    lostResponseApiStatus: firstIsolateResponse.status,
    verifiedApiStatus: secondIsolateResponse.status,
    apiStatusAndBodyIdentical: firstIsolateResponse.status === secondIsolateResponse.status && firstIsolateResponse.body === secondIsolateResponse.body,
    appContainerEnforced: result.appContainerEnforced,
    networkAccess: availability.body.networkAccess,
    allowReadDirs: result.allowReadDirs,
    output: result.stdout,
    markerContent: marker,
    gitUI: { selectedPath: "CHANGE.md", stagedCount: 1, commitSubject: committedSubject, repositoryCleanAfterCommit: sourceGitStatus() === "" },
    uiPostCount: isolatePosts.length,
    sameIdempotencyKey: firstKey === secondKey,
    sameRequestBody: firstPost.body === secondPost.body,
    pageErrors,
    consoleErrors,
    requestTrace: desktopRequests,
  };
  await page.screenshot({ path: path.join(evidenceDir, "isolated-command-completed.png"), fullPage: true });
  fs.writeFileSync(path.join(evidenceDir, "summary.json"), JSON.stringify(summary, null, 2));
  fs.writeFileSync(path.join(evidenceDir, "source-repo-status.txt"), `HEAD ${sourceHeadAfterGitUI}\nstatus: clean\n`);
  log(`PASS ID52 isolated command UI plus Git review flow; AppContainer=true; isolate POSTs=${isolatePosts.length}; Git path=CHANGE.md; staged=1; commit=${committedSubject}; source repo clean`);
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
