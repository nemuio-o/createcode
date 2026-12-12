import assert from "node:assert/strict";
import test from "node:test";
import { loadMarks, markedMessages, marksStorageKey, parseMarks, saveMarks, serializeMarks, toggleMark } from "./marks.ts";
import type { StoredMessage } from "../../api";

const message = (seq: number, role: string, content: string): StoredMessage => ({ Seq: seq, Message: { role, content } });

test("marksStorageKey separates servers and sessions", () => {
  assert.equal(marksStorageKey("http://a", "s1"), "createcode.marks.v1:http://a:s1");
  assert.notEqual(marksStorageKey("http://a", "s1"), marksStorageKey("http://a", "s2"));
  assert.equal(marksStorageKey("", ""), "createcode.marks.v1:local:");
});

test("parseMarks keeps only valid sequence numbers marked true", () => {
  assert.deepEqual(parseMarks("null"), {});
  assert.deepEqual(parseMarks("[]"), {});
  assert.deepEqual(parseMarks("not json"), {});
  assert.deepEqual(parseMarks('{"1":true,"2":false,"-3":true,"x":true,"4":"yes"}'), { 1: true });
  assert.deepEqual(parseMarks(undefined), {});
});

test("serializeMarks is null when nothing is marked", () => {
  assert.equal(serializeMarks({}), null);
  assert.equal(serializeMarks({ 2: true }), '{"2":true}');
});

test("toggleMark adds and removes a sequence", () => {
  const marked = toggleMark({}, 3);
  assert.deepEqual(marked, { 3: true });
  assert.deepEqual(toggleMark(marked, 3), {});
});

test("markedMessages preserves conversation order and roles", () => {
  const list = [message(1, "user", "a"), message(2, "assistant", "b"), message(3, "user", "c")];
  assert.deepEqual(markedMessages(list, { 3: true, 1: true }), [
    { seq: 1, role: "user", text: "a" },
    { seq: 3, role: "user", text: "c" },
  ]);
  assert.deepEqual(markedMessages(list, {}), []);
});

test("loadMarks and saveMarks work with or without storage", () => {
  const key = "createcode.marks.v1:test:storage";
  const saved = saveMarks(key, { 1: true });
  assert.equal(typeof saved, "boolean");
  assert.deepEqual(loadMarks(key), saved ? { 1: true } : {});
});
