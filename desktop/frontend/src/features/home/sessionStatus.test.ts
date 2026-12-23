import assert from "node:assert/strict";
import test from "node:test";
import type { Approval, Notice, Run, Session } from "../../api";
import { NOTHING_WAITING } from "../app/waiting";
import { sessionStatus, sessionStatusLabel, sessionStatusTabTitle, type SessionStatus } from "./sessionStatus";

const sessionRun = (ID: string, Status: string, UpdatedAt = 1, SessionID = "s"): Run => ({ ID, SessionID, Status, Prompt: "", CWD: "", Error: "", UpdatedAt });
const approval = (id: string, session = "s", status = "pending"): Approval => ({ id, run_id: "run", session, tool: "bash", args: "", status });
const notice = (id: number, type: string, read_at = 0, session = "s"): Notice => ({ id, session, type, payload: "", created_at: 1, read_at });
const session = (id: string): Session => ({ id, title: id, cwd: "/work", model: "", mode: "", pinned: false, archived: false, updated_at: 0 });

test("a pending approval outranks every other state and only healths pending approvals", () => {
  const runs = [sessionRun("run", "failed")];
  const notices = [notice(1, "completed", 0)];
  const result = sessionStatus("s", { runs, notices, approvals: [approval("a"), approval("b"), approval("c", "s", "denied")] });
  assert.deepEqual(result, { status: "waiting", waiting: { ...NOTHING_WAITING, approval: 2 } });
});

test("a failed latest run is an error, and a newer running run clears it", () => {
  assert.equal(sessionStatus("s", { runs: [sessionRun("old", "running", 1), sessionRun("new", "failed", 5)], notices: [], approvals: [] }).status, "error");
  assert.equal(sessionStatus("s", { runs: [sessionRun("failed", "failed", 1), sessionRun("new", "running", 5)], notices: [], approvals: [] }).status, "running");
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "interrupted_unknown", 2)], notices: [], approvals: [] }).status, "unknown");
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

test("a run for another thread or a decided approval does not change the status", () => {
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "running", 1, "other")], notices: [], approvals: [] }).status, "idle");
  assert.deepEqual(sessionStatus("s", { runs: [], notices: [], approvals: [approval("a", "s", "approved")] }), { status: "idle", waiting: NOTHING_WAITING });
});

test("a thread waiting on a question or a plan is waiting for you, not running or finished", () => {
  const question = { id: "q", session: "s", questions: [], created_at: 1 };
  const plan = { session: "s", version: 1, summary: "", steps: 1, created_at: 1 };
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "running")], notices: [], approvals: [], questions: [question] }).status, "waiting");
  assert.equal(sessionStatus("s", { runs: [sessionRun("run", "completed")], notices: [notice(1, "completed", 0)], approvals: [], plans: [plan] }).status, "waiting");
  assert.equal(sessionStatus("other", { runs: [], notices: [], approvals: [], questions: [question], plans: [plan] }).status, "idle");
});

test("status labels carry what waits and read naturally", () => {
  const t = (english: string) => english;
  assert.equal(sessionStatusLabel("waiting", { ...NOTHING_WAITING, approval: 3 }, t), "Waiting for you (3): Approval 3");
  assert.equal(sessionStatusLabel("error", undefined, t), "Last run failed");
  assert.equal(sessionStatusLabel("running", undefined, t), "Running");
  assert.equal(sessionStatusLabel("queued", undefined, t), "Waiting");
  assert.equal(sessionStatusLabel("unread", undefined, t), "Finished with an unread update");
  assert.equal(sessionStatusLabel("idle", undefined, t), "Not running");
});

test("threads without runs are enumerated once from the provided list", () => {
  const sessions = [session("a"), session("b")];
  const runs = [sessionRun("r", "running", 1, "a")];
  const statuses = sessions.map((item) => sessionStatus(item.id, { runs, notices: [], approvals: [] }).status);
  assert.deepEqual(statuses, ["running", "idle"]);
});

test("a tab title carries the status for a thread awaiting approval", () => {
  const t = (english: string) => english;
  const pending = sessionStatus("s", { runs: [sessionRun("r", "running")], notices: [], approvals: [approval("a")] });
  assert.equal(sessionStatusTabTitle("Fix login", pending, t), "Fix login — Waiting for you: Approval");
  assert.equal(sessionStatusTabTitle("Fix login", { status: "idle", waiting: NOTHING_WAITING }, t), "Fix login");
  assert.equal(sessionStatusTabTitle("Fix login", null, t), "Fix login");
});
