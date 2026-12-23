import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Run } from "../../api";
import DetailsPanel from "./DetailsPanel.tsx";
import type { DetailId } from "./detailsModel.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, localStorage: dom.window.localStorage,
  requestAnimationFrame: (run: () => void) => setTimeout(run, 0), IS_REACT_ACT_ENVIRONMENT: true,
});

const run: Run = { ID: "r1", SessionID: "s1", Status: "running", Prompt: "p", Goal: "Return to the first page", DoneCmd: "npm test", CWD: "/work/app", Error: "", UpdatedAt: 5 };
const replies: Record<string, unknown> = {
  "/sessions/s1/context": { historyTokens: 76000, windowTokens: 200000, windowKnown: true },
  "/sessions/s1/usage": { input_tokens: 142000, output_tokens: 10000, runs: 6 },
  "/git/status": { Branch: "main", Files: [{ Path: "src/a.ts", Index: 32, Worktree: 77 }], LineStatsAvailable: true, LineStats: [{ Path: "src/a.ts", Added: 48, Deleted: 20 }] },
  "/schedules": { items: [{ ID: "x", SessionID: "other", Prompt: "Not mine", RunAt: Date.now() / 1000 + 60, Status: "pending" }] },
};

async function render(patch: Partial<Parameters<typeof DetailsPanel>[0]> = {}, answers = replies) {
  const asked: string[] = [];
  const queries: Record<string, URLSearchParams> = {};
  globalThis.fetch = async (_input, init) => {
    const [path, search] = (JSON.parse(String(init?.body)) as { path: string }).path.replace("/api/v1", "").split("?");
    asked.push(path);
    queries[path] = new URLSearchParams(search);
    const value = answers[path];
    return new Response(JSON.stringify({ status: value ? 200 : 500, body: JSON.stringify(value ?? { detail: "broken" }), headers: {} }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const opened: string[] = [];
  const chosen: DetailId[][] = [];
  const props = {
    sessionID: "s1", server: "http://isolated.test", cwd: "/work/app", connected: true, runs: [run],
    steps: [{ step: "Look", status: "completed" as const }, { step: "Write a test", status: "in_progress" as const }],
    version: "1", items: ["goal", "checklist", "context", "changes", "schedule"] as DetailId[], onItems: (items: DetailId[]) => chosen.push(items),
    placement: "tab" as const, onOpenPanel: (panel: string) => opened.push(panel), onOpenSession() {}, ...patch,
  };
  await act(async () => root.render(<DetailsPanel {...props} />));
  await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
  return { container, opened, chosen, asked, queries, text: () => container.textContent || "", button: (name: string) => [...container.querySelectorAll("button")].find((item) => (item.getAttribute("aria-label") || item.textContent || "").startsWith(name))!,
    async done() { await act(async () => root.unmount()); container.remove(); } };
}

test("the chosen cards show what the thread has, and an empty one stays out of the way", async () => {
  const view = await render();
  try {
    assert.match(view.text(), /Return to the first page/);
    assert.match(view.text(), /1 of 2 done/);
    assert.match(view.text(), /About 38%/);
    assert.match(view.text(), /\+48−20/);
    assert.doesNotMatch(view.text(), /Not mine|Next scheduled run/, "another thread's schedule is not this thread's");
    await act(async () => view.button("Open the diff").click());
    await act(async () => view.button("src/a.ts").click());
    assert.deepEqual(view.opened, ["Diff:*", "Diff:src/a.ts"]);
  } finally { await view.done(); }
});

test("an unknown model limit gives no percentage, and a failed read says so", async () => {
  const unknown = await render({ items: ["context"] }, { ...replies, "/sessions/s1/context": { historyTokens: 76000, windowTokens: 96000, windowKnown: false } });
  try {
    assert.doesNotMatch(unknown.text(), /%/);
    assert.match(unknown.text(), /limit unknown/);
  } finally { await unknown.done(); }
  const broken = await render({ items: ["context", "changes"] }, {});
  try { assert.equal(broken.text().match(/Could not be read/g)?.length, 2); } finally { await broken.done(); }
});

test("Git is read for this thread, so the folder of a temporary thread is not refused", async () => {
  const view = await render({ items: ["changes"] });
  try {
    assert.equal(view.queries["/git/status"].get("sessionID"), "s1");
    assert.equal(view.queries["/git/status"].get("cwd"), "/work/app");
  } finally { await view.done(); }
});

test("only the chosen items are read, and none without a connection", async () => {
  const view = await render({ items: ["goal"] });
  try { assert.deepEqual(view.asked, []); } finally { await view.done(); }
  const offline = await render({ connected: false });
  try { assert.deepEqual(offline.asked, []); assert.match(offline.text(), /Connect to the server/); } finally { await offline.done(); }
});

test("Edit adds, removes and reorders items by keyboard", async () => {
  const view = await render({ items: ["goal", "changes"] });
  try {
    await act(async () => view.button("Edit").click());
    const box = (id: string) => view.container.querySelector<HTMLInputElement>(`[data-detail="${id}"] input`)!;
    await act(async () => box("note").click());
    await act(async () => box("goal").click());
    await act(async () => { view.button("Move Changes").dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true })); });
    assert.deepEqual(view.chosen, [["goal", "changes", "note"], ["changes"], ["changes", "goal"]]);
  } finally { await view.done(); }
});
