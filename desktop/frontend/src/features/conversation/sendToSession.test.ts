import assert from "node:assert/strict";
import test from "node:test";
import { clampTargetIndex, filterSendTargets, moveTargetIndex, quotedBlock } from "./sendToSession.ts";
import type { Session } from "../../api";

const session = (id: string, title: string, cwd: string, extra: Partial<Session> = {}): Session => ({
  id,
  title,
  cwd,
  model: "",
  mode: "build",
  pinned: false,
  archived: false,
  updated_at: 0,
  ...extra,
});

test("quotedBlock prefixes every line and names the source session", () => {
  assert.equal(quotedBlock("First session", "one\ntwo\n\nthree"), "From First session:\n> one\n> two\n>\n> three");
});

test("quotedBlock trims trailing blank lines and normalizes CRLF", () => {
  assert.equal(quotedBlock("  Source  ", "a\r\nb\r\n"), "From Source:\n> a\n> b");
  assert.equal(quotedBlock("", "x"), "From untitled session:\n> x");
});

test("filterSendTargets excludes the current and archived sessions", () => {
  const sessions = [
    session("a", "Alpha", "C:/work"),
    session("b", "Beta", "C:/other"),
    session("c", "Archived", "C:/work", { archived: true }),
  ];
  assert.deepEqual(filterSendTargets(sessions, "a", "").map((item) => item.id), ["b"]);
});

test("filterSendTargets matches every word case-insensitively in title or folder", () => {
  const sessions = [
    session("a", "Frontend work", "C:/projects/app"),
    session("b", "Backend work", "C:/projects/service"),
    session("c", "Frontend docs", "D:/notes"),
  ];
  assert.deepEqual(filterSendTargets(sessions, "", "frontend projects").map((item) => item.id), ["a"]);
  assert.deepEqual(filterSendTargets(sessions, "", "WORK").map((item) => item.id), ["a", "b"]);
});

test("moveTargetIndex moves one step and wraps around", () => {
  assert.equal(moveTargetIndex(0, 3, 1), 1);
  assert.equal(moveTargetIndex(2, 3, 1), 0);
  assert.equal(moveTargetIndex(0, 3, -1), 2);
  assert.equal(moveTargetIndex(1, 4, -1), 0);
  assert.equal(moveTargetIndex(0, 0, 1), 0);
});

test("clampTargetIndex keeps the highlight inside the list", () => {
  assert.equal(clampTargetIndex(-2, 3), 0);
  assert.equal(clampTargetIndex(5, 3), 2);
  assert.equal(clampTargetIndex(1, 3), 1);
  assert.equal(clampTargetIndex(4, 0), 0);
});

test("filterSendTargets puts pinned and recently used sessions first", () => {
  const sessions = [
    session("old", "Old", "", { updated_at: 1 }),
    session("new", "New", "", { updated_at: 10 }),
    session("pinned", "Pinned", "", { pinned: true, updated_at: 2 }),
  ];
  assert.deepEqual(filterSendTargets(sessions, "", "").map((item) => item.id), ["pinned", "new", "old"]);
});
