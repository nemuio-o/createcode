import assert from "node:assert/strict";
import test from "node:test";
import { excerpt, findLastIndex, lastAssistantSeq, regeneratePlan } from "./messageActions.ts";
import type { StoredMessage } from "../../api";

const message = (seq: number, role: string, content: string): StoredMessage => ({ Seq: seq, Message: { role, content } });

test("regeneratePlan targets the message before the last request and keeps its text", () => {
  const plan = regeneratePlan([
    message(0, "user", "first"),
    message(1, "assistant", "one"),
    message(2, "user", "second"),
    message(3, "tool", "result"),
    message(4, "assistant", "two"),
  ]);
  assert.deepEqual(plan, { assistantSeq: 4, userSeq: 2, userText: "second", targetSeq: 1 });
});

test("regeneratePlan is null without a reply after the last request", () => {
  assert.equal(regeneratePlan([message(0, "user", "only")]), null);
  assert.equal(regeneratePlan([message(0, "user", "ask"), message(1, "assistant", "old"), message(2, "user", "again")]), null);
  assert.equal(regeneratePlan([]), null);
});

test("regeneratePlan reports a missing target when the request is first", () => {
  const plan = regeneratePlan([message(5, "user", "hello"), message(6, "assistant", "hi")]);
  assert.equal(plan?.targetSeq, null);
  assert.equal(plan?.userSeq, 5);
});

test("regeneratePlan ignores blank replies and blank requests", () => {
  assert.equal(regeneratePlan([message(0, "user", "ask"), message(1, "assistant", "   ")]), null);
  assert.equal(regeneratePlan([message(0, "user", ""), message(1, "assistant", "hi")]), null);
});

test("lastAssistantSeq finds the newest reply with text", () => {
  assert.equal(lastAssistantSeq([message(0, "user", "a"), message(1, "assistant", "b"), message(2, "tool", "c")]), 1);
  assert.equal(lastAssistantSeq([message(0, "assistant", "")]), -1);
});

test("excerpt collapses whitespace and shortens long text", () => {
  assert.equal(excerpt("  a\n\n b\tc  "), "a b c");
  assert.equal(excerpt("abcdefghij", 5), "abcd…");
  assert.equal(excerpt("   "), "");
});

test("findLastIndex scans from the end", () => {
  assert.equal(findLastIndex([1, 2, 3, 2], (value) => value === 2), 3);
  assert.equal(findLastIndex([1, 2], (value) => value === 9), -1);
});
