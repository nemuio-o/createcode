import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { JSDOM } from "jsdom";
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { RunDetail, Session } from "../../api";
import RecoveryPanel from "./RecoveryPanel";

const sessions: Session[] = [
  { id: "session-a", title: "Interrupted section", cwd: "C:/workspace/a", model: "", mode: "build", pinned: false, archived: false, updated_at: 1 },
  { id: "session-b", title: "Other section", cwd: "C:/workspace/b", model: "", mode: "build", pinned: false, archived: false, updated_at: 1 },
];

function setup(t: test.TestContext, handler: (path: string, method: string) => unknown) {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  const previous = { window: globalThis.window, document: globalThis.document, navigator: globalThis.navigator, fetch: globalThis.fetch, act: (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT };
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const requests: Array<{ path: string; method: string }> = [];
  globalThis.fetch = (async (_input: RequestInfo | URL, init?: RequestInit) => {
    const bridgeRequest = JSON.parse(String(init?.body || "{}")) as { method?: string; path?: string };
    const path = bridgeRequest.path || "";
    const method = bridgeRequest.method || "GET";
    requests.push({ path, method });
    const payload = handler(path, method);
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify(payload), headers: { "X-Request-Id": "synthetic" } }), { status: 200, headers: { "Content-Type": "application/json" } });
  }) as typeof fetch;
  const root = createRoot(dom.window.document.getElementById("root")!);
  t.after(async () => {
    await act(async () => root.unmount());
    dom.window.close();
    Object.assign(globalThis, { window: previous.window, document: previous.document, fetch: previous.fetch });
    Object.defineProperty(globalThis, "navigator", { configurable: true, value: previous.navigator });
    if (previous.act === undefined) delete (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT;
    else (globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = previous.act;
  });
  return { dom, root, requests };
}

test("lists unknown Runs read-only, loads details on demand, and opens their session", async (t) => {
  const requests: Array<{ path: string; method: string }> = [];
  const detail: RunDetail = {
    run: { ID: "run-unknown", SessionID: "session-a", Status: "interrupted_unknown", Prompt: "Check the migration", CWD: "C:/workspace/a", Error: "", UpdatedAt: 2 },
    intents: [{ id: "intent-1", run_id: "run-unknown", session_id: "session-a", tool: "bash", outcome: "unknown", started_at: 1, ended_at: 0 }],
    duration_ms: 30,
    pending: 1,
    tool_counts: { bash: 1 },
  };
  const mounted = setup(t, (path, method) => {
    requests.push({ path, method });
    if (path.endsWith("/recovery")) return { items: [
      { RunID: "run-unknown", SessionID: "session-a", Status: "interrupted_unknown", Tools: ["bash"] },
      { RunID: "run-no-tools", SessionID: "session-b", Status: "interrupted_unknown", Tools: null },
    ] };
    if (path.endsWith("/detail")) return detail;
    throw new Error(`Unexpected request ${method} ${path}`);
  });
  const opened: string[] = [];
  await act(async () => {
    mounted.root.render(<RecoveryPanel serverURL="http://server" refreshKey={0} projectScope="" sessions={sessions} sessionProjects={{}} onOpenSession={(id) => opened.push(id)} />);
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
  assert.match(mounted.dom.window.document.body.textContent || "", /Interrupted runs need review/);
  assert.match(mounted.dom.window.document.body.textContent || "", /will not resend them automatically/);
  assert.match(mounted.dom.window.document.body.textContent || "", /Recorded tools: bash/);
  assert.match(mounted.dom.window.document.body.textContent || "", /run-no-tools/);
  assert.match(mounted.dom.window.document.body.textContent || "", /No tool operations were recorded/);
  assert.deepEqual(requests, [{ path: "/api/v1/recovery", method: "GET" }]);

  await act(async () => {
    mounted.dom.window.document.querySelector<HTMLButtonElement>('button[aria-controls^="recovery-detail-"]')!.click();
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
  assert.match(mounted.dom.window.document.body.textContent || "", /Check the migration/);
  assert.match(mounted.dom.window.document.body.textContent || "", /bash: unknown/);
  assert.match(mounted.dom.window.document.body.textContent || "", /outcomes still pending: 1/);
  assert.deepEqual(requests.map(({ path, method }) => [path, method]), [
    ["/api/v1/recovery", "GET"],
    ["/api/v1/runs/run-unknown/detail", "GET"],
  ]);

  const openSession = [...mounted.dom.window.document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "Open session");
  await act(async () => openSession!.click());
  assert.deepEqual(opened, ["session-a"]);
  assert.ok(requests.every((request) => request.method === "GET"), "reviewing recovery never posts a resend or mutation");
});

test("recovery list respects Home project scope and omits empty state", async (t) => {
  const mounted = setup(t, (path) => ({ items: [
    { RunID: "run-a", SessionID: "session-a", Status: "interrupted_unknown", Tools: [] },
    { RunID: "run-b", SessionID: "session-b", Status: "interrupted_unknown", Tools: [] },
  ] }));
  await act(async () => {
    mounted.root.render(<RecoveryPanel serverURL="http://server" refreshKey={0} projectScope="C:/workspace/a" sessions={sessions} sessionProjects={{}} onOpenSession={() => {}} />);
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
  assert.match(mounted.dom.window.document.body.textContent || "", /run-a/);
  assert.doesNotMatch(mounted.dom.window.document.body.textContent || "", /run-b/);

  await act(async () => {
    mounted.root.render(<RecoveryPanel serverURL="http://server" refreshKey={1} projectScope="C:/workspace/missing" sessions={sessions} sessionProjects={{}} onOpenSession={() => {}} />);
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
  assert.equal(mounted.dom.window.document.querySelector(".home-recovery-panel"), null);
});
