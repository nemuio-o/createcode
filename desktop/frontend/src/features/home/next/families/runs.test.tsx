import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import type { Run, Session } from "../../../../api";
import type { Feeds } from "../feeds";
import type { Cells } from "../gridLayout";
import type { WidgetKindId } from "../widgetKinds";
import type { NextHomeActions, NextHomeData, WidgetView } from "../widgetTypes";
import { IMPLS, RUNS_PATH, SCHEDULES_PATH } from "./runs.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, Node: dom.window.Node, KeyboardEvent: dom.window.KeyboardEvent, MouseEvent: dom.window.MouseEvent, IS_REACT_ACT_ENVIRONMENT: true });

const t = (english: string) => english;
const MIN = 60 * 1000;
const HOUR = 60 * MIN;
const now = new Date(2026, 11, 15, 15, 0).getTime();
const ledger = "C:/work/acme-ledger";
const docs = "C:/work/acme-docs";
const LONG = "AcmeLedger の請求 API に、キャンセル理由の記録と Webhook 通知を追加し、既存テストをすべて通す";

const sessions: Session[] = [
  { id: "s1", title: LONG, cwd: ledger, model: "m", mode: "build", pinned: false, archived: false, updated_at: now - 3 * MIN },
  { id: "s2", title: "Fix flaky invoice export test", cwd: ledger, model: "m", mode: "build", pinned: false, archived: false, updated_at: now - 20 * MIN },
  { id: "s3", title: "Rewrite the billing guide", cwd: docs, model: "m", mode: "build", pinned: false, archived: false, updated_at: now - 2 * HOUR },
  { id: "s4", title: "Upgrade the web dependencies", cwd: docs, model: "m", mode: "build", pinned: false, archived: false, updated_at: now - 26 * HOUR },
  { id: "s5", title: "Old archived thread", cwd: docs, model: "m", mode: "build", pinned: false, archived: true, updated_at: now - MIN },
];

const run = (over: Partial<Run> & Pick<Run, "ID" | "SessionID" | "Status">): Run => ({ Prompt: "Add the cancel_reason column\nand more", CWD: ledger, Error: "", UpdatedAt: now - MIN, CreatedAt: now - 30 * MIN, ...over });

const runs: Run[] = [
  run({ ID: "r1", SessionID: "s1", Status: "running", CreatedAt: now - 40 * MIN, UpdatedAt: now - 18 * MIN, AgentName: "builder" }),
  run({ ID: "r1c", SessionID: "s1", ParentRunID: "r1", Status: "running", CreatedAt: now - 10 * MIN, UpdatedAt: now - MIN, Prompt: "child work" }),
  run({ ID: "r2", SessionID: "s2", Status: "running", CreatedAt: now - 12 * MIN, UpdatedAt: now - 2 * MIN }),
  run({ ID: "r3", SessionID: "s3", Status: "queued", CWD: docs, CreatedAt: now - 5 * MIN }),
  run({ ID: "r4", SessionID: "s4", Status: "running", CWD: docs, CreatedAt: now - 50 * MIN, UpdatedAt: now - 30 * MIN }),
  run({ ID: "e1", SessionID: "s2", Status: "completed", CreatedAt: now - 3 * HOUR, EndedAt: now - 2 * HOUR }),
  run({ ID: "e2", SessionID: "s3", Status: "failed", CWD: docs, Error: "pnpm --filter api run test exited with 1", CreatedAt: now - 2 * HOUR, EndedAt: now - 90 * MIN }),
  run({ ID: "e3", SessionID: "s4", Status: "cancelled", CWD: docs, StopReason: "user", CreatedAt: now - 5 * HOUR, EndedAt: now - 4 * HOUR }),
  run({ ID: "e4", SessionID: "s1", Status: "completed", CreatedAt: now - 30 * HOUR, EndedAt: now - 29 * HOUR }),
  run({ ID: "j1", SessionID: "s1", Status: "running", Kind: "job", Prompt: "background job" }),
];

