import assert from "node:assert/strict";
import test from "node:test";
import { APIError } from "../../api";
import { canRetryWorkspaceFailure, classifyWorkspaceFailure, workspaceFailureText } from "./workspaceFailure";

const en = (english: string) => english;
const ja = (_english: string, japanese: string) => japanese;

test("a rate limit becomes a sentence with a next step, not the raw server text", () => {
  const failure = classifyWorkspaceFailure(new APIError("too many requests", 429));
  assert.deepEqual(failure, { kind: "rate-limited" });
  assert.notEqual(workspaceFailureText(failure, en), "too many requests");
  assert.match(workspaceFailureText(failure, en), /Wait a moment, then retry/);
  assert.match(workspaceFailureText(failure, ja), /少し待ってから再試行/);
  assert.equal(canRetryWorkspaceFailure(failure), true);
});

test("a refused token points to the connection settings", () => {
  for (const status of [401, 403]) {
    const failure = classifyWorkspaceFailure(new APIError("unauthorized", status));
    assert.deepEqual(failure, { kind: "auth" });
    assert.match(workspaceFailureText(failure, en), /token/);
    assert.match(workspaceFailureText(failure, ja), /トークン/);
  }
});

test("an unreachable server is told apart from a server error", () => {
  assert.deepEqual(classifyWorkspaceFailure(new APIError("offline", 0)), { kind: "unreachable" });
  assert.deepEqual(classifyWorkspaceFailure(new APIError("offline", 502, undefined, false)), { kind: "unreachable" });
  assert.deepEqual(classifyWorkspaceFailure(new TypeError("Failed to fetch")), { kind: "unreachable" });
  assert.match(workspaceFailureText({ kind: "unreachable" }, ja), /サーバーに届きませんでした/);
});

test("a folder that is not a Git repository is explained and offers no retry", () => {
  const failure = classifyWorkspaceFailure(new APIError("bad request", 400, { title: "not a git repository" }));
  assert.deepEqual(failure, { kind: "not-git" });
  assert.equal(canRetryWorkspaceFailure(failure), false);
  assert.match(workspaceFailureText(failure, ja), /Gitリポジトリではありません/);
});

test("any other failure keeps its detail inside a translated sentence", () => {
  const failure = classifyWorkspaceFailure(new APIError("disk full", 500));
  assert.deepEqual(failure, { kind: "other", detail: "disk full" });
  assert.equal(workspaceFailureText(failure, en), "Changes could not be loaded: disk full");
  assert.equal(workspaceFailureText(failure, ja), "変更を読み込めませんでした：disk full");
  assert.equal(canRetryWorkspaceFailure(failure), true);
});
