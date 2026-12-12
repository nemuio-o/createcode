import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Session } from "../../api";
import { SessionManagement } from "./SessionManagement.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return key ? (element as unknown as Record<string, Record<string, (event: never) => void>>)[key] : {};
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

function bridgeResponse(status: number, body: unknown = {}) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: { ETag: '"v1"' } }), { status: 200 });
}

const session = (id: string, title: string): Session => ({ id, title, cwd: `C:/work/${id}`, model: "m", mode: "build", pinned: false, archived: false, updated_at: 1 });

test("separates active, archived, and trash sessions and protects running sessions", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const req = JSON.parse(String(init?.body)) as { path: string };
    if (req.path.endsWith("/sessions/archived")) return bridgeResponse(200, { items: [session("arch", "Archived work")] });
    if (req.path.endsWith("/trash")) return bridgeResponse(200, { items: [session("trash", "Trashed work")] });
    throw new Error(`Unexpected request: ${req.path}`);
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [session("active", "Active work"), session("running", "Running work")], runningSessionIds: new Set<string>(["running"]), onSessionsChanged() {} })));
    assert.match(view.container.textContent || "", /Active work/);
    assert.match(view.container.textContent || "", /Archived work/);
    assert.match(view.container.textContent || "", /Trashed work/);
    const backup = view.container.querySelector<HTMLAnchorElement>('a[href="/desktop-api/backup/export"]');
    assert.ok(backup);
    assert.notEqual(backup.getAttribute("download"), null);
    assert.match(view.container.textContent || "", /Workspace files referenced by paths and desktop preferences are not included/);
    const runningRow = [...view.container.querySelectorAll("article")].find((row) => row.textContent?.includes("Running work"))!;
    assert.equal([...runningRow.querySelectorAll("button")].every((button) => button.disabled), true);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("archives with the current ETag, then refreshes without repeating the mutation", async () => {
  const originalFetch = globalThis.fetch;
  const upstream: Array<{ method: string; path: string; headers: Record<string, string> }> = [];
  let archived = false;
  let refreshes = 0;
  globalThis.fetch = async (_input, init) => {
    const req = JSON.parse(String(init?.body)) as { method: string; path: string; headers?: Record<string, string> };
    upstream.push({ method: req.method, path: req.path, headers: req.headers || {} });
    if (req.path.endsWith("/sessions/archived")) return bridgeResponse(200, { items: archived ? [session("active", "Active work")] : [] });
    if (req.path.endsWith("/trash")) return bridgeResponse(200, { items: [] });
    if (req.path.endsWith("/sessions/active") && req.method === "GET") return bridgeResponse(200, session("active", "Active work"));
    if (req.path.endsWith("/sessions/active") && req.method === "PATCH") { archived = true; return bridgeResponse(200); }
    throw new Error(`Unexpected request: ${req.method} ${req.path}`);
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [session("active", "Active work")], runningSessionIds: new Set<string>(), onSessionsChanged: async () => { refreshes++; } })));
    const archive = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Archive")!;
    await act(async () => { await props(archive).onClick({} as never); });
    const patch = upstream.find((request) => request.method === "PATCH")!;
    assert.ok(patch);
    assert.equal(patch.headers["If-Match"], '"v1"');
    assert.equal(upstream.filter((request) => request.method === "PATCH").length, 1);
    assert.equal(refreshes, 1);
    assert.match(view.container.textContent || "", /Archive completed/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("does not present failed archive or trash loads as empty lists", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const req = JSON.parse(String(init?.body)) as { path: string };
    return bridgeResponse(req.path.endsWith("/sessions/archived") ? 503 : 200, req.path.endsWith("/trash") ? { items: [] } : { error: "unavailable" });
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [], runningSessionIds: new Set<string>(), onSessionsChanged() {} })));
    assert.match(view.container.textContent || "", /Could not load archive and trash lists/);
    assert.doesNotMatch(view.container.textContent || "", /No archived sessions|Trash is empty/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("does not repeat an organization write when its result is unknown", async () => {
  const originalFetch = globalThis.fetch;
  let writes = 0;
  globalThis.fetch = async (_input, init) => {
    const req = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (req.path.endsWith("/sessions/archived")) return bridgeResponse(200, { items: [] });
    if (req.path.endsWith("/trash")) return bridgeResponse(200, { items: [] });
    if (req.path.endsWith("/sessions/active") && req.method === "GET") return bridgeResponse(200, session("active", "Active work"));
    if (req.path.endsWith("/sessions/active") && req.method === "PATCH") { writes++; return bridgeResponse(503, { error: "response unavailable" }); }
    throw new Error(`Unexpected request: ${req.method} ${req.path}`);
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [session("active", "Active work")], runningSessionIds: new Set<string>(), onSessionsChanged() {} })));
    const archive = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Archive")!;
    await act(async () => { await props(archive).onClick({} as never); });
    assert.equal(writes, 1);
    assert.match(view.container.textContent || "", /Could not confirm archive/);
    assert.doesNotMatch(view.container.textContent || "", /Archive completed/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

test("uploads a selected backup only after explicit verification and shows its digest", async () => {
  const originalFetch = globalThis.fetch;
  let verificationCalls = 0;
  let uploaded: unknown;
  const restoreRequests: Array<{ input: unknown; init?: RequestInit }> = [];
  globalThis.fetch = async (input, init) => {
    if (String(input) === "/desktop-api/backup/verify") {
      verificationCalls++;
      uploaded = init?.body;
      assert.equal(init?.method, "POST");
      assert.equal((init?.headers as Record<string, string>)?.["Content-Type"], "application/vnd.sqlite3");
      return new Response(JSON.stringify({ ok: true, bytes: 12, sha256: "a".repeat(64) }), { status: 200 });
    }
    if (String(input).startsWith("/desktop-api/backup/restore?")) {
      restoreRequests.push({ input, init });
      if (restoreRequests.length === 1) throw new Error("simulated response loss after commit");
      return new Response(JSON.stringify({ restored: "backup-copy.db", bytes: 12, sha256: "b".repeat(64) }), { status: 200 });
    }
    const req = JSON.parse(String(init?.body)) as { path: string };
    if (req.path.endsWith("/sessions/archived") || req.path.endsWith("/trash")) return bridgeResponse(200, { items: [] });
    throw new Error(`Unexpected request: ${req.path}`);
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [], runningSessionIds: new Set<string>(), onSessionsChanged() {} })));
    const input = view.container.querySelector<HTMLInputElement>('input[type="file"]')!;
    assert.ok(input.accept.includes(".db"));
    const file = new dom.window.File(["synthetic-db"], "backup.db", { type: "application/vnd.sqlite3" });
    await act(async () => { props(input).onChange({ currentTarget: { files: [file], value: "C:/fake/backup.db" } } as never); });
    assert.equal(verificationCalls, 0, "selecting a file must not upload it automatically");
    const verify = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Verify selected backup")!;
    assert.equal(verify.disabled, false);
    await act(async () => { await props(verify).onClick({} as never); });
    assert.equal(verificationCalls, 1);
    assert.equal(uploaded, file);
    assert.match(view.container.textContent || "", /SQLite integrity check passed: backup\.db · 12 B/);
    assert.match(view.container.textContent || "", new RegExp(`SHA-256 ${"a".repeat(64)}`));
    assert.match(view.container.textContent || "", /Verification itself does not restore or change data/);

    const destination = view.container.querySelector<HTMLInputElement>('input[aria-label="New database destination"]')!;
    assert.ok(destination);
    await act(async () => { props(destination).onChange({ currentTarget: { value: "backup-copy.db" } } as never); });
    const consent = view.container.querySelector<HTMLInputElement>(".session-management-backup-confirm input")!;
    assert.ok(consent);
    await act(async () => { props(consent).onChange({ currentTarget: { checked: true } } as never); });
    const restore = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Restore to a new database file")!;
    assert.equal(restore.disabled, false, "restoring requires a successful verify and explicit confirmation");
    await act(async () => { await props(restore).onClick({} as never); });
    assert.equal(restoreRequests.length, 1, "an unknown response must not trigger an automatic retry");
    assert.match(view.container.textContent || "", /Could not confirm the restore/);
    await act(async () => { await props(restore).onClick({} as never); });
    assert.equal(restoreRequests.length, 2, "retry happens only after the user clicks again");
    const restoreRequest = restoreRequests[1];
    assert.equal(restoreRequests[0].init?.method, "POST");
    assert.equal(restoreRequest.init?.method, "POST");
    assert.equal(restoreRequest.init?.body, file, "the same selected File is streamed to restore");
    assert.equal((restoreRequest.init?.headers as Record<string, string>)?.["Content-Type"], "application/vnd.sqlite3");
    const firstKey = (restoreRequests[0].init?.headers as Record<string, string>)?.["Idempotency-Key"];
    const retryKey = (restoreRequest.init?.headers as Record<string, string>)?.["Idempotency-Key"];
    assert.ok(firstKey);
    assert.equal(retryKey, firstKey, "an explicit retry reuses the key and cannot create a second restore");
    const restoreURL = new URL(String(restoreRequest.input), "http://localhost");
    assert.equal(restoreURL.searchParams.get("dest"), "backup-copy.db");
    assert.equal(restoreURL.searchParams.get("confirm"), "true");
    assert.match(view.container.textContent || "", /A separate database was created: backup-copy\.db/);
    assert.match(view.container.textContent || "", /The active database was not changed/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});
