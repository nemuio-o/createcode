// Starts the isolated test environment (.claude/skills/cc-design-verify/scripts/design_env.py):
// createcode-server and the desktop app in browser-dev mode with a temp DB, config,
// HOME, USERPROFILE and APPDATA, plus a loopback fake model. Returns a teardown that
// asks it to stop (a "stop" file), so the child processes are ended by their parent
// and nothing is killed by image name.
//
// CC_E2E_ENV=<env.json> reuses an environment that is already running instead.
import { spawn } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { isAbsolute, join, relative, resolve, sep } from "node:path";

/** Fail closed unless dir is inside os.tmpdir(); the environment must never use the real profile. */
function assertInsideTemp(label: string, dir: string) {
  const rel = relative(resolve(tmpdir()), resolve(dir));
  const inside = rel === "" || (rel !== ".." && !rel.startsWith(".." + sep) && !isAbsolute(rel));
  if (!inside) throw new Error(`Refusing to start the E2E environment: ${label} (${dir}) is outside ${tmpdir()}. Tests must never use the real user profile.`);
}

/**
 * Copies the environment's logs next to the test results, so CI keeps the server
 * side of a failure (the "api fault ... requestId=" lines match the problem
 * "instance" a trace shows). Bearer and token values are masked first.
 */
function keepLogs(out: string, dest: string) {
  mkdirSync(dest, { recursive: true });
  for (const name of ["server.log", "desktop.log", "provider.jsonl"]) {
    const from = join(out, name);
    if (!existsSync(from)) continue;
    const text = readFileSync(from, "utf8").replace(/(bearer\s+|token["']?\s*[=:]\s*["']?)[^\s"'&]+/gi, "$1[masked]");
    writeFileSync(join(dest, name), text);
  }
}

export default async function globalSetup() {
  if (process.env.CC_E2E_ENV) {
    const reused = JSON.parse(readFileSync(process.env.CC_E2E_ENV, "utf8"));
    if (typeof reused.root === "string") assertInsideTemp("reused env root", reused.root);
    process.env.CC_E2E_UI = reused.ui;
    return () => {};
  }
  const server = process.env.CC_E2E_SERVER;
  const desktop = process.env.CC_E2E_DESKTOP;
  if (!server || !desktop) {
    throw new Error("Set CC_E2E_SERVER and CC_E2E_DESKTOP to built createcode-server and createcode-desktop executables (or CC_E2E_ENV to a running env.json).");
  }
  const frontend = resolve(import.meta.dirname, "..");
  if (!existsSync(join(frontend, "dist", "index.html"))) throw new Error("Build the frontend first (npx vite build).");
  const out = mkdtempSync(join(tmpdir(), "cc-e2e-"));
  assertInsideTemp("out dir", out);
  const script = resolve(frontend, "../../.claude/skills/cc-design-verify/scripts/design_env.py");
  const python = process.env.CC_E2E_PYTHON || (process.platform === "win32" ? "python" : "python3");
  const child = spawn(python, ["-I", script, server, desktop, resolve(frontend, ".."), out], {
    stdio: "ignore",
    // The scenarios create sessions faster than a person would; raise only this test server's rate limit.
    env: { ...process.env, GATE_RATE_LIMIT: "6000" },
  });
  const envPath = join(out, "env.json");
  for (let i = 0; i < 300 && !existsSync(envPath); i++) {
    if (child.exitCode !== null) throw new Error(`The test environment exited early (${child.exitCode}); see ${out}`);
    await new Promise((r) => setTimeout(r, 200));
  }
  if (!existsSync(envPath)) throw new Error(`The test environment did not start; see ${out}`);
  const env = JSON.parse(readFileSync(envPath, "utf8"));
  if (!env.api_ok || !env.ui_ok) throw new Error(`The test environment is not healthy; see ${out}`);
  process.env.CC_E2E_UI = env.ui;
  return async () => {
    writeFileSync(join(out, "stop"), "");
    for (let i = 0; i < 100 && child.exitCode === null; i++) await new Promise((r) => setTimeout(r, 100));
    keepLogs(out, resolve(frontend, "test-results", "env-logs"));
  };
}
