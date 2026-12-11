import assert from "node:assert/strict";
import test from "node:test";
import { insertAtCursor, quoteBlock, quotedLines, selectedTextWithin } from "./quote.ts";

test("quotedLines prefixes every line and keeps blank lines quoted", () => {
  assert.equal(quotedLines("first\n\nthird"), "> first\n>\n> third");
  assert.equal(quotedLines("one"), "> one");
  assert.equal(quotedLines("crlf\r\nline"), "> crlf\n> line");
});

test("quoteBlock ends with a blank line for the new reply", () => {
  assert.equal(quoteBlock("hello\nworld"), "> hello\n> world\n\n");
  assert.equal(quoteBlock("trailing\n\n"), "> trailing\n\n");
});

test("insertAtCursor inserts at the caret and adds a leading newline", () => {
  const result = insertAtCursor("typing", 6, 6, "> quote\n\n");
  assert.equal(result.value, "typing\n> quote\n\n");
  assert.equal(result.caret, 16);
});

test("insertAtCursor does not double a newline that is already there", () => {
  const result = insertAtCursor("line\n", 5, 5, "> quote\n\n");
  assert.equal(result.value, "line\n> quote\n\n");
  assert.equal(result.caret, 14);
});

test("insertAtCursor replaces the current selection and starts on a new line", () => {
  const result = insertAtCursor("replace me", 8, 10, "you");
  assert.equal(result.value, "replace \nyou");
  assert.equal(result.caret, 12);
});

test("selectedTextWithin returns nothing without an element or selection", () => {
  assert.equal(selectedTextWithin(null, null), "");
  assert.equal(selectedTextWithin(undefined, undefined), "");
});
