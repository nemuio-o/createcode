import assert from "node:assert/strict";
import test from "node:test";
import type { Run } from "../../api";
import {
  childRunDuration,
  childRunRow,
  formatDuration,
  groupChildRuns,
  shouldRefreshChildRuns,
} from "./childRuns.ts";

const run = (overrides: Partial<Run>): Run => ({
  ID: "r",
  SessionID: "s",
  Status: "completed",
  Prompt: "",
  CWD: "/w",
  Error: "",
  UpdatedAt: 0,
  ...overrides,
});

test("groupChildRuns keeps only this parent's children in creation order", () => {
  const group = groupChildRuns("p1", [
    run({ ID: "b", ParentRunID: "p1", CreatedAt: 30 }),
    run({ ID: "a", ParentRunID: "p1", CreatedAt: 10 }),
    run({ ID: "other", ParentRunID: "p2", CreatedAt: 20 }),
  ]);
  assert.deepEqual(group.children.map((child) => child.ID), ["a", "b"]);
  assert.equal(group.running, false);
  assert.equal(group.truncated, false);
});

test("groupChildRuns marks the list running while any child is active and flags truncation", () => {
  const group = groupChildRuns("p1", [
    run({ ID: "a", ParentRunID: "p1", Status: "running" }),
    run({ ID: "b", ParentRunID: "p1", Status: "completed" }),
  ], 2);
  assert.equal(group.running, true);
  assert.equal(group.truncated, true);
});

test("shouldRefreshChildRuns refreshes while the parent or a child is active", () => {
  assert.equal(shouldRefreshChildRuns("running", []), true);
  assert.equal(shouldRefreshChildRuns("completed", [run({ Status: "queued" })]), true);
  assert.equal(shouldRefreshChildRuns("completed", [run({ Status: "completed" })]), false);
  assert.equal(shouldRefreshChildRuns("failed", [run({ Status: "failed" })]), false);
});

test("childRunDuration prefers the ended time and never goes negative", () => {
  assert.equal(childRunDuration(run({ CreatedAt: 100, EndedAt: 400, UpdatedAt: 900 })), 300);
  assert.equal(childRunDuration(run({ CreatedAt: 100, UpdatedAt: 250 })), 150);
  assert.equal(childRunDuration(run({ CreatedAt: 0, UpdatedAt: 250 })), 0);
  assert.equal(childRunDuration(run({ CreatedAt: 500, UpdatedAt: 400 })), 0);
});

test("childRunRow exposes the agent name, prompt and error for the compact row", () => {
  const row = childRunRow(run({ ID: "c1", AgentName: " review ", Prompt: " check ", Error: " oops ", Status: "failed" }));
  assert.deepEqual(
    { id: row.id, agent: row.agent, prompt: row.prompt, error: row.error, status: row.status },
    { id: "c1", agent: "review", prompt: "check", error: "oops", status: "failed" },
  );
  assert.equal(childRunRow(run({})).agent, "");
});

test("formatDuration renders milliseconds, seconds and minutes", () => {
  assert.equal(formatDuration(0), "");
  assert.equal(formatDuration(250), "250 ms");
  assert.equal(formatDuration(2500), "2.5 s");
  assert.equal(formatDuration(65_000), "1 m 5 s");
});
