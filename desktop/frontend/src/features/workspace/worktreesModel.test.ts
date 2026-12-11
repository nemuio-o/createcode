import assert from "node:assert/strict";
import test from "node:test";
import {
  mainWorktreePath,
  managedWorktreeName,
  removableWorktrees,
  sameWorktreePath,
  worktreeNameProblem,
  worktreeStatusLabel,
  type WorktreeEntry,
} from "./worktreesModel.ts";

const entry = (overrides: Partial<WorktreeEntry>): WorktreeEntry => ({
  path: "",
  branch: "",
  detached: false,
  current: false,
  ...overrides,
});

test("managedWorktreeName reads the folder directly under .createcode/worktrees", () => {
  assert.equal(managedWorktreeName("C:/repo/.createcode/worktrees/fix-login"), "fix-login");
  assert.equal(managedWorktreeName("C:\\repo\\.createcode\\worktrees\\fix-login\\"), "fix-login");
  assert.equal(managedWorktreeName("C:/repo/.createcode/worktrees/fix-login/src"), "");
  assert.equal(managedWorktreeName("C:/repo"), "");
});

test("sameWorktreePath compares ignoring slashes and case", () => {
  assert.equal(sameWorktreePath("C:\\repo\\sub", "c:/repo/sub/"), true);
  assert.equal(sameWorktreePath("C:/repo/a", "C:/repo/b"), false);
  assert.equal(sameWorktreePath("", "C:/repo"), false);
});

test("removableWorktrees excludes the main checkout, the current one and unmanaged folders", () => {
  const entries = [
    entry({ path: "C:/repo" }),
    entry({ path: "C:/repo/.createcode/worktrees/a" }),
    entry({ path: "C:/repo/.createcode/worktrees/current", current: true }),
    entry({ path: "C:/elsewhere/wt" }),
  ];
  assert.deepEqual(
    removableWorktrees(entries).map((item) => managedWorktreeName(item.path)),
    ["a"],
  );
});

test("mainWorktreePath uses the first entry and falls back to the workspace", () => {
  assert.equal(mainWorktreePath([entry({ path: "C:/repo" })], "C:/fallback"), "C:/repo");
  assert.equal(mainWorktreePath([], "C:/fallback"), "C:/fallback");
});

test("worktreeNameProblem rejects spaces, slashes and leading dots", () => {
  assert.equal(worktreeNameProblem("fix-login"), "");
  assert.equal(worktreeNameProblem(""), "");
  assert.equal(worktreeNameProblem("has space"), "chars");
  assert.equal(worktreeNameProblem("a/b"), "chars");
  assert.equal(worktreeNameProblem(".hidden"), "dot");
});

test("worktreeStatusLabel summarises the git counts the server reports", () => {
  assert.equal(worktreeStatusLabel(entry({ status_available: false })), "");
  assert.equal(
    worktreeStatusLabel(entry({ status_available: true, changed_files: 2, untracked_files: 1 })),
    "2 changed · 1 untracked",
  );
  assert.equal(
    worktreeStatusLabel(entry({ status_available: true, conflict_files: 1, changed_files: 3 })),
    "1 conflicts · 3 changed",
  );
  assert.equal(worktreeStatusLabel(entry({ status_available: true })), "");
});
