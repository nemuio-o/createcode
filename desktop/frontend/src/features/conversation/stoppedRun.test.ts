import assert from "node:assert/strict";
import test from "node:test";
import type { Approval, RunIntent } from "../../api";
import { doneCount, isEmptySummary, isStoppedStatus, leftCount, summarizeStoppedRun } from "./stoppedRun";

const intent = (id: string, tool: string, outcome: string, run_id = "run-1"): RunIntent => ({ id, run_id, session_id: "s", tool, outcome, started_at: 1, ended_at: outcome ? 2 : 0 });
const approval = (id: string, tool: string, status: string, run_id = "run-1"): Approval => ({ id, run_id, session: "s", tool, args: "{}", status });

test("only stopped or early-ended runs get the list", () => {
  for (const status of ["cancelled", "failed", "interrupted", "interrupted_unknown"]) assert.equal(isStoppedStatus(status), true, status);
  for (const status of ["completed", "running", "queued", "pending"]) assert.equal(isStoppedStatus(status), false, status);
});

test("splits steps, tool operations and expired approvals into done and left", () => {
  const summary = summarizeStoppedRun(
    "run-1",
    [{ step: "Read the code", status: "completed" }, { step: "Edit the file", status: "in_progress" }, { step: "Run the tests", status: "pending" }],
    [intent("a", "read_file", "success"), intent("b", "read_file", "success"), intent("c", "edit_file", "error"), intent("d", "bash", ""), intent("e", "bash", "success", "run-other")],
    [approval("p", "bash", "expired"), approval("q", "bash", "pending"), approval("r", "edit_file", "expired", "run-other")],
  );
  assert.deepEqual(summary.doneSteps, ["Read the code"]);
  assert.deepEqual(summary.leftSteps, ["Edit the file", "Run the tests"]);
  assert.deepEqual(summary.doneTools, [{ tool: "read_file", count: 2 }]);
  assert.deepEqual(summary.failedTools, [{ tool: "edit_file", count: 1 }]);
  assert.deepEqual(summary.unknownTools, [{ tool: "bash", count: 1 }]);
  assert.deepEqual(summary.expiredApprovals, [{ tool: "bash", count: 1 }]);
  assert.equal(doneCount(summary), 3);
  assert.equal(leftCount(summary), 5);
});

test("a run with nothing recorded is empty", () => {
  assert.equal(isEmptySummary(summarizeStoppedRun("run-1", [], [], [])), true);
});
