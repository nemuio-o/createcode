import assert from "node:assert/strict";
import test from "node:test";
import type { Approval, Notice, Run, Session } from "../../api";
import { matchesShow, sessionStatus, sessionStatusLabel, sessionStatusTabTitle, type SessionStatus } from "./sessionStatus";

const sessionRun = (ID: string, Status: string, UpdatedAt = 1, SessionID = "s"): Run => ({ ID, SessionID, Status, Prompt: "", CWD: "", Error: "", UpdatedAt });
const approval = (id: string, session = "s", status = "pending"): Approval => ({ id, run_id: "run", session, tool: "bash", args: "", status });
const notice = (id: number, type: string, read_at = 0, session = "s"): Notice => ({ id, session, type, payload: "", created_at: 1, read_at });
const session = (id: string): Session => ({ id, title: id, cwd: "/work", model: "", mode: "", pinned: false, archived: false, updated_at: 0 });

test("a pending approval outranks every other state and only healths pending approvals", () => {
  const runs = [sessionRun("run", "failed")];
  const notices = [notice(1, "completed", 0)];
  const result = sessionStatus("s", { runs, notices, approvals: [approval("a"), approval("b"), approval("c", "s", "denied")] });
  assert.deepEqual(result, { status: "approval", approvalCount: 2 });
});

test("a failed latest run is an error, and a newer running run clears it", () => {
  assert.equal(sessionStatus("s", { runs: [sessionRun("old", "running", 1), sessionRun("new", "failed", 5)], notices: [], approvals: [] }).status, "error");
  assert.equal(sessionStatus("s", { runs: [sessionRun("failed", "failed", 1), sessionRun("new", "running", 5)], notices: [], approvals: [] }).status, "running");
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "interrupted_unknown", 2)], notices: [], approvals: [] }).status, "error");
});

test("running, queued, unread and idle follow the documented priority", () => {
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "running")], notices: [notice(1, "completed")], approvals: [] }).status, "running");
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "queued")], notices: [], approvals: [] }).status, "queued");
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "pending")], notices: [], approvals: [] }).status, "queued");
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "completed")], notices: [notice(1, "completed", 0)], approvals: [] }).status, "unread");
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "completed")], notices: [notice(1, "completed", 9)], approvals: [] }).status, "idle");
  assert.equal(sessionStatus("s", { runs: [], notices: [notice(1, "info", 0)], approvals: [] }).status, "idle");
  assert.equal(sessionStatus("s", { runs: [], notices: [{ ...notice(1, "completed"), session: "other" }], approvals: [] }).status, "idle");
});

test("a run for another session or a decided approval does not change the status", () => {
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "running", 1, "other")], notices: [], approvals: [] }).status, "idle");
  assert.deepEqual(sessionStatus("s", { runs: [], notices: [], approvals: [approval("a", "s", "approved")] }), { status: "idle", approvalCount: 0 });
});

test("the show filter matches running for queued and keeps every state under all", () => {
  const states: SessionStatus[] = ["approval", "error", "running", "queued", "unread", "idle"];
  for (const state of states) assert.equal(matchesShow(state, "all"), true);
  assert.equal(matchesShow("running", "running"), true);
  assert.equal(matchesShow("queued", "running"), true);
  assert.equal(matchesShow("approval", "running"), false);
  assert.equal(matchesShow("approval", "approval"), true);
  assert.equal(matchesShow("error", "error"), true);
  assert.equal(matchesShow("unread", "unread"), true);
  assert.equal(matchesShow("idle", "unread"), false);
});

test("status labels carry the approval count and read naturally", () => {
  const t = (english: string) => english;
  assert.equal(sessionStatusLabel("approval", 3, t), "Waiting for your approval (3)");
  assert.equal(sessionStatusLabel("error", 0, t), "Last run failed");
  assert.equal(sessionStatusLabel("running", 0, t), "Running");
  assert.equal(sessionStatusLabel("queued", 0, t), "Queued");
  assert.equal(sessionStatusLabel("unread", 0, t), "Finished with an unread update");
  assert.equal(sessionStatusLabel("idle", 0, t), "Idle");
});

test("sessions without runs are enumerated once from the provided list", () => {
  const sessions = [session("a"), session("b")];
  const runs = [sessionRun("r", "running", 1, "a")];
  const statuses = sessions.map((item) => sessionStatus(item.id, { runs, notices: [], approvals: [] }).status);
  assert.deepEqual(statuses, ["running", "idle"]);
});

test("a tab title carries the status for a session awaiting approval", () => {
  const t = (english: string) => english;
  const pending = sessionStatus("s", { runs: [sessionRun("r", "running")], notices: [], approvals: [approval("a")] });
  assert.equal(sessionStatusTabTitle("Fix login", pending, t), "Fix login — Waiting for your approval (1)");
  assert.equal(sessionStatusTabTitle("Fix login", { status: "idle", approvalCount: 0 }, t), "Fix login");
  assert.equal(sessionStatusTabTitle("Fix login", null, t), "Fix login");
});
