import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { NEW_SECTION_IDEMPOTENCY_TTL_MS } from "./features/workspace/newSectionRecovery";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  HTMLInputElement: dom.window.HTMLInputElement,
  HTMLSelectElement: dom.window.HTMLSelectElement,
  HTMLTextAreaElement: dom.window.HTMLTextAreaElement,
  Node: dom.window.Node,
  Event: dom.window.Event,
  InputEvent: dom.window.InputEvent,
  localStorage: dom.window.localStorage,
  MouseEvent: dom.window.MouseEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
  matchMedia: () => ({ matches: false, addEventListener() {}, removeEventListener() {} }),
});
Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
Object.defineProperty(dom.window, "matchMedia", { configurable: true, value: globalThis.matchMedia });
Object.defineProperty(dom.window, "innerWidth", { configurable: true, value: 1280 });
Object.defineProperties(dom.window.HTMLElement.prototype, {
  attachEvent: { configurable: true, value() {} },
  detachEvent: { configurable: true, value() {} },
});
Object.defineProperties(dom.window.HTMLDialogElement.prototype, {
  showModal: { configurable: true, value() { this.setAttribute("open", ""); } },
  close: { configurable: true, value() { this.removeAttribute("open"); } },
});

class TestEventSource {
  static readonly OPEN = 1;
  static instances: TestEventSource[] = [];
  readyState = 0;
  onopen: (() => void) | null = null;
  onerror: (() => void) | null = null;
  listeners = new Map<string, Array<(event: MessageEvent<string>) => void>>();
  constructor() { TestEventSource.instances.push(this); }
  addEventListener(type: string, listener: (event: MessageEvent<string>) => void) {
    const handlers = this.listeners.get(type) || [];
    handlers.push(listener);
    this.listeners.set(type, handlers);
  }
  dispatch(type: string, data: string, lastEventId: string) {
    const event = new dom.window.MessageEvent(type, { data, lastEventId }) as unknown as MessageEvent<string>;
    this.listeners.get(type)?.forEach((listener) => listener(event));
  }
  fail() { this.readyState = 0; this.onerror?.(); }
  open() { this.readyState = TestEventSource.OPEN; this.onopen?.(); }
  close() { this.readyState = 2; }
}
Object.assign(globalThis, { EventSource: TestEventSource });

type Request = { method: string; path: string; body?: string; headers?: Record<string, string> };
type Backend = {
  records: Array<{ id: string; server: string; workspace: string; path: string; draft: string; base: string; etag: string; version: number; updatedAt: string; kind: string }>;
  recoveryWrites?: Array<{ workspace: string; draft: string }>;
  sessionRequests: Array<{ body: Record<string, unknown>; key: string }>;
  promptRequests: Array<{ body: Record<string, unknown>; key: string }>;
  injectRequests?: Array<{ body: Record<string, unknown>; key: string }>;
  injectOperationStatus?: { key: string; state: string; httpStatus?: number };
  injectStatusFailure?: boolean;
  injectResponseStatus?: number;
  loseInjectResponse?: boolean;
  attachmentRequests: Array<Record<string, unknown>>;
  statusFailure?: boolean;
  connectionRequests?: number;
  transportUnavailable?: boolean;
  apiFailureByPath?: Record<string, number>;
  duplicateRefreshFailure?: boolean;
  emptyModelCatalog?: boolean;
  missingSettingsModel?: boolean;
  recoveryUnavailable?: boolean;
  sessionId?: string;
  loseSessionCreateResponse?: boolean;
  createOperationStatus?: { key: string; state: string; httpStatus?: number; id?: string; cwd?: string };
  loseFirstPromptResponse?: boolean;
  promptOperationStatus?: { key: string; state: string; httpStatus?: number };
  runs?: Array<Record<string, unknown>>;
  projects?: Array<{ path: string; name: string; sessions: number }>;
  notices?: Array<{ id: number; session: string; type: string; payload: string; created_at: number; read_at: number }>;
  eventHistoryRows?: Array<{ id: number; session: string; type: string; payload: string; ts: number }>;
  eventHistoryRequests?: Array<{ session: string; since: number; limit: number }>;
  associatedProject?: string;
  sessionCwd?: string;
  promoteRequests?: Array<{ body: Record<string, unknown> }>;
  promoteFiles?: string[];
  promoteConflicts?: string[];
  promoteCopiedFailure?: string[];
  promoteCleanupWarning?: string;
  schedules?: Array<Record<string, unknown>>;
  /** Set when another plan arrived after the shown one: the next decision is refused. */
  planNow?: Record<string, unknown>;
  planDecisions?: Array<Record<string, unknown>>;
  sessionTitle?: string;
  otherSessions?: Array<{ id: string; title: string }>;
  /** The plan of each thread; the ones that wait are also listed at /plans. */
  plans?: Record<string, { session_id: string; version: number; summary: string; steps: string[]; status: string; created_at: number }>;
  sessionEtag?: string;
  sessionPatchStatus?: number;
  sessionModel?: string;
  sessionModelResolution?: { model: string; stored: string; source: string };
  settingsModelSource?: string;
  associationRequests?: Array<{ method: string; body?: Record<string, unknown> }>;
  storageReads?: number;
  modelRefreshRequests?: number;
  agentReads?: number;
  agents?: Array<{ id: string; name: string; model: string; cwd: string; mode: string; system: string; created_at: number; updated_at: number }>;
  requests?: Request[];
  holdSession?: { promise: Promise<void>; resolve: () => void };
  holdRecovery?: Promise<void>;
  holdAttachment?: Promise<void>;
  messages?: Array<{ Seq: number; Message: { role: string; content: string } }>;
};

function response(value: unknown, status = 200) {
  return new Response(JSON.stringify(value), { status, headers: { "Content-Type": "application/json" } });
}

function installBackend(backend: Backend) {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (input, init) => {
    const url = new URL(String(input), "http://localhost");
    if (url.pathname === "/desktop-api/connection") {
      backend.connectionRequests = (backend.connectionRequests || 0) + 1;
      return response({ connected: true, configured: true, baseURL: "http://isolated.test", recoveryScope: "isolated-test-scope" });
    }
    if (url.pathname === "/desktop-api/request" && backend.transportUnavailable)
      return response({ detail: "isolated transport unavailable" }, 502);
    if (url.pathname === "/desktop-api/new-sections" || url.pathname === "/desktop-api/live-injections") {
      const server = url.searchParams.get("server");
      const workspace = url.searchParams.get("workspace");
      const kind = url.pathname === "/desktop-api/live-injections" ? "live-injection" : "new-section";
      if (backend.recoveryUnavailable && init?.method !== "POST" && init?.method !== "DELETE")
        return response({ status: 503, body: JSON.stringify({ detail: "isolated recovery store unavailable" }), headers: {} });
      if (init?.method === "POST") {
        if (backend.holdRecovery) await backend.holdRecovery;
        const record = JSON.parse(String(init.body));
        backend.recoveryWrites ||= [];
        backend.recoveryWrites.push({ workspace: record.workspace, draft: record.draft });
        const saved = { ...record, kind, id: `test-${record.path}`, version: 1, updatedAt: new Date().toISOString() };
        backend.records = backend.records.filter((item) => item.path !== saved.path || item.server !== saved.server || item.workspace !== saved.workspace).concat(saved);
        return response({ id: saved.id });
      }
      if (init?.method === "DELETE") {
        backend.records = backend.records.filter((record) => record.id !== url.searchParams.get("id"));
        return new Response(null, { status: 204 });
      }
      return response(backend.records.filter((record) => record.server === server && (!workspace || record.workspace === workspace) && (record.kind || "new-section") === kind));
    }
    if (url.pathname === "/desktop-api/drafts") return response([]);
    if (url.pathname !== "/desktop-api/request") return response({});
    const request = JSON.parse(String(init?.body)) as Request;
    backend.requests ||= [];
    backend.requests.push(request);
    const path = new URL(request.path, "http://isolated.test");
    const body = request.body ? JSON.parse(request.body) : undefined;
    let result: unknown = {};
    let responseHeaders: Record<string, string> = {};
    const injectedFailureStatus = backend.apiFailureByPath?.[path.pathname];
    if (request.method === "GET" && injectedFailureStatus)
      return response({ status: injectedFailureStatus, body: JSON.stringify({ detail: `isolated HTTP ${injectedFailureStatus}` }), headers: {} });
    if (backend.duplicateRefreshFailure && request.method === "GET" && ["/api/v1/sessions", "/api/v1/projects", "/api/v1/status", "/api/v1/notifications", "/api/v1/approvals", "/api/v1/settings"].includes(path.pathname))
      return response({ status: 503, body: JSON.stringify({ detail: "isolated refresh unavailable" }), headers: {} });
    else if (request.method === "GET" && path.pathname.startsWith("/api/v1/operations/create-session/")) {
      const key = decodeURIComponent(path.pathname.split("/").at(-1) || "");
      result = backend.createOperationStatus?.key === key ? backend.createOperationStatus : { state: "unknown" };
    }
    else if (request.method === "GET" && path.pathname.startsWith("/api/v1/operations/prompt/")) {
      const key = decodeURIComponent(path.pathname.split("/").at(-1) || "");
      result = backend.promptOperationStatus?.key === key ? backend.promptOperationStatus : { state: "unknown" };
    }
    else if (request.method === "GET" && path.pathname.startsWith("/api/v1/operations/inject/")) {
      if (backend.injectStatusFailure) return response({ status: 503, body: JSON.stringify({ detail: "isolated injection status unavailable" }), headers: {} });
      const key = decodeURIComponent(path.pathname.split("/").at(-1) || "");
      result = backend.injectOperationStatus?.key === key ? backend.injectOperationStatus : { state: "unknown" };
    }
    if (request.method === "GET" && path.pathname === `/api/v1/sessions/${backend.sessionId}/model`) result = backend.sessionModelResolution || { sessionID: backend.sessionId, model: backend.sessionModel || "model-old", stored: backend.sessionModel || "model-old", source: "session" };
    else if (request.method === "PUT" && path.pathname === `/api/v1/sessions/${backend.sessionId}/model`) { backend.sessionModel = String(body?.model || ""); result = { sessionID: backend.sessionId, model: backend.sessionModel, stored: backend.sessionModel, source: "session" }; }
    else if (request.method === "GET" && path.pathname === "/api/v1/sessions") result = { items: backend.sessionId ? [{ id: backend.sessionId, title: backend.sessionTitle || "Session", cwd: backend.sessionCwd || "/session-workspace", model: backend.sessionModel || "model-old", mode: "plan", pinned: false, archived: false, updated_at: 1 }, ...(backend.otherSessions || []).map((item) => ({ ...item, cwd: "/session-workspace", model: "model-old", mode: "plan", pinned: false, archived: false, updated_at: 1 }))] : [] };
    else if (request.method === "GET" && path.pathname === "/api/v1/plans") result = { items: Object.values(backend.plans || {}).filter((plan) => plan.status === "awaiting_approval").map((plan) => ({ session: plan.session_id, version: plan.version, summary: plan.summary, steps: plan.steps.length, created_at: plan.created_at })) };
    else if (request.method === "GET" && /^\/api\/v1\/sessions\/[^/]+\/plan$/.test(path.pathname) && backend.plans?.[path.pathname.split("/")[4]]) result = backend.plans[path.pathname.split("/")[4]];
    else if (request.method === "GET" && path.pathname === `/api/v1/sessions/${backend.sessionId}`) {
      result = { id: backend.sessionId, title: backend.sessionTitle || "Session", cwd: backend.sessionCwd || "/session-workspace", model: backend.sessionModel || "model-old", mode: "plan", pinned: false, archived: false, updated_at: 1 };
      responseHeaders = { ETag: `"${backend.sessionEtag || "etag-1"}"` };
    }
    else if (request.method === "PATCH" && path.pathname === `/api/v1/sessions/${backend.sessionId}`) {
      if (backend.sessionPatchStatus === 412) return response({ status: 412, body: JSON.stringify({ title: "precondition failed", detail: "changed elsewhere" }), headers: {} });
      if (typeof body?.title === "string") backend.sessionTitle = body.title;
      backend.sessionModel = String(body?.model || backend.sessionModel || "model-old");
      backend.sessionEtag = "etag-2";
      result = { id: backend.sessionId, title: backend.sessionTitle || "Session", cwd: "/session-workspace", model: backend.sessionModel, mode: "plan", pinned: false, archived: false, updated_at: 2 };
      responseHeaders = { ETag: '"etag-2"' };
    }
    else if (request.method === "GET" && path.pathname === "/api/v1/sessions/archived") result = { items: [] };
    else if (request.method === "GET" && path.pathname === "/api/v1/trash") result = { items: [] };
    else if (request.method === "GET" && path.pathname === "/api/v1/projects") result = { items: backend.projects || [] };
    else if (request.method === "GET" && path.pathname === "/api/v1/status" && backend.statusFailure) return response({ status: 503, body: JSON.stringify({ detail: "isolated status failure" }), headers: {} });
    else if (request.method === "GET" && path.pathname === "/api/v1/status") result = { runs: backend.runs || [] };
    else if (request.method === "POST" && path.pathname === `/api/v1/sessions/${backend.sessionId}/promote`) {
      backend.promoteRequests ||= [];
      backend.promoteRequests.push({ body: body as Record<string, unknown> });
      const dryRun = body?.dryRun === true;
      const files = backend.promoteFiles || ["notes.txt", "report.txt"];
      if (!dryRun && backend.promoteCopiedFailure) {
        return response({ status: 500, body: JSON.stringify({ title: "promote failed", detail: "copying report.txt failed", copied: backend.promoteCopiedFailure }), headers: {} });
      }
      if (!dryRun) backend.sessionCwd = String(body?.projectPath || backend.sessionCwd || "");
      result = {
        sessionID: backend.sessionId,
        projectPath: String(body?.projectPath || ""),
        dryRun,
        files,
        conflicts: dryRun ? (backend.promoteConflicts || []) : [],
        overwritten: dryRun ? [] : (Array.isArray(body?.overwrite) ? body.overwrite : []),
        copied: dryRun ? [] : files,
        destinationHasGit: true,
        ...(!dryRun && backend.promoteCleanupWarning ? { cleanupWarning: backend.promoteCleanupWarning } : {}),
      };
    }
    else if (request.method === "POST" && /^\/api\/v1\/sessions\/[^/]+\/plan\/decision$/.test(path.pathname)) {
      const session = path.pathname.split("/")[4];
      (backend.planDecisions ||= []).push(body as Record<string, unknown>);
      if (backend.planNow) {
        backend.plans = { ...backend.plans, [session]: backend.planNow as never };
        backend.planNow = undefined;
        return response({ status: 409, body: JSON.stringify({ title: "競合しています", code: "plan_changed", detail: "a newer version of this plan was submitted" }), headers: {} });
      }
      result = { ...backend.plans![session], status: "approved" };
    }
    else if (request.method === "GET" && path.pathname === "/api/v1/schedules") result = { items: backend.schedules || [] };
    else if (path.pathname.endsWith("/workspace-association")) {
      backend.associationRequests ||= [];
      backend.associationRequests.push({ method: request.method, body: body as Record<string, unknown> | undefined });
      if (request.method === "GET") result = { projectPath: backend.associatedProject || "" };
      else if (request.method === "PUT") { backend.associatedProject = String(body?.projectPath || ""); result = { projectPath: backend.associatedProject }; }
      else if (request.method === "DELETE") { backend.associatedProject = ""; result = { projectPath: "" }; }
    }
    else if (request.method === "GET" && path.pathname === "/api/v1/notifications") result = { items: backend.notices || [] };
    else if (request.method === "POST" && path.pathname === "/api/v1/notifications/read-all") {
      backend.notices = (backend.notices || []).map((notice) => ({ ...notice, read_at: notice.read_at || Date.now() }));
      result = { updated: backend.notices.length };
    }
    else if (request.method === "POST" && /^\/api\/v1\/notifications\/\d+\/read$/.test(path.pathname)) {
      const id = Number(path.pathname.split("/").at(-2));
      backend.notices = (backend.notices || []).map((notice) => notice.id === id ? { ...notice, read_at: notice.read_at || Date.now() } : notice);
      result = { updated: true };
    }
    else if (request.method === "GET" && path.pathname === "/api/v1/approvals") result = { items: [] };
    else if (request.method === "GET" && path.pathname === "/api/v1/settings") result = { baseURL: "https://provider.example/v1", model: backend.missingSettingsModel ? "" : "model-old", profile: "test", apiKeySet: true, configSources: { model: backend.settingsModelSource || "default" } };
    else if (request.method === "GET" && path.pathname === "/api/v1/ui/settings") result = { notificationRetentionDays: 30, homeSections: ["tasks", "projects", "news"], restoreTabs: true, newsFeedURL: "" };
    else if (request.method === "GET" && path.pathname === "/api/v1/storage") {
      backend.storageReads = (backend.storageReads || 0) + 1;
      result = { page_size: 4096, page_count: 4, free_pages: 1, db_bytes: 16384, reclaim_bytes: 4096, sessions: 2, archived: 1, trashed: 0, messages: 7, message_bytes: 1536, projects: 3, agents: 1 };
    }
    else if (request.method === "GET" && path.pathname === "/api/v1/agents") {
      backend.agentReads = (backend.agentReads || 0) + 1;
      result = { items: backend.agents || [] };
    }
    else if (request.method === "GET" && path.pathname === "/api/v1/models") result = { items: backend.emptyModelCatalog ? [] : [
      { id: "model-old", name: "Old model", group: "Test", free: true, vision: true },
      { id: "model-new", name: "New model", group: "Test", free: true, vision: true },
    ] };
    else if (request.method === "POST" && path.pathname === "/api/v1/models/refresh") { backend.modelRefreshRequests = (backend.modelRefreshRequests || 0) + 1; result = { ids: ["model-old"] }; }
    else if (request.method === "GET" && path.pathname === "/api/v1/changes") result = { items: [] };
    else if (request.method === "GET" && path.pathname === "/api/v1/diff") result = { diff: "" };
    else if (request.method === "POST" && path.pathname === "/api/v1/attachments/render") {
      backend.attachmentRequests.push(body);
      if (backend.holdAttachment) await backend.holdAttachment;
      result = { rendered: `rendered:${String(body.prompt)}:${String(body.paths)}` };
    } else if (request.method === "POST" && path.pathname === "/api/v1/sessions") {
      const key = request.headers?.["Idempotency-Key"] || "";
      backend.sessionRequests.push({ body: body as Record<string, unknown>, key });
      if (backend.holdSession) await backend.holdSession.promise;
      backend.sessionId = "ses_0000000000000001";
      const created = typeof body?.cwd === "string" && body.cwd ? { id: backend.sessionId, cwd: body.cwd } : { id: backend.sessionId, cwd: "/isolated-workspaces/ses_0000000000000001", workspaceType: "temporary" };
      if (backend.loseSessionCreateResponse) {
        backend.loseSessionCreateResponse = false;
        backend.createOperationStatus = { key, state: "unknown" };
        throw new Error("synthetic response loss after thread creation");
      }
      backend.createOperationStatus = { key, state: "response-stored", httpStatus: 201, id: created.id, cwd: created.cwd };
      result = created;
    } else if (request.method === "POST" && path.pathname === "/api/v1/prompt") {
      const key = request.headers?.["Idempotency-Key"] || "";
      backend.promptRequests.push({ body: body as Record<string, unknown>, key });
      if (backend.loseFirstPromptResponse) {
        backend.loseFirstPromptResponse = false;
        backend.promptOperationStatus = { key, state: "unknown" };
        throw new Error("synthetic response loss after prompt admission");
      }
    } else if (request.method === "POST" && path.pathname === "/api/v1/inject") {
      const key = request.headers?.["Idempotency-Key"] || "";
      backend.injectRequests ||= [];
      backend.injectRequests.push({ body: body as Record<string, unknown>, key });
      if (backend.injectResponseStatus) {
        const status = backend.injectResponseStatus;
        backend.injectResponseStatus = undefined;
        backend.injectOperationStatus = { key, state: "response-stored", httpStatus: status };
        return response({ status, body: JSON.stringify({ title: "run is no longer active" }), headers: {} });
      }
      backend.injectOperationStatus = { key, state: "response-stored", httpStatus: 200 };
      if (backend.loseInjectResponse) {
        backend.loseInjectResponse = false;
        throw new Error("synthetic response loss after instruction injection");
      }
      result = { runID: String(body?.runID || ""), session: String(body?.session || ""), pending: 1 };
    } else if (request.method === "GET" && path.pathname === `/api/v1/sessions/${backend.sessionId}/messages`) result = { items: backend.messages || [] };
    else if (request.method === "GET" && path.pathname === "/api/v1/events/history") {
      const session = path.searchParams.get("session") || "";
      const since = Number(path.searchParams.get("since") || 0);
      const limit = Number(path.searchParams.get("limit") || 200);
      backend.eventHistoryRequests ||= [];
      backend.eventHistoryRequests.push({ session, since, limit });
      result = { items: (backend.eventHistoryRows || []).filter((event) => event.session === session && event.id > since).slice(0, limit) };
    }
    return response({ status: 200, body: JSON.stringify(result), headers: responseHeaders });
  };
  return () => { globalThis.fetch = originalFetch; };
}

