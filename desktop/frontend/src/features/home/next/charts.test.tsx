import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { Approval, Project, Run } from "../../../api";
import { projectKey } from "./gitSummary";
import { widgetView, type NextHomeActions, type NextHomeData } from "./widgets";
import { DotStrip, HBars, ShareBar, TimeBands } from "./charts";

const t = (english: string) => english;
const now = Date.UTC(2026, 11, 8, 12);
const actions: NextHomeActions = { openSession: () => {}, newSection: () => {}, refresh: () => {} };
const base: NextHomeData = { approvals: [], runs: [], sessions: [], projects: [], notices: [], loading: false, runState: "ready", connected: true, now };
const html = (view: ReturnType<typeof widgetView>) => renderToStaticMarkup(<>{view.children}</>);
const run = (id: string, status: string, minutesAgo = 5, cwd = ""): Run => ({ ID: id, SessionID: "s1", Status: status, Prompt: `task ${id}`, CWD: cwd, Error: "", UpdatedAt: now - minutesAgo * 60000, EndedAt: now - minutesAgo * 60000 });

test("share bar writes every count, including zero, and skips empty parts in the band", () => {
  const markup = renderToStaticMarkup(<ShareBar label="Results" parts={[{ key: "d", label: "Done", value: 3, tone: "done" }, { key: "f", label: "Failed", value: 0, tone: "failed" }]} />);
  assert.match(markup, /Done 3/);
  assert.match(markup, /Failed 0/);
  assert.equal((markup.match(/data-tone="failed"/g) || []).length, 1, "the zero part is only in the legend");
});

test("an unknown bar value is drawn as unknown, not as zero", () => {
  const markup = renderToStaticMarkup(<HBars label="Lines" rows={[{ key: "a", label: "a.bin", display: "—", segments: [] }]} />);
  assert.match(markup, /nh-hbar-unknown/);
  assert.doesNotMatch(markup, /nh-hbar-fill/);
});

test("dots carry a spoken label per run", () => {
  const markup = renderToStaticMarkup(<DotStrip label="CI" dots={[{ key: "1", tone: "failed", label: "CI main: Failed" }]} />);
  assert.match(markup, /aria-label="CI"/);
  assert.match(markup, /CI main: Failed/);
});

test("waiting in the wait-time view draws one bar per decision with its age", () => {
  const approval = (id: string, minutesAgo: number): Approval => ({ id, run_id: "r", session: "s1", tool: `bash ${id}`, args: "", status: "pending", requested_at: now - minutesAgo * 60000 });
  const view = widgetView("approvals", "medium", { ...base, approvals: [approval("a", 3), approval("b", 150)] }, actions, t, "ages");
  assert.equal(view.answer, "2");
  const markup = html(view);
  assert.equal((markup.match(/class="nh-hbar"/g) || []).length, 2);
  assert.match(markup, /2 h 30 min/);
  assert.ok(markup.indexOf("bash b") < markup.indexOf("bash a"), "oldest first");
  assert.match(html(widgetView("approvals", "small", { ...base, approvals: [approval("a", 3)] }, actions, t, "ages")), /Oldest/);
});

test("results in the share view: band when small, per project when medium, 7 days when large", () => {
  const projects: Project[] = [{ path: "C:\\work\\app", name: "app", sessions: 0 }];
  const runs = [run("a", "completed", 5, "c:/work/app"), run("b", "failed", 10, "C:\\work\\app"), run("c", "cancelled", 20)];
  const data = { ...base, projects, runs };
  assert.match(html(widgetView("results", "small", data, actions, t, "share")), /Failed 1/);
  const medium = html(widgetView("results", "medium", data, actions, t, "share"));
  assert.match(medium, /app/);
  assert.match(medium, /1 failed/);
  assert.match(html(widgetView("results", "large", data, actions, t, "share")), /Results per day/);
  assert.equal(widgetView("results", "medium", { ...data, runs: Array.from({ length: 100 }, (_, i) => run(String(i), "completed")) }, actions, t, "share").partial, "Only the latest 100 runs are counted.");
});

test("changes in the lines view counts lines and does not draw files Git cannot count", () => {
  const projects: Project[] = [{ path: "C:\\work\\app", name: "app", sessions: 0 }];
  const files = [{ Path: "a.ts", Index: 32, Worktree: 77 }, { Path: "img.png", Index: 63, Worktree: 63 }];
  const ready = (lines?: { stats: { Path: string; Added: number | null; Deleted: number | null }[]; truncated: boolean }) => ({ ...base, projects, changesProject: "C:\\work\\app", git: { [projectKey("C:\\work\\app")]: { state: "ready" as const, branch: "main", files, lines } } });
  const view = widgetView("changes", "medium", ready({ stats: [{ Path: "a.ts", Added: 12, Deleted: 3 }, { Path: "img.png", Added: null, Deleted: null }], truncated: false }), actions, t, "lines");
  const markup = html(view);
  assert.match(markup, /\+12 −3/);
  assert.match(markup, /Added 12/);
  assert.match(markup, /nh-hbar-unknown/);
  assert.match(view.partial || "", /1 files cannot be counted/);
  const missing = widgetView("changes", "medium", ready(undefined), actions, t, "lines");
  assert.match(missing.partial || "", /Line counts could not be read/);
});

