import assert from "node:assert/strict";
import test from "node:test";
import { renderToStaticMarkup } from "react-dom/server";
import type { GithubPullRequest, GithubRun } from "../../../workspace/githubModel";
import { feedKey, type Feed, type Feeds } from "../feeds";
import type { GitFile, GitSummary } from "../gitSummary";
import type { GithubSummary } from "../githubSummary";
import type { Cells } from "../gridLayout";
import type { WidgetKindId } from "../widgetKinds";
import type { NextHomeActions, NextHomeData } from "../widgetTypes";
import { branchesPath, ciRunsPath, historyPath, IMPLS, orderFiles, releasesPath, statusPath } from "./code";

const t = (english: string) => english;
const now = Date.UTC(2026, 11, 15, 12);
const MIN = 60_000;
const PROJECT = "C:/work/acme-ledger";
const REPO = "acme/acme-ledger";
const iso = (minutesAgo: number) => new Date(now - minutesAgo * MIN).toISOString();
const c = (w: number, h: number): Cells => ({ w, h });

const file = (Path: string, code: string, OrigPath?: string): GitFile => ({ Path, OrigPath, Index: code.charCodeAt(0), Worktree: code.charCodeAt(1) });
const FILES: GitFile[] = [
  file("apps/web/src/routes/invoices/+page.svelte", " M"),
  file("apps/api/migrations/0012_cancel_reason.sql", "??"),
  file("apps/api/src/routes/invoices.ts", "M "),
  file("apps/api/src/jobs/webhook.ts", "A "),
  file("apps/api/src/legacy/cancel.ts", "D "),
  file("apps/api/src/billing/ledger.ts", "UU"),
  file("apps/api/src/notify/send.ts", "R ", "apps/api/src/notify/old-send.ts"),
];
const READY_GIT: GitSummary = {
  state: "ready", branch: "feature/cancel-reason", files: FILES,
  lines: { truncated: false, stats: [
    { Path: "apps/api/src/routes/invoices.ts", Added: 120, Deleted: 40 },
    { Path: "apps/web/src/routes/invoices/+page.svelte", Added: 12, Deleted: 3 },
    { Path: "apps/api/src/jobs/webhook.ts", Added: 64, Deleted: 0 },
    { Path: "apps/api/src/legacy/cancel.ts", Added: 0, Deleted: 88 },
    { Path: "apps/api/src/billing/ledger.ts", Added: null, Deleted: null },
  ] },
};

const pr = (number: number, title: string, head: string, minutesAgo: number, isDraft = false): GithubPullRequest & { createdAt: string } =>
  ({ number, title, state: "OPEN", url: `https://github.com/${REPO}/pull/${number}`, headRefName: head, baseRefName: "main", isDraft, author: { login: "dev-sato" }, createdAt: iso(minutesAgo) });
const PRS = [
  pr(123, "Record cancel reasons and send webhook notices", "feature/cancel-reason", 60),
  pr(124, "Fix rounding in monthly invoice totals", "fix/rounding", 30, true),
  pr(120, "Upgrade the payment SDK to v5", "chore/sdk-v5", 3000),
  pr(118, "Add a CSV export for ledgers", "feature/csv", 5000),
];
let runId = 1;
const run = (workflowName: string, headBranch: string, conclusion: string, minutesAgo: number, status = "completed"): GithubRun =>
  ({ databaseId: runId++, workflowName, status, conclusion, headBranch, headSha: "abc", displayTitle: workflowName, createdAt: iso(minutesAgo), url: `https://github.com/${REPO}/actions/runs/${runId}` });
const RUNS: GithubRun[] = [
  run("CI", "main", "success", 300), run("CI", "main", "failure", 20),
  run("Lint", "main", "success", 25),
  run("CI", "feature/cancel-reason", "failure", 15),
  run("E2E", "fix/rounding", "timed_out", 10),
  run("CI", "experiments/old", "failure", 5), // not the default branch and not an open PR head
];
const READY_GITHUB: GithubSummary = { state: "ready", repo: REPO, prs: PRS, runs: RUNS, runsFailed: false, truncated: false };

