import assert from "node:assert/strict";
import test from "node:test";
import type { Approval, Notice, Project, Run, Session } from "../../../api";
import { middlePath, projectKey } from "./gitSummary";
import { renderToStaticMarkup } from "react-dom/server";
import { moreText, rowsThatFit } from "./FitList";
import WidgetFrame from "./WidgetFrame";
import { approvalTarget, approvalTitle, attentionText, changesProjectFor, noticeLines, widgetView, type NextHomeActions, type NextHomeData } from "./widgets";

const t = (english: string) => english;
const now = Date.UTC(2026, 11, 8, 12);
const actions: NextHomeActions = { openSession: () => {}, newSection: () => {}, refresh: () => {} };
const base: NextHomeData = { approvals: [], runs: [], sessions: [], projects: [], notices: [], loading: false, runState: "ready", connected: true, now };
const approval = (id: string, minutesAgo: number, status = "pending"): Approval => ({ id, run_id: "r", session: "s1", tool: `bash ${id}`, args: "", status, requested_at: now - minutesAgo * 60000 });
const run = (id: string, status: string, minutesAgo = 5): Run => ({ ID: id, SessionID: "s1", Status: status, Prompt: `task ${id}`, CWD: "", Error: status === "failed" ? "exit 1" : "", UpdatedAt: now - minutesAgo * 60000 });

test("waiting counts only pending approvals, oldest first", () => {
  const view = widgetView("approvals", "medium", { ...base, approvals: [approval("new", 1), approval("old", 30), approval("done", 50, "approved")] }, actions, t);
  assert.equal(view.state, "ready");
  assert.equal(view.answer, "2");
  assert.equal(view.answerLabel, "2 waiting");
});

test("questions from the agent wait for the user too, oldest first with the approvals", () => {
  const question = { id: "q1", session: "s1", questions: [{ question: "Which part first?" }], created_at: now - 45 * 60000, status: "pending" };
  const answered = { ...question, id: "q2", status: "answered" };
  const view = widgetView("approvals", "medium", { ...base, approvals: [approval("new", 1)], questions: [question, answered] }, actions, t);
  assert.equal(view.answer, "2");
  const rows = JSON.stringify(view.children);
  assert.ok(rows.indexOf("Question: Which part first?") >= 0 && rows.indexOf("Question: Which part first?") < rows.indexOf("bash new"), "the older question comes first");
  const ages = widgetView("approvals", "medium", { ...base, questions: [question] }, actions, t, "ages");
  assert.equal(ages.state, "ready");
  assert.equal(ages.answer, "1");
});

test("waiting never shows 0 when the server is not connected", () => {
  const view = widgetView("approvals", "small", { ...base, connected: false }, actions, t);
  assert.equal(view.state, "unavailable");
  assert.equal(view.answer, undefined);
});

test("running separates running and queued, and is empty with a next step when nothing runs", () => {
  const busy = widgetView("running", "medium", { ...base, runs: [run("a", "running"), run("b", "queued"), run("c", "completed")] }, actions, t);
  assert.equal(busy.answer, "1 running, 1 queued");
  const idle = widgetView("running", "medium", base, actions, t);
  assert.equal(idle.state, "empty");
  assert.equal(idle.action?.label, "New section");
});

test("running says it failed, with a retry, when runs could not be read", () => {
  const view = widgetView("running", "medium", { ...base, runState: "failed" }, actions, t);
  assert.equal(view.state, "failed");
  assert.ok(view.retry);
});

test("recent results count the last 24 hours", () => {
  const view = widgetView("results", "medium", { ...base, runs: [run("a", "completed"), run("b", "failed"), run("c", "cancelled"), run("d", "completed", 60 * 30)] }, actions, t);
  assert.equal(view.answer, "1 done, 1 failed");
  assert.match(view.answerLabel || "", /1 stopped/);
});

test("a widget whose feed has not arrived is loading, never 0", () => {
  const view = widgetView("news", "small", base, actions, t);
  assert.equal(view.state, "loading");
  assert.equal(view.answer, undefined);
});

const session = (id: string, minutesAgo: number, cwd = "C:\\work\\app"): Session => ({ id, title: `chat ${id}`, cwd, model: "", mode: "", pinned: false, archived: false, updated_at: now - minutesAgo * 60000 });

