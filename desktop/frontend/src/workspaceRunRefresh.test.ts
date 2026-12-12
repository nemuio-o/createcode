import assert from "node:assert/strict";
import test from "node:test";
import { observeWorkspaceRuns, type WorkspaceRunRefreshCursor, type WorkspaceRunSnapshot } from "./workspaceRunRefresh.ts";

const row = (ID: string, Status: string, CWD = "C:/work") => ({ ID, Status, CWD });
const cursor = (runs: WorkspaceRunSnapshot[], server = "http://127.0.0.1:8090", cwd = "C:/work"): WorkspaceRunRefreshCursor =>
  observeWorkspaceRuns(undefined, server, cwd, runs).cursor;

test("refreshes once when an observed workspace run settles", () => {
  const active = cursor([row("run-1", "running")]);
  const settled = observeWorkspaceRuns(active, "http://127.0.0.1:8090", "C:/work", [row("run-1", "completed")]);
  assert.equal(settled.refresh, true);
  assert.equal(observeWorkspaceRuns(settled.cursor, "http://127.0.0.1:8090", "C:/work", [row("run-1", "completed")]).refresh, false);
});

test("refreshes when a short run first appears already terminal", () => {
  const before = cursor([]);
  assert.equal(observeWorkspaceRuns(before, "http://127.0.0.1:8090", "C:/work", [row("run-fast", "completed")]).refresh, true);
});

test("does not refresh for queued-to-running or unrelated workspace runs", () => {
  const queued = cursor([row("run-1", "queued")]);
  assert.equal(observeWorkspaceRuns(queued, "http://127.0.0.1:8090", "C:/work", [row("run-1", "running"), row("other", "completed", "C:/else")]).refresh, false);
});

test("does not carry a run transition across a server or workspace change", () => {
  const active = cursor([row("run-1", "running")]);
  assert.equal(observeWorkspaceRuns(active, "http://127.0.0.1:8091", "C:/work", [row("run-1", "completed")]).refresh, false);
  assert.equal(observeWorkspaceRuns(active, "http://127.0.0.1:8090", "C:/other", [row("run-1", "completed")]).refresh, false);
});