const ready = (value: unknown): Feed => ({ state: "ready", value, fetchedAt: now - 3 * MIN });
const BRANCHES = {
  repository: REPO, defaultBranch: "main", remoteAvailable: true,
  items: [
    { name: "main", local: true, upstream: "origin/main", ahead: 0, behind: 3 },
    { name: "feature/cancel-reason", local: true, upstream: "origin/feature/cancel-reason", ahead: 2, behind: 0 },
    { name: "fix/rounding", local: true, upstream: "origin/fix/rounding", ahead: 0, behind: 0 },
    { name: "spike/local-only", local: true, upstream: "", ahead: null, behind: null },
    { name: "release/1.4", local: false, upstream: "", ahead: null, behind: null },
  ],
};
const COMMITS = { items: Array.from({ length: 9 }, (_, index) => ({
  hash: `${index}abcdef0123456789`, subject: index === 0 ? "Add cancel_reason column and webhook job" : `Commit number ${index}`,
  author: "dev-sato", date: iso(30 + index * 60), decorations: index === 0 ? "HEAD -> main, tag: v1.4.0" : "",
})), nextCursor: "9" };
const RELEASES = { repo: REPO, items: [
  { tagName: "v1.5.0-rc.1", name: "Cancel reasons", publishedAt: iso(60), isDraft: false, isPrerelease: true, url: `https://github.com/${REPO}/releases/tag/v1.5.0-rc.1` },
  { tagName: "v1.6.0", name: "Draft notes", publishedAt: "", isDraft: true, isPrerelease: false },
  { tagName: "v1.4.0", name: "v1.4.0", publishedAt: iso(60 * 24 * 10), isDraft: false, isPrerelease: false, url: `https://github.com/${REPO}/releases/tag/v1.4.0` },
  { tagName: "v1.3.2", name: "", publishedAt: iso(60 * 24 * 40), isDraft: false, isPrerelease: false },
  { tagName: "v1.3.1", name: "", publishedAt: iso(60 * 24 * 50), isDraft: false, isPrerelease: false },
  { tagName: "v1.3.0", name: "", publishedAt: iso(60 * 24 * 60), isDraft: false, isPrerelease: false },
  { tagName: "v1.2.0", name: "", publishedAt: iso(60 * 24 * 90), isDraft: false, isPrerelease: false },
] };
const CI_RUNS = { items: [
  ...Array.from({ length: 20 }, (_, index) => run("CI", "main", index % 5 === 3 ? "failure" : "success", 2000 - index * 60)),
  ...Array.from({ length: 4 }, (_, index) => run("Lint", "main", "success", 1500 - index * 60)),
  run("Release", "main", "success", 3000),
] };

function feedsOf(entries: [string, Feed][]): Feeds {
  return Object.fromEntries(entries.map(([path, feed]) => [feedKey(path), feed]));
}
const FEEDS = feedsOf([
  [statusPath(PROJECT), ready({ Branch: "feature/cancel-reason", Upstream: "origin/feature/cancel-reason", Ahead: 1, Behind: 2, Files: [] })],
  [branchesPath(PROJECT), ready(BRANCHES)],
  [historyPath(PROJECT), ready(COMMITS)],
  [releasesPath(PROJECT), ready(RELEASES)],
  [ciRunsPath(PROJECT, REPO, "main"), ready(CI_RUNS)],
]);

function makeData(over: Partial<NextHomeData> = {}): NextHomeData {
  return {
    approvals: [], runs: [], sessions: [], notices: [], approvalsState: "ready", questionsState: "ready", noticesState: "ready",
    projects: [{ path: PROJECT, name: "AcmeLedger", sessions: 4 }, { path: "C:/work/docs-site", name: "Docs site", sessions: 1 }],
    loading: false, runState: "ready", connected: true, now,
    git: {}, gitFor: () => READY_GIT, github: READY_GITHUB, githubFor: () => READY_GITHUB,
    feeds: FEEDS, project: PROJECT, changesProject: PROJECT, server: "http://127.0.0.1:8090",
    ...over,
  };
}

