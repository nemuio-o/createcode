import assert from "node:assert/strict";
import test from "node:test";
import { approvalDecisionOutcome, approvalKindLabel, approvalTarget } from "./approvalModel.ts";

const en = (value: string) => value;
const ja = (_en: string, value: string) => value;

test("only shell tools are command approvals; other tools are tool approvals", () => {
  assert.equal(approvalKindLabel("bash", en), "Command approval");
  assert.equal(approvalKindLabel("PowerShell", en), "Command approval");
  assert.equal(approvalKindLabel("glob", en), "Tool approval");
  assert.equal(approvalKindLabel("glob", ja), "ツールの承認");
});

test("the target is read from the arguments, one line and shortened", () => {
  assert.deepEqual(approvalTarget('{"pattern":"*"}'), { key: "pattern", value: "*" });
  assert.deepEqual(approvalTarget('{"command":"git status\\ngit diff","cwd":"C:/work"}'), { key: "command", value: "git status" });
  assert.equal(approvalTarget('{"path":"' + "a".repeat(200) + '"}')?.value.length, 120);
  assert.equal(approvalTarget("echo safe"), null);
  assert.equal(approvalTarget('{"options":{}}'), null);
  assert.equal(approvalTarget("[1,2]"), null);
});

test("a re-read approval tells a landed retry from a pending or different outcome", () => {
  assert.equal(approvalDecisionOutcome("approved", "allow"), "applied");
  assert.equal(approvalDecisionOutcome("approved", "allow-always"), "applied");
  assert.equal(approvalDecisionOutcome("denied", "deny"), "applied");
  assert.equal(approvalDecisionOutcome("pending", "allow"), "pending");
  assert.equal(approvalDecisionOutcome("denied", "allow"), "other");
  assert.equal(approvalDecisionOutcome("approved", "deny"), "other");
  assert.equal(approvalDecisionOutcome("expired", "allow"), "other");
});
