import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act } from "react";
import { createRoot } from "react-dom/client";
import type { Approval, PendingQuestion, Run, WaitingPlan } from "../../api";
import { DEFAULT_NOTIFICATION_PREFS } from "./notificationPrefs";
import { useDesktopNotifications } from "./Notifications";

type State = { runs: Run[]; approvals: Approval[]; questions: PendingQuestion[]; plans: WaitingPlan[]; loaded?: boolean; server?: string };
const EMPTY: State = { runs: [], approvals: [], questions: [], plans: [] };
const run = (Status: string) => ({ ID: "r1", SessionID: "s1", Status, UpdatedAt: 5, Prompt: "" }) as Run;

function Probe({ state }: { state: State }) {
  useDesktopNotifications({ ...state, prefs: { ...DEFAULT_NOTIFICATION_PREFS, enabled: true, approvalNeeded: true }, onOpen: () => {}, titleOf: () => "Refund flow" });
  return null;
}

/** Renders each state in turn and returns the titles and texts of the notifications shown. */
async function shown(states: State[]): Promise<string[][]> {
  const dom = new JSDOM("<!doctype html><div id='root'></div>", { url: "http://localhost" });
  const messages: string[][] = [];
  class FakeNotification {
    static permission = "granted";
    onclick: (() => void) | null = null;
    constructor(title: string, options?: { body?: string }) { messages.push([title, options?.body || ""]); }
    close() {}
  }
  Object.assign(dom.window, { Notification: FakeNotification });
  Object.defineProperty(dom.window.document, "hasFocus", { value: () => false });
  const before = { window: globalThis.window, document: globalThis.document, Notification: globalThis.Notification };
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, Notification: FakeNotification, IS_REACT_ACT_ENVIRONMENT: true });
  const root = createRoot(dom.window.document.getElementById("root")!);
  try {
    for (const state of states) await act(async () => root.render(<Probe state={state} />));
  } finally {
    await act(async () => root.unmount());
    Object.assign(globalThis, before);
    dom.window.close();
  }
  return messages;
}

test("a plan, a question and an approval each notify once, naming the thread and what waits", async () => {
  const plans = [{ session: "s1", version: 1, summary: "Add the gate\nmore", steps: 3, created_at: 1 }];
  const questions = [{ id: "q", session: "s1", questions: [{ question: "Which scope?" }], created_at: 2 }];
  const approvals = [{ id: "a", run_id: "r", session: "s1", tool: "bash", args: "", status: "pending" }];
  const messages = await shown([EMPTY, { ...EMPTY, plans }, { ...EMPTY, plans, questions }, { runs: [], plans, questions, approvals }]);
  assert.deepEqual(messages, [
    ["Waiting for you: Refund flow", "Plan: Add the gate"],
    ["Waiting for you: Refund flow", "Question: Which scope?"],
    ["Waiting for you: Refund flow", "The agent wants to use bash."],
  ]);
});

test("a run that ends with a plan to decide is not announced as done", async () => {
  const plans = [{ session: "s1", version: 1, summary: "Add the gate", steps: 3, created_at: 1 }];
  const messages = await shown([{ ...EMPTY, runs: [run("running")] }, { ...EMPTY, runs: [run("completed")], plans }]);
  assert.deepEqual(messages.map(([title]) => title), ["Waiting for you: Refund flow"]);
});

test("an older decision in the thread hides neither the end nor the failure of a later run", async () => {
  const plans = [{ session: "s1", version: 1, summary: "Add the gate", steps: 3, created_at: 1 }];
  const later = (Status: string) => ({ ...run(Status), CreatedAt: 100, UpdatedAt: 200 }) as Run;
  assert.deepEqual((await shown([{ ...EMPTY, runs: [later("running")], plans }, { ...EMPTY, runs: [later("completed")], plans }])).map(([title]) => title), ["Done: Refund flow"]);
  assert.deepEqual((await shown([{ ...EMPTY, runs: [later("running")], plans }, { ...EMPTY, runs: [later("failed")], plans }])).map(([title]) => title), ["Failed: Refund flow"]);
});

test("what the first full read brings is old, not news", async () => {
  const plans = [{ session: "s1", version: 1, summary: "Add the gate", steps: 3, created_at: 1 }];
  const messages = await shown([{ ...EMPTY, loaded: false }, { ...EMPTY, runs: [run("completed")], plans }, { ...EMPTY, runs: [run("completed")], plans }]);
  assert.deepEqual(messages, []);
});

test("what ended while the connection to the same server was lost is announced; another server starts anew", async () => {
  const away = { ...EMPTY, loaded: false };
  const before = { ...EMPTY, runs: [run("running")], server: "http://a" };
  const after = { ...EMPTY, runs: [run("completed")] };
  assert.deepEqual((await shown([before, { ...away, server: "http://a" }, { ...after, server: "http://a" }])).map(([title]) => title), ["Done: Refund flow"]);
  assert.deepEqual(await shown([before, { ...away, server: "http://b" }, { ...after, server: "http://b" }]), []);
});

test("a run whose result was not saved is not announced as failed", async () => {
  assert.deepEqual(await shown([{ ...EMPTY, runs: [run("running")] }, { ...EMPTY, runs: [run("interrupted_unknown")] }]),
    [["Outcome unknown: Refund flow", "The run stopped before its result was saved."]]);
});