function makeData(over: Partial<NextHomeData> = {}): NextHomeData {
  return {
    approvals: [{ id: "a1", run_id: "r4", session: "s4", tool: "bash", args: "{\"command\":\"pnpm --filter api exec db-migrate up --env staging\"}", status: "pending", requested_at: now - 12 * MIN }],
    questions: [], runs, sessions, notices: [],
    projects: [{ path: ledger, name: "AcmeLedger", sessions: 2 }, { path: docs, name: "Acme Docs", sessions: 2 }],
    approvalsState: "ready", questionsState: "ready", noticesState: "ready",
    loading: false, runState: "ready", connected: true, now,
    git: {}, gitFor: () => ({ state: "not-git" }), github: { state: "none" }, githubFor: () => ({ state: "none" }),
    feeds: {}, project: "", changesProject: "", server: "http://127.0.0.1:8090",
    ...over,
  };
}

const calls: string[] = [];
const actions: NextHomeActions = {
  openSession: (id) => calls.push(`open:${id}`), newSection: () => calls.push("new"), refresh: () => calls.push("refresh"),
  stopRun: (item) => calls.push(`stop:${item.ID}`), openProject: (path) => calls.push(`project:${path}`),
};

const c = (w: number, h: number): Cells => ({ w, h });
function show(kind: WidgetKindId, cells: Cells, data = makeData(), over: Partial<NextHomeActions> = {}): { view: WidgetView; html: string } {
  const view = IMPLS[kind]!.view({ cells, data, actions: { ...actions, ...over }, t, language: "en" });
  const html = view.children ? renderToStaticMarkup(<>{view.children as ReactNode}</>) : "";
  return { view, html };
}
const feedsWith = (path: string, value: unknown): Feeds => ({ [path]: { state: "ready", value, fetchedAt: now - 2 * MIN } });

// ---------- running ----------

test("running: 1x1 shows the running count and the queue, without rows", () => {
  const { view, html } = show("running", c(1, 1));
  assert.equal(view.state, "ready");
  assert.equal(view.answer, "2", "child runs, jobs and a run that waits for a decision are not counted");
  assert.equal(view.answerNote, "1 waiting for you · 1 queued");
  assert.equal(html, "");
});

test("running: 2x1 shows the oldest running run only", () => {
  const { html } = show("running", c(2, 1));
  assert.match(html, /Upgrade the web dependencies/);
  assert.equal((html.match(/class="nh-row"/g) || []).length, 1);
});

test("running: 3x3 rows show the thread, its project and how long it has run; a word only for another state; no Stop", () => {
  assert.equal((show("running", c(3, 2)).html.match(/class="nh-row"/g) || []).length, 4, "3x2 fits four one-line rows");
  const { html } = show("running", c(3, 3));
  assert.match(html, /Waiting for a decision · Acme Docs/);
  assert.match(html, /<span class="sr-only">Running <\/span>AcmeLedger/);
  assert.match(html, /class="nh-meter"[\s\S]*?class="nh-row-meta">\d+ /);
  assert.match(html, /Queued · Acme Docs/);
  assert.doesNotMatch(html, /child work|background job/);
  assert.doesNotMatch(html, />Stop</);
  assert.doesNotMatch(html, /C:\/work/, "never a raw path");
});

