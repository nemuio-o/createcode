import assert from "node:assert/strict";
import test from "node:test";
import { deriveStatusEntries, latestActiveRun, statusTarget, statusTone } from "./statusStrip.ts";
import type { Run } from "../../api";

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

test("idle threads with nothing to report produce no strip", () => {
  assert.deepEqual(deriveStatusEntries({ runs: [], sessionID: "s1" }), []);
  assert.deepEqual(deriveStatusEntries({ runs: [], sessionID: "home" }), []);
  assert.deepEqual(deriveStatusEntries({ runs: [run("r", "completed", 1)], sessionID: "other" }), []);
});

test("an active run is summarised and hides the previous outcome", () => {
  const entries = deriveStatusEntries({
    runs: [run("old", "failed", 1, { Error: "boom" }), run("now", "running", 2)],
    sessionID: "s1",
  });
  assert.deepEqual(entries, [{ kind: "running" }]);
  assert.deepEqual(deriveStatusEntries({ runs: [run("q", "queued", 1)], sessionID: "s1" }), [{ kind: "queued" }]);
  assert.deepEqual(deriveStatusEntries({ runs: [run("p", "pending", 1)], sessionID: "s1" }), [{ kind: "queued" }]);
});

test("what waits for you replaces the running and the finished run, and keeps a failure in sight", () => {
  const waiting = { approval: 1, question: 0, plan: 1 };
  assert.deepEqual(deriveStatusEntries({ runs: [run("now", "running", 2)], sessionID: "s1", waiting }), [{ kind: "needs-you", waiting }]);
  assert.deepEqual(deriveStatusEntries({ runs: [run("done", "completed", 2)], sessionID: "s1", waiting }), [{ kind: "needs-you", waiting }]);
  assert.deepEqual(deriveStatusEntries({ runs: [run("bad", "failed", 2, { Error: "boom" })], sessionID: "s1", waiting }), [{ kind: "needs-you", waiting }, { kind: "failed", error: "boom" }]);
});

test("a failed last run keeps its error and a cancelled one is reported", () => {
  assert.deepEqual(
    deriveStatusEntries({ runs: [run("r", "failed", 3, { Error: "command failed" })], sessionID: "s1" }),
    [{ kind: "failed", error: "command failed" }],
  );
  assert.deepEqual(
    deriveStatusEntries({ runs: [run("r", "cancelled", 3)], sessionID: "s1" }),
    [{ kind: "cancelled", error: "" }],
  );
  assert.deepEqual(
    deriveStatusEntries({ runs: [run("r", "completed", 3)], sessionID: "s1" }),
    [{ kind: "completed" }],
  );
});

test("latestActiveRun ignores finished runs and picks the newest", () => {
  const active = latestActiveRun([run("a", "running", 1), run("b", "queued", 2), run("c", "completed", 3)], "s1");
  assert.equal(active?.ID, "b");
  assert.equal(latestActiveRun([], "s1"), undefined);
});

test("status targets point at the run, the decision, or the last reply", () => {
  assert.equal(statusTarget("running"), "run");
  assert.equal(statusTarget("queued"), "run");
  assert.equal(statusTarget("failed"), "run");
  assert.equal(statusTarget("cancelled"), "run");
  assert.equal(statusTarget("completed"), "last-reply");
});

test("a waiting decision leads to the decision box in the needs-you tone", () => {
  assert.equal(statusTarget("needs-you"), "decision");
  assert.equal(statusTone({ kind: "needs-you" }), "waiting");
});

test("status tones follow the DESIGN 7 colours", () => {
  assert.equal(statusTone({ kind: "running" }), "busy");
  assert.equal(statusTone({ kind: "queued" }), "queued");
  assert.equal(statusTone({ kind: "failed" }), "error");
  assert.equal(statusTone({ kind: "cancelled" }), "stopped");
  assert.equal(statusTone({ kind: "completed" }), "done");
});

