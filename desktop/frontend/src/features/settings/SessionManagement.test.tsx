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

test("separates active, archived, and trash threads and protects running threads", async () => {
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
    const button = (name: string) => [...runningRow.querySelectorAll("button")].find((item) => item.textContent === name)!;
    assert.equal(button("Archive").disabled, true);
    assert.equal(button("Move to trash").disabled, false, "a running thread can be trashed after a question");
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

test("permanently deletes a trashed thread only after confirmation and cancels safely", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string }> = [];
  let trashed = [session("trash", "Trashed work")];
  globalThis.fetch = async (_input, init) => {
    const req = JSON.parse(String(init?.body)) as { method: string; path: string };
    calls.push({ method: req.method, path: req.path });
    if (req.path.endsWith("/sessions/archived")) return bridgeResponse(200, { items: [] });
    if (req.path.endsWith("/trash") && req.method === "GET") return bridgeResponse(200, { items: trashed });
    if (req.path.endsWith("/sessions/trash") && req.method === "DELETE") { trashed = []; return bridgeResponse(204); }
    throw new Error(`Unexpected request: ${req.method} ${req.path}`);
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [], runningSessionIds: new Set<string>(), onSessionsChanged() {} })));
    const trigger = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Delete permanently")!;
    await act(async () => { props(trigger).onClick({} as never); });
    const confirm = view.container.querySelector(".session-management-confirm")!;
    assert.ok(confirm);
    assert.match(confirm.textContent || "", /cannot be undone/i);
    assert.match(confirm.textContent || "", /scheduled runs/i);
    assert.equal(calls.some((call) => call.method === "DELETE"), false, "opening the confirmation must not delete");
    const cancel = [...confirm.querySelectorAll("button")].find((button) => button.textContent === "Cancel")!;
    await act(async () => { props(cancel).onClick({} as never); });
    assert.equal(view.container.querySelector(".session-management-confirm"), null);
    assert.equal(calls.some((call) => call.method === "DELETE"), false, "cancelling must not delete");
    assert.match(view.container.textContent || "", /Trashed work/);

    const triggerAgain = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Delete permanently")!;
    await act(async () => { props(triggerAgain).onClick({} as never); });
    const confirmDelete = [...view.container.querySelectorAll(".session-management-confirm button")].find((button) => button.textContent === "Delete permanently")!;
    await act(async () => { await props(confirmDelete).onClick({} as never); });
    const deletes = calls.filter((call) => call.method === "DELETE");
    assert.equal(deletes.length, 1);
    assert.ok(deletes[0].path.endsWith("/sessions/trash"));
    assert.match(view.container.textContent || "", /Delete permanently completed/);
    assert.doesNotMatch(view.container.textContent || "", /Trashed work/);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
});

type Call = { method: string; path: string; body?: string };
async function withTrash(options: { active?: Session[]; trashed?: Session[]; running?: string[]; answer: (call: Call) => Response }, check: (view: ReturnType<typeof setup>, calls: Call[], press: (name: string, inside?: string) => Promise<void>) => Promise<void>) {
  const originalFetch = globalThis.fetch;
  const calls: Call[] = [];
  globalThis.fetch = async (_input, init) => {
    const req = JSON.parse(String(init?.body)) as Call;
    if (req.method === "GET") return bridgeResponse(200, { items: req.path.endsWith("/trash") ? options.trashed || [] : [] });
    calls.push(req);
    return options.answer(req);
  };
  const view = setup();
  const press = async (name: string, inside = "") => {
    const button = [...view.container.querySelectorAll<HTMLButtonElement>(`${inside} button`)].find((item) => item.textContent === name);
    assert.ok(button, `no button ${name}`);
    assert.equal(button.disabled, false, `${name} is disabled`);
    await act(async () => { await props(button).onClick({} as never); });
  };
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: options.active || [], runningSessionIds: new Set<string>(options.running), onSessionsChanged() {} })));
    await check(view, calls, press);
  } finally { globalThis.fetch = originalFetch; view.cleanup(); }
}
const question = ".session-management-confirm";

test("asks before stopping and deleting a running thread", async () => {
  await withTrash({ trashed: [session("run", "Running work")], running: ["run"], answer: () => bridgeResponse(204) }, async (view, calls, press) => {
    await press("Delete permanently");
    assert.match(view.container.querySelector(question)!.textContent || "", /This thread is running.*cannot be undone/);
    assert.equal(calls.length, 0);
    await press("Cancel", question);
    assert.equal(calls.length, 0, "cancelling stops and deletes nothing");
    await press("Delete permanently");
    await press("Stop and delete", question);
    assert.deepEqual(calls.map((call) => `${call.method} ${call.path}`), ["DELETE /api/v1/sessions/run?stopRunning=true"]);
    await press("Empty trash");
    assert.match(view.container.querySelector(question)!.textContent || "", /threads in the trash are running/);
    await press("Stop and empty trash", question);
    assert.deepEqual(JSON.parse(calls[1].body!), { confirm: true, stopRunning: true });
  });
});