test("running: 4x3 adds prompt, agent and sub-agents, and Stop only on running rows", () => {
  const { html } = show("running", c(4, 3));
  assert.match(html, /Add the cancel_reason column · builder · 1 sub-agent/);
  assert.equal((html.match(/aria-label="Stop /g) || []).length, 2, "not on the decision row or the queued row");
  assert.doesNotMatch(html, /aria-label="Stop Upgrade the web dependencies"/);
});

test("running: Stop asks first; Keep running cancels; Stop stops", async () => {
  const { view } = show("running", c(4, 3));
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  await act(async () => { root.render(createElement("div", null, view.children as ReactNode)); });
  calls.length = 0;
  const stop = () => container.querySelector<HTMLButtonElement>(`button[aria-label="Stop ${LONG}"]`)!;
  await act(async () => { stop().click(); });
  assert.match(container.textContent || "", /Stop this run\?/);
  assert.equal(calls.length, 0, "nothing is stopped before confirming");
  const keep = [...container.querySelectorAll("button")].find((button) => button.textContent === "Keep running")!;
  assert.equal(document.activeElement, keep, "focus moves to the safe choice");
  await act(async () => { keep.click(); });
  assert.equal(calls.length, 0);
  await act(async () => { stop().click(); });
  const confirm = [...container.querySelectorAll("button.danger")][0] as HTMLButtonElement;
  await act(async () => { confirm.click(); });
  assert.deepEqual(calls, ["stop:r1"]);
  act(() => root.unmount()); container.remove();
});

test("running: empty, loading, failed and not connected", () => {
  assert.equal(show("running", c(3, 2), makeData({ runs: [runs[5]] })).view.state, "empty");
  assert.equal(show("running", c(3, 2), makeData({ runState: "loading" })).view.state, "loading");
  const failedView = show("running", c(3, 2), makeData({ runState: "failed" })).view;
  assert.equal(failedView.state, "failed");
  calls.length = 0; failedView.retry?.(); assert.deepEqual(calls, ["refresh"]);
  assert.equal(show("running", c(3, 2), makeData({ connected: false, runState: "loading" })).view.state, "unavailable");
  assert.ok(show("running", c(3, 2), makeData({ connected: false })).view.partial, "stale data is marked partial");
});

// ---------- run-silence ----------

test("run-silence: 1x1 shows the longest silence and flags it after 10 minutes", () => {
  const { view } = show("run-silence", c(1, 1));
  assert.equal(view.answer, "18 min", "the decision-waiting run (30 min) is excluded");
  assert.equal(view.answerNote, "without an update");
  assert.equal(view.tone, "warn");
  assert.doesNotMatch(JSON.stringify(view), /stuck/i);
});

test("run-silence: 2x1 names the thread and project of the longest", () => {
  const { html } = show("run-silence", c(2, 1));
  assert.match(html, /AcmeLedger/);
  assert.match(html, /キャンセル理由/);
});

test("run-silence: 2x2 draws a dial per run against 10 minutes, longest first", () => {
  const { html } = show("run-silence", c(2, 2));
  assert.match(html, /a full ring is 10 minutes/);
  assert.ok(html.indexOf("18 min without") < html.indexOf("2 min without"), "longest first");
  assert.match(html, /stroke-dasharray="100 100"/, "past 10 minutes the ring is full");
  assert.match(html, /stroke-dasharray="20 100"/);
  assert.match(html, /1 run waiting for a decision is not counted/);
  assert.doesNotMatch(html, />Stop</);
});

test("run-silence: 3x3 offers Stop only for runs over 10 minutes", () => {
  const { html } = show("run-silence", c(3, 3));
  assert.equal((html.match(/aria-label="Stop /g) || []).length, 1);
});

test("run-silence: empty and failed", () => {
  assert.equal(show("run-silence", c(2, 2), makeData({ runs: [runs[3]] })).view.state, "empty");
  assert.equal(show("run-silence", c(2, 2), makeData({ runState: "failed" })).view.state, "failed");
});

// ---------- scheduled ----------

const schedules = { items: [
  { ID: "p2", SessionID: "s2", Cwd: ledger, Prompt: "Run the nightly invoice export", RunAt: now + 3 * HOUR, Status: "pending", Recurrence: "daily", Every: 1, StopAt: new Date(2026, 11, 31, 9, 0).getTime() },
  { ID: "p1", SessionID: "s3", Cwd: docs, Prompt: "Check broken links", RunAt: now + 25 * MIN, Status: "pending" },
  { ID: "p3", SessionID: "s1", Cwd: ledger, Prompt: "Weekly dependency review", RunAt: now + 30 * HOUR, Status: "pending", Recurrence: "weekly", Every: 2 },
  { ID: "px", SessionID: "s1", Prompt: "already done", RunAt: now - HOUR, Status: "completed" },
] };

test("scheduled: 1x1 shows when the next run starts and its thread", () => {
  const { view } = show("scheduled", c(1, 1), makeData({ feeds: feedsWith(SCHEDULES_PATH, schedules) }));
  assert.equal(view.answer, "in 25 min");
  assert.equal(view.answerNote, "Rewrite the billing guide");
});

test("scheduled: a row opens the thread's schedules, or the thread where the app cannot open them", () => {
  const press = (actions: Partial<NextHomeActions>) => {
    const { view } = show("scheduled", c(2, 1), makeData({ feeds: feedsWith(SCHEDULES_PATH, schedules) }), actions);
    const host = document.createElement("div");
    const root = createRoot(host);
    act(() => { root.render(createElement("div", null, view.children as ReactNode)); });
    act(() => { host.querySelector<HTMLButtonElement>(".nh-row")!.click(); });
    act(() => { root.unmount(); });
  };
  const opened: string[] = [];
  press({ openSession: (id) => { opened.push(`thread ${id}`); }, openSchedules: (id) => { opened.push(`schedules ${id}`); } });
  press({ openSession: (id) => { opened.push(`thread ${id}`); }, openSchedules: undefined });
  assert.deepEqual(opened, ["schedules s3", "thread s3"]);
});

test("scheduled: 2x1 shows the next one; 3x3 lists by time; 4x3 adds cadence and prompt", () => {
  const data = makeData({ feeds: feedsWith(SCHEDULES_PATH, schedules) });
  assert.equal((show("scheduled", c(2, 1), data).html.match(/class="nh-row"/g) || []).length, 1);
  const list = show("scheduled", c(3, 3), data).html;
  assert.ok(list.indexOf("Rewrite the billing guide") < list.indexOf("Fix flaky invoice export test"));
  assert.doesNotMatch(list, /already done|Every day/);
  const wideView = show("scheduled", c(4, 3), data);
  assert.match(wideView.html, /Every day · until 12\/31/);
  assert.match(wideView.html, /Every 2 weeks · Weekly dependency review/);
  assert.match(wideView.view.updated || "", /Updated 2 min ago/);
  assert.deepEqual(IMPLS.scheduled!.feeds!({ project: "", latestSession: "", recentSessions: [], feeds: {} }), [SCHEDULES_PATH]);
});

test("scheduled: loading, empty, failed and unavailable", () => {
  assert.equal(show("scheduled", c(2, 2)).view.state, "loading");
  assert.equal(show("scheduled", c(2, 2), makeData({ feeds: feedsWith(SCHEDULES_PATH, { items: [] }) })).view.state, "empty");
  assert.equal(show("scheduled", c(2, 2), makeData({ feeds: { [SCHEDULES_PATH]: { state: "failed", message: "boom", status: 500 } } })).view.state, "failed");
  assert.equal(show("scheduled", c(2, 2), makeData({ feeds: { [SCHEDULES_PATH]: { state: "failed", message: "no", status: 501 } } })).view.state, "unavailable");
});

// ---------- results ----------

test("results: 1x1 shows the latest result word, its thread and when", () => {
  const { view, html } = show("results", c(1, 1));
  assert.equal(view.answer, "Failed");
  assert.equal(view.tone, "failed");
  assert.equal(view.answerNote, "1 h ago");
  assert.match(html, /Rewrite the billing guide/);
});

test("results: 3x4 lists ended runs newest first with word and project; 4x4 adds the reason", () => {
  const { view, html } = show("results", c(3, 4));
  assert.equal(view.answer, "Failed", "the headline is the latest result at every size");
  assert.ok(html.indexOf("Failed · Acme Docs") < html.indexOf("Done · AcmeLedger"));
  assert.match(html, /Stopped · Acme Docs/);
  assert.doesNotMatch(html, /exited with 1/);
  assert.match(show("results", c(4, 4)).html, /pnpm --filter api run test exited with 1 · Add the cancel_reason column/);
  assert.equal((show("results", c(2, 1)).html.match(/class="nh-row"/g) || []).length, 1);
});

test("results: empty and failed", () => {
  assert.equal(show("results", c(3, 2), makeData({ runs: [runs[0]] })).view.state, "empty");
  assert.equal(show("results", c(3, 2), makeData({ runState: "failed" })).view.state, "failed");
});

// ---------- outcome-mix ----------

const runsFeed = (items: Run[]) => feedsWith(RUNS_PATH, { items, nextCursor: "" });

test("outcome-mix: 1x1 shows done out of finished in 24 h", () => {
  const { view } = show("outcome-mix", c(1, 1), makeData({ feeds: runsFeed(runs) }));
  assert.equal(view.answer, "1 / 3");
  assert.match(view.answerLabel || "", /1 failed, 1 stopped/);
});

test("outcome-mix: a bar with every count, and at 4x3 a column per project, most failures first", () => {
  const data = makeData({ feeds: runsFeed(runs) });
  const band = show("outcome-mix", c(2, 1), data).html;
  assert.match(band, /Stopped<\/span> <b>1<\/b>/);
  assert.match(show("outcome-mix", c(2, 2), data).html, /nh-split-bar[\s\S]*Failed<\/span> <b>1<\/b>/);
  const wideHtml = show("outcome-mix", c(4, 3), data).html;
  assert.ok(wideHtml.indexOf("Acme Docs") < wideHtml.indexOf("AcmeLedger"), "the project with failures first");
  assert.match(wideHtml, /Acme Docs: Done 0, Failed 1, Stopped 1/);
});

test("results and outcome-mix: an unknown outcome is counted apart from failures, and named only when there is one", () => {
  const lost = run({ ID: "e5", SessionID: "s1", Status: "interrupted_unknown", CreatedAt: now - 20 * MIN, EndedAt: now - 5 * MIN });
  const data = makeData({ runs: [...runs, lost], feeds: runsFeed([...runs, lost]) });
  const mix = show("outcome-mix", c(4, 3), data);
  assert.equal(mix.view.answer, "1 / 4");
  assert.match(mix.view.answerLabel || "", /1 failed, 1 outcome unknown, 1 stopped/);
  assert.match(mix.html, /data-tone="unclear"[^>]*title="Outcome unknown 1"/);
  assert.match(mix.html, /AcmeLedger: Done 1, Failed 0, Outcome unknown 1, Stopped 0/);
  assert.doesNotMatch(show("outcome-mix", c(4, 3), makeData({ feeds: runsFeed(runs) })).html, /Outcome unknown/);
  const latest = show("results", c(3, 2), data);
  assert.equal(latest.view.answer, "Outcome unknown");
  assert.match(latest.html, /data-result="unclear"/);
});

test("outcome-mix: nothing in 24 h is a dash; failed feed falls back to /status; both failing is failed", () => {
  const empty = show("outcome-mix", c(2, 2), makeData({ feeds: runsFeed([runs[0]]) })).view;
  assert.equal(empty.state, "empty"); assert.equal(empty.answer, "—");
  const fallback = show("outcome-mix", c(2, 2), makeData({ feeds: { [RUNS_PATH]: { state: "failed", message: "x" } } })).view;
  assert.equal(fallback.state, "ready"); assert.ok(fallback.partial);
  assert.equal(show("outcome-mix", c(2, 2), makeData({ runState: "failed", feeds: { [RUNS_PATH]: { state: "failed", message: "x" } } })).view.state, "failed");
  assert.equal(show("outcome-mix", c(2, 2)).view.state, "loading");
});

// ---------- resume ----------

test("resume: 1x1 shows the last idle thread, never a running or waiting one", () => {
  const data = makeData({ runs: runs.filter((item) => item.ID !== "r2") });
  const { view, html } = show("resume", c(1, 1), data);
  assert.equal(view.answer, "20 min ago");
  assert.match(html, /Fix flaky invoice export test/);
  assert.doesNotMatch(html, /キャンセル理由/, "s1 is running");
});

test("resume: 3x2 rows with project; 4x4 groups by project; archived never shows", () => {
  const data = makeData({ runs: [] , approvals: [] });
  const rows = show("resume", c(3, 2), data).html;
  assert.match(rows, /AcmeLedger/);
  assert.doesNotMatch(rows, /Old archived thread/);
  const grouped = show("resume", c(4, 4), data).html;
  assert.match(grouped, /<h3>AcmeLedger<\/h3>/);
  assert.match(grouped, /<h3>Acme Docs<\/h3>/);
});

test("resume: empty, loading and partial when runs failed", () => {
  assert.equal(show("resume", c(3, 2), makeData({ sessions: [] })).view.state, "empty");
  assert.equal(show("resume", c(3, 2), makeData({ loading: true })).view.state, "loading");
  assert.ok(show("resume", c(3, 2), makeData({ runState: "failed" })).view.partial);
});

// ---------- activity ----------

const dayRuns: Run[] = [
  run({ ID: "a1", SessionID: "s1", Status: "completed", CreatedAt: now - 1 * HOUR }),
  run({ ID: "a2", SessionID: "s1", Status: "completed", CreatedAt: now - 2 * HOUR }),
  run({ ID: "a3", SessionID: "s1", Status: "completed", CreatedAt: now - 26 * HOUR }),
  run({ ID: "a4", SessionID: "s1", Status: "completed", CreatedAt: now - 3 * 24 * HOUR }),
  run({ ID: "a5", SessionID: "s1", ParentRunID: "a4", Status: "completed", CreatedAt: now - 3 * 24 * HOUR }),
];

test("activity: 1x1 is today's count; 2x1 adds 24 hourly bars", () => {
  const data = makeData({ feeds: runsFeed(dayRuns) });
  assert.equal(show("activity", c(1, 1), data).view.answer, "2");
  const hours = show("activity", c(2, 1), data).html;
  assert.equal((hours.match(/<li/g) || []).length, 24);
});

test("activity: 3x2 shows 7 days, 6x2 shows 14 days; complete history keeps true zeros", () => {
  const data = makeData({ feeds: runsFeed(dayRuns) });
  const week = show("activity", c(3, 2), data).html;
  assert.match(week, /Runs started per day, last 7 days/);
  assert.match(week, /Today: 2/);
  assert.doesNotMatch(week, /nh-bar-missing/);
  assert.match(show("activity", c(6, 2), data).html, /last 14 days/);
});

test("activity: from three rows up, 7 days by hour", () => {
  const { html } = show("activity", c(4, 3), makeData({ feeds: runsFeed(dayRuns) }));
  assert.match(html, /Runs started by day and hour, last 7 days/);
  assert.equal((html.match(/<li/g) || []).length, 7);
  assert.equal((html.match(/data-level="4" title/g) || []).length, 4, "four starts of one run each; the child run is not counted");
  assert.match(html, /Today: 2/);
});

test("activity: days before the loaded range are a dash, not 0", () => {
  const many = Array.from({ length: 200 }, (_, index) => run({ ID: `m${index}`, SessionID: "s1", Status: "completed", CreatedAt: now - 2 * 24 * HOUR + index * 60 * 1000 }));
  const { html, view } = show("activity", c(3, 2), makeData({ feeds: runsFeed(many) }));
  assert.match(html, /nh-bar-missing/);
  assert.match(html, /: —/);
  assert.ok(view.partial);
});

test("activity: loading and failed", () => {
  assert.equal(show("activity", c(3, 2)).view.state, "loading");
  assert.equal(show("activity", c(3, 2), makeData({ runState: "failed", feeds: { [RUNS_PATH]: { state: "failed", message: "x" } } })).view.state, "failed");
});

// ---------- timeline ----------

test("timeline: 2x1 is one merged band with active time of 6 h", () => {
  const { view, html } = show("timeline", c(2, 1));
  assert.equal(view.answer, "3 h 20 min");
  assert.match(view.answerLabel || "", /last 6 hours/);
  assert.match(html, /All projects: active/);
  assert.doesNotMatch(html, /data-tone="(done|failed|stopped)"/, "no result colours");
});

test("timeline: 4x2 per project over 6 h, 5x3 over 12 h, 6x4 over 24 h", () => {
  const mid = show("timeline", c(4, 2)).html;
  assert.match(mid, /AcmeLedger: active/);
  assert.match(mid, /Acme Docs: active/);
  assert.match(mid, /to now/);
  assert.match(show("timeline", c(5, 3)).html, /last 12 hours/);
  const day = show("timeline", c(6, 4)).html;
  assert.match(day, /last 24 hours/);
  assert.doesNotMatch(day, /data-stuck/);
});

test("timeline: empty and failed", () => {
  assert.equal(show("timeline", c(4, 2), makeData({ runs: [runs[3]] })).view.state, "empty");
  assert.equal(show("timeline", c(4, 2), makeData({ runState: "failed" })).view.state, "failed");
});
