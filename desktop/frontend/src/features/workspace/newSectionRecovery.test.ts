import assert from "node:assert/strict";
import test from "node:test";
import {
  decodeNewSectionRecovery,
  encodeNewSectionRecovery,
  newSectionRecoveryPath,
  newSectionOutcomeExpired,
  newSectionSubmissionMatches,
  newSectionMayStart,
  listNewSectionRecovery,
  submitNewSectionSafely,
} from "./newSectionRecovery";

const section = (sectionId: string, workspace: string, text: string) => ({
  version: 1 as const,
  sectionId,
  workspace,
  draft: { text, cwd: workspace, files: "", model: "m1", mode: "build", effort: "high" },
  phase: "draft" as const,
  createdAt: "2026-10-18T00:00:00.000Z",
});

test("new-section recovery keeps multiple drafts separate and rejects cross-workspace records", () => {
  const first = section("s1", "C:/work/one", "draft one");
  const second = section("s2", "C:/work/two", "draft two");
  const restoredFirst = decodeNewSectionRecovery(encodeNewSectionRecovery(first), first.workspace, first.sectionId);
  const restoredSecond = decodeNewSectionRecovery(encodeNewSectionRecovery(second), second.workspace, second.sectionId);
  assert.equal(restoredFirst?.draft.text, "draft one");
  assert.equal(restoredSecond?.draft.text, "draft two");
  assert.equal(decodeNewSectionRecovery(encodeNewSectionRecovery(first), second.workspace, first.sectionId), null);
  assert.equal(newSectionRecoveryPath(first.sectionId), "new-sections/s1.json");
});

test("new-section recovery preserves bounded local image payloads for the exact first prompt", async () => {
  const initial = {
    ...section("image-section", "pending:image-section", "Describe this image"),
    draft: { ...section("image-section", "pending:image-section", "Describe this image").draft, cwd: "", files: "", attachments: [{ id: "image-1", name: "map.png", kind: "image" as const, mediaType: "image/png" as const, data: "AQID" }] },
  };
  const roundTrip = decodeNewSectionRecovery(encodeNewSectionRecovery(initial), "pending:image-section", "image-section");
  assert.deepEqual(roundTrip?.draft.attachments, initial.draft.attachments);

  let sent: Array<{ name: string; data: string }> = [];
  const result = await submitNewSectionSafely(initial, {
    render: async (draft) => draft.text,
    createSession: async () => ({ id: "session-image", cwd: "/managed/image-session" }),
    sendPrompt: async (prompt) => { sent = prompt.inlineImages || []; },
    status: async () => ({ state: "unknown" }),
    persist: async () => {},
    remove: async () => {},
    newKey: (() => { let id = 0; return () => `image-key-${++id}`; })(),
    now: () => "2026-11-08T00:00:00.000Z",
  });
  assert.equal(result.state, "submitted");
  assert.deepEqual(sent, [{ name: "map.png", data: "AQID" }]);
});

test("older recovery records default missing effort to provider auto", () => {
  const record = section("s1", "C:/work/one", "draft one");
  const oldRecord = JSON.parse(encodeNewSectionRecovery(record));
  delete oldRecord.draft.effort;
  const restored = decodeNewSectionRecovery(JSON.stringify(oldRecord), record.workspace, record.sectionId);
  assert.equal(restored?.draft.effort, "");
  assert.equal(restored?.draft.agentName, "");
  assert.equal(restored?.draft.goal, "");
  assert.equal(restored?.draft.done, "");
  assert.equal(restored?.draft.autoContinue, false);
  assert.equal(restored?.draft.maxTurns, "3");
});

test("ambiguous first-prompt recovery preserves bounded goal request fields", () => {
  const original = section("s1", "pending:s1", "draft");
  const plan = {
    ...original,
    draft: { ...original.draft, goal: "finish the task", done: "test -f result.txt", autoContinue: true, maxTurns: "4" },
    phase: "needs-verification" as const,
    createRequest: { key: "create-key", startedAt: original.createdAt, signature: "thread request", renderedPrompt: "draft" },
    firstPrompt: { key: "prompt-key", startedAt: original.createdAt, originalText: "draft", renderedPrompt: "draft", mode: "build", effort: "high", sessionId: "session-1", goal: "finish the task", done: "test -f result.txt", maxTurns: 4, autoContinue: true },
  };
  const restored = decodeNewSectionRecovery(encodeNewSectionRecovery(plan), "pending:s1", "s1");
  assert.equal(restored?.draft.goal, "finish the task");
  assert.equal(restored?.draft.done, "test -f result.txt");
  assert.equal(restored?.firstPrompt?.goal, "finish the task");
  assert.equal(restored?.firstPrompt?.done, "test -f result.txt");
  assert.equal(restored?.firstPrompt?.maxTurns, 4);
  assert.equal(restored?.firstPrompt?.autoContinue, true);
  assert.equal(newSectionSubmissionMatches(restored!, restored!.draft), true);
  assert.equal(newSectionSubmissionMatches(restored!, { ...restored!.draft, maxTurns: "5" }), false);
});