function setValue(element: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement, value: string) {
  const prototype = element instanceof dom.window.HTMLInputElement
    ? dom.window.HTMLInputElement.prototype
    : element instanceof dom.window.HTMLSelectElement
      ? dom.window.HTMLSelectElement.prototype
      : dom.window.HTMLTextAreaElement.prototype;
  Object.getOwnPropertyDescriptor(prototype, "value")!.set!.call(element, value);
}

async function mountApp(sessionId?: string, reuseStoredPreferences = false) {
  if (!reuseStoredPreferences) {
    const appTabs = sessionId
      ? [{ id: "home", kind: "home" }, { id: `session:${sessionId}`, kind: "session", sessionId, cwd: "/session-workspace" }]
      : [{ id: "home", kind: "home" }, { id: "new:section-1", kind: "new", sectionId: "section-1" }];
    localStorage.setItem("createcode.workspace", JSON.stringify({
      restore: true,
      serverURL: "http://isolated.test",
      workspaceProject: "/old-workspace",
      workspace: false,
      appTabs,
      activeTabId: sessionId ? `session:${sessionId}` : "new:section-1",
    }));
  }
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const { default: App } = await import("./App.tsx");
  await act(async () => { root.render(createElement(App)); await new Promise((resolve) => setTimeout(resolve, 0)); });
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); localStorage.clear(); } };
}

function field(container: HTMLElement, name: string) {
  const node = container.querySelector(`[aria-label="${name}"]`) || document.querySelector(`[aria-label="${name}"]`);
  assert.ok(node, `missing ${name} field`);
  return node as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement;
}

async function waitForEnabledTrigger(selector: string, container: HTMLElement) {
  await act(async () => {
    const deadline = Date.now() + 1500;
    while (Date.now() < deadline) {
      const trigger = container.querySelector<HTMLButtonElement>(selector);
      if (trigger && !trigger.disabled) return;
      await new Promise((resolve) => setTimeout(resolve, 10));
    }
  });
  const trigger = container.querySelector<HTMLButtonElement>(selector);
  assert.ok(trigger && !trigger.disabled, `trigger ${selector} never became enabled`);
  return trigger;
}

async function openComposerMenu(container: HTMLElement) {
  const trigger = await waitForEnabledTrigger(".composer-plus-trigger", container);
  await act(async () => { trigger.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
}

async function chooseComposerMenu(container: HTMLElement, label: string) {
  await openComposerMenu(container);
  const item = [...document.querySelectorAll<HTMLButtonElement>(".composer-plus-menu [role='menuitem'], .composer-plus-menu [role='menuitemcheckbox']")]
    .find((button) => button.textContent?.includes(label));
  assert.ok(item, `missing composer menu item ${label}`);
  await act(async () => { item.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
}

async function openModelMenu(container: HTMLElement) {
  const trigger = await waitForEnabledTrigger(".composer-model-trigger", container);
  await act(async () => { trigger.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
}

async function change(container: HTMLElement, name: string, value: string) {
  const element = field(container, name);
  setValue(element, value);
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (element as unknown as Record<string, { onChange?: (event: { target: { value: string } }) => void }>)[key] : undefined;
  assert.ok(props?.onChange, `missing React change handler for ${name}`);
  await act(async () => { props.onChange!({ target: { value } }); });
}

async function waitForCondition(predicate: () => boolean, timeoutMs = 1500) {
  const deadline = Date.now() + timeoutMs;
  while (!predicate()) {
    if (Date.now() >= deadline) throw new Error("Timed out waiting for the UI condition.");
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}

async function check(container: HTMLElement, name: string, checked: boolean) {
  const element = field(container, name) as HTMLInputElement;
  element.checked = checked;
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (element as unknown as Record<string, { onChange?: (event: { target: { checked: boolean } }) => void }>)[key] : undefined;
  assert.ok(props?.onChange, `missing React change handler for ${name}`);
  await act(async () => { props.onChange!({ target: { checked } }); });
}

function freshBackend(): Backend {
  return { records: [], sessionRequests: [], promptRequests: [], attachmentRequests: [] };
}

test("New task starts without a workspace path or project candidate picker", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    assert.equal(app.container.querySelector('[aria-label="Workspace path"]'), null);
    assert.equal(app.container.querySelector('[aria-label="Workspace file paths"]'), null);
    assert.match(app.container.textContent || "", /private workspace is created when you send/);
  } finally { app.cleanup(); restoreFetch(); }
});

test("private New task attaches and securely recovers a local image with the first prompt", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Describe this picture");
    const input = field(app.container, "Choose files for the first message") as HTMLInputElement;
    const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
    const props = key ? (input as unknown as Record<string, { onChange?: (event: { currentTarget: { files: File[]; value: string } }) => void }>)[key] : undefined;
    assert.ok(props?.onChange, "local file input has a change handler");
    const bytes = new Uint8Array([1, 2, 3]);
    const file = { name: "reference.png", type: "image/png", size: bytes.length, arrayBuffer: async () => bytes.buffer } as unknown as File;
    await act(async () => { props.onChange!({ currentTarget: { files: [file], value: "selected" } }); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(app.container.querySelectorAll(".new-section-uploaded-attachments img").length, 1);
    await waitForCondition(() => !(field(app.container, "Start task") as HTMLButtonElement).disabled);
    await act(async () => { (field(app.container, "Start task") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 50)); });
    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.promptRequests.length, 1);
    assert.deepEqual(backend.promptRequests[0].body.inlineImages, [{ name: "reference.png", data: "AQID" }]);
    const saved = backend.recoveryWrites?.map((entry) => JSON.parse(entry.draft)).find((record) => record.phase === "creating-session");
    assert.equal(saved?.draft.attachments[0].data, "AQID", "the exact image payload is part of the encrypted recovery record before thread creation");
  } finally { app.cleanup(); restoreFetch(); }
});

test("private New task can stage an Office file before sending and extracts it locally for the first prompt", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Summarize this document");
    const input = field(app.container, "Choose files for the first message") as HTMLInputElement;
    const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
    const props = key ? (input as unknown as Record<string, { onChange?: (event: { currentTarget: { files: File[]; value: string } }) => void }>)[key] : undefined;
    assert.ok(props?.onChange);
    const bytes = new Uint8Array([0x50, 0x4b, 0x03, 0x04, 1, 2, 3]);
    const file = { name: "brief.docx", type: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", size: bytes.length, arrayBuffer: async () => bytes.buffer } as unknown as File;
    await act(async () => { props.onChange!({ currentTarget: { files: [file], value: "selected" } }); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(app.container.querySelector('[aria-label="Local files attached"]')?.textContent || "", /brief\.docx/);
    assert.equal(backend.attachmentRequests.length, 0, "selecting an Office file should not contact the server before the user sends");
    assert.equal(backend.sessionRequests.length, 0);
    assert.equal(backend.promptRequests.length, 0);
    await act(async () => { (field(app.container, "Start task") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 50)); });
    assert.equal(backend.attachmentRequests.length, 1);
    assert.deepEqual(backend.attachmentRequests[0].officeFiles, [{ name: "brief.docx", data: "UEsDBAECAw==" }]);
    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.promptRequests.length, 1);
    assert.match(String(backend.promptRequests[0].body.prompt), /rendered:Summarize this document/);
    assert.doesNotMatch(JSON.stringify(backend.promptRequests[0].body), /UEsDBAECAw==/, "Office bytes must go to the local extractor, not the model prompt");
    const saved = backend.recoveryWrites?.map((entry) => JSON.parse(entry.draft)).find((record) => record.phase === "creating-session");
    assert.equal(saved?.draft.attachments[0].kind, "office");
    assert.equal(saved?.draft.attachments[0].data, "UEsDBAECAw==", "the selected Office bytes must be preserved in encrypted recovery before thread creation");
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task keeps an image attached but blocks sending when the model's image support is unknown", async () => {
  const backend = freshBackend();
  backend.emptyModelCatalog = true;
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Describe this picture");
    const input = field(app.container, "Choose files for the first message") as HTMLInputElement;
    const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
    const props = key ? (input as unknown as Record<string, { onChange?: (event: { currentTarget: { files: File[]; value: string } }) => void }>)[key] : undefined;
    assert.ok(props?.onChange);
    const bytes = new Uint8Array([1, 2, 3]);
    const file = { name: "unknown-model.png", type: "image/png", size: bytes.length, arrayBuffer: async () => bytes.buffer } as unknown as File;
    await act(async () => { props.onChange!({ currentTarget: { files: [file], value: "selected" } }); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(app.container.textContent || "", /Image support for the selected model is not confirmed/);
    assert.equal(app.container.querySelectorAll(".new-section-uploaded-attachments img").length, 1);
    assert.equal((field(app.container, "Start task") as HTMLButtonElement).disabled, true);
    assert.equal(backend.sessionRequests.length, 0);
    assert.equal(backend.promptRequests.length, 0);
  } finally { app.cleanup(); restoreFetch(); }
});

test("a new conversation opened from a project starts in that project folder", async () => {
  const projectPath = "/project/repo";
  const backend: Backend = { ...freshBackend(), projects: [{ path: projectPath, name: "repo", sessions: 0 }] };
  localStorage.setItem("createcode.workspace", JSON.stringify({
    restore: true,
    serverURL: "http://isolated.test",
    workspaceProject: projectPath,
    workspace: false,
    appTabs: [{ id: "home", kind: "home" }, { id: `project:${projectPath}`, kind: "project", path: projectPath }],
    activeTabId: `project:${projectPath}`,
  }));
  const restoreFetch = installBackend(backend);
  const app = await mountApp(undefined, true);
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    const create = app.container.querySelector<HTMLButtonElement>(".nh-project-actions .primary")!;
    assert.match(create.textContent || "", /New thread in this project/);
    await act(async () => create.click());
    assert.match(app.container.querySelector(".new-section-project-context")?.textContent || "", /This conversation will use the selected project folder/);
    assert.equal(app.container.querySelector(".new-section-project-context code")?.textContent, projectPath);
    await change(app.container, "New task", "Add a project-local README note");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 300)));
    await act(async () => { (field(app.container, "Start task") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 50)); });
    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.sessionRequests[0].body.cwd, projectPath);
    assert.equal(backend.sessionRequests[0].body.workspaceType, undefined);
    assert.equal(backend.promptRequests.length, 1);
    assert.equal(backend.promptRequests[0].body.cwd, projectPath);
  } finally { app.cleanup(); restoreFetch(); }
});