test("resume answers with the time of the last conversation and is empty with a next step", () => {
  const view = widgetView("resume", "medium", { ...base, sessions: [session("old", 90), session("new", 3)] }, actions, t);
  assert.equal(view.state, "ready");
  assert.equal(view.answer, "3 min ago");
  const empty = widgetView("resume", "medium", base, actions, t);
  assert.equal(empty.state, "empty");
  assert.equal(empty.action?.label, "New section");
});

test("projects counts one folder once whatever the slashes, and flags waiting decisions", () => {
  const projects: Project[] = [{ path: "C:\\work\\app", name: "app", sessions: 1 }, { path: "c:/work/app/", name: "app copy", sessions: 0 }, { path: "C:\\work\\site", name: "site", sessions: 0 }];
  const view = widgetView("projects", "small", { ...base, projects, sessions: [session("s1", 5)], approvals: [approval("a", 1)] }, actions, t);
  assert.equal(view.answer, "2");
  assert.equal(view.answerLabel, "2 projects, 1 needs attention");
  assert.match(JSON.stringify(view.children), /1 needs attention/);
});

test("attention agrees with its count", () => {
  assert.equal(attentionText(1, t), "1 needs attention");
  assert.equal(attentionText(2, t), "2 need attention");
});

test("changes asks for a project first, then reads its Git status", () => {
  const projects: Project[] = [{ path: "C:\\work\\app", name: "app", sessions: 0 }];
  const unset = widgetView("changes", "medium", { ...base, projects }, actions, t);
  assert.equal(unset.answer, "Choose a project", "not chosen is said in words, not a bare dash");
  assert.equal(unset.answerTone, "muted");
  const git = { [projectKey("C:\\work\\app")]: { state: "ready" as const, branch: "main", files: [{ Path: "a.ts", Index: 32, Worktree: 77 }, { Path: "b.ts", Index: 63, Worktree: 63 }] } };
  const ready = widgetView("changes", "medium", { ...base, projects, git, changesProject: "c:/work/app" }, actions, t);
  assert.equal(ready.state, "ready");
  assert.equal(ready.answer, "2 files");
  const plain = widgetView("changes", "medium", { ...base, projects, git: { [projectKey("C:\\work\\app")]: { state: "not-git" } }, changesProject: "C:\\work\\app" }, actions, t);
  assert.equal(plain.state, "unavailable");
});

test("folder keys and short paths", () => {
  assert.equal(projectKey("C:\\Work\\App\\"), projectKey("c:/work/app"));
  assert.equal(middlePath("src/a.ts"), "src/a.ts");
  assert.equal(middlePath("desktop/frontend/src/features/home/next/widgets.tsx", 36), "desktop/…/widgets.tsx");
});

test("notifications counts unread and offers mark all read only when something is unread", () => {
  const notice = (id: number, read: boolean): Notice => ({ id, session: "s1", type: "run_completion", payload: "Task completed\nmore", created_at: now - id * 60000, read_at: read ? now : 0 });
  const view = widgetView("notifications", "medium", { ...base, notices: [notice(1, true), notice(2, false)] }, { ...actions, readAllNotices: () => {} }, t);
  assert.equal(view.answer, "1");
  assert.equal(view.action?.label, "Mark all read");
  const allRead = widgetView("notifications", "medium", { ...base, notices: [notice(1, true)] }, { ...actions, readAllNotices: () => {} }, t);
  assert.equal(allRead.action, undefined);
});

test("github says not connected instead of 0, and counts failing CI once per workflow", () => {
  const setup = widgetView("github", "medium", { ...base, github: { state: "setup", hint: "Run gh auth login." } }, actions, t);
  assert.equal(setup.state, "unavailable");
  assert.equal(setup.answer, "—");
  const run = (id: number, conclusion: string, at: string) => ({ databaseId: id, workflowName: "CI", status: "completed", conclusion, headBranch: "main", headSha: "", displayTitle: "", createdAt: at, url: "" });
  const ready = widgetView("github", "small", { ...base, github: { state: "ready", repo: "o/r", prs: [], runs: [run(1, "failure", "2026-12-08T10:00:00Z"), run(2, "failure", "2026-12-08T09:00:00Z")], runsFailed: false, truncated: false } }, actions, t);
  assert.equal(ready.answer, "0 PRs, 1 failing");
});