test("github in the CI history view groups runs by workflow, oldest first", () => {
  const ci = (id: number, name: string, conclusion: string, hour: number) => ({ databaseId: id, workflowName: name, status: "completed", conclusion, headBranch: "main", headSha: "", displayTitle: "", createdAt: `2026-12-08T${String(hour).padStart(2, "0")}:00:00Z`, url: "" });
  const github = { state: "ready" as const, repo: "o/r", prs: [], runs: [ci(1, "CI", "success", 9), ci(2, "CI", "failure", 10), ci(3, "Deploy", "success", 8)], runsFailed: false, truncated: false };
  const markup = html(widgetView("github", "medium", { ...base, github }, actions, t, "signals"));
  assert.equal((markup.match(/class="nh-signal-name"/g) || []).length, 2);
  assert.ok(markup.indexOf('data-tone="done"') < markup.indexOf('data-tone="failed"'), "older success before the newer failure");
  assert.equal(widgetView("github", "medium", { ...base, github: { ...github, runs: [] } }, actions, t, "signals").state, "empty");
});

test("activity in the today view has 24 hourly bars", () => {
  const view = widgetView("activity", "medium", { ...base, runs: [run("a", "completed", 5)] }, actions, t, "today");
  assert.equal((html(view).match(/<li>/g) || []).length, 24);
});

test("time bands place each run on the axis with a title, a spoken row and a now line", () => {
  const hour = 60 * 60 * 1000;
  const markup = renderToStaticMarkup(<TimeBands label="Runs" from={now - 6 * hour} to={now} now={now} nowLabel="now" ticks={[{ at: now - 3 * hour, label: "09:00" }]}
    rows={[{ key: "app", label: "app", spoken: "app: 1 done, 1 running", bands: [
      { key: "a", start: now - 6 * hour, end: now - 3 * hour, tone: "done", label: "task a: done" },
      { key: "b", start: now - 3 * hour, end: now, tone: "running", label: "task b: running" },
    ] }]} />);
  assert.match(markup, /aria-label="Runs"/);
  assert.match(markup, /title="task a: done"[^>]*left:0%;width:50%/);
  assert.match(markup, /left:50%;width:50%/);
  assert.match(markup, /class="sr-only">app: 1 done, 1 running</);
  assert.match(markup, /class="nh-timeband-now"[^>]*left:100%/);
  assert.match(markup, />09:00</);
  assert.doesNotMatch(markup, /data-stuck/);
});

test("a stuck band gets an end mark, a hatched quiet part and a note, not only a colour", () => {
  const hour = 60 * 60 * 1000;
  const markup = renderToStaticMarkup(<TimeBands label="Runs" from={now - 6 * hour} to={now} now={now} nowLabel="now" ticks={[]}
    rows={[{ key: "app", label: "app", spoken: "app: 1 running, 1 may be stuck", note: "May be stuck", bands: [
      { key: "a", start: now - 2 * hour, end: now, tone: "running", label: "task a: may be stuck", stuck: true, quiet: now - hour },
    ] }]} />);
  assert.match(markup, /data-stuck="true"/);
  assert.match(markup, /class="nh-timeband-quiet" style="width:50%"/);
  assert.match(markup, /class="nh-flag">May be stuck</);
});

test("bands outside the axis are clamped to it", () => {
  const hour = 60 * 60 * 1000;
  const markup = renderToStaticMarkup(<TimeBands label="Runs" from={now - hour} to={now} now={now} nowLabel="now" ticks={[]}
    rows={[{ key: "x", label: "x", spoken: "x", bands: [{ key: "a", start: now - 5 * hour, end: now - 0.5 * hour, tone: "failed", label: "a" }] }]} />);
  assert.match(markup, /left:0%;width:50%/);
});

test("a share legend entry keeps its count apart from the name that may shorten", () => {
  const markup = renderToStaticMarkup(<ShareBar label="Results" parts={[{ key: "d", label: "Done", value: 3, tone: "done" }]} />);
  assert.match(markup, /<span class="nh-share-name">Done<\/span> 3/);
  assert.match(markup, /title="Done 3"/);
});