test("closing an untouched New thread does not restore an empty draft", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const originalRAF = globalThis.requestAnimationFrame;
  globalThis.requestAnimationFrame = (callback) => { setTimeout(() => callback(0), 0); return 1; };
  const app = await mountApp();
  let secondRoot: ReturnType<typeof createRoot> | undefined;
  let secondContainer: HTMLDivElement | undefined;
  let firstUnmounted = false;
  try {
    const tab = app.container.querySelector<HTMLButtonElement>('[data-tab-id="new:section-1"]')!;
    const close = tab.closest(".app-tab")?.querySelector<HTMLButtonElement>('button[aria-label^="Close"]');
    assert.ok(close);
    await act(async () => {
      close.click();
      await new Promise((resolve) => setTimeout(resolve, 300));
    });

    assert.equal(tab.isConnected, false);
    assert.equal(backend.records.length, 0);
    const saved = JSON.parse(localStorage.getItem("createcode.workspace") || "{}");
    assert.equal(saved.appTabs.some((item: { kind?: string }) => item.kind === "new"), false);

    act(() => app.root.unmount());
    app.container.remove();
    firstUnmounted = true;
    secondContainer = document.createElement("div");
    document.body.append(secondContainer);
    secondRoot = createRoot(secondContainer);
    const { default: App } = await import("./App.tsx");
    await act(async () => { secondRoot!.render(createElement(App)); await new Promise((resolve) => setTimeout(resolve, 50)); });
    assert.equal(secondContainer.querySelector('[data-tab-id^="new:"]'), null);
  } finally {
    if (secondRoot) act(() => secondRoot!.unmount());
    secondContainer?.remove();
    if (!firstUnmounted) { act(() => app.root.unmount()); app.container.remove(); }
    localStorage.clear();
    restoreFetch();
    globalThis.requestAnimationFrame = originalRAF;
  }
});

test("closing a New thread preserves a selected model when the server has no default model", async () => {
  const backend: Backend = { ...freshBackend(), missingSettingsModel: true };
  const restoreFetch = installBackend(backend);
  const originalRAF = globalThis.requestAnimationFrame;
  globalThis.requestAnimationFrame = (callback) => { setTimeout(() => callback(0), 0); return 1; };
  const app = await mountApp();
  let firstUnmounted = false;
  let secondRoot: ReturnType<typeof createRoot> | undefined;
  let secondContainer: HTMLDivElement | undefined;
  try {
    await openModelMenu(app.container);
    await change(app.container, "Model", "model-new");
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 300)); });
    const saved = backend.records.find((record) => record.path === "new-sections/section-1.json");
    assert.ok(saved);
    assert.equal(JSON.parse(saved.draft).draft.model, "model-new");

    const tab = app.container.querySelector<HTMLButtonElement>('[data-tab-id="new:section-1"]')!;
    const close = tab.closest(".app-tab")?.querySelector<HTMLButtonElement>('button[aria-label^="Close"]');
    assert.ok(close);
    await act(async () => { close.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(tab.isConnected, false);
    assert.equal(backend.records.some((record) => record.path === "new-sections/section-1.json"), true);

    act(() => app.root.unmount());
    app.container.remove();
    firstUnmounted = true;
    secondContainer = document.createElement("div");
    document.body.append(secondContainer);
    secondRoot = createRoot(secondContainer);
    const { default: App } = await import("./App.tsx");
    await act(async () => { secondRoot!.render(createElement(App)); await new Promise((resolve) => setTimeout(resolve, 50)); });
    const restoredTab = secondContainer.querySelector<HTMLButtonElement>('[data-tab-id="new:section-1"]');
    assert.ok(restoredTab);
    await act(async () => { restoredTab.click(); });
    await openModelMenu(secondContainer);
    assert.equal((field(secondContainer, "Model") as HTMLSelectElement).value, "model-new");
  } finally {
    if (secondRoot) act(() => secondRoot!.unmount());
    secondContainer?.remove();
    if (!firstUnmounted) { act(() => app.root.unmount()); app.container.remove(); }
    localStorage.clear();
    restoreFetch();
    globalThis.requestAnimationFrame = originalRAF;
  }
});

test("notification bell opens a floating list and marks notifications read without switching tabs", async () => {
  const backend = freshBackend();
  backend.notices = [{ id: 7, session: "", type: "task.completed", payload: "A test task finished", created_at: Date.now(), read_at: 0 }];
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    const newTaskTab = app.container.querySelector<HTMLButtonElement>("[data-tab-id='new:section-1']")!;
    assert.equal(newTaskTab.getAttribute("aria-selected"), "true");
    const bell = app.container.querySelector<HTMLButtonElement>(".header-notifications")!;
    await act(async () => bell.click());
    assert.equal(bell.getAttribute("aria-expanded"), "true");
    const popover = document.querySelector('[role="dialog"][aria-label="Notifications"]');
    assert.ok(popover);
    assert.match(popover.textContent || "", /A test task finished/);
    assert.equal(newTaskTab.getAttribute("aria-selected"), "true");

    const markAll = [...popover.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Mark all read"));
    assert.ok(markAll);
    await act(async () => { markAll.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.ok(backend.requests?.some((request) => request.method === "POST" && request.path === "/api/v1/notifications/read-all"));
    assert.match(popover.textContent || "", /0 unread/);
    assert.equal(newTaskTab.getAttribute("aria-selected"), "true");

    await act(async () => window.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    assert.equal(document.querySelector('[role="dialog"][aria-label="Notifications"]'), null);
    assert.equal(document.activeElement, bell);
  } finally { app.cleanup(); restoreFetch(); }
});

test("Settings loads thread administration only when its category is opened", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    const category = [...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent?.includes("Threads and data"));
    assert.ok(category);
    assert.equal(backend.requests?.some((request) => request.path.endsWith("/sessions/archived")), false);
    await act(async () => { category.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.ok(backend.requests?.some((request) => request.method === "GET" && request.path.endsWith("/sessions/archived")));
    assert.ok(backend.requests?.some((request) => request.method === "GET" && request.path.endsWith("/trash")));
    assert.match(app.container.textContent || "", /No archived threads\./);
    assert.match(app.container.textContent || "", /Trash is empty\./);
  } finally { app.cleanup(); restoreFetch(); }
});

test("Connection settings explain the token source and loopback-only desktop HTTP flow", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    assert.match(app.container.textContent || "", /Only loopback URLs \(127\.0\.0\.1\)\. For a remote server, use a local tunnel\./);

    assert.match(app.container.querySelector(".settings-connection-status")?.textContent || "", /^(Connected|Not connected)/);
    assert.match(app.container.textContent || "", /Where do I get the access token\?/);
    assert.match(app.container.textContent || "", /Enter it again after restarting the app/);
    assert.match(app.container.textContent || "", /server operator configures CREATECODE_SERVE_TOKEN/);
    assert.match(app.container.textContent || "", /CreateCode cannot issue or recover a server token/);
    assert.match(app.container.textContent || "", /this screen does not create the tunnel/i);
  } finally { app.cleanup(); restoreFetch(); }
});

test("Settings search mounts a matching lazy category without requiring a category click", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    assert.equal(app.container.querySelectorAll('[aria-keyshortcuts="Control+Comma"]').length, 1);
    assert.equal(app.container.querySelector("button.connection-status"), null);
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    await change(app.container, "Search all settings", "agent definitions");
    assert.equal(backend.agentReads, 2);
    assert.match(app.container.textContent || "", /No custom agents configured/);
    assert.equal(app.container.querySelector('dialog [role="tab"][aria-selected="true"]')?.textContent, "Agents");
  } finally { app.cleanup(); restoreFetch(); }
});

test("Choosing a text size in Appearance changes --app-text-scale and stores it", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    const category = [...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent?.includes("Appearance"));
    assert.ok(category);
    await act(async () => { category.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const select = [...app.container.querySelectorAll<HTMLSelectElement>(".settings-content select")].find((element) => element.getAttribute("aria-describedby") === "settings-text-size-help");
    assert.ok(select, "the text size select is shown in Appearance");
    assert.equal(select.value, "100");
    assert.equal(document.documentElement.style.getPropertyValue("--app-text-scale"), "1");
    const key = Object.keys(select).find((name) => name.startsWith("__reactProps$"));
    const props = key ? (select as unknown as Record<string, { onChange?: (event: { target: { value: string } }) => void }>)[key] : undefined;
    assert.ok(props?.onChange, "the text size select has a change handler");
    await act(async () => { props.onChange!({ target: { value: "130" } }); });
    assert.equal(document.documentElement.style.getPropertyValue("--app-text-scale"), "1.3");
    assert.equal(document.documentElement.dataset.textSize, "130");
    assert.equal(localStorage.getItem("createcode.textSize.v1"), "130");
    assert.equal(select.value, "130");
  } finally {
    app.cleanup();
    restoreFetch();
    document.documentElement.style.removeProperty("--app-text-scale");
    delete document.documentElement.dataset.textSize;
  }
});

test("Settings loads read-only storage measurements only when Usage and storage is opened", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    assert.equal(backend.storageReads, undefined);
    const category = [...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent === "Threads and data")!;
    assert.ok(category);
    await act(async () => { category.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.storageReads, 1);
    assert.match(app.container.textContent || "", /Database size/);
    assert.match(app.container.textContent || "", /Provider and model token totals, costs, budget controls, and cache usage are not available/);
  } finally { app.cleanup(); restoreFetch(); }
});

test("Models settings loads the provider catalog lazily and checks live availability only on request", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    assert.equal(backend.modelRefreshRequests, undefined);
    const category = [...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent === "Models")!;
    await act(async () => { category.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(app.container.textContent || "", /provider\.example/);
    assert.match(app.container.textContent || "", /Old model/);
    assert.equal(backend.modelRefreshRequests, undefined);
    const custom = app.container.querySelector('[data-provider="custom"]')!;
    await act(async () => { custom.querySelector<HTMLButtonElement>(".pv-toggle")!.click(); });
    const check = [...custom.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "Check")!;
    await act(async () => { check.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.modelRefreshRequests, 1);
    assert.match(custom.textContent || "", /Connected/);
    assert.match(custom.textContent || "", /Models listed: 1/);
  } finally { app.cleanup(); restoreFetch(); }
});

test("Agent picker loads definitions while management remains lazy until its category is opened", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => { (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click(); });
    assert.equal(backend.agentReads, 1);
    const category = [...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent === "Agents")!;
    assert.ok(category);
    await act(async () => { category.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.agentReads, 2);
    assert.match(app.container.textContent || "", /No custom agents configured/);
    await act(async () => { [...app.container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "New agent")!.click(); });
    await change(app.container, "Agent name", "draft-agent");
    const storage = [...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent === "Threads and data")!;
    await act(async () => { storage.click(); });
    await act(async () => { category.click(); });
    assert.equal((app.container.querySelector('[aria-label="Agent name"]') as HTMLInputElement).value, "draft-agent");
  } finally { app.cleanup(); restoreFetch(); }
});

test("run status failure remains distinct from an empty run history", async () => {
  const backend: Backend = { ...freshBackend(), statusFailure: true, sessionId: "session-status-failed" };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("session-status-failed");
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    assert.match(app.container.textContent || "", /Run history refresh failed/);
    assert.equal(app.container.querySelector('[aria-label="Run history"]'), null);
  } finally { app.cleanup(); restoreFetch(); }
});