test("notes counts the to-dos left", () => {
  const notes = { todos: [{ id: "a", label: "one", done: false }, { id: "b", label: "two", done: true }], note: "", readFailed: false, saveFailed: false, add: () => {}, toggle: () => {}, setNote: () => {} };
  assert.equal(widgetView("notes", "small", { ...base, notes }, actions, t).answer, "1");
});

test("connections says unknown, not working, when a source cannot be read", () => {
  const feeds = { "/diagnostics": { state: "failed" as const, message: "x" }, "/mcp": { state: "ready" as const, value: { servers: {} } }, "/terminals": { state: "ready" as const, value: [] } };
  const view = widgetView("connections", "large", { ...base, feeds }, actions, t);
  assert.equal(view.answer, "1");
  assert.equal(view.answerLabel, "1 problems");
});

test("news without a feed asks to set one up; usage marks totals as partial", () => {
  const news = widgetView("news", "medium", { ...base, feeds: { "/ui/news": { state: "ready", value: { items: [], sourceURL: "" } } } }, actions, t);
  assert.equal(news.state, "unavailable");
  const usage = widgetView("usage", "small", { ...base, feeds: { "/usage": { state: "ready", value: { models: [{ model: "m", input_tokens: 1500, output_tokens: 500 }] } } } }, actions, t);
  assert.equal(usage.answer, "2.0k tokens");
  assert.ok(usage.partial);
});

test("activity counts today's runs", () => {
  const view = widgetView("activity", "small", { ...base, runs: [run("a", "completed", 5), run("b", "completed", 60 * 30)] }, actions, t);
  assert.equal(view.answer, "1");
});

test("the title row is always ready and names the screen", () => {
  const view = widgetView("title", "large", base, actions, t);
  assert.equal(view.state, "ready");
  assert.ok(view.children);
  const scoped = widgetView("title", "medium", { ...base, connected: false, title: "createcode", description: "C:/work/createcode" }, actions, t);
  assert.equal(scoped.state, "ready");
});

