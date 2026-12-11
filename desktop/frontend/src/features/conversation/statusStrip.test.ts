import assert from "node:assert/strict";
import test from "node:test";
import { deriveStatusEntries, latestActiveRun, statusTarget, statusTone } from "./statusStrip.ts";
import type { Approval, Run } from "../../api";

const run = (id: string, status: string, updated: number, extra: Partial<Run> = {}): Run => ({
  ID: id,
  SessionID: "s1",
  Status: status,
  Prompt: "",
  CWD: "",
  Error: "",
  UpdatedAt: updated,
  ...extra,
});

const approval = (id: string, session: string, status = "pending"): Approval => ({ id, run_id: "", session, tool: "shell", args: "{}", status });

test("idle sessions with nothing to report produce no strip", () => {
  assert.deepEqual(deriveStatusEntries({ runs: [], approvals: [], sessionID: "s1" }), []);
  assert.deepEqual(deriveStatusEntries({ runs: [], approvals: [], sessionID: "home" }), []);
  assert.deepEqual(deriveStatusEntries({ runs: [run("r", "completed", 1)], approvals: [], sessionID: "other" }), []);
});

test("an active run is summarised and hides the previous outcome", () => {
  const entries = deriveStatusEntries({
    runs: [run("old", "failed", 1, { Error: "boom" }), run("now", "running", 2)],
    approvals: [],
    sessionID: "s1",
  });
  assert.deepEqual(entries, [{ kind: "running" }]);
  assert.deepEqual(deriveStatusEntries({ runs: [run("q", "queued", 1)], approvals: [], sessionID: "s1" }), [{ kind: "queued" }]);
  assert.deepEqual(deriveStatusEntries({ runs: [run("p", "pending", 1)], approvals: [], sessionID: "s1" }), [{ kind: "queued" }]);
});

test("pending approvals for this session are counted alongside the run", () => {
  const entries = deriveStatusEntries({
    runs: [run("now", "running", 2)],
    approvals: [approval("a", "s1"), approval("b", "s1"), approval("c", "s2")],
    sessionID: "s1",
  });
  assert.deepEqual(entries, [{ kind: "running" }, { kind: "approvals", count: 2 }]);
});

test("a failed last run keeps its error and a cancelled one is reported", () => {
  assert.deepEqual(
    deriveStatusEntries({ runs: [run("r", "failed", 3, { Error: "command failed" })], approvals: [], sessionID: "s1" }),
    [{ kind: "failed", error: "command failed" }],
  );
  assert.deepEqual(
    deriveStatusEntries({ runs: [run("r", "cancelled", 3)], approvals: [], sessionID: "s1" }),
    [{ kind: "cancelled", error: "" }],
  );
  assert.deepEqual(
    deriveStatusEntries({ runs: [run("r", "completed", 3)], approvals: [], sessionID: "s1" }),
    [{ kind: "completed" }],
  );
});

test("latestActiveRun ignores finished runs and picks the newest", () => {
  const active = latestActiveRun([run("a", "running", 1), run("b", "queued", 2), run("c", "completed", 3)], "s1");
  assert.equal(active?.ID, "b");
  assert.equal(latestActiveRun([], "s1"), undefined);
});

test("status targets point at the run, approvals, or the last reply", () => {
  assert.equal(statusTarget("running"), "run");
  assert.equal(statusTarget("queued"), "run");
  assert.equal(statusTarget("failed"), "run");
  assert.equal(statusTarget("cancelled"), "run");
  assert.equal(statusTarget("approvals"), "approval");
  assert.equal(statusTarget("completed"), "last-reply");
});

test("a running run with a pending question reads as waiting for you, not running", () => {
  const entries = deriveStatusEntries({ runs: [run("now", "running", 2)], approvals: [], sessionID: "s1", questionCount: 1 });
  assert.deepEqual(entries, [{ kind: "needs-you" }]);
  assert.equal(statusTarget("needs-you"), "approval");
  assert.equal(statusTone({ kind: "needs-you" }), "waiting");
  // Questions do not turn a queued run into a decision.
  assert.deepEqual(deriveStatusEntries({ runs: [run("q", "queued", 1)], approvals: [], sessionID: "s1", questionCount: 2 }), [{ kind: "queued" }]);
});

test("status tones follow the DESIGN 7 colours", () => {
  assert.equal(statusTone({ kind: "running" }), "busy");
  assert.equal(statusTone({ kind: "queued" }), "queued");
  assert.equal(statusTone({ kind: "approvals", count: 1 }), "waiting");
  assert.equal(statusTone({ kind: "failed" }), "error");
  assert.equal(statusTone({ kind: "cancelled" }), "stopped");
  assert.equal(statusTone({ kind: "completed" }), "done");
});
