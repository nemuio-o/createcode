import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { Project, Run, Session } from "../../../../api";
import type { Feed, Feeds } from "../feeds";
import type { GitSummary } from "../gitSummary";
import type { Cells } from "../gridLayout";
import { WIDGET_KINDS, type WidgetKindId } from "../widgetKinds";
import type { NextHomeActions, NextHomeData, WidgetView } from "../widgetTypes";
import { localDay } from "../widgetUtils";
import { IMPLS, byteText, compactNumber, dailyWindow } from "./workspace";

const t = (english: string) => english;
const now = Date.UTC(2026, 11, 15, 12);
const DAY = 24 * 60 * 60 * 1000;
const sec = (time: number) => Math.floor(time / 1000);

const projects: Project[] = [
  { path: "C:/work/acme-ledger", name: "AcmeLedger", sessions: 3, favorite: true, last_used: sec(now - DAY) },
  { path: "C:/work/billing-web", name: "billing-web", sessions: 1, last_used: sec(now - 2 * DAY) },
  { path: "C:/work/docs-site", name: "docs-site", sessions: 1, last_used: sec(now - 3 * DAY) },
  { path: "C:/work/infra", name: "infra", sessions: 0, last_used: sec(now - 4 * DAY) },
  { path: "C:/work/sandbox", name: "", sessions: 0, last_used: sec(now - 5 * DAY) },
];

const session = (id: string, title: string, cwd: string, ageHours: number, extra: Partial<Session> = {}): Session =>
  ({ id, title, cwd, model: "", mode: "build", pinned: false, archived: false, updated_at: sec(now - ageHours * 60 * 60 * 1000), ...extra });

const sessions: Session[] = [
  session("s1", "AcmeLedger の請求 API に、キャンセル理由の記録と Webhook 通知を追加する", "C:/work/acme-ledger", 1, { pinned: true }),
  session("s2", "Fix the flaky invoice export test", "C:/work/billing-web", 2),
  session("s3", "Rewrite the deployment guide", "C:/work/docs-site", 3, { pinned: true }),
  session("s4", "Old archived spike", "C:/work/infra", 4, { archived: true, pinned: true }),
];

const run = (id: string, sessionId: string, status: string, cwd: string, endedAgo?: number): Run =>
  ({ ID: id, SessionID: sessionId, Status: status, Prompt: "", CWD: cwd, Error: "", UpdatedAt: sec(now - 60_000), EndedAt: endedAgo === undefined ? undefined : sec(now - endedAgo) });

const git = (files: number): GitSummary => ({ state: "ready", branch: "main", files: Array.from({ length: files }, (_, index) => ({ Path: `f${index}.ts`, Index: 77, Worktree: 32 })) });
const gits: Record<string, GitSummary> = { "c:/work/acme-ledger": git(0), "c:/work/billing-web": git(0), "c:/work/docs-site": git(0), "c:/work/infra": git(3), "c:/work/sandbox": { state: "not-git" } };

const ready = (value: unknown): Feed => ({ state: "ready", value, fetchedAt: now - 2 * 60 * 1000 });
const failed = (message: string, status?: number): Feed => ({ state: "failed", message, status });

function makeData(overrides: Partial<NextHomeData> = {}): NextHomeData {
  return {
    approvals: [{ id: "a1", run_id: "r1", session: "s1", tool: "Bash", args: JSON.stringify({ command: "pnpm --filter api exec db-migrate up --env staging" }), status: "pending", requested_at: sec(now - 5 * 60 * 1000) }],
    questions: [], runs: [run("r1", "s1", "running", "C:/work/acme-ledger"), run("r2", "s2", "failed", "C:/work/billing-web", 2 * 60 * 60 * 1000), run("r3", "s3", "running", "C:/work/docs-site")],
    sessions, projects, notices: [], approvalsState: "ready", questionsState: "ready", noticesState: "ready",
    loading: false, runState: "ready", connected: true, now,
    git: gits, gitFor: (path) => gits[path.toLowerCase()] ?? { state: "loading" }, github: { state: "none" }, githubFor: () => ({ state: "none" }),
    feeds: {}, project: "", changesProject: "", server: "http://127.0.0.1:8090",
    ...overrides,
  };
}

