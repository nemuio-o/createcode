import assert from "node:assert/strict";
import test from "node:test";
import {
  collapseFold,
  expandFold,
  foldToken,
  insertFragment,
  isFoldCollapsed,
  makeFold,
  nextFoldNumber,
  pasteLineCount,
  pruneFolds,
  removeFold,
  resolveFolds,
  shouldFoldPaste,
} from "./pasteFold.ts";

test("shouldFoldPaste folds by line count and character count", () => {
  assert.equal(shouldFoldPaste("short"), false);
  assert.equal(shouldFoldPaste(Array.from({ length: 21 }, () => "line").join("\n")), true);
  assert.equal(shouldFoldPaste("x".repeat(2001)), true);
  assert.equal(shouldFoldPaste("x".repeat(2000)), false);
  assert.equal(shouldFoldPaste(Array.from({ length: 20 }, () => "line").join("\n")), false);
});

test("pasteLineCount counts newline-separated lines", () => {
  assert.equal(pasteLineCount("a"), 1);
  assert.equal(pasteLineCount("a\nb"), 2);
  assert.equal(pasteLineCount("a\n"), 2);
});

test("insertFragment replaces the selection and reports the caret", () => {
  assert.deepEqual(insertFragment("hello world", 6, 11, "[token]"), {
    value: "hello [token]",
    caret: 13,
  });
  assert.deepEqual(insertFragment("abc", 1, 2, "X"), { value: "aXc", caret: 2 });
});

test("makeFold produces a short numbered token with the line count", () => {
  const fold = makeFold(1, Array.from({ length: 40 }, () => "x").join("\n"));
  assert.equal(fold.token, "[Pasted text #1 · 40 lines]");
  assert.equal(fold.lines, 40);
  assert.equal(foldToken(2, 3), "[Pasted text #2 · 3 lines]");
});

test("nextFoldNumber fills the smallest number not used by another fold", () => {
  assert.equal(nextFoldNumber([]), 1);
  assert.equal(nextFoldNumber([makeFold(1, "a")]), 2);
  assert.equal(nextFoldNumber([makeFold(2, "b")]), 1);
  assert.equal(nextFoldNumber([makeFold(1, "a"), makeFold(3, "c")]), 2);
  assert.equal(nextFoldNumber([makeFold(1, "a"), makeFold(2, "b")]), 3);
});

test("nextFoldNumber ignores the legacy [[...]] token form", () => {
  const legacy = { token: "[[Pasted text abc123]]", text: "x", lines: 1 };
  assert.equal(nextFoldNumber([legacy]), 1);
});

test("expandFold swaps the token for the full text, then collapse restores it", () => {
  const fold = makeFold(1, "alpha\nbeta\ngamma");
  const draft = `before ${fold.token} after`;
  const expanded = expandFold(draft, fold);
  assert.equal(expanded.found, true);
  assert.equal(expanded.value, "before alpha\nbeta\ngamma after");
  assert.equal(expanded.caret, expanded.value.length - " after".length);

  const collapsed = collapseFold(expanded.value, fold);
  assert.equal(collapsed.found, true);
  assert.equal(collapsed.value, draft);
  assert.equal(isFoldCollapsed(collapsed.value, fold), true);
  assert.equal(isFoldCollapsed(expanded.value, fold), false);
});

test("expandFold reports a missing token without changing the draft", () => {
  const fold = makeFold(1, "body");
  assert.deepEqual(expandFold("no token here", fold), { value: "no token here", caret: -1, found: false });
});

test("removeFold deletes the token or the expanded text", () => {
  const fold = makeFold(1, "body");
  assert.deepEqual(removeFold(`a ${fold.token} b`, fold), { value: "a  b", found: true });
  assert.deepEqual(removeFold("a body b", fold), { value: "a  b", found: true });
  assert.deepEqual(removeFold("unrelated", fold), { value: "unrelated", found: false });
});

test("resolveFolds expands every token so sent text matches an unfolded paste", () => {
  const first = makeFold(1, "one\ntwo");
  const second = makeFold(2, "three");
  const draft = `start ${first.token} middle ${second.token} end`;
  assert.equal(resolveFolds(draft, [first, second]), "start one\ntwo middle three end");
});

test("resolveFolds still expands legacy [[Pasted text id]] tokens from storage", () => {
  const legacy = { token: "[[Pasted text abc123]]", text: "old body", lines: 1 };
  assert.equal(resolveFolds("x [[Pasted text abc123]] y", [legacy]), "x old body y");
});

test("resolveFolds leaves a token that is not in the folds list untouched", () => {
  assert.equal(resolveFolds("plain [[Pasted text 9]]", []), "plain [[Pasted text 9]]");
});

test("pruneFolds drops folds the user has edited away", () => {
  const kept = makeFold(1, "keep");
  const gone = makeFold(2, "gone");
  const folds = pruneFolds(`text ${kept.token}`, [kept, gone]);
  assert.deepEqual(folds.map((fold) => fold.token), [kept.token]);
});