test("selected Agent profile is encrypted with the draft and frozen for an ambiguous first prompt", () => {
  const original = { ...section("s1", "C:/work/one", "draft"), draft: { ...section("s1", "C:/work/one", "draft").draft, agentName: "reviewer" } };
  const restored = decodeNewSectionRecovery(encodeNewSectionRecovery(original), original.workspace, original.sectionId);
  assert.equal(restored?.draft.agentName, "reviewer");
  const uncertain = {
    ...original,
    phase: "needs-verification" as const,
    firstPrompt: { key: "prompt-key", startedAt: "2026-10-18T00:00:00.000Z", originalText: "draft", renderedPrompt: "draft", mode: "build", effort: "high", agentName: "reviewer", sessionId: "session-1" },
  };
  assert.equal(newSectionSubmissionMatches(uncertain, original.draft), true);
  assert.equal(newSectionSubmissionMatches(uncertain, { ...original.draft, agentName: "other-agent" }), false);
});

test("auto effort survives recovery for both draft and first-prompt stages", () => {
  const base = section("s1", "pending:s1", "draft");
  const draft = { ...base, draft: { ...base.draft, effort: "" } };
  assert.equal(decodeNewSectionRecovery(encodeNewSectionRecovery(draft), "pending:s1", "s1")?.draft.effort, "");
  const created = {
    ...draft,
    phase: "session-created" as const,
    createRequest: { key: "create", startedAt: draft.createdAt, signature: "signature", renderedPrompt: draft.draft.text },
    firstPrompt: { key: "prompt", startedAt: "", originalText: draft.draft.text, renderedPrompt: draft.draft.text, mode: draft.draft.mode, effort: "", sessionId: "session-1" },
  };
  assert.equal(decodeNewSectionRecovery(encodeNewSectionRecovery(created), "pending:s1", "s1")?.firstPrompt?.effort, "");
});

test("recovery rejects malformed records and stops unknown operations after the idempotency TTL", () => {
  const record = { ...section("s1", "C:/work/one", "original"), phase: "creating-session" as const, create: { key: "k", startedAt: "2026-10-16T00:00:00.000Z" } };
  assert.equal(decodeNewSectionRecovery("{}", record.workspace, record.sectionId), null);
  assert.equal(newSectionMayStart(record), false);
  assert.equal(newSectionOutcomeExpired(record.create.startedAt, Date.parse("2026-10-18T00:00:00.000Z")), true);
});

test("a recovered ambiguous prompt cannot be replayed with changed content", () => {
  const record = { ...section("s1", "C:/work/one", "original"), phase: "sending-first-prompt" as const, firstPrompt: { key: "prompt-key", startedAt: "2026-10-18T00:00:00.000Z", originalText: "original", renderedPrompt: "original\nattachment", mode: "build", effort: "high", sessionId: "session-1" } };
  assert.equal(newSectionSubmissionMatches(record, { ...record.draft, text: "changed" }), false);
  assert.equal(newSectionSubmissionMatches(record, record.draft), true);
});

