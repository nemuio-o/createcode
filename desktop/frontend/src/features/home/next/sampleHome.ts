import type { Run, Session } from "../../../api";
import { feedKey, type Feed, type Feeds } from "./feeds";
import { branchesPath, ciRunsPath, historyPath, releasesPath, statusPath } from "./families/code";
import { projectKey, type GitSummary } from "./gitSummary";
import type { GithubSummary } from "./githubSummary";
import { SAMPLE_SERVER } from "./localNotes";
import type { NextHomeActions, NextHomeData, Translate } from "./widgetTypes";
import { localDay } from "./widgetUtils";

/** What the widget gallery draws: every widget with something in it, so it can be told apart at a glance. Nothing here is read from or sent to the server. */

const MIN = 60_000, HOUR = 60 * MIN, DAY = 24 * HOUR;
const APP = "/sample/app", WEB = "/sample/web", DOCS = "/sample/docs";
const REPO = "example/app";
const GIB = 1024 ** 3;
const nothing = () => {};

export const SAMPLE_ACTIONS: NextHomeActions = { openSession: nothing, newSection: nothing, refresh: nothing };

export function sampleHome(now: number, t: Translate): NextHomeData {
  const iso = (ago: number) => new Date(now - ago).toISOString();
  const title = {
    login: t("Fix the sign-in redirect", "ログイン後の移動先を直す"), search: t("Speed up search", "検索を速くする"),
    guide: t("Update the setup guide", "導入手順を書き直す"), tests: t("Add tests for billing", "請求のテストを足す"),
  };
  const session = (id: string, name: string, cwd: string, ago: number, pinned = false): Session =>
    ({ id, title: name, cwd, model: "", mode: "build", pinned, archived: false, updated_at: now - ago });
  const sessions = [session("s1", title.login, APP, 3 * MIN, true), session("s2", title.search, WEB, 20 * MIN), session("s3", title.guide, DOCS, 2 * HOUR, true), session("s4", title.tests, APP, 5 * HOUR), session("s5", t("Tidy the error messages", "エラーの文言をそろえる"), WEB, 7 * HOUR), session("s6", t("Plan the next release", "次の公開の予定を立てる"), DOCS, 26 * HOUR)];
  const run = (ID: string, SessionID: string, Status: string, CWD: string, started: number, ended?: number): Run =>
    ({ ID, SessionID, Status, CWD, Prompt: "", Error: "", CreatedAt: now - started, UpdatedAt: now - (ended ?? 4 * MIN), EndedAt: ended === undefined ? undefined : now - ended });
  const past = Array.from({ length: 22 }, (_, index) => run(`p${index}`, `s${(index % 4) + 1}`, index % 7 === 3 ? "failed" : index % 9 === 5 ? "cancelled" : "completed", [APP, WEB, DOCS][index % 3], (index * 3 + 2) * HOUR, (index * 3 + 1.3) * HOUR));
  const runs = [run("r1", "s1", "running", APP, 35 * MIN), run("r2", "s2", "running", WEB, 12 * MIN), { ...run("r3", "s3", "running", DOCS, 55 * MIN), UpdatedAt: now - 22 * MIN }, { ...run("r4", "s4", "running", APP, 18 * MIN), UpdatedAt: now - 9 * MIN }, ...past];
  const file = (Path: string, code: string) => ({ Path, Index: code.charCodeAt(0), Worktree: code.charCodeAt(1) });
  const git: GitSummary = {
    state: "ready", branch: "main", fetchedAt: now - MIN,
    files: [file("src/login.ts", " M"), file("src/session.ts", " M"), file("src/redirect.ts", "??"), file("test/login.test.ts", "A ")],
    lines: { truncated: false, stats: [{ Path: "src/login.ts", Added: 48, Deleted: 20 }, { Path: "src/session.ts", Added: 26, Deleted: 9 }, { Path: "src/redirect.ts", Added: 31, Deleted: 0 }, { Path: "test/login.test.ts", Added: 64, Deleted: 2 }] },
  };
  const check = (id: number, workflowName: string, conclusion: string, ago: number, headBranch = "main") =>
    ({ databaseId: id, workflowName, status: "completed", conclusion, headBranch, headSha: "", displayTitle: workflowName, createdAt: iso(ago), url: "https://github.com/example/app" });
  const pull = (number: number, name: string, ago: number) =>
    ({ number, title: name, state: "OPEN", url: "https://github.com/example/app", headRefName: `topic-${number}`, baseRefName: "main", isDraft: false, author: { login: "dev" }, createdAt: iso(ago) });
  const github: GithubSummary = {
    state: "ready", repo: REPO, runsFailed: false, truncated: false, fetchedAt: now - MIN,
    prs: [pull(42, title.login, 3 * HOUR), pull(41, title.search, DAY), pull(38, title.guide, 3 * DAY)],
    runs: [check(1, "CI", "failure", 20 * MIN), check(2, "Lint", "success", 25 * MIN)],
  };
  const ready = (value: unknown): Feed => ({ state: "ready", value, fetchedAt: now - MIN });
  const feeds: Feeds = Object.fromEntries(([
    [statusPath(APP), { Branch: "main", Upstream: "origin/main", Ahead: 2, Behind: 1, Files: [] }],
    [branchesPath(APP), { repository: REPO, defaultBranch: "main", remoteAvailable: true, items: [
      { name: "main", local: true, upstream: "origin/main", ahead: 2, behind: 1 }, { name: "topic-42", local: true, upstream: "origin/topic-42", ahead: 3, behind: 0 }, { name: "topic-41", local: true, upstream: "origin/topic-41", ahead: 0, behind: 4 },
    ] }],
    [historyPath(APP), { nextCursor: "", items: [title.login, title.tests, title.search, title.guide].map((subject, index) => ({ hash: `${index}a1b2c3d`, subject, author: "dev", date: iso((index * 5 + 1) * HOUR), decorations: index ? "" : "HEAD -> main" })) }],
    [releasesPath(APP), { repo: REPO, items: [["v1.4.0", 2], ["v1.3.2", 16], ["v1.3.1", 30]].map(([tagName, days]) => ({ tagName, name: "", publishedAt: iso(Number(days) * DAY), isDraft: false, isPrerelease: false, url: "https://github.com/example/app" })) }],
    [ciRunsPath(APP, REPO, "main"), { items: [...Array.from({ length: 18 }, (_, index) => check(100 + index, "CI", index % 6 === 4 ? "failure" : "success", (index + 1) * 2 * HOUR)), ...Array.from({ length: 12 }, (_, index) => check(200 + index, "Lint", "success", (index + 1) * 3 * HOUR))] }],
    ["/runs?limit=200", { items: runs, nextCursor: "" }],
    ["/schedules?status=active", { items: [
      { ID: "a", SessionID: "s4", Cwd: APP, Prompt: "", RunAt: now + 25 * MIN, Status: "pending" }, { ID: "b", SessionID: "s3", Cwd: DOCS, Prompt: "", RunAt: now + 5 * HOUR, Status: "pending", Recurrence: "daily", Every: 1 }, { ID: "c", SessionID: "s2", Cwd: WEB, Prompt: "", RunAt: now + 30 * HOUR, Status: "pending", Recurrence: "weekly", Every: 1 },
    ] }],
    ["/diagnostics", { checks: [{ id: "db", name: t("Database", "データベース"), status: "ok", detail: "" }, { id: "git", name: "Git", status: "ok", detail: "" }, { id: "keys", name: t("Key store", "キーの保管場所"), status: "warn", detail: t("Locked", "ロック中") }] }],
    ["/mcp", { servers: { browser: { enabled: true, needsTrust: false } } }],
    ["/storage", { observed_at: iso(MIN), db_bytes: 2 * GIB, reclaim_bytes: GIB / 2, message_bytes: GIB, sessions: 42, archived: 7, trashed: 1, messages: 1234, disk_volume: { total_bytes: 256 * GIB, free_bytes: 90 * GIB, available_bytes: 84 * GIB } }],
    ...sessions.slice(0, 3).map((item, index) => [`/sessions/${item.id}/checkpoints`, { revision: "", items: Array.from({ length: 4 - index }, (_, n) => ({ path: `f${n}`, existed: true, action: "restore" })) }]),
    ["/usage?bucket=day&days=30", { bucket: "day", recording_since: localDay(now - 29 * DAY), days: Array.from({ length: 30 }, (_, index) => ({ day: localDay(now - (29 - index) * DAY), input_tokens: 60_000 + ((index * 37) % 11) * 14_000, output_tokens: 8_000, unknown: 0 })) }],
    ["/usage?since=30d", { runs: 40, unknown: 0, models: [["model-a", 620], ["model-b", 280], ["model-c", 90]].map(([model, tokens]) => ({ model, input_tokens: Number(tokens) * 1000, output_tokens: 0, unknown: 0, runs: 10 })) }],
    ["/ui/news", { sourceURL: "https://example.com/feed", fetchedAt: now - MIN, items: [t("New release of the web framework", "ウェブフレームワークの新版が公開"), t("Ten tips for faster builds", "ビルドを速くする10の方法"), t("A guide to safer sign-in", "安全なログインの作り方"), t("What changed in the browser", "ブラウザの変更点まとめ")].map((name, index) => ({ title: name, url: "https://example.com/", published: iso((index * 9 + 1) * HOUR), source: "example.com" })) }],
  ] as [string, unknown][]).map(([path, value]) => [feedKey(path), ready(value)]));
  const clean: GitSummary = { state: "ready", branch: "main", files: [] };
  return {
    approvals: [
      { id: "a1", run_id: "r1", session: "s1", tool: "Bash", args: JSON.stringify({ command: "npm test" }), status: "pending", requested_at: now - 4 * MIN, expires_at: now + 6 * MIN },
      { id: "a2", run_id: "r2", session: "s2", tool: "Edit", args: JSON.stringify({ file_path: "src/search.ts" }), status: "pending", requested_at: now - MIN, expires_at: now + 9 * MIN },
    ],
    questions: [], runs, sessions,
    projects: [{ path: APP, name: "app", sessions: 2, favorite: true, last_used: now - MIN }, { path: WEB, name: "web", sessions: 1, last_used: now - HOUR }, { path: DOCS, name: "docs", sessions: 1, last_used: now - DAY }],
    notices: [
      { id: 2, session: "s4", type: "run.failed", category: "run_failure", payload: t("The tests did not pass.", "テストに失敗しました。"), created_at: now - 12 * MIN, read_at: 0, incident_id: "run:a" },
      { id: 1, session: "s3", type: "run.interrupted", category: "run_failure", payload: t("The run stopped partway.", "途中で止まりました。"), created_at: now - 2 * HOUR, read_at: 0, incident_id: "run:b" },
    ],
    approvalsState: "ready", questionsState: "ready", noticesState: "ready", statusAt: now, loading: false, runState: "ready", connected: true, now,
    git: { [projectKey(APP)]: git, [projectKey(WEB)]: clean, [projectKey(DOCS)]: clean },
    gitFor: (path) => projectKey(path) === projectKey(APP) ? git : clean, github, githubFor: () => github,
    feeds, project: APP, changesProject: APP, server: SAMPLE_SERVER,
  };
}
