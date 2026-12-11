// Accessibility check of the main screens in jsdom with axe-core (DESIGN.md 9).
// Colour contrast needs real layout, so it is checked on the real render by the
// Playwright checks (e2e/) instead; every other WCAG A/AA rule and axe's best
// practices run here.
//
// Violations that existed when the check was introduced are listed in
// a11y-known.json (screen | rule -> number of elements). New ones fail; fixed ones
// fail until removed with A11Y_KNOWN=prune. A11Y_KNOWN=write rewrites the list and
// needs the user's approval.
import assert from "node:assert/strict";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Plan } from "./features/conversation/planEvents.ts";
import type { Approval } from "./api.ts";

const dom = new JSDOM("<!doctype html><html lang=\"en\"><head><title>CreateCode</title></head><body></body></html>", { url: "http://localhost", pretendToBeVisual: true });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  HTMLInputElement: dom.window.HTMLInputElement,
  HTMLSelectElement: dom.window.HTMLSelectElement,
  HTMLTextAreaElement: dom.window.HTMLTextAreaElement,
  HTMLDialogElement: dom.window.HTMLDialogElement,
  Node: dom.window.Node,
  Element: dom.window.Element,
  Event: dom.window.Event,
  InputEvent: dom.window.InputEvent,
  MouseEvent: dom.window.MouseEvent,
  localStorage: dom.window.localStorage,
  IS_REACT_ACT_ENVIRONMENT: true,
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
});
Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
Object.defineProperty(dom.window, "matchMedia", { configurable: true, value: globalThis.matchMedia });
Object.defineProperty(dom.window, "innerWidth", { configurable: true, value: 1280 });
Object.defineProperties(dom.window.HTMLDialogElement.prototype, {
  showModal: { configurable: true, value() { this.setAttribute("open", ""); } },
  close: { configurable: true, value() { this.removeAttribute("open"); } },
});
class TestEventSource {
  static readonly OPEN = 1;
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  addEventListener() {}
  close() { this.readyState = 2; }
}
Object.assign(globalThis, { EventSource: TestEventSource });

const { default: axe } = await import("axe-core");

const KNOWN_PATH = new URL("../a11y-known.json", import.meta.url);
const known: Record<string, number> = existsSync(KNOWN_PATH) ? JSON.parse(readFileSync(KNOWN_PATH, "utf8")) : {};
const found: Record<string, number> = {};
const details: Record<string, string[]> = {};

async function audit(screen: string, root: Element) {
  assert.ok(root.querySelectorAll("button").length > 0, `${screen} rendered no buttons; the check would pass on an empty screen`);
  const result = await axe.run(root, {
    runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"] },
    rules: { "color-contrast": { enabled: false } },
    resultTypes: ["violations"],
  });
  for (const v of result.violations) {
    const key = `${screen} | ${v.id}`;
    found[key] = (found[key] ?? 0) + v.nodes.length;
    details[key] = v.nodes.map((n) => String(n.target.join(" "))).slice(0, 5);
  }
}

function response(value: unknown) {
  return new Response(JSON.stringify(value), { status: 200, headers: { "Content-Type": "application/json" } });
}

function installBackend() {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (input, init) => {
    const url = new URL(String(input), "http://localhost");
    if (url.pathname === "/desktop-api/connection") return response({ connected: true, configured: true, baseURL: "http://a11y.test", recoveryScope: "a11y" });
    if (url.pathname === "/desktop-api/new-sections" || url.pathname === "/desktop-api/live-injections" || url.pathname === "/desktop-api/drafts") return response([]);
    if (url.pathname !== "/desktop-api/request") return response({});
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    const path = new URL(request.path, "http://a11y.test").pathname;
    let result: unknown = {};
    if (["/api/v1/sessions", "/api/v1/projects", "/api/v1/notifications", "/api/v1/approvals", "/api/v1/models", "/api/v1/agents", "/api/v1/sessions/archived", "/api/v1/trash"].includes(path)) result = { items: [] };
    else if (path === "/api/v1/status") result = { runs: [] };
    else if (path === "/api/v1/settings") result = { baseURL: "", model: "", profile: "test", apiKeySet: true };
    else if (path === "/api/v1/ui/settings") result = { notificationRetentionDays: 30, homeSections: ["tasks", "projects", "news"], restoreTabs: true, newsFeedURL: "" };
    return response({ status: 200, body: JSON.stringify(result), headers: {} });
  };
  return () => { globalThis.fetch = originalFetch; };
}