test("thread creation and first prompt are persisted as separate idempotent stages", async () => {
  const initial = section("s1", "C:/work/one", "original");
  const persisted: string[] = [];
  const createdSessions: string[] = [];
  const prompts: Array<{ prompt: string; effort: string }> = [];
  let removals = 0;
  const ops = {
    render: async (draft: typeof initial.draft) => draft.text,
    createSession: async (_body: { title: string; model: string; workspaceType: "temporary" }, key: string) => { createdSessions.push(key); return { id: "session-1", cwd: "/managed/session-1" }; },
    sendPrompt: async (prompt: { sessionId: string; prompt: string; effort: string }, key: string) => { prompts.push({ prompt: `${prompt.sessionId}:${prompt.prompt}:${key}`, effort: prompt.effort }); },
    status: async () => ({ state: "unknown" as const }),
    persist: async (record: { phase: string }) => { persisted.push(record.phase); },
    remove: async () => { removals++; },
    newKey: (() => { let id = 0; return () => `key-${++id};` })(),
    now: () => "2026-10-18T00:00:00.000Z",
  };

  const result = await submitNewSectionSafely(initial, ops);
  assert.equal(result.state, "submitted");
  assert.equal(result.sessionId, "session-1");
  assert.deepEqual(persisted, ["draft", "creating-session", "session-created", "sending-first-prompt"]);
  assert.equal(createdSessions.length, 1);
  assert.equal(prompts.length, 1);
  assert.equal(prompts[0].prompt.split(":")[1], "original");
  assert.equal(prompts[0].effort, "high");
  assert.equal(result.record.workspace, "/managed/session-1");
  assert.equal(removals, 1);
});

test("a project-scoped new thread keeps its folder through recovery and creates a project thread", async () => {
  const projectPath = "C:/work/project";
  const base = section("project-section", "pending:project-section", "original");
  const initial = { ...base, projectPath, draft: { ...base.draft, cwd: projectPath } };
  const recovered = decodeNewSectionRecovery(encodeNewSectionRecovery(initial), "pending:project-section", "project-section");
  assert.equal(recovered?.projectPath, projectPath);
  assert.equal(recovered?.draft.cwd, projectPath);

  let createBody: { title: string; model: string; workspaceType?: "temporary"; cwd?: string } | undefined;
  const result = await submitNewSectionSafely(initial, {
    render: async (draft) => draft.text,
    createSession: async (body) => {
      createBody = body;
      return { id: "project-session", cwd: body.cwd || "/managed/project-session" };
    },
    sendPrompt: async () => {},
    status: async () => ({ state: "unknown" }),
    persist: async () => {},
    remove: async () => {},
    newKey: (() => { let id = 0; return () => `project-key-${++id}`; })(),
    now: () => "2026-11-08T00:00:00.000Z",
  });
  assert.deepEqual(createBody, { title: "original", model: "m1", cwd: projectPath });
  assert.equal(result.state, "submitted");
  assert.equal(result.record.workspace, projectPath);
});

test("unknown or expired thread creation never triggers a second creation", async () => {
  const initial = section("s1", "C:/work/one", "original");
  let creations = 0;
  let now = "2026-10-18T00:00:00.000Z";
  const ops = {
    render: async () => "original",
    createSession: async () => { creations++; throw new Error("response lost"); },
    sendPrompt: async () => {},
    status: async () => ({ state: "unknown" as const }),
    persist: async () => {},
    remove: async () => {},
    newKey: () => "create-key",
    now: () => now,
  };
  const first = await submitNewSectionSafely(initial, ops);
  assert.equal(first.state, "unknown");
  const expired = { ...first.record, phase: "creating-session" as const, createRequest: { ...first.record.createRequest!, startedAt: "2026-10-16T00:00:00.000Z" } };
  now = "2026-10-18T00:00:00.000Z";
  const second = await submitNewSectionSafely(expired, ops);
  assert.equal(second.state, "unknown");
  assert.equal(creations, 1);
});

test("a confirmed unaccepted thread restores the draft without replaying or sending its prompt", async () => {
  const initial = section("s1", "pending:s1", "original");
  let creations = 0;
  let prompts = 0;
  const ops = {
    render: async () => "original",
    createSession: async () => { creations++; throw Object.assign(new Error("request failed"), { status: 502, requestId: "req-123" }); },
    sendPrompt: async () => { prompts++; },
    status: async () => ({ state: "not-accepted" as const, requestId: "status-456" }),
    persist: async () => {},
    remove: async () => {},
    newKey: () => "create-key",
    now: () => "2026-10-18T00:00:00.000Z",
  };
  const result = await submitNewSectionSafely(initial, ops);
  assert.equal(result.state, "rejected");
  assert.equal(result.record.phase, "draft");
  assert.equal(result.record.draft.text, "original");
  assert.equal(result.record.diagnostics?.at(-2)?.stage, "session-create");
  assert.equal(result.record.diagnostics?.at(-2)?.httpStatus, 502);
  assert.equal(result.record.diagnostics?.at(-2)?.requestId, "req-123");
  assert.equal(result.record.diagnostics?.at(-1)?.outcome, "not-accepted");
  assert.equal(result.record.diagnostics?.at(-1)?.requestId, "status-456");
  assert.equal(creations, 1);
  assert.equal(prompts, 0);
  const restored = decodeNewSectionRecovery(encodeNewSectionRecovery(result.record), "pending:s1", "s1");
  assert.equal(restored?.diagnostics?.at(-2)?.requestId, "req-123");
});

