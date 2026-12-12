import assert from "node:assert/strict";
import test from "node:test";
import {
  acquireWorkingTreeLock,
  getWorkingTreeLock,
  releaseWorkingTreeLock,
  updateWorkingTreeLock,
  workingTreeKey,
} from "./workingTreeLock.ts";

test("working tree locks survive subscribers unmounting and isolate targets and operations", () => {
  const first = { server: "http://one", cwd: "/repo", operationId: "op-a", action: "switch", phase: "running" as const, detail: "Switching branch" };
  const second = { ...first, operationId: "op-b", cwd: "/other" };
  const key = workingTreeKey(first.server, first.cwd);
  assert.equal(acquireWorkingTreeLock(first), true);
  assert.equal(acquireWorkingTreeLock({ ...first, operationId: "op-other" }), false);
  assert.equal(acquireWorkingTreeLock(second), true);
  assert.equal(updateWorkingTreeLock({ ...first, operationId: "stale" }, { phase: "unknown" }), false);
  assert.equal(releaseWorkingTreeLock({ ...first, operationId: "stale" }), false);
  assert.equal(getWorkingTreeLock(key)?.operationId, "op-a");
  assert.equal(updateWorkingTreeLock(first, { phase: "unknown", detail: "Checking server state" }), true);
  assert.equal(getWorkingTreeLock(key)?.phase, "unknown");
  assert.equal(releaseWorkingTreeLock(first), true);
  assert.equal(getWorkingTreeLock(key), null);
  assert.equal(getWorkingTreeLock(workingTreeKey(second.server, second.cwd))?.operationId, "op-b");
  releaseWorkingTreeLock(second);
});
