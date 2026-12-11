import assert from "node:assert/strict";
import test from "node:test";
import { foldsStorageKey, parseFolds } from "./foldStorage.ts";

test("parseFolds reads saved folds and drops malformed entries", () => {
  const raw = JSON.stringify([
    { token: "[[Pasted text a1]]", text: "one\ntwo", lines: 2 },
    { token: "", text: "missing token", lines: 1 },
    { token: "[[Pasted text b2]]", text: 5, lines: 1 },
    { token: "[[Pasted text c3]]", text: "ok", lines: "many" },
    { token: "[[Pasted text d4]]", text: "kept", lines: 1 },
    { token: "[Pasted text #2 · 3 lines]", text: "new\nbody", lines: 3 },
  ]);
  assert.deepEqual(parseFolds(raw), [
    { token: "[[Pasted text a1]]", text: "one\ntwo", lines: 2 },
    { token: "[[Pasted text d4]]", text: "kept", lines: 1 },
    { token: "[Pasted text #2 · 3 lines]", text: "new\nbody", lines: 3 },
  ]);
});

test("parseFolds keeps both legacy and numbered token forms", () => {
  const raw = JSON.stringify([
    { token: "[[Pasted text legacy1]]", text: "old", lines: 1 },
    { token: "[Pasted text #1 · 2 lines]", text: "new\nbody", lines: 2 },
  ]);
  assert.deepEqual(parseFolds(raw), [
    { token: "[[Pasted text legacy1]]", text: "old", lines: 1 },
    { token: "[Pasted text #1 · 2 lines]", text: "new\nbody", lines: 2 },
  ]);
});

test("parseFolds tolerates missing or broken storage values", () => {
  assert.deepEqual(parseFolds(null), []);
  assert.deepEqual(parseFolds(""), []);
  assert.deepEqual(parseFolds("not json"), []);
  assert.deepEqual(parseFolds("{}"), []);
});

test("foldsStorageKey scopes by server and session", () => {
  assert.equal(foldsStorageKey("https://x:session-1"), "createcode.composer.folds.v1:https://x:session-1");
  assert.equal(foldsStorageKey(""), "createcode.composer.folds.v1:local");
});