test("conflicting legacy recovery records are retained and isolated from other threads", async () => {
  const startedAt = "2026-10-18T00:00:00.000Z";
  const pending = {
    ...section("s1", "pending:s1", "same title"),
    phase: "creating-session" as const,
    createRequest: { key: "create-a", startedAt, signature: "request-a", renderedPrompt: "same title" },
    firstPrompt: { key: "prompt-a", startedAt: "", originalText: "same title", renderedPrompt: "same title", mode: "build", effort: "high", sessionId: "" },
  };
  const workspace = {
    ...pending,
    workspace: "/managed/session-a",
    draft: { ...pending.draft, cwd: "/managed/session-a" },
    phase: "session-created" as const,
    createRequest: { ...pending.createRequest, key: "create-b", signature: "request-b" },
    firstPrompt: { ...pending.firstPrompt, key: "prompt-b", sessionId: "session-a" },
  };
  const records = [
    { id: "legacy-pending", workspace: pending.workspace, path: "new-sections/s1.json", draft: encodeNewSectionRecovery(pending) },
    { id: "legacy-workspace", workspace: workspace.workspace, path: "new-sections/s1.json", draft: encodeNewSectionRecovery(workspace) },
  ];
  const originalFetch = globalThis.fetch;
  const calls: string[] = [];
  try {
    globalThis.fetch = async (_input, init) => {
      calls.push(init?.method || "GET");
      return new Response(JSON.stringify(records), { status: 200 });
    };
    const result = await listNewSectionRecovery("server-scope");
    assert.deepEqual(result.entries, []);
    assert.deepEqual(result.conflicts.map((item) => item.sectionId), ["s1"]);
    assert.deepEqual(calls, ["GET"]);
  } finally { globalThis.fetch = originalFetch; }
});

test("a lost stable-save response keeps legacy records and recovers them on the next startup", async () => {
  const startedAt = "2026-10-18T00:00:00.000Z";
  const record = {
    ...section("s1", "/managed/session-a", "same task"),
    phase: "needs-verification" as const,
    createRequest: { key: "create-key", startedAt, signature: "create-signature", renderedPrompt: "same task" },
    firstPrompt: { key: "prompt-key", startedAt, originalText: "same task", renderedPrompt: "same task", mode: "build", effort: "high", sessionId: "session-a" },
  };
  const stored = [
    { id: "legacy-pending", workspace: "pending:s1", path: "new-sections/s1.json", draft: encodeNewSectionRecovery({ ...record, workspace: "pending:s1", draft: { ...record.draft, cwd: "" } }) },
    { id: "legacy-managed", workspace: record.workspace, path: "new-sections/s1.json", draft: encodeNewSectionRecovery(record) },
  ];
  const originalFetch = globalThis.fetch;
  let loseFirstSaveResponse = true;
  try {
    globalThis.fetch = async (input, init) => {
      const url = new URL(String(input), "http://local");
      if (url.pathname !== "/desktop-api/new-sections") throw new Error(`unexpected request ${url.pathname}`);
      if (!init?.method || init.method === "GET") return new Response(JSON.stringify(stored), { status: 200 });
      if (init.method === "POST") {
        const body = JSON.parse(String(init.body));
        const stable = { id: "stable-s1", workspace: body.workspace, path: body.path, draft: body.draft };
        const index = stored.findIndex((entry) => entry.id === stable.id);
        if (index < 0) stored.push(stable);
        else stored[index] = stable;
        if (loseFirstSaveResponse) {
          loseFirstSaveResponse = false;
          throw new Error("save response lost after durable write");
        }
        return new Response(JSON.stringify({ id: stable.id }), { status: 200 });
      }
      if (init.method === "DELETE") {
        const id = url.searchParams.get("id");
        const index = stored.findIndex((entry) => entry.id === id);
        if (index >= 0) stored.splice(index, 1);
        return new Response(null, { status: 204 });
      }
      throw new Error(`unexpected method ${init.method}`);
    };

    const interrupted = await listNewSectionRecovery("server-scope");
    assert.deepEqual(interrupted.entries, []);
    assert.equal(interrupted.conflicts[0]?.sectionId, "s1");
    assert.equal(stored.length, 3);

    const resumed = await listNewSectionRecovery("server-scope");
    assert.deepEqual(resumed.conflicts, []);
    assert.equal(resumed.entries.length, 1);
    assert.equal(resumed.entries[0].record.phase, "needs-verification");
    assert.equal(stored.length, 1);
    assert.equal(stored[0].id, "stable-s1");
    assert.equal(JSON.parse(stored[0].draft).firstPrompt.key, "prompt-key");
  } finally { globalThis.fetch = originalFetch; }
});