test("total API transport loss disconnects and stops background polling", async () => {
  const backend = { ...freshBackend(), sessionId: "session-offline-recovery" };
  const restoreFetch = installBackend(backend);
  const originalSetInterval = globalThis.setInterval;
  const originalClearInterval = globalThis.clearInterval;
  const intervals = new Map<number, { callback: TimerHandler; delay: number }>();
  let nextIntervalID = 0;
  globalThis.setInterval = ((callback: TimerHandler, delay?: number) => {
    const id = ++nextIntervalID;
    intervals.set(id, { callback, delay: delay || 0 });
    return id as unknown as ReturnType<typeof setInterval>;
  }) as unknown as typeof globalThis.setInterval;
  globalThis.clearInterval = ((id: ReturnType<typeof setInterval>) => {
    intervals.delete(id as unknown as number);
  }) as typeof globalThis.clearInterval;
  let app: Awaited<ReturnType<typeof mountApp>> | undefined;
  try {
    TestEventSource.instances.length = 0;
    app = await mountApp();
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    const fullRefresh = [...intervals.values()].find((interval) => interval.delay === 30000);
    assert.ok(fullRefresh, "expected the connected full-refresh timer");
    assert.ok([...intervals.values()].some((interval) => interval.delay === 10000), "expected the connected run-state timer");

    backend.transportUnavailable = true;
    await act(async () => {
      if (typeof fullRefresh.callback === "function") fullRefresh.callback();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });

    assert.match(app.container.textContent || "", /Reconnecting to the configured server/);
    assert.equal([...intervals.values()].some((interval) => interval.delay === 10000 || interval.delay === 30000), false);
    const requestCount = backend.requests?.length;
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    assert.equal(backend.requests?.length, requestCount, "offline UI should not keep issuing periodic API requests");

    const connectionChecksBeforeRecovery = backend.connectionRequests || 0;
    backend.transportUnavailable = false;
    await act(async () => new Promise((resolve) => setTimeout(resolve, 1100)));
    assert.ok((backend.connectionRequests || 0) > connectionChecksBeforeRecovery, "the disconnected UI should probe again and reconnect when the server returns");
    const recoveredStream = TestEventSource.instances.at(-1);
    assert.ok(recoveredStream, "reconnection should restore the event stream without a page reload");
    await act(async () => { recoveredStream.open(); await new Promise((resolve) => setTimeout(resolve, 20)); });
    assert.ok(app.container.querySelector('[aria-label="Server connected"]'), "the same mounted UI should report the recovered server connection");
    assert.equal(app.container.querySelector(".composer-connection.offline"), null, "the offline warning should clear after recovery");
    assert.equal(backend.sessionRequests.length, 0, "reconnection must not create another thread");
    assert.equal(backend.promptRequests.length, 0, "reconnection must not replay a prompt");
  } finally {
    app?.cleanup();
    globalThis.setInterval = originalSetInterval;
    globalThis.clearInterval = originalClearInterval;
    restoreFetch();
  }
});

test("a 401 on a required API route asks for authentication and disables new work", async () => {
  const backend: Backend = { ...freshBackend(), apiFailureByPath: { "/api/v1/approvals": 401 } };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    assert.match(app.container.textContent || "", /Authentication failed\. Check your server token, then reconnect\./);
    assert.equal((app.container.querySelector('[aria-label="Start task"]') as HTMLButtonElement).disabled, true);
    assert.equal(backend.connectionRequests, 1, "an authentication error does not retry with the same credentials");
  } finally { app.cleanup(); restoreFetch(); }
});

for (const status of [403, 503]) {
  test(`a route-level ${status} keeps the server connected and other controls usable`, async () => {
    const backend: Backend = { ...freshBackend(), apiFailureByPath: { "/api/v1/approvals": status } };
    const restoreFetch = installBackend(backend);
    const app = await mountApp();
    try {
      await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
      assert.ok(app.container.querySelector('[aria-label="Some API functions unavailable"]'));
      assert.equal(app.container.querySelector('[aria-label="Authentication required"]'), null);
      assert.ok(app.container.querySelector('[aria-label="Start task"]'), "the rest of the connected workspace remains usable");
      assert.equal(backend.connectionRequests, 1, "route-level failure does not trigger credential reconnection");
    } finally { app.cleanup(); restoreFetch(); }
  });
}

test("a 429 keeps the workspace on screen and shows one busy line instead of the raw error", async () => {
  const limited = Object.fromEntries(["/api/v1/sessions", "/api/v1/projects", "/api/v1/status", "/api/v1/notifications", "/api/v1/approvals", "/api/v1/settings"].map((path) => [path, 429]));
  const backend: Backend = { ...freshBackend(), apiFailureByPath: limited };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    const busy = app.container.querySelector(".server-busy-banner[role=status]");
    assert.ok(busy, "a busy server gets one status line");
    assert.match(busy.textContent || "", /The server is limiting requests \(429\)\. Retrying in \d+ s\./);
    assert.ok(busy.querySelector("button.text-button"), "the line offers Retry now");
    assert.equal(app.container.querySelector(".disconnected"), null, "no first-run 'Connect a server' screen");
    assert.doesNotMatch(app.container.textContent || "", /A workspace for your next idea/);
    assert.equal(app.container.querySelector(".error-banner"), null, "the raw 429 text is not shown as an error");
    assert.ok(app.container.querySelector('[aria-label="Server busy; retrying"]'));
    assert.equal(backend.connectionRequests, 1, "a busy server is not treated as a lost connection");
  } finally { app.cleanup(); restoreFetch(); }
});

