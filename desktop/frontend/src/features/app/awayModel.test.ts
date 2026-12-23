import assert from "node:assert/strict";
import test from "node:test";
import type { Approval, Run } from "../../api";
import { awayDue, collectAway, isTerminalStatus, runEndedAt, AWAY_THRESHOLD_MS } from "./awayModel.ts";

const run = (overrides: Partial<Run>): Run => ({
  ID: "r",
  SessionID: "s",
  Status: "completed",
  Prompt: "",
  CWD: "",
  Error: "",
  UpdatedAt: 0,
  ...overrides,
});

test("isTerminalStatus and runEndedAt", () => {
  assert.equal(isTerminalStatus("completed"), true);
  assert.equal(isTerminalStatus("failed"), true);
  assert.equal(isTerminalStatus("running"), false);
  assert.equal(runEndedAt(run({ EndedAt: 5, UpdatedAt: 9 })), 5);
  assert.equal(runEndedAt(run({ UpdatedAt: 9 })), 9);
});

test("collectAway keeps only terminal runs newer than since, newest first", () => {
  const runs = [
    run({ ID: "a", SessionID: "s1", Status: "completed", UpdatedAt: 200, Prompt: "First task" }),
    run({ ID: "b", SessionID: "s2", Status: "failed", UpdatedAt: 300, Prompt: "Second task" }),
    run({ ID: "c", SessionID: "s3", Status: "completed", UpdatedAt: 50 }),
    run({ ID: "d", SessionID: "s4", Status: "running", UpdatedAt: 400 }),
  ];
  const result = collectAway({ since: 100, runs, approvals: [] });
  assert.deepEqual(result.completed.map((item) => item.id), ["a"]);
  assert.deepEqual(result.failed.map((item) => item.id), ["b"]);
  assert.equal(result.total, 2);
  assert.equal(result.failed[0].title, "Second task");
});

test("collectAway de-duplicates runs by id", () => {
  const runs = [
    run({ ID: "a", Status: "running", UpdatedAt: 50 }),
    run({ ID: "a", Status: "completed", UpdatedAt: 200 }),
  ];
  const result = collectAway({ since: 100, runs, approvals: [] });
  assert.equal(result.completed.length, 1);
});

test("collectAway reports every pending approval and skips decided ones", () => {
  const approvals: Approval[] = [
    { id: "1", run_id: "r", session: "s1", tool: "shell", args: "{}", status: "pending" },
    { id: "2", run_id: "r", session: "s2", tool: "edit", args: "{}", status: "approved" },
    { id: "3", run_id: "r", session: "s3", tool: "web", args: "{}", status: "" },
  ];
  const result = collectAway({ since: 0, runs: [], approvals });
  assert.deepEqual(result.waiting.map((item) => item.id).sort(), ["approval-1", "approval-3"]);
});

test("collectAway lists a finished run under its waiting plan or question, not as done", () => {
  const runs = [run({ ID: "a", SessionID: "s1", Status: "completed", CreatedAt: 30, UpdatedAt: 50 }), run({ ID: "b", SessionID: "s2", Status: "completed", UpdatedAt: 50 })];
  const result = collectAway({ since: 0, runs, approvals: [], plans: [{ session: "s1", version: 1, summary: "Refund flow", steps: 3, created_at: 40 }], questions: [{ id: "q", session: "s3", questions: [{ question: "Which scope?" }], created_at: 45 }] });
  assert.deepEqual(result.completed.map((item) => item.session), ["s2"]);
  assert.deepEqual(result.waiting.map((item) => [item.kind, item.detail]), [["question", "Which scope?"], ["plan", "Refund flow"]]);
  assert.equal(result.total, 3);
});

test("collectAway falls back to the thread title when the run has no prompt", () => {
  const result = collectAway({
    since: 0,
    runs: [run({ ID: "a", SessionID: "s1", Status: "completed", UpdatedAt: 10 })],
    approvals: [],
    titleOf: (id) => `Thread ${id}`,
  });
  assert.equal(result.completed[0].title, "Thread s1");
});

test("awayDue compares the gap against the threshold", () => {
  assert.equal(awayDue(AWAY_THRESHOLD_MS, 0), true);
  assert.equal(awayDue(AWAY_THRESHOLD_MS - 1, 0), false);
});

test("a decision that already waited is listed but is no reason to show the summary", () => {
  const plans = [{ session: "s1", version: 1, summary: "Old plan", steps: 1, created_at: 5 }];
  const quiet = collectAway({ since: 1000, runs: [], approvals: [], plans });
  assert.equal(quiet.waiting.length, 1);
  assert.equal(quiet.total, 0);
  assert.equal(collectAway({ since: 1, runs: [], approvals: [], plans }).total, 1);
});

test("collectAway keeps a finished run whose thread only has an older decision", () => {
  const runs = [run({ ID: "a", SessionID: "s1", Status: "completed", CreatedAt: 110, UpdatedAt: 150 })];
  const result = collectAway({ since: 100, runs, approvals: [], plans: [{ session: "s1", version: 1, summary: "Refund flow", steps: 3, created_at: 40 }] });
  assert.deepEqual(result.completed.map((item) => item.id), ["a"]);
  assert.equal(result.total, 1);
});

test("collectAway keeps an unknown outcome apart from failures", () => {
  const runs = [run({ ID: "a", Status: "failed", UpdatedAt: 150 }), run({ ID: "b", Status: "interrupted_unknown", UpdatedAt: 160 })];
  const result = collectAway({ since: 100, runs, approvals: [] });
  assert.deepEqual([result.failed.map((item) => item.id), result.unclear.map((item) => item.id), result.total], [["a"], ["b"], 2]);
});