type Calls = { git: [string, string, string | undefined][]; refresh: number };
function render(kind: WidgetKindId, cells: Cells, over: Partial<NextHomeData> = {}) {
  const calls: Calls = { git: [], refresh: 0 };
  const actions: NextHomeActions = {
    openSession: () => {}, newSection: () => {}, refresh: () => { calls.refresh += 1; },
    openProjectGit: (path, tab, target) => { calls.git.push([path, tab, target]); },
  };
  const view = IMPLS[kind]!.view({ cells, data: makeData(over), actions, t, language: "en" });
  const html = view.children ? renderToStaticMarkup(<>{view.children}</>) : "";
  const rows = (html.match(/<li/g) || []).length;
  return { view, html, rows, calls };
}

const FAILED: Feed = { state: "failed", message: "boom", status: 500 };

// ---------- uncommitted-files ----------

test("uncommitted files: order is conflict, modified, added, deleted, untracked", () => {
  assert.deepEqual(orderFiles(FILES).map((item) => item.mark), ["!", "M", "M", "R", "A", "D", "U"]);
});

test("uncommitted files 1x1 shows the count and the project name, never a path", () => {
  const { view, html } = render("uncommitted-files", c(1, 1));
  assert.equal(view.answer, "7 files");
  assert.match(view.answerLabel!, /AcmeLedger/);
  assert.match(html, /AcmeLedger/);
  assert.doesNotMatch(html, /C:\/work/);
});

test("uncommitted files 2x1 shows the first file in mark order", () => {
  const { html, rows } = render("uncommitted-files", c(2, 1));
  assert.equal(rows, 1);
  assert.match(html, /ledger\.ts/);
  assert.match(html, /Conflict/);
});

test("uncommitted files 3x2 shows 4 rows; 4x4 shows renames with their origin and opens the file in changes", () => {
  assert.equal(render("uncommitted-files", c(3, 2)).rows, 3, "4 lines: the rename that would come fourth needs two");
  const { html, rows, view } = render("uncommitted-files", c(4, 4));
  assert.equal(rows, 7);
  assert.match(html, /from apps\/api\/src\/notify\/old-send\.ts/);
  assert.equal(view.detail, "AcmeLedger");
});

test("uncommitted files: empty, not a Git folder, failed and no project", () => {
  assert.equal(render("uncommitted-files", c(2, 1), { gitFor: () => ({ state: "ready", branch: "main", files: [] }) }).view.state, "empty");
  assert.equal(render("uncommitted-files", c(2, 1), { gitFor: () => ({ state: "not-git" }) }).view.state, "unavailable");
  const failed = render("uncommitted-files", c(2, 2), { gitFor: () => ({ state: "failed", message: "x" }) });
  assert.equal(failed.view.state, "failed");
  failed.view.retry?.();
  assert.equal(failed.calls.refresh, 1);
  assert.equal(render("uncommitted-files", c(2, 2), { project: "" }).view.state, "unavailable");
  assert.equal(render("uncommitted-files", c(2, 2), { connected: false }).view.state, "unavailable");
});

// ---------- changed-lines ----------

test("changed lines 1x1 is the total of known counts", () => {
  const { view } = render("changed-lines", c(1, 1));
  assert.equal(view.answer, "+196 −131");
  assert.match(view.partial!, /cannot be counted/);
});

test("changed lines 3x1 shows the largest file; 3x2 lists 4 files with their split, unknown last as —", () => {
  assert.match(render("changed-lines", c(3, 1)).html, /invoices\.ts.*\+120 −40/);
  const mid = render("changed-lines", c(3, 2));
  assert.equal(mid.rows, 4);
  assert.equal((mid.html.match(/class="nh-squares"/g) || []).length, 4, "each file shows how its change splits");
  const max = render("changed-lines", c(6, 4));
  assert.equal(max.rows, 7);
  assert.match(max.html, /—<\/span><span class="nh-squares" aria-hidden="true">(<i data-unknown=""><\/i>){5}<\/span><\/button><\/li><\/ul>/, "the unknown file is last, drawn as unknown");
});

