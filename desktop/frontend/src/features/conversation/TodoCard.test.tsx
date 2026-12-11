import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { JSDOM } from "jsdom";
import { createRoot } from "react-dom/client";
import { act } from "react";
import type { RunDetail } from "../../api";
import { GoalSummary, goalForLatestRun, TodoCard } from "./TodoCard";

const runs = ["completed", "running", "pending", "failed"].map((Status, index) => ({ ID: String(index), SessionID: "s", Status, Prompt: `Task ${index}`, CWD: "/", Error: "", UpdatedAt: index }));
test("an older Run goal is not displayed when the newest Run has no Goal", () => {
  const sessionRuns = [
    { ...runs[0], UpdatedAt: 20, Goal: "" },
    { ...runs[1], UpdatedAt: 10, Goal: "Older objective" },
  ];
  assert.equal(goalForLatestRun(sessionRuns), undefined);
});

test("run history shows only active work collapsed and actual run states expanded", async () => {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  await act(async () => root.render(<TodoCard runs={runs} />));
  assert.match(dom.window.document.body.textContent || "", /Task 1/);
  assert.match(dom.window.document.body.textContent || "", /Task 2/);
  assert.doesNotMatch(dom.window.document.body.textContent || "", /Task 0|Task 3/);
  await act(async () => dom.window.document.querySelector("button")!.dispatchEvent(new dom.window.MouseEvent("click", { bubbles: true })));
  assert.match(dom.window.document.body.textContent || "", /Completed/);
  // DESIGN 7 words: pending reads "Waiting", running reads "Running".
  assert.match(dom.window.document.body.textContent || "", /Waiting/);
  assert.match(dom.window.document.body.textContent || "", /Running/);
  assert.doesNotMatch(dom.window.document.body.textContent || "", /Queued|In progress/);
  assert.match(dom.window.document.body.textContent || "", /Failed/);
  await act(async () => root.unmount()); dom.window.close();
});

test("Run details load on demand and show duration, pending count, and tool outcomes", async () => {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  const calls: string[] = [];
  const detail: RunDetail = {
    run: runs[0],
    intents: [{ id: "intent-1", run_id: runs[0].ID, session_id: "s", tool: "bash", outcome: "completed", started_at: 10, ended_at: 14 }],
    duration_ms: 86,
    pending: 0,
    tool_counts: { bash: 1 },
    children: [{ id: "child-1", agent_name: "reviewer", status: "completed", prompt: "Review the change", response: "Review result", created_at: 10, updated_at: 14 }],
  };
  await act(async () => root.render(<TodoCard runs={[runs[0]]} expanded onLoadRunDetail={async (id) => { calls.push(id); return detail; }} />));
  assert.deepEqual(calls, []);
  const toggle = dom.window.document.querySelector<HTMLButtonElement>(".todo-detail-toggle")!;
  assert.equal(toggle.textContent, "Details");
  await act(async () => { toggle.click(); await Promise.resolve(); });
  assert.deepEqual(calls, [runs[0].ID]);
  assert.match(dom.window.document.body.textContent || "", /86 ms/);
  assert.match(dom.window.document.body.textContent || "", /Tool operations1/);
  assert.match(dom.window.document.body.textContent || "", /bashcompleted/);
  assert.match(dom.window.document.body.textContent || "", /Pending0/);
  assert.match(dom.window.document.body.textContent || "", /reviewerCompleted/);
  assert.match(dom.window.document.body.textContent || "", /Review the change/);
  assert.match(dom.window.document.body.textContent || "", /Review result/);
  await act(async () => root.unmount()); dom.window.close();
});

test("Run detail failures remain visible and can be retried", async () => {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  let attempts = 0;
  const detail: RunDetail = { run: runs[0], intents: null, duration_ms: 10, pending: 0, tool_counts: {} };
  await act(async () => root.render(<TodoCard runs={[runs[0]]} expanded onLoadRunDetail={async () => {
    attempts++;
    if (attempts === 1) throw new Error("run detail unavailable");
    return detail;
  }} />));
  await act(async () => { dom.window.document.querySelector<HTMLButtonElement>(".todo-detail-toggle")!.click(); await Promise.resolve(); });
  assert.match(dom.window.document.querySelector('[role="alert"]')?.textContent || "", /run detail unavailable/);
  await act(async () => { dom.window.document.querySelector<HTMLButtonElement>(".todo-detail-retry")!.click(); await Promise.resolve(); });
  assert.equal(attempts, 2);
  assert.match(dom.window.document.body.textContent || "", /No tool operations were recorded/);
  await act(async () => root.unmount()); dom.window.close();
});

test("empty run history is not rendered as an empty To-do card", async () => {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  await act(async () => root.render(<TodoCard runs={[]} />));
  assert.equal(dom.window.document.querySelector('[aria-label="Run history"]'), null);
  await act(async () => root.unmount()); dom.window.close();
});

test("Goal is rendered only when real goal data exists", async () => {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  await act(async () => root.render(<><GoalSummary/><GoalSummary goal="  "/></>));
  assert.equal(dom.window.document.querySelector('[aria-label="Goal"]'), null);
  await act(async () => root.render(<GoalSummary goal="Ship tested changes"/>));
  const goal = dom.window.document.querySelector('[aria-label="Goal"]');
  assert.equal(goal?.textContent, "GoalShip tested changes");
  assert.equal(goal?.className, "goal-summary", "the goal is its own one-line row, not a shrinking run card");
  assert.equal(goal?.querySelector("p")?.getAttribute("title"), "Ship tested changes");
  await act(async () => root.unmount()); dom.window.close();
});

test("while a decision waits, run history is one summary row that carries the goal", async () => {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  await act(async () => root.render(<TodoCard runs={runs} compact goal="probe goal" />));
  const card = dom.window.document.querySelector('[aria-label="Run history"]')!;
  assert.ok(card.classList.contains("is-compact"));
  assert.equal(card.querySelectorAll(".todo-item").length, 0, "no run rows while folded");
  assert.equal(card.querySelector(".todo-empty"), null);
  assert.equal(card.querySelector(".todo-goal")?.textContent, "Goal: probe goal");
  const heading = card.querySelector<HTMLButtonElement>(".todo-heading")!;
  assert.equal(heading.getAttribute("aria-expanded"), "false");
  await act(async () => heading.click());
  assert.equal(card.querySelectorAll(".todo-item").length, runs.length, "opening it shows every run");
  await act(async () => root.unmount()); dom.window.close();
});