test("partial legacy cleanup survives a restart without replaying an unknown operation", async () => {
  const startedAt = "2026-10-18T00:00:00.000Z";
  const record = {
    ...section("s1", "/managed/session-a", "same task"),
    phase: "needs-verification" as const,
    createRequest: { key: "create-key", startedAt, signature: "create-signature", renderedPrompt: "same task" },
    firstPrompt: { key: "prompt-key", startedAt, originalText: "same task", renderedPrompt: "same task", mode: "build", effort: "high", sessionId: "session-a" },
  };
  const legacy = ["legacy-a", "legacy-b"].map((id) => ({ id, workspace: record.workspace, path: "new-sections/s1.json", draft: encodeNewSectionRecovery(record) }));
  const unrelated = { id: "other", workspace: "pending:s2", path: "new-sections/s2.json", draft: encodeNewSectionRecovery(section("s2", "pending:s2", "other draft")) };
  const stored = [...legacy, unrelated];
  const originalFetch = globalThis.fetch;
  let loseFirstDeleteResponse = true;
  let failSecondDelete = true;
  try {
    globalThis.fetch = async (input, init) => {
      const url = new URL(String(input), "http://local");
      if (url.pathname !== "/desktop-api/new-sections") throw new Error(`unexpected request ${url.pathname}`);
      if (!init?.method || init.method === "GET") return new Response(JSON.stringify(stored), { status: 200 });
      if (init.method === "POST") {
        const body = JSON.parse(String(init.body));
        const id = `stable-${JSON.parse(body.draft).sectionId}`;
        const stable = { id, workspace: body.workspace, path: body.path, draft: body.draft };
        const index = stored.findIndex((entry) => entry.id === id);
        if (index < 0) stored.push(stable);
        else stored[index] = stable;
        return new Response(JSON.stringify({ id }), { status: 200 });
      }
      if (init.method === "DELETE") {
        const id = url.searchParams.get("id");
        if (failSecondDelete && id === "legacy-b") return new Response("delete unavailable", { status: 503 });
        const index = stored.findIndex((entry) => entry.id === id);
        if (index >= 0) stored.splice(index, 1);
        if (loseFirstDeleteResponse && id === "legacy-a") {
          loseFirstDeleteResponse = false;
          throw new Error("delete response lost after durable removal");
        }
        return new Response(null, { status: 204 });
      }
      throw new Error(`unexpected method ${init.method}`);
    };

    const interrupted = await listNewSectionRecovery("server-scope");
    assert.deepEqual(interrupted.entries.map((entry) => entry.record.sectionId), ["s1", "s2"]);
    assert.equal(stored.some((entry) => entry.id === "stable-s1"), true);
    assert.equal(stored.some((entry) => entry.id === "legacy-a"), false);
    assert.equal(stored.some((entry) => entry.id === "legacy-b"), true);

    failSecondDelete = false;
    const resumed = await listNewSectionRecovery("server-scope");
    assert.deepEqual(resumed.conflicts, []);
    assert.deepEqual(resumed.entries.map((entry) => entry.record.sectionId).sort(), ["s1", "s2"]);
    assert.equal(stored.filter((entry) => entry.path === "new-sections/s1.json").length, 1);
    assert.equal(stored.some((entry) => entry.id === "stable-s2" && JSON.parse(entry.draft).draft.text === "other draft"), true);
  } finally { globalThis.fetch = originalFetch; }
});