const dayOf = (daysAgo: number) => { const date = new Date(now - daysAgo * 24 * 60 * 60 * 1000); return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}-${String(date.getDate()).padStart(2, "0")}`; };
test("usage counts runs on the server's default model, which are recorded with no model name", () => {
  const usage = widgetView("usage", "medium", { ...base, feeds: { "/usage": { state: "ready", value: { models: [{ model: "", input_tokens: 3, output_tokens: 1 }] } } } }, actions, t);
  assert.equal(usage.state, "ready");
  assert.equal(usage.answer, "4 tokens");
  const markup = renderToStaticMarkup(<>{usage.children}</>);
  assert.match(markup, /Server default model/);
});

const dailyPath = "/usage?bucket=day&days=14";
const daily = (value: unknown, size: "small" | "medium" = "medium") => widgetView("usage", size, { ...base, feeds: { [dailyPath]: { state: "ready", value } } }, actions, t, "daily");

test("usage daily view: days before recording show Not recorded, never a zero bar", () => {
  const days = [3, 2, 1, 0].map((ago) => ({ day: dayOf(ago), input_tokens: ago === 1 ? 0 : 1000, output_tokens: ago === 1 ? 0 : 500, unknown: 0, cost: ago === 1 ? 0 : 0.5, pricing_source: "builtin" }));
  const view = daily({ bucket: "day", recording_since: dayOf(3), days });
  assert.equal(view.state, "ready");
  assert.equal(view.answer, "$1.50", "the answer is the total cost when every shown day has a price");
  assert.equal(view.partial, undefined, "the 'daily amounts are not recorded' note is not shown");
  const markup = renderToStaticMarkup(<>{view.children}</>);
  assert.equal((markup.match(/nh-bar-missing/g) || []).length, 1, "the ten days before recording are one gap");
  assert.match(markup, /Not recorded/);
  assert.equal((markup.match(/nh-bar-stack/g) || []).length, 4, "only recorded days get a bar, the unused day included");
  assert.match(markup, /0 tokens/);
});

test("usage daily view: a missing price shows tokens and says why; nothing recorded is empty", () => {
  const view = daily({ bucket: "day", recording_since: dayOf(0), days: [{ day: dayOf(0), input_tokens: 1500, output_tokens: 500, unknown: 2, cost: null }] });
  assert.equal(view.answer, "2.0k tokens");
  assert.match(String(view.partial), /no price/);
  assert.match(String(view.partial), /2 calls/);
  const empty = daily({ bucket: "day", recording_since: "", days: [] });
  assert.equal(empty.state, "empty");
  const total = widgetView("usage", "small", { ...base, feeds: { "/usage": { state: "ready", value: { models: [{ model: "m", input_tokens: 1, output_tokens: 1 }] } } } }, actions, t);
  assert.equal(total.answer, "2 tokens", "the total view stays the first view");
});

const timed = (id: string, status: string, cwd: string, startedMinutesAgo: number, updatedMinutesAgo: number): Run => ({ ID: id, SessionID: "s1", Status: status, Prompt: `task ${id}`, CWD: cwd, Error: "", CreatedAt: now - startedMinutesAgo * 60000, UpdatedAt: now - updatedMinutesAgo * 60000, EndedAt: status === "running" ? undefined : now - updatedMinutesAgo * 60000 });

test("timeline answers with running and may-be-stuck counts, and small shows only the answer", () => {
  const runs = [timed("a", "running", "C:/w/app", 30, 1), timed("b", "running", "C:/w/app", 60, 15), timed("c", "completed", "C:/w/app", 90, 80)];
  const view = widgetView("timeline", "small", { ...base, runs }, actions, t);
  assert.equal(view.state, "ready");
  assert.equal(view.answer, "2 running, 1 may be stuck");
  assert.equal(view.children, null);
});

test("timeline draws one row per project, most runs first, with the rest as more", () => {
  const runs = ["p1", "p1", "p1", "p2", "p2", "p3", "p4", "p5", "p6"].map((cwd, index) => timed(`r${index}`, index === 0 ? "failed" : "completed", `C:/w/${cwd}`, 120, 100));
  runs.push(timed("live", "running", "C:/w/p2", 20, 12));
  const projects: Project[] = [{ path: "C:/w/p1", name: "app" } as Project];
  const view = widgetView("timeline", "medium", { ...base, runs, projects }, actions, t);
  const markup = renderToStaticMarkup(<>{view.children}</>);
  assert.equal((markup.match(/<li/g) || []).length, 4, "medium keeps 4 rows");
  assert.match(markup, /app: 2 done, 1 failed/);
  assert.match(markup, /p2: 2 done, 1 running, 1 may be stuck/);
  assert.ok(markup.indexOf("app:") < markup.indexOf("p2:"), "most runs first");
  assert.match(markup, /2 more projects/);
  assert.match(markup, /class="nh-flag">May be stuck</);
  assert.match(markup, /title="task live: may be stuck, no update for 12 min, /);
  const large = renderToStaticMarkup(<>{widgetView("timeline", "large", { ...base, runs, projects }, actions, t).children}</>);
  assert.equal((large.match(/<li/g) || []).length, 6);
});

test("timeline views look back 6 or 24 hours and say when only 100 runs are seen", () => {
  const runs = [timed("old", "completed", "C:/w/app", 600, 590)];
  assert.equal(widgetView("timeline", "medium", { ...base, runs }, actions, t).state, "empty");
  assert.equal(widgetView("timeline", "medium", { ...base, runs }, actions, t, "24h").state, "ready");
  const many = Array.from({ length: 100 }, (_, index) => timed(`r${index}`, "completed", "C:/w/app", 30, 20));
  assert.equal(widgetView("timeline", "medium", { ...base, runs: many }, actions, t).partial, "Only the latest 100 runs are shown.");
  assert.equal(widgetView("timeline", "medium", { ...base, runs: many.slice(1) }, actions, t).partial, undefined);
});

test("timeline says it failed or is loading instead of showing 0", () => {
  assert.equal(widgetView("timeline", "medium", { ...base, runState: "failed" }, actions, t).state, "failed");
  assert.equal(widgetView("timeline", "medium", { ...base, runState: "loading" }, actions, t).state, "loading");
});

test("changes picks the only project, else the project of the latest conversation, and keeps a valid choice", () => {
  const one: Project[] = [{ path: "C:/work/app", name: "app", sessions: 0 }];
  assert.equal(changesProjectFor("", one, []), "C:/work/app");
  const two: Project[] = [...one, { path: "C:/work/site", name: "site", sessions: 0 }];
  const sessions = [{ ...session("old", 30), cwd: "C:/work/app" }, { ...session("new", 2), cwd: "c:/work/site/" }];
  assert.equal(changesProjectFor("", two, sessions), "C:/work/site");
  assert.equal(changesProjectFor("C:/work/app", two, sessions), "C:/work/app");
  assert.equal(changesProjectFor("C:/gone", two, []), "", "a stale choice with several projects and no conversation leaves it unset");
});

test("a waiting approval names what it acts on and takes the needs colour", () => {
  assert.equal(approvalTarget(JSON.stringify({ pattern: "src/**/*.ts" })), "src/**/*.ts");
  assert.equal(approvalTarget(JSON.stringify({ command: "npm   test" })), "npm test");
  assert.equal(approvalTarget("plain words"), "plain words");
  assert.equal(approvalTarget(""), "");
  assert.equal(approvalTitle({ ...approval("x", 1), tool: "glob", args: JSON.stringify({ pattern: "*.md" }) }, t), "glob: *.md");
  const view = widgetView("approvals", "medium", { ...base, approvals: [approval("a", 1)] }, actions, t);
  assert.equal(view.answerTone, "needs");
  assert.equal(view.light, true, "one waiting row is light");
});

test("run and result rows carry their state for the state colours", () => {
  const running = widgetView("running", "medium", { ...base, runs: [run("r1", "running"), run("q1", "queued")] }, actions, t);
  const runningRows = renderToStaticMarkup(<>{running.children}</>);
  assert.match(runningRows, /data-state="running"/);
  assert.match(runningRows, /data-state="queued"/);
  const results = widgetView("results", "medium", { ...base, runs: [run("d1", "completed")] }, actions, t);
  assert.match(renderToStaticMarkup(<>{results.children}</>), /data-result="done"/);
});

test("lists keep whole rows and say how many more there are", () => {
  const runs = Array.from({ length: 14 }, (_, index) => run(`d${index}`, "completed", index + 1));
  const html = renderToStaticMarkup(<>{widgetView("results", "medium", { ...base, runs }, actions, t).children}</>);
  assert.match(html, /4 more/, "rows past the tenth are counted in the more line before measuring");
});

test("notification rows lead with what happened, in work words, and name the conversation under it", () => {
  const notice = (type: string, payload: string): Notice => ({ id: 1, session: "s1", type, category: type, payload, created_at: now, read_at: 0 });
  assert.deepEqual(noticeLines(notice("approval", "Approval requested: glob"), "Loop probe", t), { title: "Approval requested: glob", sub: "Loop probe" });
  assert.deepEqual(noticeLines(notice("run_completion", "Task completed"), "Loop probe", t), { title: "Run completed", sub: "Loop probe" });
  assert.deepEqual(noticeLines(notice("run_failure", "exit 1"), "Loop probe", t), { title: "Run failed", sub: "Loop probe · exit 1" });
  const ja = (_english: string, japanese: string) => japanese;
  assert.equal(noticeLines(notice("approval", "Approval requested: bash"), "", ja).title, "承認待ち：bash");
});

test("pick up's small tile answers with the last conversation's name and puts the time after it", () => {
  const view = widgetView("resume", "small", { ...base, sessions: [{ ...session("s1", 3), title: "Fix login" }] }, actions, t);
  assert.equal(view.answer, "Fix login");
  assert.equal(view.answerNote, "3 min ago");
});

test("a list counts the rows that end inside the box, keeping room for the more line", () => {
  assert.equal(rowsThatFit([40, 80, 120], 130, 3, 20), 3, "all fit: no more line needed");
  assert.equal(rowsThatFit([40, 80, 120, 160], 130, 4, 20), 2, "the third row would sit under the more line");
  assert.equal(rowsThatFit([40, 80], 100, 9, 20), 2, "rows the caller did not pass still need the more line");
  assert.equal(moreText(0, t), "");
  assert.equal(moreText(3, t), "3 more");
});

test("a failed widget leads with Try again in its header and says it could not read", () => {
  const html = renderToStaticMarkup(<WidgetFrame id="x" name="GitHub" size="small" state="failed" message="GitHub could not be read: a long error" retry={() => {}} />);
  const head = html.slice(0, html.indexOf("</header>"));
  assert.match(head, /Try again/);
  assert.match(head, /data-tone="error"[^>]*>Could not read</);
  assert.match(html, /title="GitHub could not be read: a long error"/);
});
