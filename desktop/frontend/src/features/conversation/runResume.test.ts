import assert from "node:assert/strict";
import test from "node:test";
import type { Run } from "../../api";
import { resumeOffer, resumeReasonText } from "./runResume";

const t = (english: string) => english;
const goalRun = { ID: "r1", Status: "failed", StopReason: "max-turns", Goal: "ship", DoneCmd: "npm test" } as Run;
const plainRun = { ID: "r2", Status: "failed", StopReason: "error" } as Run;

test("nothing is offered while resume is being read", () => {
  assert.equal(resumeOffer(goalRun, undefined), null);
});

test("an older server without resume falls back to the run fields", () => {
  assert.deepEqual(resumeOffer(goalRun, null), { kind: "button" });
  assert.equal(resumeOffer(plainRun, null), null);
});

test("the server's answer wins over the run fields", () => {
  assert.deepEqual(resumeOffer(plainRun, { eligible: true }), { kind: "button" });
  assert.deepEqual(resumeOffer(goalRun, { eligible: false, reason: "session_busy" }), { kind: "blocked", reason: "session_busy" });
  assert.deepEqual(resumeOffer(goalRun, { eligible: false, reason: "already_resumed", resumed_run_id: "r9" }), { kind: "resumed", runID: "r9" });
});

test("reasons where resuming does not apply show nothing", () => {
  for (const reason of ["not_agent", "no_goal", "completed", "not_failed", "not_turn_limit", "unknown_outcome"]) {
    assert.equal(resumeOffer(goalRun, { eligible: false, reason }), null, reason);
  }
});

test("every blocking reason has its own sentence", () => {
  const texts = ["open_intents", "session_busy", "workspace_missing", "stopped", "active"].map((reason) => resumeReasonText(reason, t));
  assert.equal(new Set(texts).size, texts.length);
  assert.ok(!texts.includes(resumeReasonText("other", t)));
});
