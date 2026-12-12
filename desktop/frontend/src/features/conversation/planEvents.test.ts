import assert from "node:assert/strict";
import test from "node:test";
import { latestPlanSignal, latestPlanSteps, planStatusLabel } from "./planEvents.ts";
import type { EventRow } from "../../api";

const plan = (id: number, payload: unknown): EventRow => ({ id, session: "session-a", type: "plan", payload: JSON.stringify(payload), ts: id });

test("latest plan steps use the newest array event and normalise malformed rows", () => {
  const events = [
    plan(1, [{ step: "Old step", status: "completed" }]),
    plan(2, { version: 1, status: "awaiting_approval" }),
    plan(3, [
      { step: "Read the README", status: "completed" },
      { step: "Draft the change", status: "in_progress" },
      { step: "Run the tests", status: "unknown" },
      { nope: true },
      null,
      "plain text",
      { step: "  ", status: "pending" },
    ]),
  ];
  assert.deepEqual(latestPlanSteps(events), [
    { step: "Read the README", status: "completed" },
    { step: "Draft the change", status: "in_progress" },
    { step: "Run the tests", status: "pending" },
  ]);
});

test("plan steps are undefined when no plan event carries an array payload", () => {
  assert.equal(latestPlanSteps([plan(1, { version: 1, status: "approved" })]), undefined);
  assert.equal(latestPlanSteps([]), undefined);
  assert.equal(latestPlanSteps([{ id: 9, session: "session-a", type: "state", payload: "[]", ts: 9 }]), undefined);
});

test("latest plan signal tracks the newest object payload and ignores arrays and malformed payloads", () => {
  assert.equal(latestPlanSignal([plan(5, [{ step: "Read", status: "pending" }])]), 0);
  assert.equal(latestPlanSignal([
    plan(4, [{ step: "Read", status: "pending" }]),
    plan(6, { version: 1, status: "awaiting_approval" }),
    plan(9, { version: 2, status: "approved" }),
  ]), 9);
  assert.equal(latestPlanSignal([plan(1, "not json"), plan(2, null)]), 0);
});

test("plan status labels describe the approval state", () => {
  const t = (english: string, _japanese: string) => english;
  assert.equal(planStatusLabel("awaiting_approval", t), "Awaiting your approval");
  assert.equal(planStatusLabel("approved", t), "Approved");
  assert.equal(planStatusLabel("draft", t), "Changes requested");
  assert.equal(planStatusLabel("rejected", t), "Rejected");
  assert.equal(planStatusLabel("superseded", t), "Superseded");
});