test("changed lines: unreadable counts fail with a retry, no changes is empty", () => {
  const missing = render("changed-lines", c(3, 2), { gitFor: () => ({ state: "ready", branch: "main", files: FILES }) });
  assert.equal(missing.view.state, "failed");
  assert.equal(missing.view.answer, "—");
  assert.equal(render("changed-lines", c(3, 2), { gitFor: () => ({ state: "ready", branch: "main", files: [], lines: { stats: [], truncated: false } }) }).view.state, "empty");
});

// ---------- branch-sync ----------

test("branch sync 1x1 reads the current branch against its upstream", () => {
  const { view, html } = render("branch-sync", c(1, 1));
  assert.equal(view.answer, "2 behind · 1 ahead");
  assert.match(html, /feature\/cancel-reason/);
  const none = render("branch-sync", c(1, 1), { feeds: feedsOf([[statusPath(PROJECT), ready({ Branch: "main", Upstream: "", Ahead: 0, Behind: 0 })]]) });
  assert.equal(none.view.answer, "—");
  assert.equal(none.view.answerNote, "No upstream");
});

test("branch sync 3x1 names branch and upstream; 2x2+ lists drifted local branches, behind first", () => {
  assert.match(render("branch-sync", c(3, 1)).html, /feature\/cancel-reason → origin\/feature\/cancel-reason/);
  const { html, rows, view } = render("branch-sync", c(4, 4));
  assert.equal(rows, 2);
  assert.ok(html.indexOf(">main<") < html.indexOf(">feature/cancel-reason<"));
  assert.match(html, /1 in sync · 1 without upstream/);
  assert.doesNotMatch(html, /release\/1\.4/);
  assert.doesNotMatch(html, /Commit|Add cancel/, "no commit subjects");
  assert.equal(view.answer, "2 out of sync");
  assert.match(view.updated!, /3 min ago/);
});

test("branch sync: loading and failed feeds", () => {
  assert.equal(render("branch-sync", c(2, 2), { feeds: {} }).view.state, "loading");
  assert.equal(render("branch-sync", c(2, 2), { feeds: feedsOf([[branchesPath(PROJECT), FAILED]]) }).view.state, "failed");
  assert.equal(render("branch-sync", c(2, 1), { feeds: feedsOf([[statusPath(PROJECT), { state: "failed", message: "fatal: not a git repository" }]]) }).view.state, "unavailable");
});

// ---------- recent-commits ----------

test("recent commits 2x1 shows the latest subject with relative time", () => {
  const { view, html, rows } = render("recent-commits", c(2, 1));
  assert.equal(rows, 1);
  assert.equal(view.answer, "30 min ago");
  assert.match(html, /Add cancel_reason column and webhook job/);
});

test("recent commits rows: 3 at x2, 8 at x4 with author and tags from 3 columns; taps open history at the hash", () => {
  const mid = render("recent-commits", c(2, 2));
  assert.equal(mid.rows, 3);
  assert.doesNotMatch(mid.html, /dev-sato/);
  const max = render("recent-commits", c(4, 4));
  assert.equal(max.rows, 8);
  assert.match(max.html, /0abcdef · 30 min ago · dev-sato · v1\.4\.0/);
  assert.equal(IMPLS["recent-commits"]!.feeds!({ project: PROJECT, latestSession: "", recentSessions: [], feeds: {} })[0], historyPath(PROJECT));
});

test("recent commits: empty and failed", () => {
  assert.equal(render("recent-commits", c(3, 2), { feeds: feedsOf([[historyPath(PROJECT), ready({ items: [] })]]) }).view.state, "empty");
  assert.equal(render("recent-commits", c(3, 2), { feeds: feedsOf([[historyPath(PROJECT), FAILED]]) }).view.state, "failed");
});

