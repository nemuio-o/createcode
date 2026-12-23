import assert from "node:assert/strict";
import test from "node:test";
import type { Approval, PendingQuestion, WaitingPlan } from "../../api";
import { NOTHING_WAITING, waitingIn, waitingLabel, waitingTotal } from "./waiting";

const approval = (id: string, session = "s", status = "pending"): Approval => ({ id, run_id: "r", session, tool: "bash", args: "", status });
const question = (id: string, session = "s", status?: string): PendingQuestion => ({ id, session, status, questions: [], created_at: 1 });
const plan = (session = "s"): WaitingPlan => ({ session, version: 1, summary: "Add the gate", steps: 3, created_at: 1 });
const en = (english: string) => english;
const ja = (_english: string, japanese: string) => japanese;

test("approvals, questions and plans of one thread are counted together, decided ones and other threads are not", () => {
  const counts = waitingIn("s", {
    approvals: [approval("a"), approval("b", "s", "approved"), approval("c", "other")],
    questions: [question("q"), question("p", "s", "pending"), question("x", "s", "answered"), question("y", "other")],
    plans: [plan(), plan("other")],
  });
  assert.deepEqual(counts, { approval: 1, question: 2, plan: 1 });
  assert.equal(waitingTotal(counts), 4);
  assert.deepEqual(waitingIn("s", { approvals: [] }), NOTHING_WAITING, "an older server sends no plans or questions");
});

test("the label names what waits; the count shows only when there is more than one", () => {
  assert.equal(waitingLabel({ ...NOTHING_WAITING, plan: 1 }, en), "Waiting for you: Plan");
  assert.equal(waitingLabel({ ...NOTHING_WAITING, plan: 1 }, ja), "判断待ち：計画");
  assert.equal(waitingLabel({ approval: 2, question: 1, plan: 0 }, en), "Waiting for you (3): Approval 2, Question 1");
  assert.equal(waitingLabel({ approval: 2, question: 1, plan: 0 }, ja), "判断待ち 3 件：承認 2・質問 1");
});