const opened: string[] = [];
const actions: NextHomeActions = {
  openSession: (id) => opened.push(`session:${id}`), newSection: () => {}, refresh: () => opened.push("refresh"),
  openProject: (path) => opened.push(`project:${path}`), openSettings: () => opened.push("settings"), addProject: () => {},
};

const c = (w: number, h: number): Cells => ({ w, h });
const view = (kind: WidgetKindId, cells: Cells, data: NextHomeData): WidgetView => IMPLS[kind]!.view({ cells, data, actions, t, language: "en" });
const html = (result: WidgetView) => renderToStaticMarkup(<>{result.children}</>);

test("every workspace kind is built (no placeholder) and stays inside its sizes", () => {
  for (const kind of WIDGET_KINDS.filter((item) => item.family === "workspace")) {
    for (const cells of [kind.min, kind.size, kind.max]) {
      const result = view(kind.id, cells, makeData());
      assert.notEqual(result.message, "Not built yet", `${kind.id} ${cells.w}x${cells.h}`);
    }
  }
});

// projects -------------------------------------------------------------------

test("projects ranks by state: waiting > failed > running > changes > idle", () => {
  const one = view("projects", c(1, 1), makeData());
  assert.equal(one.answer, "AcmeLedger");
  assert.equal(one.answerNote, "Waiting for you");
  assert.equal(one.tone, "needs");
  const mid = html(view("projects", c(2, 3), makeData()));
  const order = ["AcmeLedger", "billing-web", "docs-site", "infra", "sandbox"].map((name) => mid.indexOf(name));
  assert.deepEqual([...order].sort((a, b) => a - b), order, "ranked order");
  assert.match(mid, /Failed/);
  assert.match(mid, /Changes/);
  assert.match(mid, /Idle/);
  // data-project-path is for the right-click menu; nobody reads or hears it.
  assert.doesNotMatch(mid.replace(/ data-project-path="[^"]*"/g, ""), /C:\/work/, "no raw paths");
  assert.doesNotMatch(mid, /<table/, "no table");
});

test("projects: an unknown outcome is named as such, below a failure and above a running run", () => {
  const data = makeData({ approvals: [] });
  const lost = data.runs.map((item) => item.ID === "r2" ? { ...item, Status: "interrupted_unknown" } : item);
  const top = view("projects", c(1, 1), makeData({ approvals: [], runs: lost }));
  assert.deepEqual([top.answer, top.answerNote, top.tone], ["billing-web", "Outcome unknown", "needs"]);
  assert.doesNotMatch(html(view("projects", c(2, 3), makeData({ approvals: [], runs: lost }))), /Failed/);
});

test("projects at its max shows every state word in two columns", () => {
  const markup = html(view("projects", c(6, 4), makeData()));
  assert.match(markup, /nh-split/);
  assert.match(markup, /Waiting for you · Running/);
});

test("projects small sizes show 2 or 4 items", () => {
  assert.equal((html(view("projects", c(2, 1), makeData())).match(/<button/g) || []).length, 2);
  assert.equal((html(view("projects", c(2, 2), makeData())).match(/<button/g) || []).length, 4);
});

test("projects: unknown run state is shown as — with a partial note, never idle", () => {
  const result = view("projects", c(2, 3), makeData({ runState: "failed", approvals: [] }));
  assert.equal(result.partial, "Run states are unknown.");
  assert.match(html(result), /—/);
  assert.doesNotMatch(html(result), /Idle/);
  assert.equal(view("projects", c(2, 3), makeData({ projects: [] })).state, "empty");
  assert.equal(view("projects", c(2, 3), makeData({ loading: true })).state, "loading");
});

// pinned ---------------------------------------------------------------------

test("pinned lists favourite projects then pinned, non-archived threads", () => {
  const one = view("pinned", c(1, 1), makeData());
  assert.equal(one.answer, "AcmeLedger");
  assert.equal(one.answerNote, "Project");
  const big = html(view("pinned", c(3, 4), makeData()));
  assert.ok(big.indexOf("AcmeLedger") < big.indexOf("Rewrite the deployment guide"));
  assert.match(big, /docs-site/, "threads carry their project name at 3 columns");
  assert.doesNotMatch(big, /Old archived spike/);
  const small = html(view("pinned", c(2, 2), makeData()));
  assert.doesNotMatch(small, /<small>docs-site<\/small>/, "no project name below 3 columns");
  assert.equal(view("pinned", c(2, 2), makeData({ projects: projects.map((item) => ({ ...item, favorite: false })), sessions: [] })).state, "empty");
});

// connections ----------------------------------------------------------------

const connectionFeeds = (diag: Feed, mcp: Feed): Feeds => ({ "/diagnostics": diag, "/mcp": mcp });
const diagnostics = ready({ checks: [
  { id: "db", name: "Database", status: "ok", detail: "" },
  { id: "git", name: "Git", status: "fail", detail: "git was not found on PATH" },
  { id: "keychain", name: "Key store", status: "warn", detail: "Locked" },
] });
const mcp = ready({ servers: { github: { enabled: true, needsTrust: false }, playwright: { enabled: true, needsTrust: true }, off: { enabled: false } } });

test("connections: one word at 1x1, problem rows in the middle, grouped systems at 3x3+", () => {
  const data = makeData({ feeds: connectionFeeds(diagnostics, mcp) });
  const one = view("connections", c(1, 1), data);
  assert.equal(one.answer, "Problems");
  assert.equal(one.answerNote, "3 problems");
  assert.equal(one.tone, "failed");
  const mid = html(view("connections", c(2, 2), data));
  assert.match(mid, /git was not found on PATH/);
  assert.match(mid, /Waiting for trust/);
  assert.doesNotMatch(mid, /MCP github/, "working systems are not listed in the middle form");
  const big = html(view("connections", c(4, 4), data));
  assert.match(big, /<h3>Server<\/h3>/);
  assert.match(big, /<h3>MCP<\/h3>/);
  assert.match(big, /MCP github/);
  assert.doesNotMatch(big, /terminal/i);
  assert.ok(big.indexOf("System checks") < big.indexOf("<h3>Server</h3>"), "the group with a failure comes first");
});

test("connections: all working, unreadable feeds, not connected, failed", () => {
  const fine = makeData({ feeds: connectionFeeds(ready({ checks: [{ id: "db", name: "Database", status: "ok" }] }), ready({ servers: { github: { enabled: true } } })) });
  assert.match(html(view("connections", c(2, 2), fine)), /All 3 are working\./);
  const partly = view("connections", c(2, 2), makeData({ feeds: connectionFeeds(diagnostics, failed("boom")) }));
  assert.match(html(partly), /Unknown —/);
  const offline = view("connections", c(1, 1), makeData({ connected: false, feeds: connectionFeeds(failed("offline"), failed("offline")) }));
  assert.equal(offline.answer, "Not connected");
  const broken = view("connections", c(2, 2), makeData({ feeds: connectionFeeds(failed("500"), failed("500")) }));
  assert.equal(broken.state, "failed");
  assert.equal(broken.retry, actions.refresh);
  assert.equal(view("connections", c(2, 2), makeData()).state, "loading");
});

// storage-room ---------------------------------------------------------------

const GiB = 1024 ** 3;
const storage = { observed_at: new Date(now - 60_000).toISOString(), db_bytes: 2 * GiB, reclaim_bytes: 512 * 1024 ** 2, disk_volume: { total_bytes: 256 * GiB, free_bytes: 90 * GiB, available_bytes: 84 * GiB } };

test("storage-room: free space at 1x1, then a bar; three rows add what the database holds", () => {
  const data = makeData({ feeds: { "/storage": ready(storage) } });
  const one = view("storage-room", c(1, 1), data);
  assert.equal(one.answer, "84 GiB free");
  assert.equal(one.answerNote, "33%");
  const row = html(view("storage-room", c(3, 1), data));
  assert.match(row, /nh-split-bar/);
  assert.doesNotMatch(row, /nh-rows/);
  const big = view("storage-room", c(4, 2), data);
  assert.match(html(big), /Database/);
  assert.match(html(big), /Other/);
  assert.equal(big.action?.label, "Reclaim");
  assert.doesNotMatch(html(big), /Threads/);
  const held = { ...storage, message_bytes: GiB, sessions: 42, archived: 7, trashed: 0, messages: 1234 };
  const tall = html(view("storage-room", c(4, 3), makeData({ feeds: { "/storage": ready(held) } })));
  assert.match(tall, /In the database/);
  assert.match(tall, /Reclaimable<\/span> <b>512 MiB<\/b>/);
  assert.match(tall, /<dt>Threads<\/dt><dd>42<\/dd>/);
  assert.match(tall, /<dt>In the trash<\/dt><dd>0<\/dd>/);
  const unknown = html(view("storage-room", c(4, 3), data));
  assert.doesNotMatch(unknown, /In the database/, "no split without the size of the messages");
  assert.match(unknown, /<dt>Threads<\/dt><dd>—<\/dd>/);
});

test("storage-room: unknown disk, empty values, failed", () => {
  const noDisk = view("storage-room", c(3, 2), makeData({ feeds: { "/storage": ready({ db_bytes: 2 * GiB }) } }));
  assert.equal(noDisk.answer, "—");
  assert.match(html(noDisk), /Disk size is unknown/);
  const noDb = view("storage-room", c(3, 2), makeData({ feeds: { "/storage": ready({ disk_volume: storage.disk_volume }) } }));
  assert.match(html(noDb), /—/);
  const broken = view("storage-room", c(3, 2), makeData({ feeds: { "/storage": failed("disk error") } }));
  assert.equal(broken.state, "failed");
  assert.equal(broken.retry, actions.refresh);
});

// restore-points -------------------------------------------------------------

const checkpoints = (actionsList: string[]): Feed => ready({ items: actionsList.map((action, index) => ({ path: `apps/api/src/f${index}.ts`, existed: true, action })), revision: "r" });

test("restore-points asks the checkpoints of the 10 most recent non-archived threads", () => {
  const paths = IMPLS["restore-points"]!.feeds!({ project: "", latestSession: "s1", recentSessions: ["s1", "s2", "s3"], feeds: {} });
  assert.deepEqual(paths, ["/sessions/s1/checkpoints", "/sessions/s2/checkpoints", "/sessions/s3/checkpoints"]);
});

test("restore-points shows only threads with files to put back", () => {
  const feeds: Feeds = { "/sessions/s1/checkpoints": checkpoints(["restore", "delete", ""]), "/sessions/s2/checkpoints": checkpoints([""]), "/sessions/s3/checkpoints": failed("workspace changed", 409) };
  const data = makeData({ feeds });
  const one = view("restore-points", c(1, 1), data);
  assert.match(one.answer!, /AcmeLedger の請求 API/);
  assert.equal(one.answerNote, "2 files can go back");
  const big = view("restore-points", c(3, 2), data);
  assert.match(html(big), /2 files/);
  assert.match(html(big), /AcmeLedger/);
  assert.doesNotMatch(html(big), /flaky invoice/);
  assert.match(big.updated!, /workspace changed/);
  const empty = view("restore-points", c(2, 2), makeData({ feeds: { "/sessions/s1/checkpoints": checkpoints([""]), "/sessions/s2/checkpoints": checkpoints([]), "/sessions/s3/checkpoints": checkpoints([]) } }));
  assert.equal(empty.state, "empty");
  const broken = view("restore-points", c(2, 2), makeData({ feeds: { "/sessions/s1/checkpoints": failed("500"), "/sessions/s2/checkpoints": failed("500"), "/sessions/s3/checkpoints": failed("500") } }));
  assert.equal(broken.state, "failed");
  assert.equal(view("restore-points", c(2, 2), makeData()).state, "loading");
});

// usage-daily ----------------------------------------------------------------

const today = localDay(now);
const daysAgo = (n: number) => localDay(now - n * DAY);
const daily = ready({ bucket: "day", recording_since: daysAgo(9), days: Array.from({ length: 10 }, (_, index) => ({ day: daysAgo(9 - index), input_tokens: 1000 * (index + 1), output_tokens: 200, unknown: 0, cost: 1.5 })) });

test("usage-daily: today's tokens at 1x1, window widens with width, no cost", () => {
  const data = makeData({ feeds: { "/usage?bucket=day&days=30": daily } });
  const one = view("usage-daily", c(1, 1), data);
  assert.equal(one.answer, "10.2k");
  assert.deepEqual([dailyWindow(c(2, 1)), dailyWindow(c(3, 1)), dailyWindow(c(3, 2)), dailyWindow(c(4, 2)), dailyWindow(c(5, 2)), dailyWindow(c(6, 2))], [7, 7, 14, 14, 30, 30]);
  const mid = html(view("usage-daily", c(3, 2), data));
  assert.match(mid, /last 14 days/);
  assert.match(mid, /Not recorded/, "days before recording are not zero");
  const max = html(view("usage-daily", c(6, 2), data));
  assert.match(max, /last 30 days/);
  assert.match(max, new RegExp(`${today.slice(5).replace("-", "/")}: 10200 tokens`));
  assert.doesNotMatch(max + JSON.stringify(view("usage-daily", c(6, 2), data).answerLabel), /\$|cost/i);
});

test("usage-daily: three rows add the figures behind the same days", () => {
  const tall = html(view("usage-daily", c(6, 3), makeData({ feeds: { "/usage?bucket=day&days=30": daily } })));
  assert.match(tall, /<dt>Last 30 days<\/dt><dd>57\.0k<\/dd>/);
  assert.match(tall, /<dt>Daily average<\/dt><dd>5\.7k<\/dd>/, "over the 10 recorded days, not 30");
  assert.match(tall, /<dt>Sent \/ received<\/dt><dd>55\.0k \/ 2\.0k<\/dd>/);
});

test("usage-daily: nothing recorded is empty, failure can retry", () => {
  assert.equal(view("usage-daily", c(3, 2), makeData({ feeds: { "/usage?bucket=day&days=30": ready({ bucket: "day", recording_since: "", days: [] }) } })).state, "empty");
  const broken = view("usage-daily", c(3, 2), makeData({ feeds: { "/usage?bucket=day&days=30": failed("500") } }));
  assert.equal(broken.state, "failed");
  assert.equal(broken.retry, actions.refresh);
});

// usage-by-model -------------------------------------------------------------

const byModel = ready({ runs: 40, unknown: 2, cost: 12.5, models: [
  { model: "deepseek-v4", input_tokens: 600_000, output_tokens: 20_000, unknown: 0, runs: 20, cost: 3 },
  { model: "claude-opus-5-5", input_tokens: 250_000, output_tokens: 30_000, unknown: 0, runs: 12, cost: 9 },
  { model: "openrouter::openai/gpt-5-mini", input_tokens: 50_000, output_tokens: 5_000, unknown: 1, runs: 4 },
  { model: "local-qwen", input_tokens: 30_000, output_tokens: 1_000, unknown: 1, runs: 3 },
  { model: "", input_tokens: 10_000, output_tokens: 0, unknown: 0, runs: 1 },
] });

test("usage-by-model: top share at 1x1, then a bar per model; what does not fit is Other", () => {
  const data = makeData({ feeds: { "/usage?since=30d": byModel } });
  const one = view("usage-by-model", c(1, 1), data);
  assert.equal(one.answer, "62%");
  assert.equal(one.answerNote, "deepseek-v4");
  const band = html(view("usage-by-model", c(3, 1), data));
  assert.equal((band.match(/nh-meter/g) || []).length, 1, "one row names the top model");
  const mid = html(view("usage-by-model", c(2, 2), data));
  assert.equal((mid.match(/nh-meter/g) || []).length, 4);
  assert.match(mid, /Other \(2\)/);
  const bars = view("usage-by-model", c(4, 3), data);
  assert.match(html(bars), /Server default model/);
  assert.match(html(bars), />openai\/gpt-5-mini</, "the name the model list shows, without the provider's key");
  assert.doesNotMatch(html(bars), /openrouter::/);
  assert.match(html(bars), /620k · 62%/);
  assert.doesNotMatch(html(bars), /\$/);
  assert.equal(bars.action?.label, "Models");
});

test("usage-by-model: mostly unreported tokens show —, empty and failed", () => {
  const unreported = view("usage-by-model", c(2, 2), makeData({ feeds: { "/usage?since=30d": ready({ runs: 10, unknown: 8, models: [{ model: "x", input_tokens: 10, output_tokens: 0, unknown: 8, runs: 10 }] }) } }));
  assert.equal(unreported.answer, "—");
  assert.match(html(unreported), /not reported/);
  assert.equal(view("usage-by-model", c(2, 2), makeData({ feeds: { "/usage?since=30d": ready({ runs: 0, models: [] }) } })).state, "empty");
  assert.equal(view("usage-by-model", c(2, 2), makeData({ feeds: { "/usage?since=30d": failed("500") } })).state, "failed");
});

test("formatting keeps unknown as — and never 0", () => {
  assert.equal(compactNumber(undefined), "—");
  assert.equal(byteText(undefined), "—");
  assert.equal(compactNumber(12_345), "12.3k");
  assert.equal(byteText(84 * GiB), "84 GiB");
});