test("asks before stopping a running thread and moving it to the trash", async () => {
  await withTrash({ active: [session("run", "Running work")], running: ["run"], answer: () => bridgeResponse(204) }, async (view, calls, press) => {
    await press("Move to trash");
    assert.match(view.container.querySelector(question)!.textContent || "", /This thread is running/);
    assert.equal(calls.length, 0);
    await press("Stop and move to trash", question);
    assert.deepEqual(calls.map((call) => call.path), ["/api/v1/sessions/run/trash?stopRunning=true"]);
  });
});

test("asks again when only the server knows that the thread is running", async () => {
  let stopped = true;
  const answer = (call: Call) => call.path.includes("stopRunning=true") && stopped ? bridgeResponse(204) : bridgeResponse(409, { code: "run_active", detail: "active run" });
  await withTrash({ trashed: [session("run", "Running elsewhere")], answer }, async (view, calls, press) => {
    await press("Delete permanently");
    assert.doesNotMatch(view.container.querySelector(question)!.textContent || "", /is running/);
    await press("Delete permanently", question);
    assert.match(view.container.querySelector(question)!.textContent || "", /This thread is running/);
    assert.equal(view.container.querySelector('[role="alert"]'), null);
    stopped = false;
    await press("Stop and delete", question);
    assert.match(view.container.querySelector('[role="alert"]')!.textContent || "", /did not stop, so nothing was deleted/);
    assert.equal(calls.length, 2, "a refused delete is not repeated on its own");
  });
});

test("empties the trash after confirmation and explains a non-admin token", async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ method: string; path: string; body?: string }> = [];
  let trashed = [session("t1", "First trashed"), session("t2", "Second trashed")];
  globalThis.fetch = async (_input, init) => {
    const req = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    calls.push(req);
    if (req.path.endsWith("/sessions/archived")) return bridgeResponse(200, { items: [] });
    if (req.path.endsWith("/trash") && req.method === "GET") return bridgeResponse(200, { items: trashed });
    if (req.path.endsWith("/trash/purge") && req.method === "POST") { trashed = []; return bridgeResponse(200, { purged: 2 }); }
    throw new Error(`Unexpected request: ${req.method} ${req.path}`);
  };
  const view = setup();
  try {
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [], runningSessionIds: new Set<string>(), onSessionsChanged() {} })));
    const empty = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Empty trash")!;
    await act(async () => { props(empty).onClick({} as never); });
    const confirm = view.container.querySelector(".session-management-confirm")!;
    assert.ok(confirm);
    assert.match(confirm.textContent || "", /cannot be undone/i);
    assert.equal(calls.some((call) => call.path.endsWith("/trash/purge")), false, "opening the confirmation must not purge");
    const cancel = [...confirm.querySelectorAll("button")].find((button) => button.textContent === "Cancel")!;
    await act(async () => { props(cancel).onClick({} as never); });
    assert.equal(calls.some((call) => call.path.endsWith("/trash/purge")), false, "cancelling must not purge");

    const emptyAgain = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Empty trash")!;
    await act(async () => { props(emptyAgain).onClick({} as never); });
    const confirmEmpty = [...view.container.querySelectorAll(".session-management-confirm button")].find((button) => button.textContent === "Empty trash")!;
    await act(async () => { await props(confirmEmpty).onClick({} as never); });
    const purges = calls.filter((call) => call.path.endsWith("/trash/purge"));
    assert.equal(purges.length, 1);
    assert.deepEqual(JSON.parse(purges[0].body || "{}"), { confirm: true });
    assert.match(view.container.textContent || "", /Empty trash completed/);
    assert.match(view.container.textContent || "", /Trash is empty/);

    await act(async () => { view.root.unmount(); });
    view.root = createRoot(view.container);
    trashed = [session("t1", "First trashed")];
    await act(async () => view.root.render(createElement(SessionManagement, { activeSessions: [], runningSessionIds: new Set<string>(), admin: false, onSessionsChanged() {} })));
    const nonAdminEmpty = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Empty trash")!;
    assert.ok(nonAdminEmpty, "the empty trash button stays visible for a non-admin token");
    assert.equal(nonAdminEmpty.disabled, true);
    assert.match(view.container.textContent || "", /does not have the admin scope/);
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
    assert.doesNotMatch(view.container.textContent || "", /No archived threads|Trash is empty/);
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