test("a failed stable save retains old records and does not block another thread", async () => {
  const startedAt = "2026-10-18T00:00:00.000Z";
  const pending = {
    ...section("s1", "pending:s1", "same task"),
    phase: "creating-session" as const,
    createRequest: { key: "create-key", startedAt, signature: "create-signature", renderedPrompt: "same task" },
  };
  const managed = {
    ...pending,
    workspace: "/managed/session-a",
    draft: { ...pending.draft, cwd: "/managed/session-a" },
  };
  const stored = [
    { id: "legacy-pending", workspace: pending.workspace, path: "new-sections/s1.json", draft: encodeNewSectionRecovery(pending) },
    { id: "legacy-managed", workspace: managed.workspace, path: "new-sections/s1.json", draft: encodeNewSectionRecovery(managed) },
    { id: "other", workspace: "pending:s2", path: "new-sections/s2.json", draft: encodeNewSectionRecovery(section("s2", "pending:s2", "other draft")) },
  ];
  const originalFetch = globalThis.fetch;
  let failFirstSave = true;
  try {
    globalThis.fetch = async (input, init) => {
      const url = new URL(String(input), "http://local");
      if (url.pathname !== "/desktop-api/new-sections") throw new Error(`unexpected request ${url.pathname}`);
      if (!init?.method || init.method === "GET") return new Response(JSON.stringify(stored), { status: 200 });
      if (init.method === "POST") {
        const body = JSON.parse(String(init.body));
        const id = `stable-${JSON.parse(body.draft).sectionId}`;
        if (failFirstSave && id === "stable-s1") {
          failFirstSave = false;
          return new Response("storage full", { status: 503 });
        }
        const stable = { id, workspace: body.workspace, path: body.path, draft: body.draft };
        const index = stored.findIndex((entry) => entry.id === id);
        if (index < 0) stored.push(stable);
        else stored[index] = stable;
        return new Response(JSON.stringify({ id }), { status: 200 });
      }
      if (init.method === "DELETE") {
        const id = url.searchParams.get("id");
        const index = stored.findIndex((entry) => entry.id === id);
        if (index >= 0) stored.splice(index, 1);
        return new Response(null, { status: 204 });
      }
      throw new Error(`unexpected method ${init.method}`);
    };

    const firstStart = await listNewSectionRecovery("server-scope");
    assert.deepEqual(firstStart.entries.map((entry) => entry.record.sectionId), ["s2"]);
    assert.deepEqual(firstStart.conflicts.map((entry) => entry.sectionId), ["s1"]);
    assert.deepEqual(stored.filter((entry) => entry.path === "new-sections/s1.json").map((entry) => entry.id), ["legacy-pending", "legacy-managed"]);
    assert.equal(stored.some((entry) => entry.id === "stable-s2"), true);

    const nextStart = await listNewSectionRecovery("server-scope");
    assert.deepEqual(nextStart.conflicts, []);
    assert.deepEqual(nextStart.entries.map((entry) => entry.record.sectionId).sort(), ["s1", "s2"]);
    assert.equal(stored.filter((entry) => entry.path === "new-sections/s1.json").length, 1);
    assert.equal(stored.find((entry) => entry.id === "stable-s2")?.draft && JSON.parse(stored.find((entry) => entry.id === "stable-s2")!.draft).draft.text, "other draft");
  } finally { globalThis.fetch = originalFetch; }
});

test("a lost create response is reconciled to its original workspace before the first prompt", async () => {
  const initial = section("s1", "pending:s1", "original");
  let creates = 0;
  const sent: Array<{ cwd: string; sessionId: string }> = [];
  const result = await submitNewSectionSafely(initial, {
    render: async (draft) => draft.text,
    createSession: async () => { creates++; throw new Error("response lost"); },
    sendPrompt: async (body) => { sent.push({ cwd: body.cwd, sessionId: body.sessionId }); },
    status: async () => ({ state: "response-stored", httpStatus: 201, id: "session-1", cwd: "/managed/session-1" }),
    persist: async () => {},
    remove: async () => {},
    newKey: (() => { let id = 0; return () => `key-${++id}`; })(),
    now: () => "2026-10-18T00:00:00.000Z",
  });
  assert.equal(result.state, "submitted");
  assert.equal(creates, 1);
  assert.deepEqual(sent, [{ cwd: "/managed/session-1", sessionId: "session-1" }]);
  assert.equal(result.record.workspace, "/managed/session-1");
});