const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });

async function mountApp(activeTabId: string) {
  localStorage.setItem("createcode.workspace", JSON.stringify({
    restore: true,
    serverURL: "http://a11y.test",
    workspace: false,
    appTabs: [{ id: "home", kind: "home" }, { id: "new:section-1", kind: "new", sectionId: "section-1" }],
    activeTabId,
  }));
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const { default: App } = await import("./App.tsx");
  await act(async () => { root.render(createElement(App)); await new Promise((resolve) => setTimeout(resolve, 0)); });
  await settle();
  return { container, cleanup: () => { act(() => root.unmount()); container.remove(); localStorage.clear(); } };
}

test("Home has no new accessibility violations", async () => {
  const restore = installBackend();
  const app = await mountApp("home");
  try { await audit("home", document.body); } finally { app.cleanup(); restore(); }
});

test("a new conversation has no new accessibility violations", async () => {
  const restore = installBackend();
  const app = await mountApp("new:section-1");
  try { await audit("new-conversation", document.body); } finally { app.cleanup(); restore(); }
});

test("Settings has no new accessibility violations", async () => {
  const restore = installBackend();
  const app = await mountApp("home");
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    await settle();
    await audit("settings", document.body);
  } finally { app.cleanup(); restore(); }
});

test("the decision box with a plan and two command approvals has no new accessibility violations", async () => {
  const { DecisionDock } = await import("./features/conversation/DecisionDock.tsx");
  const plan: Plan = {
    session_id: "s1", version: 2,
    summary: "Add an absence reason to the attendance API, notify guardians, and keep every existing test passing",
    steps: ["Add the absence_reason column in a migration", "Accept the reason in POST /attendance", "Send the guardian notice with waitUntil", "Add three unit tests"],
    files: ["apps/api/src/routes/attendance.ts", "apps/api/migrations/0012_absence_reason.sql"],
    verification: ["pnpm --filter api run test"],
    status: "awaiting_approval", comment: "", decision: "submit", decided_by: "",
    created_at: 2, updated_at: 2, decided_at: 0,
  };
  const approval = (id: string, args: string): Approval => ({ id, run_id: `run-${id}`, session: "s1", tool: "bash", args, status: "pending", reason_code: "policy_explicit_ask" });
  const container = document.createElement("main");
  document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(DecisionDock, {
      plan, planBusy: false, planError: "", onPlanDecide: async () => {}, onSwitchToBuild: () => {}, canSwitchToBuild: true,
      onAskForRevision: () => {},
      approvals: [approval("a1", "pnpm --filter api exec wrangler d1 migrations apply gradebook-db --remote"), approval("a2", "git push origin feature/absence-reason")],
      onApprovalDecide: async () => {}, onApprovalVerify: async () => {}, approvalBusyID: "", approvalUncertainID: "",
    })));
    await audit("decision-box", container);
  } finally { act(() => root.unmount()); container.remove(); }
});

test("the known accessibility violations only shrink", () => {
  const mode = process.env.A11Y_KNOWN;
  if (mode === "write") {
    writeFileSync(KNOWN_PATH, JSON.stringify(Object.fromEntries(Object.entries(found).sort()), null, 2) + "\n");
    return;
  }
  const added = Object.entries(found).filter(([key, n]) => n > (known[key] ?? 0)).map(([key, n]) => `${key}: ${n} (known ${known[key] ?? 0}) ${details[key]?.join(", ")}`);
  const fixed = Object.entries(known).filter(([key, n]) => (found[key] ?? 0) < n);
  if (mode === "prune" && fixed.length) {
    const next = { ...known };
    for (const [key] of fixed) { if (found[key]) next[key] = found[key]; else delete next[key]; }
    writeFileSync(KNOWN_PATH, JSON.stringify(Object.fromEntries(Object.entries(next).sort()), null, 2) + "\n");
  }
  assert.deepEqual(added, [], "new accessibility violations; fix them (DESIGN.md 8, 9)");
  if (mode !== "prune") assert.deepEqual(fixed.map(([key]) => key), [], "fixed violations are still listed; run with A11Y_KNOWN=prune");
});