test("an SSE reconnect keeps the stream cursor and refreshes live notifications without a page reload", async () => {
  const backend: Backend = { ...freshBackend(), sessionId: "session-stream-reconnect" };
  const restoreFetch = installBackend(backend);
  TestEventSource.instances.length = 0;
  const app = await mountApp("session-stream-reconnect");
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    const first = TestEventSource.instances[TestEventSource.instances.length - 1];
    assert.ok(first);
    await act(async () => { first.open(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const connectionChecksBeforeError = backend.connectionRequests || 0;
    const historyReadsBeforeError = backend.eventHistoryRequests?.length || 0;

    await act(async () => { first.fail(); });
    await act(async () => new Promise((resolve) => setTimeout(resolve, 1100)));

    assert.ok((backend.connectionRequests || 0) > connectionChecksBeforeError, "SSE retry should check whether the API is back");
    assert.equal(TestEventSource.instances.length, 1, "a healthy API keeps the current EventSource so its Last-Event-ID cursor survives");
    const reopened = TestEventSource.instances[TestEventSource.instances.length - 1];
    assert.equal(reopened, first);
    backend.eventHistoryRows = [{
      id: 42,
      session: "session-stream-reconnect",
      type: "notice",
      payload: JSON.stringify({ status: "recovered", message: "Recovered event after stream gap" }),
      ts: 1,
    }];
    await act(async () => { reopened.open(); await new Promise((resolve) => setTimeout(resolve, 20)); });
    assert.equal(reopened.readyState, TestEventSource.OPEN);
    assert.ok((backend.eventHistoryRequests?.length || 0) > historyReadsBeforeError, "opening the replacement stream reloads durable thread history");
    assert.ok(backend.eventHistoryRequests?.some((request) => request.session === "session-stream-reconnect" && request.since === 0), "the recovery fetch starts from the saved history cursor");
    assert.ok(app.container.querySelector('[data-event-id="42"]'), "the event missed during the SSE gap is rendered after resynchronization");

    backend.notices = [{ id: 43, session: "session-stream-reconnect", type: "error", payload: "Recovered error notice", created_at: Date.now(), read_at: 0 }];
    await act(async () => {
      reopened.dispatch("notice", JSON.stringify({ id: 43, runID: "run-failed", status: "failed" }), "43");
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.ok(app.container.querySelector(".notification-indicator"), "a live notification event refreshes the unread notification badge");
  } finally { app.cleanup(); restoreFetch(); }
});

test("Goal only comes from the newest run and does not inherit an older run goal", async () => {
  const backend: Backend = {
    ...freshBackend(),
    sessionId: "session-goal-history",
    runs: [
      { ID: "newest", SessionID: "session-goal-history", Status: "completed", Prompt: "Current task", Goal: "", CWD: "/session-workspace", Error: "", UpdatedAt: 20 },
      { ID: "older", SessionID: "session-goal-history", Status: "completed", Prompt: "Older task", Goal: "Old objective", CWD: "/session-workspace", Error: "", UpdatedAt: 10 },
    ],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("session-goal-history");
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await chooseComposerMenu(app.container, "Goal and automatic continuation");
    assert.equal((field(app.container, "Goal") as HTMLTextAreaElement).value, "", "an older Run goal is not copied into the new-run composer");
  } finally { app.cleanup(); restoreFetch(); }
});

test("duplicate recovery records for one New task do not block unrelated drafts", async () => {
  const backend = freshBackend();
  const startedAt = "2026-10-18T00:00:00.000Z";
  const originalText = "Recover this submitted task";
  const renderedPrompt = "Recover this submitted task";
  const common = {
    version: 1,
    sectionId: "section-1",
    createdAt: startedAt,
    createRequest: { key: "create-key", startedAt, signature: '{"title":"Recover this submitted task","model":"model-old","workspaceType":"temporary"}', renderedPrompt },
    firstPrompt: { key: "prompt-key", startedAt: "", originalText, renderedPrompt, mode: "plan", effort: "", sessionId: "session-recovered" },
  };
  const oldRecord = {
    ...common,
    workspace: "pending:section-1",
    draft: { text: originalText, cwd: "", files: "", model: "model-old", mode: "plan", effort: "" },
    phase: "creating-session",
    firstPrompt: { ...common.firstPrompt, sessionId: "" },
  };
  const newRecord = {
    ...common,
    workspace: "/isolated-workspaces/session-recovered",
    draft: { text: originalText, cwd: "/isolated-workspaces/session-recovered", files: "", model: "model-old", mode: "plan", effort: "" },
    phase: "session-created",
  };
  const unrelated = {
    version: 1, sectionId: "section-2", workspace: "pending:section-2", phase: "draft", createdAt: startedAt,
    draft: { text: "Keep this independent draft", cwd: "", files: "", model: "model-old", mode: "plan", effort: "" },
  };
  backend.records = [
    { id: "legacy-pending", server: "isolated-test-scope", workspace: oldRecord.workspace, path: "new-sections/section-1.json", draft: JSON.stringify(oldRecord), base: "", etag: "new-section-v1", version: 1, updatedAt: startedAt, kind: "new-section" },
    { id: "legacy-workspace", server: "isolated-test-scope", workspace: newRecord.workspace, path: "new-sections/section-1.json", draft: JSON.stringify(newRecord), base: "", etag: "new-section-v1", version: 1, updatedAt: startedAt, kind: "new-section" },
    { id: "unrelated", server: "isolated-test-scope", workspace: unrelated.workspace, path: "new-sections/section-2.json", draft: JSON.stringify(unrelated), base: "", etag: "new-section-v1", version: 1, updatedAt: startedAt, kind: "new-section" },
  ];
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 50)));
    assert.doesNotMatch(app.container.textContent || "", /Secure New task recovery is unavailable/);
    assert.equal(backend.records.filter((record) => record.path === "new-sections/section-1.json").length, 1);
    assert.equal(backend.records.find((record) => record.path === "new-sections/section-1.json")?.workspace, "pending:section-1");
    const secondTab = app.container.querySelector<HTMLElement>("[data-tab-id='new:section-2']");
    assert.ok(secondTab);
    await act(async () => secondTab!.click());
    assert.equal((field(app.container, "New task") as HTMLTextAreaElement).value, "Keep this independent draft");
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task shows one shared refresh error instead of repeating it in the page", async () => {
  const backend: Backend = { ...freshBackend(), duplicateRefreshFailure: true };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    assert.equal(app.container.querySelectorAll(".error-banner[role=alert]").length, 1);
    assert.equal(app.container.querySelector(".new-section-view [role=alert]"), null);
    const error = app.container.querySelector(".error-banner span")?.textContent || "";
    assert.equal(error.split(" · ").length, 1);
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task explains that a model must be chosen after connecting when no models are available", async () => {
  const backend: Backend = { ...freshBackend(), emptyModelCatalog: true, missingSettingsModel: true };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await openModelMenu(app.container);
    const model = field(app.container, "Model") as HTMLSelectElement;
    assert.equal(model.options.length, 1);
    assert.equal(model.options[0].textContent, "Choose a model after connecting");
    const connectProvider = [...app.container.querySelectorAll("button")].find((button) => button.textContent?.trim() === "Connect an AI provider");
    assert.ok(connectProvider, "empty model catalog should offer a direct provider setup route");
    await act(async () => { connectProvider!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(app.container.querySelector('.settings-dialog [role="tab"][aria-selected="true"]')?.textContent?.trim(), "Models");
    assert.match(app.container.querySelector(".settings-dialog")?.textContent || "", /Providers/);
  } finally { app.cleanup(); restoreFetch(); }
});

test("existing conversations offer provider setup only after a confirmed empty model catalog", async () => {
  const backend: Backend = { ...freshBackend(), sessionId: "empty-model-session", emptyModelCatalog: true };
  const restoreFetch = installBackend(backend);
  const app = await mountApp(backend.sessionId);
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    const connectProvider = [...app.container.querySelectorAll("button")].find((button) => button.textContent?.trim() === "Connect an AI provider");
    assert.ok(connectProvider);
    await act(async () => { connectProvider!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(app.container.querySelector('.settings-dialog [role="tab"][aria-selected="true"]')?.textContent?.trim(), "Models");
  } finally { app.cleanup(); restoreFetch(); }
});

test("provider setup is not offered when the model catalog request fails", async () => {
  const backend: Backend = { ...freshBackend(), apiFailureByPath: { "/api/v1/models": 503 } };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    assert.equal([...app.container.querySelectorAll("button")].some((button) => button.textContent?.trim() === "Connect an AI provider"), false);
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task explains secure recovery failure and keeps sending disabled", async () => {
  const backend: Backend = { ...freshBackend(), recoveryUnavailable: true };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    const page = app.container.querySelector(".new-section-view")!;
    assert.match(page.textContent || "", /Sending is disabled because secure draft recovery is unavailable/);
    assert.ok(page.querySelector("details summary"));
    assert.equal((field(app.container, "Start task") as HTMLButtonElement).disabled, true);
  } finally { app.cleanup(); restoreFetch(); }
});

test("project association is a manual metadata change and does not change the thread workspace", async () => {
  const backend: Backend = {
    ...freshBackend(), sessionId: "session-association", projects: [{ path: "/project/repo", name: "repo", sessions: 1 }], associationRequests: [],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("session-association");
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await act(async () => { (field(app.container, "Thread options") as unknown as HTMLButtonElement).click(); });
    assert.equal((field(app.container, "Associated project") as HTMLSelectElement).value, "");
    await change(app.container, "Associated project", "/project/repo");
    assert.equal(backend.associatedProject, "/project/repo");
    assert.equal(backend.associationRequests?.at(-1)?.method, "PUT");
    assert.equal(app.container.querySelector(".conversation-session-info-value[title]")?.textContent, "/session-workspace");
    await change(app.container, "Associated project", "");
    assert.equal(backend.associatedProject, "");
    assert.equal(backend.associationRequests?.at(-1)?.method, "DELETE");
  } finally { app.cleanup(); restoreFetch(); }
});

test("renames a thread inline with Enter and Escape, sends If-Match, and reloads after a 412 conflict", async () => {
  const backend: Backend = { ...freshBackend(), sessionId: "session-rename" };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("session-rename");
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await act(async () => { (field(app.container, "Thread options") as unknown as HTMLButtonElement).click(); });
    const renameButton = () => [...app.container.querySelectorAll("button")].find((button) => button.textContent === "Rename thread")!;
    assert.ok(renameButton());
    await act(async () => { renameButton().click(); });
    const input = app.container.querySelector<HTMLInputElement>(".name-form-input")!;
    assert.ok(input);
    assert.equal(document.activeElement, input, "the rename input takes focus so the menu stays keyboard-only");
    await change(app.container, "Thread name", "Renamed thread");
    await act(async () => { input.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const patch = (backend.requests || []).find((request) => request.method === "PATCH")!;
    assert.ok(patch);
    assert.equal(patch.headers?.["If-Match"], '"etag-1"');
    assert.deepEqual(JSON.parse(patch.body || "{}"), { title: "Renamed thread" });
    assert.equal(backend.sessionTitle, "Renamed thread");
    assert.equal(app.container.querySelector(".name-form-input"), null);
    assert.match(app.container.querySelector(".session-link")?.textContent || "", /Renamed thread/, "the sidebar updates the thread name");
    assert.equal(renameButton().tabIndex, 0, "the menu returns to the rename button");
    assert.equal((app.container.querySelector(".name-form-actions button") as HTMLButtonElement | null), null, "Save and Cancel buttons are native focusable buttons only while editing");

    const patchCount = () => (backend.requests || []).filter((request) => request.method === "PATCH").length;
    const beforeEscape = patchCount();
    await act(async () => { renameButton().click(); });
    const escapeInput = app.container.querySelector<HTMLInputElement>(".name-form-input")!;
    const renameActions = [...app.container.querySelectorAll<HTMLButtonElement>(".name-form-actions button")];
    assert.equal(renameActions.length, 2);
    assert.ok(renameActions.every((button) => button.tabIndex === 0 && !button.disabled), "Save and Cancel stay in the Tab order while editing");
    await change(app.container, "Thread name", "Should not save");
    await act(async () => { escapeInput.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })); });
    assert.equal(patchCount(), beforeEscape, "Escape cancels without saving");
    assert.equal(app.container.querySelector(".name-form-input"), null);
    assert.ok(app.container.querySelector("#conversation-options-popover"), "Escape cancels the rename without closing the menu");
    assert.equal(backend.sessionTitle, "Renamed thread");

    backend.sessionPatchStatus = 412;
    await act(async () => { renameButton().click(); });
    const conflictInput = app.container.querySelector<HTMLInputElement>(".name-form-input")!;
    await change(app.container, "Thread name", "Conflicting rename");
    const listGetsBefore = (backend.requests || []).filter((request) => request.method === "GET" && request.path.startsWith("/api/v1/sessions?")).length;
    await act(async () => { conflictInput.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(app.container.querySelector('[role="alert"]')?.textContent || "", /changed elsewhere/i);
    await act(async () => { await waitForCondition(() => (backend.requests || []).filter((request) => request.method === "GET" && request.path.startsWith("/api/v1/sessions?")).length > listGetsBefore); });
    assert.equal(backend.sessionTitle, "Renamed thread");
  } finally { app.cleanup(); restoreFetch(); }
});

test("moves a temporary thread into a project only after conflicts are explicitly overwritten", async () => {
  const backend: Backend = {
    ...freshBackend(),
    sessionId: "session-promote",
    sessionCwd: "C:\\temp\\CreateCode\\workspaces\\ses_0123456789abcdef",
    projects: [{ path: "/project/repo", name: "repo", sessions: 0 }],
    promoteConflicts: ["report.txt"],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("session-promote");
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await act(async () => { (field(app.container, "Thread options") as unknown as HTMLButtonElement).click(); });
    const promoteButton = [...app.container.querySelectorAll("button")].find((button) => button.textContent === "Move to project…");
    assert.ok(promoteButton, "temporary threads offer moving to a project");
    await act(async () => { promoteButton.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await waitForCondition(() => (backend.promoteRequests || []).length === 1);
    const dialog = app.container.querySelector<HTMLElement>(".promote-dialog")!;
    assert.ok(dialog);
    assert.deepEqual(backend.promoteRequests?.[0].body, { projectPath: "/project/repo", dryRun: true });
    assert.match(dialog.textContent || "", /notes\.txt/);
    assert.match(dialog.textContent || "", /report\.txt/);
    assert.match(dialog.textContent || "", /uncommitted changes/i);
    assert.match(dialog.textContent || "", /cannot rewind to them/i);
    const confirm = () => [...dialog.querySelectorAll("button")].find((button) => button.textContent === "Move to project") as HTMLButtonElement;
    assert.equal(confirm().disabled, true, "a conflicting file blocks the move until overwrite is chosen");
    await check(dialog, "Overwrite report.txt", true);
    assert.equal(confirm().disabled, false);
    await act(async () => { confirm().click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await waitForCondition(() => (backend.promoteRequests || []).length === 2);
    assert.deepEqual(backend.promoteRequests?.[1].body, { projectPath: "/project/repo", dryRun: false, overwrite: ["report.txt"] });
    assert.match(dialog.textContent || "", /Moved the thread to \/project\/repo/);
    assert.equal(backend.sessionCwd, "/project/repo");
  } finally { app.cleanup(); restoreFetch(); }
});

test("keeps the thread temporary and lists copied files when promotion fails midway", async () => {
  const backend: Backend = {
    ...freshBackend(),
    sessionId: "session-promote-fail",
    sessionCwd: "C:\\temp\\CreateCode\\workspaces\\ses_1123456789abcdef",
    projects: [{ path: "/project/repo", name: "repo", sessions: 0 }],
    promoteCopiedFailure: ["notes.txt"],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("session-promote-fail");
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await act(async () => { (field(app.container, "Thread options") as unknown as HTMLButtonElement).click(); });
    const promoteButton = [...app.container.querySelectorAll("button")].find((button) => button.textContent === "Move to project…")!;
    await act(async () => { promoteButton.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await waitForCondition(() => (backend.promoteRequests || []).length === 1);
    const dialog = app.container.querySelector<HTMLElement>(".promote-dialog")!;
    const confirm = () => [...dialog.querySelectorAll("button")].find((button) => button.textContent === "Move to project") as HTMLButtonElement;
    await waitForCondition(() => !confirm().disabled);
    await act(async () => { confirm().click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    await waitForCondition(() => (dialog.querySelector('[role="alert"]')?.textContent || "").length > 0);
    assert.match(dialog.querySelector('[role="alert"]')?.textContent || "", /copying report\.txt failed/i);
    assert.match(dialog.textContent || "", /Files copied before the failure: notes\.txt/);
    assert.equal(backend.sessionCwd, "C:\\temp\\CreateCode\\workspaces\\ses_1123456789abcdef");
  } finally { app.cleanup(); restoreFetch(); }
});

test("a move that leaves the temporary folder behind does not say that it was removed", async () => {
  const backend: Backend = { ...freshBackend(), sessionId: "session-promote-left", sessionCwd: "C:\\temp\\CreateCode\\workspaces\\ses_2123456789abcdef", projects: [{ path: "/project/repo", name: "repo", sessions: 0 }], promoteCleanupWarning: "the folder is in use" };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("session-promote-left");
  const wait = async (done: () => boolean) => { for (let turn = 0; turn < 60 && !done(); turn++) await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); }); assert.ok(done()); };
  try {
    await act(async () => { (field(app.container, "Thread options") as unknown as HTMLButtonElement).click(); });
    await wait(() => [...app.container.querySelectorAll("button")].some((button) => button.textContent === "Move to project…"));
    await act(async () => { [...app.container.querySelectorAll("button")].find((button) => button.textContent === "Move to project…")!.click(); });
    const dialog = () => app.container.querySelector<HTMLElement>(".promote-dialog")!;
    const confirm = () => [...dialog().querySelectorAll("button")].find((button) => button.textContent === "Move to project") as HTMLButtonElement;
    await wait(() => !!dialog() && !!confirm() && !confirm().disabled);
    await act(async () => { confirm().click(); });
    await wait(() => /Moved the thread to/.test(dialog().textContent || ""));
    assert.doesNotMatch(dialog().textContent || "", /was removed/);
    assert.match(dialog().textContent || "", /The temporary folder is still there\..*the folder is in use/);
  } finally { app.cleanup(); restoreFetch(); }
});

test("App sends the latest New task fields even before the debounce persists them", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Previously saved task");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 300)));
    const savedBeforeEdit = backend.records.find((record) => record.workspace === "pending:section-1");
    assert.ok(savedBeforeEdit);
    assert.equal(JSON.parse(savedBeforeEdit.draft).draft.text, "Previously saved task");
    await change(app.container, "Execution mode", "build");
    await openModelMenu(app.container);
    await change(app.container, "Model", "model-new");
    await change(app.container, "Effort", "high");
    assert.deepEqual([...document.querySelectorAll("#" + document.querySelector(".composer-model-popover")?.id + " select")].map((item) => item.getAttribute("aria-label")), ["Agent profile", "Model", "Effort"]);
    await change(app.container, "New task", "Use the newest draft");
    await act(async () => { (app.container.querySelector('[aria-label="Start task"]') as HTMLButtonElement).click(); });
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));

    assert.equal(backend.sessionRequests.length, 1);
    assert.deepEqual(backend.sessionRequests[0].body, { title: "Use the newest draft", model: "model-new", workspaceType: "temporary" });
    assert.equal(backend.attachmentRequests.length, 0);
    assert.equal(backend.promptRequests.length, 1);
    assert.equal(backend.promptRequests[0].body.prompt, "Use the newest draft");
    assert.equal(backend.promptRequests[0].body.cwd, "/isolated-workspaces/ses_0000000000000001");
    assert.equal(backend.promptRequests[0].body.mode, "build");
    assert.equal(backend.promptRequests[0].body.effort, "high");
    assert.equal(backend.promptRequests[0].body.agentName, "");
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task forwards the selected Plan mode to the prompt API", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "Execution mode", "plan");
    const modeSelect = field(app.container, "Execution mode");
    assert.equal(modeSelect.getAttribute("aria-describedby"), "new-task-mode-help");
    assert.equal(app.container.querySelector("#new-task-mode-help")?.textContent, "Outlines implementation steps and tests without changing project files.");
    await change(app.container, "New task", "Plan this change");
    await act(async () => { (app.container.querySelector('[aria-label="Start task"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.equal(backend.promptRequests.length, 1);
    assert.equal(backend.promptRequests[0].body.mode, "plan");
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task sends a bounded goal plan and keeps it in encrypted recovery metadata", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Build the release artifact");
    await chooseComposerMenu(app.container, "Goal and automatic continuation");
    await change(app.container, "Goal", "Produce the Windows release artifact");
    await change(app.container, "Completion check command", "test -f dist/app.exe");
    await check(app.container, "Automatic continuation", true);
    await change(app.container, "Maximum turns", "4");
    assert.equal((field(app.container, "Start task") as HTMLButtonElement).disabled, false);
    await act(async () => { (field(app.container, "Start task") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.equal(backend.promptRequests.length, 1);
    assert.equal(backend.promptRequests[0].body.goal, "Produce the Windows release artifact");
    assert.equal(backend.promptRequests[0].body.done, "test -f dist/app.exe");
    assert.equal(backend.promptRequests[0].body.maxTurns, 4);
    const saved = backend.recoveryWrites?.map((entry) => JSON.parse(entry.draft)).find((record) => record.phase === "sending-first-prompt");
    assert.ok(saved, "the request and bounded plan are persisted before first-prompt submission");
    assert.equal(saved.draft.autoContinue, true);
    assert.equal(saved.firstPrompt.goal, "Produce the Windows release artifact");
    assert.equal(saved.firstPrompt.done, "test -f dist/app.exe");
    assert.equal(saved.firstPrompt.maxTurns, 4);
  } finally { app.cleanup(); restoreFetch(); }
});

test("automatic continuation requires a goal, completion check, and a valid turn bound", async () => {
  const restoreFetch = installBackend(freshBackend());
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Continue only after a failed check");
    await chooseComposerMenu(app.container, "Goal and automatic continuation");
    await check(app.container, "Automatic continuation", true);
    const start = field(app.container, "Start task") as HTMLButtonElement;
    assert.equal(start.disabled, true);
    assert.match(app.container.textContent || "", /Enter a goal before enabling automatic continuation/);
    await change(app.container, "Goal", "Build the expected output");
    assert.match(app.container.textContent || "", /Enter a completion check command before enabling automatic continuation/);
    await change(app.container, "Completion check command", "test -f output.txt");
    await change(app.container, "Maximum turns", "101");
    assert.equal(start.disabled, true);
    assert.match(app.container.textContent || "", /Choose between 2 and 100 turns/);
    await change(app.container, "Maximum turns", "2");
    assert.equal(start.disabled, false);
  } finally { app.cleanup(); restoreFetch(); }
});

test("existing thread sends bounded goal fields only on a new prompt", async () => {
  const sessionId = "session-bounded-goal";
  const backend: Backend = { ...freshBackend(), sessionId };
  const restoreFetch = installBackend(backend);
  const app = await mountApp(sessionId);
  try {
    await chooseComposerMenu(app.container, "Goal and automatic continuation");
    await change(app.container, "Goal", "Complete the local verification");
    await change(app.container, "Completion check command", "go test ./internal/core");
    await check(app.container, "Automatic continuation", true);
    await change(app.container, "Maximum turns", "3");
    await change(app.container, "Message", "Finish the task");
    await act(async () => { (field(app.container, "Send message") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const request = backend.requests?.find((item) => item.method === "POST" && item.path === "/api/v1/prompt");
    assert.ok(request);
    const body = JSON.parse(request.body || "{}");
    assert.equal(body.goal, "Complete the local verification");
    assert.equal(body.done, "go test ./internal/core");
    assert.equal(body.maxTurns, 3);
    assert.equal(body.prompt, "Finish the task");
  } finally { app.cleanup(); restoreFetch(); }
});

test("execution mode help explains non-editing modes and omits the generic Build notice", async () => {
  const restoreFetch = installBackend(freshBackend());
  const app = await mountApp();
  try {
    const help = () => app.container.querySelector("#new-task-mode-help")?.textContent;
    await change(app.container, "Execution mode", "ask");
    assert.equal(help(), "Answers questions without changing project files.");
    await change(app.container, "Execution mode", "architect");
    assert.equal(help(), "Explores structure and trade-offs without changing project files.");
    await change(app.container, "Execution mode", "build");
    assert.equal(help(), undefined);
    assert.equal(field(app.container, "Execution mode").getAttribute("aria-describedby"), null);
  } finally { app.cleanup(); restoreFetch(); }
});

test("existing thread mode selector exposes non-editing help and omits Build notice", async () => {
  const backend: Backend = { ...freshBackend(), sessionId: "session-mode-help" };
  const restoreFetch = installBackend(backend);
  const app = await mountApp(backend.sessionId);
  try {
    const modeSelect = field(app.container, "Execution mode");
    await change(app.container, "Execution mode", "ask");
    assert.equal(modeSelect.getAttribute("aria-describedby"), "session-mode-help");
    assert.equal(app.container.querySelector("#session-mode-help")?.textContent, "Answers questions without changing project files.");
    await change(app.container, "Execution mode", "build");
    assert.equal(modeSelect.getAttribute("aria-describedby"), null);
    assert.equal(app.container.querySelector("#session-mode-help"), null);
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task applies the selected Agent profile and stores it in encrypted recovery", async () => {
  const backend = freshBackend();
  backend.agents = [{ id: "agent-1", name: "reviewer", model: "model-new", cwd: "/must-not-be-used", mode: "ask", system: "Review instructions", created_at: 1, updated_at: 1 }];
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await openModelMenu(app.container);
    await change(app.container, "Agent profile", "reviewer");
    await change(app.container, "New task", "Review the current design");
    await act(async () => { (app.container.querySelector('[aria-label="Start task"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.sessionRequests[0].body.model, "model-new");
    assert.equal(backend.promptRequests.length, 1);
    assert.equal(backend.promptRequests[0].body.mode, "ask");
    assert.equal(backend.promptRequests[0].body.agentName, "reviewer");
    assert.equal(backend.promptRequests[0].body.cwd, "/isolated-workspaces/ses_0000000000000001");
    assert.notEqual(String(backend.promptRequests[0].body.cwd), backend.agents[0].cwd);
    const savedPrefs = JSON.parse(localStorage.getItem("createcode.workspace") || "{}");
    assert.equal(savedPrefs.agentsBySession["http://isolated.test::ses_0000000000000001"], "reviewer");
    const saved = backend.recoveryWrites?.find((record) => record.workspace === "pending:section-1");
    assert.ok(saved);
    assert.equal(JSON.parse(saved.draft).draft.agentName, "reviewer");
  } finally { app.cleanup(); restoreFetch(); }
});

test("New task shows and uses the server environment model when an Agent requests another model", async () => {
  const backend: Backend = {
    ...freshBackend(),
    settingsModelSource: "environment",
    agents: [{ id: "agent-1", name: "reviewer", model: "model-new", cwd: "", mode: "ask", system: "Review instructions", created_at: 1, updated_at: 1 }],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await openModelMenu(app.container);
    await change(app.container, "Agent profile", "reviewer");
    const model = field(app.container, "Model") as HTMLSelectElement;
    assert.equal(model.value, "model-old");
    assert.equal(model.disabled, true);
    assert.match(app.container.textContent || "", /Agent “reviewer” requests model-new, but the server override keeps this task on model-old/);
    await change(app.container, "New task", "Review the current code");
    await act(async () => { (field(app.container, "Start task") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.sessionRequests[0].body.model, "model-old");
    assert.equal(backend.promptRequests[0].body.agentName, "reviewer");
  } finally { app.cleanup(); restoreFetch(); }
});

test("an existing thread sends the selected Agent name without changing its workspace", async () => {
  const backend = freshBackend();
  backend.sessionId = "isolated-session-1";
  backend.agents = [{ id: "agent-1", name: "reviewer", model: "model-new", cwd: "/must-not-be-used", mode: "ask", system: "Review instructions", created_at: 1, updated_at: 1 }];
  const restoreFetch = installBackend(backend);
  const app = await mountApp(backend.sessionId);
  try {
    await openModelMenu(app.container);
    await change(app.container, "Agent profile", "reviewer");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    assert.equal(backend.sessionModel, "model-new");
    await change(app.container, "Message", "Review this");
    await act(async () => { (app.container.querySelector('[aria-label="Send message"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const request = backend.requests?.find((item) => item.method === "POST" && item.path === "/api/v1/prompt");
    assert.ok(request);
    assert.equal(JSON.parse(request.body || "{}").agentName, "reviewer");
    assert.equal(JSON.parse(request.body || "{}").cwd, "/session-workspace");
  } finally { app.cleanup(); restoreFetch(); }
});

test("an Agent remains selectable when a server model override is active and explains the model precedence", async () => {
  const backend: Backend = {
    ...freshBackend(),
    sessionId: "session-agent-model-override",
    sessionModelResolution: { model: "forced-model", stored: "model-old", source: "env" },
    agents: [{ id: "agent-1", name: "reviewer", model: "model-new", cwd: "", mode: "ask", system: "Review instructions", created_at: 1, updated_at: 1 }],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp(backend.sessionId);
  try {
    await openModelMenu(app.container);
    await change(app.container, "Agent profile", "reviewer");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    assert.equal((field(app.container, "Agent profile") as HTMLSelectElement).value, "reviewer");
    assert.match(app.container.textContent || "", /Agent “reviewer” requests model-new, but the server override keeps this conversation on forced-model/);
    assert.equal(backend.requests?.some((request) => request.method === "PUT" && request.path === "/api/v1/sessions/session-agent-model-override/model"), false);
    await change(app.container, "Message", "Review the current change");
    await act(async () => { (app.container.querySelector('[aria-label="Send message"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const prompt = backend.requests?.find((request) => request.method === "POST" && request.path === "/api/v1/prompt");
    assert.equal(JSON.parse(prompt?.body || "{}").agentName, "reviewer");
  } finally { app.cleanup(); restoreFetch(); }
});

test("an active Run receives an added instruction with a stable idempotency key instead of a new prompt", async () => {
  const sessionId = "isolated-session-inject";
  const backend: Backend = {
    ...freshBackend(),
    sessionId,
    runs: [{ ID: "run-live-inject", SessionID: sessionId, Kind: "agent", Status: "running", Prompt: "Current task", CWD: "/session-workspace", Error: "", UpdatedAt: 10 }],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp(sessionId);
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await change(app.container, "Message", "Also check the regression tests");
    assert.equal(field(app.container, "Add instruction to current run").getAttribute("title"), "Add instruction to the active Run");
    await act(async () => { (field(app.container, "Add instruction to current run") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.equal(backend.injectRequests?.length, 1);
    assert.equal(backend.promptRequests.length, 0);
    assert.deepEqual(backend.injectRequests?.[0].body, { session: sessionId, runID: "run-live-inject", text: "Also check the regression tests" });
    assert.ok(backend.injectRequests?.[0].key);
    assert.equal(field(app.container, "Message").value, "");
    assert.match(app.container.textContent || "", /accepted this instruction/);
  } finally { app.cleanup(); restoreFetch(); }
});

test("a lost injection response is resolved from operation status without submitting a second instruction", async () => {
  const sessionId = "isolated-session-inject-loss";
  const backend: Backend = {
    ...freshBackend(),
    sessionId,
    loseInjectResponse: true,
    runs: [{ ID: "run-live-inject-loss", SessionID: sessionId, Kind: "agent", Status: "running", Prompt: "Current task", CWD: "/session-workspace", Error: "", UpdatedAt: 10 }],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp(sessionId);
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await change(app.container, "Message", "Inspect the changed files too");
    await act(async () => { (field(app.container, "Add instruction to current run") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.equal(backend.injectRequests?.length, 1);
    assert.ok(backend.injectRequests?.[0].key);
    assert.ok(backend.requests?.some((request) => request.method === "GET" && request.path.startsWith("/api/v1/operations/inject/")));
    assert.equal(backend.promptRequests.length, 0);
    assert.equal(field(app.container, "Message").value, "");
    assert.match(app.container.textContent || "", /accepted this instruction/);
  } finally { app.cleanup(); restoreFetch(); }
});

test("an injection rejected by a finishing Run is retried with a fresh idempotency key", async () => {
  const sessionId = "isolated-session-inject-rejected";
  const backend: Backend = {
    ...freshBackend(),
    sessionId,
    injectResponseStatus: 409,
    runs: [{ ID: "run-live-inject-rejected", SessionID: sessionId, Kind: "agent", Status: "running", Prompt: "Current task", CWD: "/session-workspace", Error: "", UpdatedAt: 10 }],
  };
  const restoreFetch = installBackend(backend);
  const app = await mountApp(sessionId);
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await change(app.container, "Message", "Check the output too");
    await act(async () => { (field(app.container, "Add instruction to current run") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.injectRequests?.length, 1);
    assert.equal(backend.records.filter((record) => record.kind === "live-injection").length, 0, "a confirmed rejection clears only the retry record");
    assert.equal(field(app.container, "Message").value, "Check the output too");

    await act(async () => { (field(app.container, "Add instruction to current run") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.injectRequests?.length, 2);
    assert.notEqual(backend.injectRequests?.[0].key, backend.injectRequests?.[1].key, "a rejected key is never reused");
    assert.equal(backend.promptRequests.length, 0);
    assert.equal(field(app.container, "Message").value, "");
  } finally { app.cleanup(); restoreFetch(); }
});

test("an injection with an unknown outcome survives App restart and is resolved without duplicate submission", async () => {
  const sessionId = "isolated-session-inject-restart";
  const backend: Backend = {
    ...freshBackend(),
    sessionId,
    loseInjectResponse: true,
    injectStatusFailure: true,
    runs: [{ ID: "run-live-inject-restart", SessionID: sessionId, Kind: "agent", Status: "running", Prompt: "Current task", CWD: "/session-workspace", Error: "", UpdatedAt: 10 }],
  };
  const restoreFetch = installBackend(backend);
  const first = await mountApp(sessionId);
  let second: Awaited<ReturnType<typeof mountApp>> | undefined;
  let firstUnmounted = false;
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
    await change(first.container, "Message", "Inspect the changed files too");
    await act(async () => { (field(first.container, "Add instruction to current run") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.injectRequests?.length, 1);
    assert.equal(backend.records.filter((record) => record.kind === "live-injection").length, 1);
    assert.equal(field(first.container, "Message").value, "Inspect the changed files too");

    act(() => first.root.unmount());
    first.container.remove();
    firstUnmounted = true;
    backend.injectStatusFailure = false;
    second = await mountApp(sessionId, true);
    await act(async () => new Promise((resolve) => setTimeout(resolve, 25)));
    assert.equal(field(second.container, "Message").value, "Inspect the changed files too", "the exact text is restored from encrypted recovery");
    const check = Array.from(second.container.querySelectorAll("button")).find((button) => button.textContent === "Check instruction status");
    assert.ok(check, "recovered operation exposes an explicit status check");
    await act(async () => { check!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.equal(backend.injectRequests?.length, 1, "confirmed acceptance is not resubmitted after restart");
    assert.equal(backend.promptRequests.length, 0, "an unresolved add-to-Run is never converted into a new prompt");
    assert.equal(backend.records.filter((record) => record.kind === "live-injection").length, 0, "resolved recovery is deleted");
    assert.equal(field(second.container, "Message").value, "");
    assert.match(second.container.textContent || "", /accepted this instruction/);
  } finally { second?.cleanup(); if (!firstUnmounted) first.cleanup(); restoreFetch(); }
});

test("App cannot let a pending debounce roll recovery from creating-session back to draft", async () => {
  const backend = freshBackend();
  let release!: () => void;
  backend.holdSession = { promise: new Promise<void>((resolve) => { release = resolve; }), resolve: () => release() };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Previously saved task");
    await act(async () => new Promise((resolve) => setTimeout(resolve, 300)));
    await change(app.container, "New task", "Race the debounce");
    await act(async () => { (app.container.querySelector('[aria-label="Start task"]') as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(backend.sessionRequests.length, 1);
    await act(async () => new Promise((resolve) => setTimeout(resolve, 300)));
    const persisted = JSON.parse(backend.records.find((record) => record.workspace === "pending:section-1")!.draft);
    assert.equal(persisted.phase, "creating-session");
    assert.equal(persisted.draft.cwd, "");
  } finally {

    backend.loseSessionCreateResponse = true;
    await act(async () => {
      release();
      for (let attempt = 0; attempt < 20; attempt++) {
        if (backend.records.some((record) => { try { return JSON.parse(record.draft).phase === "needs-verification"; } catch { return false; } })) break;
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
    });
    app.cleanup();
    restoreFetch();
  }
});

test("lost New thread creation response is recovered after App restart without duplicate creation", async () => {
  const backend: Backend = { ...freshBackend(), loseSessionCreateResponse: true };
  const restoreFetch = installBackend(backend);
  const first = await mountApp();
  let second: Awaited<ReturnType<typeof mountApp>> | undefined;
  let firstUnmounted = false;
  try {
    await change(first.container, "New task", "Recover this task");
    await act(async () => {
      (first.container.querySelector('[aria-label="Start task"]') as HTMLButtonElement).click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.promptRequests.length, 0, `unexpected prompt after lost create response: ${JSON.stringify({ createResponseLossRemaining: backend.loseSessionCreateResponse, createStatus: backend.createOperationStatus, prompts: backend.promptRequests })}`);
    assert.equal(backend.createOperationStatus?.state, "unknown");
    const saved = backend.records.find((record) => record.workspace === "pending:section-1");
    assert.ok(saved, "encrypted recovery persists before thread creation");
    assert.equal(JSON.parse(saved.draft).phase, "needs-verification");

    act(() => first.root.unmount());
    first.container.remove();
    firstUnmounted = true;
    backend.createOperationStatus = {
      key: backend.sessionRequests[0].key,
      state: "response-stored",
      httpStatus: 201,
      id: "ses_0000000000000001",
      cwd: "/isolated-workspaces/ses_0000000000000001",
    };
    second = await mountApp(undefined, true);
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));

    assert.ok(second.container.querySelector('[data-tab-id="session:ses_0000000000000001"]'), "confirmed thread is restored in the tab bar");
    assert.equal((field(second.container, "Message") as HTMLTextAreaElement).value, "Recover this task");
    assert.equal(backend.sessionRequests.length, 1, "restart did not create a second thread");
    assert.equal(backend.promptRequests.length, 0, "first prompt is not sent automatically during recovery");
    const operationReads = (backend.requests || []).filter((request) => request.method === "GET" && request.path.includes("/operations/create-session/"));
    assert.ok(operationReads.length >= 2, "initial uncertainty and restart both checked the same creation operation");
  } finally {
    second?.cleanup();
    if (!firstUnmounted) first.cleanup();
    restoreFetch();
  }
});

test("lost first-prompt outcome stays blocked after App restart with a distinct recovery scope", async () => {
  const backend: Backend = { ...freshBackend(), loseFirstPromptResponse: true };
  const restoreFetch = installBackend(backend);
  const first = await mountApp();
  let second: Awaited<ReturnType<typeof mountApp>> | undefined;
  let third: Awaited<ReturnType<typeof mountApp>> | undefined;
  let firstUnmounted = false;
  try {
    await change(first.container, "New task", "Do not duplicate this prompt");
    await chooseComposerMenu(first.container, "Goal and automatic continuation");
    await change(first.container, "Goal", "Finish the saved recovery plan");
    await change(first.container, "Completion check command", "test -f result.txt");
    await check(first.container, "Automatic continuation", true);
    await change(first.container, "Maximum turns", "5");
    await act(async () => {
      (first.container.querySelector('[aria-label="Start task"]') as HTMLButtonElement).click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.promptRequests.length, 1);
    assert.equal(backend.promptRequests[0].body.goal, "Finish the saved recovery plan");
    assert.equal(backend.promptRequests[0].body.done, "test -f result.txt");
    assert.equal(backend.promptRequests[0].body.maxTurns, 5);
    assert.ok(backend.promptRequests[0].key);
    const saved = backend.records.find((record) => record.path === "new-sections/section-1.json");
    assert.ok(saved, "recovery record is saved in the secure pending-workspace store");
    const savedRecord = JSON.parse(saved.draft);
    assert.equal(savedRecord.workspace, "/isolated-workspaces/ses_0000000000000001");
    assert.equal(savedRecord.phase, "needs-verification");
    assert.equal(savedRecord.firstPrompt.goal, "Finish the saved recovery plan");
    assert.equal(savedRecord.firstPrompt.done, "test -f result.txt");
    assert.equal(savedRecord.firstPrompt.maxTurns, 5);

    act(() => first.root.unmount());
    first.container.remove();
    firstUnmounted = true;
    backend.promptOperationStatus = { key: backend.promptRequests[0].key, state: "unknown" };
    second = await mountApp(undefined, true);
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));

    assert.ok(second.container.querySelector('[data-tab-id="session:ses_0000000000000001"]'), "the unresolved thread is restored");
    assert.equal((field(second.container, "Message") as HTMLTextAreaElement).value, "Do not duplicate this prompt");
    assert.equal((field(second.container, "Goal") as HTMLTextAreaElement).value, "Finish the saved recovery plan");
    assert.equal((field(second.container, "Completion check command") as HTMLInputElement).value, "test -f result.txt");
    assert.equal((field(second.container, "Automatic continuation") as HTMLInputElement).checked, true);
    assert.equal((field(second.container, "Maximum turns") as HTMLInputElement).value, "5");
    await act(async () => {
      (second!.container.querySelector('[aria-label="Send message"]') as HTMLButtonElement).click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.match(second.container.textContent || "", /first message has an unknown outcome/i);
    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.promptRequests.length, 1, "an unknown first prompt is never automatically replayed or sent again");

    const promptStatusReadsBeforeExpiry = (backend.requests || []).filter((request) => request.method === "GET" && request.path.includes("/operations/prompt/")).length;
    const latestRecovery = backend.records.find((record) => record.path === "new-sections/section-1.json");
    assert.ok(latestRecovery, "unknown first-prompt state remains stored after remount");
    const expiredRecord = JSON.parse(latestRecovery.draft);
    expiredRecord.firstPrompt.startedAt = new Date(Date.now() - NEW_SECTION_IDEMPOTENCY_TTL_MS - 1000).toISOString();
    backend.records = backend.records.map((record) => record.id === latestRecovery.id ? { ...record, draft: JSON.stringify(expiredRecord) } : record);
    backend.promptOperationStatus = { key: backend.promptRequests[0].key, state: "response-stored", httpStatus: 200 };

    act(() => second!.root.unmount());
    second.container.remove();
    second = undefined;
    third = await mountApp(undefined, true);
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    assert.ok(third.container.querySelector('[data-tab-id="session:ses_0000000000000001"]'), "the thread remains available after the idempotency TTL");
    assert.match(third.container.textContent || "", /first message’s status has expired/i);
    const promptStatusReadsAfterExpiry = (backend.requests || []).filter((request) => request.method === "GET" && request.path.includes("/operations/prompt/")).length;
    assert.equal(promptStatusReadsAfterExpiry, promptStatusReadsBeforeExpiry, "an expired operation is not treated as safe to replay or queried as if its key were still valid");
    await act(async () => {
      (third!.container.querySelector('[aria-label="Send message"]') as HTMLButtonElement).click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.equal(backend.sessionRequests.length, 1);
    assert.equal(backend.promptRequests.length, 1, "expired unknown prompt stays locked after another user send attempt");
  } finally {
    third?.cleanup();
    second?.cleanup();
    if (!firstUnmounted) first.cleanup();
    restoreFetch();
  }
});

test("tab bar keeps one fixed New task button and groups tabs from the tab context menu", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    const tabbar = app.container.querySelector(".tabbar")!;
    const addButtons = [...app.container.querySelectorAll<HTMLButtonElement>(".tab-add")];
    assert.equal(addButtons.length, 1);
    assert.equal(addButtons[0].parentElement, app.container.querySelector(".app-tabs"));
    assert.equal(addButtons[0], app.container.querySelector(".app-tabs")?.lastElementChild);
    assert.equal(app.container.querySelector(".sidebar [aria-label='Notifications']"), null);
    assert.equal(app.container.querySelectorAll(".header-notifications").length, 1);
    const newTab = app.container.querySelector<HTMLElement>("[data-tab-id='new:section-1']")!;
    assert.equal(newTab.textContent?.trim(), "New thread");
    assert.equal(newTab.querySelector("svg"), null);
    assert.ok(field(app.container, "Project scope"));
    const executionMode = field(app.container, "Execution mode") as HTMLSelectElement;
    assert.equal(executionMode.value, "build");
    assert.deepEqual([...executionMode.options].map((option) => option.value), ["ask", "plan", "build", "architect"]);
    assert.deepEqual([...executionMode.options].map((option) => option.text), ["Ask", "Plan", "Build", "Architect"]);
    assert.equal(executionMode.getAttribute("aria-describedby"), null);
    await openModelMenu(app.container);
    assert.ok(field(app.container, "Effort"));
    assert.equal(app.container.querySelector(".open-project"), null);

    const wrapper = newTab.closest(".app-tab")!;
    await act(async () => { wrapper.dispatchEvent(new dom.window.MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 80, clientY: 90 })); });
    const groupItem = [...app.container.querySelectorAll<HTMLButtonElement>("[role='menuitem']")].find((node) => node.textContent === "Tab group…")!;
    await act(async () => groupItem.click());
    await change(app.container, "Tab group name", "Review");
    const apply = [...app.container.querySelectorAll(".name-form-actions button")].find((node) => node.textContent === "Apply group") as HTMLButtonElement;
    await act(async () => apply.click());
    assert.ok(wrapper.classList.contains("grouped"));
    assert.equal(app.container.querySelector(".name-dialog"), null);
    await act(async () => { newTab.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "F10", shiftKey: true, bubbles: true })); });
    assert.ok(app.container.querySelector("[role='menu']"));
    await act(async () => { app.container.querySelector("[role='menu'] button")!.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true })); });
    assert.equal(app.container.querySelector("[role='menu']"), null);
    await act(async () => addButtons[0].click());
    assert.equal(app.container.querySelectorAll("[data-tab-id^='new:']").length, 2);
  } finally { app.cleanup(); restoreFetch(); }
});

test("sidebar collapse from the title bar keeps the open tab draft mounted", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await change(app.container, "New task", "Draft stays in this tab");
    const toggle = app.container.querySelector<HTMLButtonElement>(".titlebar-sidebar-toggle")!;
    await act(async () => toggle.click());
    assert.ok(app.container.querySelector(".app.rail"));
    assert.equal((field(app.container, "New task") as HTMLTextAreaElement).value, "Draft stays in this tab");
    assert.equal(toggle.getAttribute("aria-label"), "Expand sidebar");
  } finally { app.cleanup(); restoreFetch(); }
});

test("title bar window controls invoke the Wails beta runtime operations", async () => {
  const calls: string[] = [];
  Object.defineProperty(dom.window, "wails", { configurable: true, value: { Window: {
    Minimise: () => calls.push("minimise"),
    ToggleMaximise: () => calls.push("toggle-maximise"),
    Close: () => calls.push("close"),
  } } });
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    for (const [label, expected] of [["Minimize window", "minimise"], ["Maximize or restore window", "toggle-maximise"], ["Close window", "close"]]) {
      await act(async () => { (app.container.querySelector(`[aria-label="${label}"]`) as HTMLButtonElement).click(); });
      assert.equal(calls.at(-1), expected);
    }
  } finally {
    app.cleanup();
    restoreFetch();
    Reflect.deleteProperty(dom.window, "wails");
  }
});

test("Settings owns Escape while a Search tab is behind it", async () => {
  const restoreFetch = installBackend(freshBackend());
  const app = await mountApp();
  try {
    await act(async () => window.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "f", ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true })));
    const search = app.container.querySelector<HTMLElement>('[data-tab-id="search"]');
    assert.ok(search);
    await act(async () => (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click());
    const dialog = app.container.querySelector<HTMLDialogElement>('dialog[open]')!;
    const escape = new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true });
    await act(async () => dialog.dispatchEvent(escape));
    assert.equal(escape.defaultPrevented, false);
    assert.ok(app.container.querySelector('[data-tab-id="search"]'));
    await act(async () => dialog.dispatchEvent(new dom.window.Event("cancel", { cancelable: true })));
    assert.equal(app.container.querySelector('dialog[open]'), null);
  } finally { app.cleanup(); restoreFetch(); }
});

test("attachment uses the native workspace picker and reads the selected file", async () => {
  const backend = freshBackend(); backend.sessionId = "isolated-session-ime";
  const restoreFetch = installBackend(backend);
  const host = dom.window as unknown as { wails?: { Dialogs?: { OpenFile: (options: { Directory?: string; AllowsMultipleSelection?: boolean }) => Promise<string | string[]> } } };
  const previousWails = host.wails;
  let directory = "";
  let allowsMultipleSelection = false;
  host.wails = { Dialogs: { OpenFile: async (options) => {
    directory = options.Directory || "";
    allowsMultipleSelection = !!options.AllowsMultipleSelection;
    return "/session-workspace/notes.txt";
  } } };
  const app = await mountApp(backend.sessionId);
  try {
    await chooseComposerMenu(app.container, "Add files or images");
    await act(async () => { await waitForCondition(() => backend.attachmentRequests.length === 1); });
    assert.equal(directory, "/session-workspace");
    assert.equal(allowsMultipleSelection, true);
    assert.equal(backend.attachmentRequests.length, 1);
    assert.deepEqual(backend.attachmentRequests[0].paths, ["notes.txt"]);
  } finally { host.wails = previousWails; app.cleanup(); restoreFetch(); }
});

test("closing an active middle tab focuses the surviving selected tab", async () => {
  const restoreFetch = installBackend(freshBackend());
  const originalRAF = globalThis.requestAnimationFrame;
  globalThis.requestAnimationFrame = (callback) => { setTimeout(() => callback(0), 0); return 1; };
  const app = await mountApp();
  try {
    await act(async () => (app.container.querySelector('.tab-add') as HTMLButtonElement).click());
    const tabs = app.container.querySelectorAll<HTMLButtonElement>('[data-tab-id]');
    const middle = tabs[1];
    const next = tabs[2];
    await act(async () => middle.click());
    await act(async () => {
      middle.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Delete", bubbles: true, cancelable: true }));
      await new Promise((resolve) => setTimeout(resolve, 10));
    });
    assert.equal(middle.isConnected, false);
    assert.equal(next.getAttribute("aria-selected"), "true");
    assert.equal(document.activeElement, next);
  } finally { app.cleanup(); restoreFetch(); globalThis.requestAnimationFrame = originalRAF; }
});

test("closing a saving draft keeps focus on a tab selected while saving", async () => {
  const backend = freshBackend();
  const restoreFetch = installBackend(backend);
  const originalRAF = globalThis.requestAnimationFrame;
  globalThis.requestAnimationFrame = (callback) => { setTimeout(() => callback(0), 0); return 1; };
  const app = await mountApp();
  let release!: () => void;
  try {
    await act(async () => (app.container.querySelector('.tab-add') as HTMLButtonElement).click());
    const tabs = app.container.querySelectorAll<HTMLButtonElement>('[data-tab-id]');
    const draftTab = tabs[1];
    const otherTab = tabs[2];
    await act(async () => draftTab.click());
    await change(app.container, "New task", "Keep this draft");
    backend.holdRecovery = new Promise<void>((resolve) => { release = resolve; });
    await act(async () => draftTab.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Delete", bubbles: true, cancelable: true })));
    await act(async () => otherTab.click());
    backend.holdRecovery = undefined;
    await act(async () => { release(); await new Promise((resolve) => setTimeout(resolve, 20)); });
    assert.equal(draftTab.isConnected, false);
    assert.equal(otherTab.getAttribute("aria-selected"), "true");
    assert.equal(document.activeElement, otherTab);
  } finally { if (release) release(); app.cleanup(); restoreFetch(); globalThis.requestAnimationFrame = originalRAF; }
});

test("language selection updates the interface immediately while keeping the new-task draft", async () => {
  const restoreFetch = installBackend(freshBackend());
  const app = await mountApp();
  const { setLanguage } = await import("./i18n.ts");
  try {
    await change(app.container, "New task", "Keep this draft while translating");
    await act(async () => (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click());
    await act(async () => ([...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent === "Appearance")!).click());
    await change(app.container, "Language", "ja");
    assert.ok(app.container.querySelector('[aria-label="表示言語"]'));
    assert.match(app.container.textContent || "", /外観/);
    await act(async () => (app.container.querySelector('[aria-label="ダイアログを閉じる"]') as HTMLButtonElement).click());
    assert.equal(field(app.container, "新しいタスク").value, "Keep this draft while translating");
    await act(async () => (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click());
    await act(async () => ([...app.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent === "外観")!).click());
    await change(app.container, "表示言語", "en");
    assert.ok(app.container.querySelector('[aria-label="Language"]'));
    await act(async () => (app.container.querySelector('[aria-label="Close dialog"]') as HTMLButtonElement).click());
    assert.equal(field(app.container, "New task").value, "Keep this draft while translating");
  } finally { act(() => { setLanguage("en"); }); app.cleanup(); restoreFetch(); }
});

test("editing an earlier prompt only loads it and protects an existing draft", async () => {
  const backend = freshBackend();
  backend.sessionId = "isolated-session-1";
  backend.messages = [{ Seq: 1, Message: { role: "user", content: "Original prompt" } }];
  const restoreFetch = installBackend(backend);
  const originalRAF = globalThis.requestAnimationFrame;
  globalThis.requestAnimationFrame = (callback) => { setTimeout(() => callback(0), 0); return 1; };
  const app = await mountApp(backend.sessionId);
  try {
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 10)); });
    const edit = app.container.querySelector<HTMLButtonElement>("button[aria-label='Edit latest prompt']") || undefined;
    assert.ok(edit);
    await act(async () => { edit.click(); await new Promise((resolve) => setTimeout(resolve, 10)); });
    assert.equal(field(app.container, "Message").value, "Original prompt");
    assert.equal(backend.promptRequests.length, 0);
    await change(app.container, "Message", "A newer unsent draft");
    await act(async () => edit.click());
    assert.equal(field(app.container, "Message").value, "A newer unsent draft");
    assert.match(app.container.textContent || "", /current draft was kept/);
    assert.equal(backend.promptRequests.length, 0);
  } finally { app.cleanup(); restoreFetch(); globalThis.requestAnimationFrame = originalRAF; }
});

test("a delayed attachment preserves newer draft text and the selected file", async () => {
  const backend = freshBackend(); backend.sessionId = "isolated-session-1";
  let release!: () => void;
  backend.holdAttachment = new Promise<void>((resolve) => { release = resolve; });
  const restoreFetch = installBackend(backend);
  const host = dom.window as unknown as { wails?: { Dialogs?: { OpenFile: (options: { Directory?: string; AllowsMultipleSelection?: boolean }) => Promise<string | string[]> } } };
  const previousWails = host.wails;
  host.wails = { Dialogs: { OpenFile: async () => "/session-workspace/first.txt" } };
  const app = await mountApp(backend.sessionId);
  try {
    await change(app.container, "Message", "Original draft");
    await chooseComposerMenu(app.container, "Add files or images");
    await act(async () => { await waitForCondition(() => backend.attachmentRequests.length === 1); });
    assert.equal(backend.attachmentRequests.length, 1);
    await change(app.container, "Message", "Newer draft");
    backend.holdAttachment = undefined;
    await act(async () => { release(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(field(app.container, "Message").value, "Newer draft");
    assert.ok([...app.container.querySelectorAll<HTMLElement>(".composer-attachment-chip")].some((chip) => chip.textContent?.includes("first.txt")));
    assert.match(app.container.textContent || "", /draft changed while files were being read/);
    assert.equal(backend.promptRequests.length, 0);
  } finally { if (release) release(); host.wails = previousWails; app.cleanup(); restoreFetch(); }
});

test("Japanese settings search finds storage by its Japanese item label", async () => {
  const restoreFetch = installBackend(freshBackend());
  const app = await mountApp();
  const { setLanguage } = await import("./i18n.ts");
  try {
    await act(async () => { setLanguage("ja"); });
    await act(async () => (app.container.querySelector('[aria-keyshortcuts="Control+Comma"]') as HTMLButtonElement).click());
    await change(app.container, "すべての設定を検索", "容量");
    assert.match(app.container.textContent || "", /スレッドとデータ/);
    assert.doesNotMatch(app.container.textContent || "", /該当する設定がありません/);
    for (const word of ["フォルダー", "作業場所"]) {
      await change(app.container, "すべての設定を検索", word);
      assert.doesNotMatch(app.container.textContent || "", /該当する設定がありません/, `the other spelling ${word} still finds settings`);
    }
  } finally { act(() => { setLanguage("en"); }); app.cleanup(); restoreFetch(); }
});

test("sidebar search ignores Enter during IME composition", async () => {
  const restoreFetch = installBackend(freshBackend());
  const app = await mountApp();
  try {
    const input = field(app.container, "Search all work");
    await act(async () => input.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Enter", isComposing: true, bubbles: true, cancelable: true })));
    assert.equal(app.container.querySelector('[data-tab-id="search"]'), null);
    await act(async () => input.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })));
    assert.ok(app.container.querySelector('[data-tab-id="search"]'));
  } finally { app.cleanup(); restoreFetch(); }
});

test("a plan is shown and counted only in its own thread, also when the next thread's plan cannot be read", async () => {
  const plan = (session_id: string, summary: string) => ({ session_id, version: 1, summary, steps: ["one"], files: [], verification: [], status: "awaiting_approval", comment: "", decision: "", decided_by: "", created_at: 1 });
  const backend: Backend = { ...freshBackend(), sessionId: "s1", sessionTitle: "Alpha", otherSessions: [{ id: "s2", title: "Beta" }], plans: { s1: plan("s1", "Plan of Alpha"), s2: plan("s2", "Plan of Beta") }, apiFailureByPath: { "/api/v1/sessions/s2/plan": 503 } };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("s1");
  const row = (name: string) => [...app.container.querySelectorAll<HTMLButtonElement>(".session-link")].find((item) => item.textContent?.includes(name))!;
  try {
    await act(async () => { await waitForCondition(() => !!app.container.querySelector(".decision-dock")); });
    assert.match(app.container.querySelector(".decision-dock")!.textContent || "", /Plan of Alpha/);
    await act(async () => { row("Beta").click(); await new Promise((resolve) => setTimeout(resolve, 50)); });
    assert.doesNotMatch(app.container.querySelector(".decision-dock")?.textContent || "", /Plan of Alpha/, "Alpha's plan cannot be approved from Beta");
    assert.match(row("Beta").closest(".session-row, li, div")!.innerHTML, /Waiting for you: Plan/, "Beta still waits");
    backend.apiFailureByPath = undefined;
    const dock = () => app.container.querySelector(".decision-dock")?.textContent || "";
    act(() => { dom.window.dispatchEvent(new dom.window.Event("pageshow")); });
    for (let turn = 0; turn < 50 && !/Plan of Beta/.test(dock()); turn++) await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); });
    assert.match(dock(), /Plan of Beta/, "the card is read again once the server answers");
  } finally { app.cleanup(); restoreFetch(); }
});

test("Escape on a question about another object only closes the question; the open thread keeps running", async () => {
  const run = (ID: string, SessionID: string) => ({ ID, SessionID, Kind: "agent", Status: "running", Prompt: "x", CWD: "/session-workspace", Error: "", UpdatedAt: 10 });
  const backend = { ...freshBackend(), sessionId: "s1", sessionTitle: "Alpha", otherSessions: [{ id: "s2", title: "Beta" }], projects: [{ path: "/repo", name: "Repo", sessions: 0 }], runs: [run("r1", "s1"), run("r2", "s2")] } as Backend;
  const globals = globalThis as { Element?: unknown };
  const previousElement = globals.Element;
  globals.Element = dom.window.Element; // The key handler that stops a run reads it.
  const restoreFetch = installBackend(backend);
  const app = await mountApp("s1");
  const settle = () => act(async () => { await new Promise((resolve) => setTimeout(resolve, 60)); });
  const question = () => app.container.querySelector("[role='alertdialog']");
  try {
    await settle();
    for (const [target, item] of [
      [() => [...app.container.querySelectorAll(".session-link")].find((link) => link.textContent?.includes("Beta"))!, /trash/i],
      [() => app.container.querySelector("[data-project-path]")!, /Remove from list/],
    ] as const) {
      await act(async () => { target().dispatchEvent(new dom.window.MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })); });
      const entry = [...document.querySelectorAll<HTMLButtonElement>("[role='menu'] [role='menuitem']")].find((button) => item.test(button.textContent || ""))!;
      await act(async () => { entry.click(); });
      await settle();
      assert.ok(question(), `${item} asks first`);
      backend.requests = [];
      await act(async () => { document.activeElement!.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })); });
      await settle();
      assert.equal(question(), null, "the question is closed");
      assert.deepEqual(backend.requests.filter((request) => request.method !== "GET").map((request) => request.path), [], "nothing was stopped or removed");
    }
  } finally { globals.Element = previousElement; app.cleanup(); restoreFetch(); }
});

test("deciding a plan names the version that was read; a newer one is shown and explained instead", async () => {
  const plan = (version: number, summary: string) => ({ session_id: "s1", version, summary, steps: ["one"], files: [], verification: [], status: "awaiting_approval", comment: "", decision: "", decided_by: "", created_at: 1 });
  const backend: Backend = { ...freshBackend(), sessionId: "s1", plans: { s1: plan(2, "The plan that was read") }, planNow: plan(3, "The newer plan") };
  const restoreFetch = installBackend(backend);
  const app = await mountApp("s1");
  const dock = () => app.container.querySelector(".decision-dock");
  const settle = async (done: () => boolean) => { for (let turn = 0; turn < 50 && !done(); turn++) await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); }); assert.ok(done()); };
  const approve = () => [...dock()!.querySelectorAll<HTMLButtonElement>("button")].find((button) => /^Approve/.test(button.textContent || ""))!;
  try {
    await settle(() => /The plan that was read/.test(dock()?.textContent || ""));
    await act(async () => { approve().click(); });
    await settle(() => /The newer plan/.test(dock()?.textContent || ""));
    assert.deepEqual(backend.planDecisions!.map((item) => [item.decision, item.version]), [["approve", 2]]);
    assert.match(dock()!.textContent || "", /The plan changed while you were reading it/);
    await act(async () => { approve().click(); });
    await settle(() => backend.planDecisions!.length === 2);
    assert.equal(backend.planDecisions![1].version, 3);
  } finally { app.cleanup(); restoreFetch(); }
});

test("a schedule on Home opens the schedules of its thread", async () => {
  const backend: Backend = { ...freshBackend(), sessionId: "s1", sessionTitle: "Alpha", schedules: [{ ID: "p1", SessionID: "s1", Prompt: "Check the links", RunAt: Date.now() + 3_600_000, Status: "pending" }] };
  const restoreFetch = installBackend(backend);
  localStorage.setItem("createcode.workspace", JSON.stringify({ restore: true, serverURL: "http://isolated.test", workspace: false, appTabs: [{ id: "home", kind: "home" }], activeTabId: "home" }));
  const measure = dom.window.Element.prototype.getBoundingClientRect; // jsdom has no layout; rows show from a real width on.
  dom.window.Element.prototype.getBoundingClientRect = () => ({ x: 0, y: 0, left: 0, top: 0, right: 1200, bottom: 700, width: 1200, height: 700, toJSON: () => ({}) }) as DOMRect;
  const app = await mountApp(undefined, true);
  const until = async (find: () => Element | null | undefined) => { for (let turn = 0; turn < 60 && !find(); turn++) await act(async () => { await new Promise((resolve) => setTimeout(resolve, 20)); }); return find(); };
  try {
    const row = await until(() => [...app.container.querySelectorAll(".nh-widget")].find((widget) => /Scheduled/.test(widget.querySelector("h2")?.textContent || ""))?.querySelector(".nh-row"));
    assert.ok(row, app.container.querySelector(".nh-home")?.textContent || "no Home");
    await act(async () => { (row as HTMLButtonElement).click(); });
    const dialog = await until(() => app.container.querySelector(".schedule-prompt-dialog"));
    assert.match(dialog?.textContent || "", /Check the links/);
    assert.ok(app.container.querySelector("[data-tab-id='session:s1']"), "the thread is open behind it");
  } finally { dom.window.Element.prototype.getBoundingClientRect = measure; app.cleanup(); restoreFetch(); }
});

test("a saved draft that only has a folder is not turned into a tab again", async () => {
  const record = (sectionId: string, text: string) => {
    const draft = { version: 1, sectionId, workspace: `pending:${sectionId}`, projectPath: "/repo", phase: "draft", createdAt: "2026-12-20T00:00:00.000Z", draft: { text, cwd: "/repo", files: "", model: "model-old", mode: "build", effort: "" } };
    return { id: `r-${sectionId}`, server: "isolated-test-scope", workspace: draft.workspace, path: `new-sections/${sectionId}.json`, draft: JSON.stringify(draft), base: "", etag: "new-section-v1", version: 1, updatedAt: draft.createdAt, kind: "new-section" };
  };
  const backend: Backend = { ...freshBackend(), records: [record("section-1", ""), record("section-2", ""), record("section-3", "Written text")] };
  const restoreFetch = installBackend(backend);
  const app = await mountApp();
  try {
    await act(async () => new Promise((resolve) => setTimeout(resolve, 50)));
    const tab = (id: string) => app.container.querySelector(`[data-tab-id='new:${id}']`);
    assert.ok(tab("section-1"), "the tab that was open stays");
    assert.equal(tab("section-2"), null, "a folder alone does not bring a tab back");
    assert.ok(tab("section-3"), "written text does");
    assert.match(app.container.querySelector(".new-section-project-context")?.textContent || "", /\/repo/, "the open tab keeps its folder");
    assert.equal(backend.records.length, 3, "nothing was deleted");
  } finally { app.cleanup(); restoreFetch(); }
});

test("a closed New thread with a project folder comes back at the next start and sending still works", async () => {
  const backend = freshBackend();
  const projectPath = "C:/work/shop";
  backend.projects = [{ path: projectPath, name: "Shop", sessions: 0 }];
  localStorage.setItem("createcode.workspace", JSON.stringify({ restore: true, serverURL: "http://isolated.test", workspaceProject: projectPath, workspace: false,
    appTabs: [{ id: "home", kind: "home" }, { id: `project:${projectPath}`, kind: "project", path: projectPath }], activeTabId: `project:${projectPath}` }));
  const restoreFetch = installBackend(backend);
  const wait = (ms: number) => act(async () => { await new Promise((resolve) => setTimeout(resolve, ms)); });
  const originalFrame = globalThis.requestAnimationFrame;
  globalThis.requestAnimationFrame = (callback) => { setTimeout(() => callback(0), 0); return 1; };
  let app = await mountApp(undefined, true);
  try {
    await wait(20);
    await act(async () => app.container.querySelector<HTMLButtonElement>(".nh-project-actions .primary")!.click());
    await change(app.container, "New task", "Add a README note");
    await wait(300);
    const close = app.container.querySelector('[data-tab-id^="new:"]')!.closest(".app-tab")!.querySelector<HTMLButtonElement>('button[aria-label^="Close"]')!;
    await act(async () => { close.click(); });
    await wait(50);
    act(() => app.root.unmount());
    app.container.remove();

    app = await mountApp(undefined, true);
    await wait(80);
    assert.equal(app.container.querySelectorAll('[data-tab-id^="new:"]').length, 1);
    await act(async () => { app.container.querySelector<HTMLButtonElement>('[data-tab-id^="new:"]')!.click(); });
    await wait(20);
    assert.equal((field(app.container, "New task") as HTMLTextAreaElement).value, "Add a README note");
    const start = field(app.container, "Start task") as HTMLButtonElement;
    assert.equal(start.disabled, false);
    await act(async () => { start.click(); });
    await wait(60);
    assert.deepEqual(backend.sessionRequests.map((request) => request.body.cwd), [projectPath]);
  } finally { app.cleanup(); restoreFetch(); globalThis.requestAnimationFrame = originalFrame; }
});