test("an unknown first-prompt outcome is retained and never automatically replayed", async () => {
  const initial = section("s1", "C:/work/one", "original");
  let prompts = 0;
  let removals = 0;
  const ops = {
    render: async () => "original",
    createSession: async () => ({ id: "session-1", cwd: "/managed/session-1" }),
    sendPrompt: async () => { prompts++; throw new Error("response lost"); },
    status: async () => ({ state: "unknown" as const }),
    persist: async () => {},
    remove: async () => { removals++; },
    newKey: (() => { let id = 0; return () => `key-${++id}`; })(),
    now: () => "2026-10-18T00:00:00.000Z",
  };
  const first = await submitNewSectionSafely(initial, ops);
  assert.equal(first.state, "unknown");
  assert.equal(first.record.phase, "needs-verification");
  assert.equal(first.record.firstPrompt?.renderedPrompt, "original");
  const second = await submitNewSectionSafely(first.record, ops);
  assert.equal(second.state, "unknown");
  assert.equal(prompts, 1);
  assert.equal(removals, 0);
});

test("failed and corrupt secure recovery reads reject instead of appearing as empty success", async () => {
  const originalFetch = globalThis.fetch;
  try {
    globalThis.fetch = async () => new Response("storage unavailable", { status: 501 });
    await assert.rejects(listNewSectionRecovery("server-scope"), /storage unavailable/);
    globalThis.fetch = async () => new Response(JSON.stringify([{ path: "../unsafe", workspace: "C:/work", draft: "{}" }]), { status: 200 });
    await assert.rejects(listNewSectionRecovery("server-scope"), /identity is invalid/);
  } finally { globalThis.fetch = originalFetch; }
});

test("a status lookup that hits a brief server fault is retried before the outcome is unknown", async () => {
  const initial = section("s1", "pending:s1", "original");
  let lookups = 0;
  const waits: number[] = [];
  const result = await submitNewSectionSafely(initial, {
    render: async () => "original",
    createSession: async () => { throw Object.assign(new Error("request failed"), { status: 500 }); },
    sendPrompt: async () => {},
    status: async () => {
      lookups++;
      if (lookups < 3) throw Object.assign(new Error("operation status unavailable"), { status: 500 });
      return { state: "response-stored" as const, httpStatus: 201, id: "session-1", cwd: "/managed/s1" };
    },
    persist: async () => {},
    remove: async () => {},
    newKey: () => "create-key",
    now: () => "2026-10-18T00:00:00.000Z",
    sleep: async (ms) => { waits.push(ms); },
  });
  assert.equal(result.state, "submitted");
  assert.equal(lookups, 3);
  assert.deepEqual(waits, [500, 1500]);
});

test("a status lookup rejected with a client error is not retried", async () => {
  const initial = section("s1", "pending:s1", "original");
  let lookups = 0;
  const result = await submitNewSectionSafely(initial, {
    render: async () => "original",
    createSession: async () => { throw new Error("response lost"); },
    sendPrompt: async () => {},
    status: async () => { lookups++; throw Object.assign(new Error("forbidden"), { status: 403 }); },
    persist: async () => {},
    remove: async () => {},
    newKey: () => "create-key",
    now: () => "2026-10-18T00:00:00.000Z",
    sleep: async () => {},
  });
  assert.equal(result.state, "unknown");
  assert.equal(result.record.phase, "needs-verification");
  assert.equal(lookups, 1);
});

test("a draft saved without its folder is read, and an unreadable record locks only its own thread", async () => {
  const closed = { ...section("s1", "pending:s1", "kept text"), draft: { ...section("s1", "pending:s1", "kept text").draft, cwd: "C:\\work\\shop" } };
  const stored = [
    { id: "closed", workspace: "pending:s1", path: "new-sections/s1.json", draft: encodeNewSectionRecovery(closed) },
    { id: "broken", workspace: "pending:s2", path: "new-sections/s2.json", draft: "{" },
  ];
  const originalFetch = globalThis.fetch;
  const calls: string[] = [];
  try {
    globalThis.fetch = async (_input, init) => {
      calls.push(init?.method || "GET");
      return new Response(JSON.stringify(init?.method === "POST" ? { id: "closed" } : stored), { status: 200 });
    };
    const result = await listNewSectionRecovery("server-scope");
    assert.deepEqual(result.entries.map((entry) => [entry.record.draft.text, entry.record.projectPath]), [["kept text", "C:\\work\\shop"]]);
    assert.deepEqual(result.conflicts.map((entry) => entry.sectionId), ["s2"]);
    assert.equal(calls.includes("DELETE"), false, "the unreadable record is kept");
  } finally { globalThis.fetch = originalFetch; }
});