// ---------- open-prs ----------

test("open PRs 1x1 is the count and repository name", () => {
  const { view, html } = render("open-prs", c(1, 1));
  assert.equal(view.answer, "4 open");
  assert.match(html, /acme-ledger/);
});

test("open PRs 2x1 shows the newest PR; 3x2 lists newest first with draft, branches and author, no CI state", () => {
  assert.match(render("open-prs", c(2, 1)).html, /#124 Fix rounding/);
  const mid = render("open-prs", c(3, 2));
  assert.equal(mid.rows, 3);
  assert.match(mid.html, /Draft · fix\/rounding → main · .* · dev-sato/);
  assert.doesNotMatch(mid.html, /Failed|Passed/);
  assert.equal(render("open-prs", c(4, 4)).rows, 4);
  assert.equal(render("open-prs", c(2, 2)).html.includes("dev-sato"), false);
});

test("open PRs: not connected, failed, empty", () => {
  const setup = render("open-prs", c(3, 2), { githubFor: () => ({ state: "setup", hint: "Run gh auth login in a terminal, or set GH_TOKEN in the server's environment." }) });
  assert.equal(setup.view.state, "unavailable");
  assert.match(setup.view.message!, /gh auth login/);
  assert.equal(render("open-prs", c(3, 2), { githubFor: () => ({ state: "failed", message: "x" }) }).view.state, "failed");
  assert.equal(render("open-prs", c(3, 2), { githubFor: () => ({ ...READY_GITHUB, prs: [] }) }).view.state, "empty");
  assert.equal(render("open-prs", c(3, 2), { githubFor: () => ({ state: "loading" }) }).view.state, "loading");
});

// ---------- failing-checks ----------

test("failing checks only counts the default branch and open PR heads", () => {
  const { view, html } = render("failing-checks", c(1, 1));
  assert.equal(view.answer, "3 failing");
  assert.equal(view.tone, "failed");
  assert.doesNotMatch(html, /experiments/);
});

test("failing checks 2x1 names workflow and PR; 3x2 lists 3 two-line rows with PR titles or branch", () => {
  assert.match(render("failing-checks", c(2, 1)).html, /E2E · PR #124/);
  const mid = render("failing-checks", c(3, 2));
  assert.equal(mid.rows, 3);
  assert.match(mid.html, /PR #123 Record cancel reasons/);
  assert.match(mid.html, /Failed · main · /);
  assert.equal(render("failing-checks", c(4, 4)).rows, 3);
});

test("failing checks: passing, nothing to check, runs unreadable, default branch unknown", () => {
  const passing = render("failing-checks", c(2, 1), { githubFor: () => ({ ...READY_GITHUB, runs: [run("CI", "main", "success", 5)] }) });
  assert.equal(passing.view.answer, "Passing");
  assert.equal(passing.view.state, "empty");
  assert.equal(render("failing-checks", c(1, 1), { githubFor: () => ({ ...READY_GITHUB, runs: [] }) }).view.answer, "—");
  assert.equal(render("failing-checks", c(2, 1), { githubFor: () => ({ ...READY_GITHUB, runsFailed: true }) }).view.state, "failed");
  const noDefault = render("failing-checks", c(2, 2), { feeds: feedsOf([[branchesPath(PROJECT), FAILED]]) });
  assert.equal(noDefault.view.answer, "2 failing");
  assert.match(noDefault.view.partial!, /default branch is unknown/);
});

// ---------- ci-history ----------

test("ci-history asks for the default branch's runs once the branch summary is read", () => {
  const feeds = IMPLS["ci-history"]!.feeds!;
  assert.deepEqual(feeds({ project: PROJECT, latestSession: "", recentSessions: [], feeds: {} }), [branchesPath(PROJECT)]);
  assert.deepEqual(feeds({ project: PROJECT, latestSession: "", recentSessions: [], feeds: FEEDS }), [branchesPath(PROJECT), ciRunsPath(PROJECT, REPO, "main")]);
  assert.match(ciRunsPath(PROJECT, REPO, "main"), /branch=main&limit=50/);
});

test("ci-history 2x1 is one workflow, a mark per run, and its last state word", () => {
  const { view, html, rows } = render("ci-history", c(2, 1));
  assert.equal(rows, 12);
  assert.equal(view.answer, "CI Passed");
  assert.match(html, /CI: last 12 runs, oldest first/);
});

test("ci-history 3x2 shows 3 workflows up to 10 runs; 6x3 shows up to 15, without padding", () => {
  const mid = render("ci-history", c(3, 2));
  assert.match(mid.html, /CI: last 10 runs/);
  assert.match(mid.html, /Lint: last 4 runs/);
  assert.match(mid.html, /Release: last 1 runs/);
  const max = render("ci-history", c(6, 3));
  assert.match(max.html, /CI: last 15 runs/);
  assert.match(max.html, /Failed, /, "each dot has a spoken state");
});

test("ci-history: unknown default branch, not on GitHub, failed and empty", () => {
  const all = { ...BRANCHES, defaultBranch: "" };
  const noDefault = render("ci-history", c(3, 2), { feeds: feedsOf([[branchesPath(PROJECT), ready(all)], [ciRunsPath(PROJECT, REPO, ""), ready(CI_RUNS)]]) });
  assert.match(noDefault.view.partial!, /all branches/);
  assert.equal(render("ci-history", c(3, 2), { feeds: feedsOf([[branchesPath(PROJECT), ready({ ...BRANCHES, repository: "" })]]) }).view.state, "unavailable");
  assert.equal(render("ci-history", c(3, 2), { feeds: feedsOf([[branchesPath(PROJECT), ready(BRANCHES)], [ciRunsPath(PROJECT, REPO, "main"), FAILED]]) }).view.state, "failed");
  assert.equal(render("ci-history", c(3, 2), { feeds: feedsOf([[branchesPath(PROJECT), ready(BRANCHES)], [ciRunsPath(PROJECT, REPO, "main"), ready({ items: [] })]]) }).view.state, "empty");
});

// ---------- releases ----------

test("releases 2x1 shows the latest published tag and its date; drafts are left out", () => {
  const { view, html } = render("releases", c(2, 1));
  assert.equal(view.answer, "v1.5.0-rc.1");
  assert.match(html, /Pre-release/);
  assert.doesNotMatch(html, /Draft notes/);
});

test("releases rows: 3 at x2, 5 at 3x3, no interval", () => {
  assert.equal(render("releases", c(2, 2)).rows, 3);
  const max = render("releases", c(3, 3));
  assert.equal(max.rows, 5);
  assert.doesNotMatch(max.html, /v1\.6\.0/);
  assert.doesNotMatch(max.html, /days between/i);
});

test("releases: no origin is unavailable, other errors fail, none is empty", () => {
  assert.equal(render("releases", c(2, 2), { feeds: feedsOf([[releasesPath(PROJECT), { state: "failed", message: "no GitHub origin", status: 400 }]]) }).view.state, "unavailable");
  assert.equal(render("releases", c(2, 2), { feeds: feedsOf([[releasesPath(PROJECT), FAILED]]) }).view.state, "failed");
  assert.equal(render("releases", c(2, 2), { feeds: feedsOf([[releasesPath(PROJECT), ready({ repo: REPO, items: [] })]]) }).view.state, "empty");
});

test("row taps open the project's Git changes or history at the item", () => {
  const files = render("uncommitted-files", c(2, 1));
  // Rendered markup cannot click; call the handler through the element tree instead.
  const children = files.view.children as { props: { children: { props: { children: { props: { onClick: () => void } } } } } };
  children.props.children.props.children.props.onClick();
  assert.deepEqual(files.calls.git, [[PROJECT, "changes", "apps/api/src/billing/ledger.ts"]]);
});
