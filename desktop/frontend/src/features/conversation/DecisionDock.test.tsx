import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { DecisionDock } from "./DecisionDock.tsx";
import type { Plan } from "./planEvents.ts";
import type { Approval } from "../../api.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

const plan: Plan = {
  session_id: "s1",
  version: 2,
  summary: "Draft the change",
  steps: ["Read the README"],
  files: ["src/App.tsx"],
  verification: ["npx tsc --noEmit"],
  status: "awaiting_approval",
  comment: "",
  decision: "submit",
  decided_by: "",
  created_at: 2,
  updated_at: 2,
  decided_at: 0,
};

const approval = (id: string, tool = "bash"): Approval => ({
  id, run_id: `run-${id}`, session: "s1", tool, args: "echo safe", status: "pending", reason_code: "policy_explicit_ask",
});

function props(overrides: Partial<Parameters<typeof DecisionDock>[0]> = {}) {
  return {
    plan: undefined as Plan | undefined,
    planBusy: false,
    planError: "",
    onPlanDecide: async () => {},
    onSwitchToBuild: () => {},
    canSwitchToBuild: false,
    onAskForRevision: () => {},
    approvals: [] as Approval[],
    onApprovalDecide: async () => {},
    onApprovalVerify: async () => {},
    approvalBusyID: "",
    approvalUncertainID: "",
    ...overrides,
  };
}

function mount() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return {
    container,
    root,
    render: (next: Parameters<typeof DecisionDock>[0]) => act(() => root.render(createElement(DecisionDock, next))),
    button: (label: string) => [...container.querySelectorAll<HTMLButtonElement>("button")].find((node) => node.getAttribute("aria-label") === label),
    buttonText: (label: string) => [...container.querySelectorAll<HTMLButtonElement>("button")].find((node) => node.textContent?.trim() === label),
    head: () => container.querySelector(".decision-dock-head")?.textContent || "",
    close: () => { act(() => root.unmount()); container.remove(); },
  };
}

test("renders nothing with no plan and no approvals", () => {
  const view = mount();
  try {
    view.render(props());
    assert.equal(view.container.querySelector(".decision-dock"), null);
    assert.equal(view.container.textContent, "");
  } finally { view.close(); }
});

test("renders the outcome card for an approved plan with no approvals", () => {
  const view = mount();
  try {
    view.render(props({ plan: { ...plan, status: "approved" } }));
    assert.equal(view.container.querySelector(".decision-dock"), null);
    assert.ok(view.container.querySelector(".plan-approval-card"));
    assert.match(view.container.textContent || "", /Approved\./);
  } finally { view.close(); }
});

test("shows one heading and no counter for a single approval", () => {
  const view = mount();
  try {
    view.render(props({ approvals: [approval("ap1")] }));
    assert.ok(view.container.querySelector(".decision-dock"));
    assert.match(view.head(), /Command approval · bash/);
    assert.doesNotMatch(view.container.textContent || "", /1 of 1/);
    assert.equal(view.button("Previous decision"), undefined);
    assert.equal(view.button("Next decision"), undefined);
  } finally { view.close(); }
});

test("shows plan first then approval with 1 of 2 navigation", () => {
  const view = mount();
  try {
    view.render(props({ plan, approvals: [approval("ap1")], now: () => 5000 }));
    assert.match(view.head(), /Plan approval · Plan v2 · just now/);
    assert.match(view.container.textContent || "", /1 of 2/);
    assert.equal(view.button("Previous decision")?.disabled, true);
    assert.equal(view.button("Next decision")?.disabled, false);
    assert.ok(view.container.querySelector(".plan-approval-card.is-embedded"));
    assert.equal(view.container.querySelector(".plan-card-heading"), null);
    assert.match(view.container.querySelector(".plan-visually-hidden")?.textContent || "", /Plan v2 · Awaiting your approval/);
    act(() => view.button("Next decision")!.click());
    assert.match(view.head(), /Command approval · bash/);
    assert.match(view.container.textContent || "", /2 of 2/);
    assert.equal(view.button("Next decision")?.disabled, true);
    assert.equal(view.button("Previous decision")?.disabled, false);
    assert.ok(view.container.querySelector(".approval-dock.is-embedded"));
  } finally { view.close(); }
});

test("clamps the index when the shown approval disappears", () => {
  const view = mount();
  try {
    const approvals = [approval("ap1", "grep"), approval("ap2", "sed"), approval("ap3", "curl")];
    view.render(props({ approvals }));
    act(() => view.button("Next decision")!.click());
    act(() => view.button("Next decision")!.click());
    assert.match(view.head(), /Tool approval · curl/);
    view.render(props({ approvals: [approval("ap1", "grep"), approval("ap2", "sed")] }));
    assert.match(view.head(), /Tool approval · sed/);
    assert.match(view.container.textContent || "", /2 of 2/);
  } finally { view.close(); }
});

test("approving in the embedded plan card calls onPlanDecide", async () => {
  const view = mount();
  const calls: Array<[string, string]> = [];
  try {
    view.render(props({ plan, approvals: [approval("ap1")], onPlanDecide: async (decision, comment) => { calls.push([decision, comment]); } }));
    const approve = view.buttonText("Approve plan");
    assert.ok(approve);
    await act(async () => { approve.click(); await Promise.resolve(); });
    assert.deepEqual(calls, [["approve", ""]]);
  } finally { view.close(); }
});

test("allowing in the embedded approval calls onApprovalDecide", async () => {
  const view = mount();
  const calls: Array<[string, string]> = [];
  try {
    view.render(props({ approvals: [approval("ap1")], onApprovalDecide: async (id, action) => { calls.push([id, action]); } }));
    const allow = view.buttonText("Allow once");
    assert.ok(allow);
    await act(async () => { allow.click(); await Promise.resolve(); });
    assert.deepEqual(calls, [["ap1", "allow"]]);
  } finally { view.close(); }
});

test("keeps a decided plan's outcome visible while a command approval waits", () => {
  const view = mount();
  try {
    view.render(props({ plan: { ...plan, status: "approved" }, approvals: [approval("ap1")] }));
    assert.ok(view.container.querySelector(".decision-dock"));
    assert.match(view.head(), /Command approval · bash/);
    const outcome = view.container.querySelector(".plan-approval-card:not(.is-embedded)");
    assert.ok(outcome, "the approved plan card stays outside the dock");
    assert.equal(outcome?.closest(".decision-dock"), null);
    assert.match(outcome?.textContent || "", /Approved\./);
  } finally { view.close(); }
});

test("offers Expand only when the plan does not fit, and toggles the box", () => {
  const proto = dom.window.HTMLElement.prototype;
  const original = Object.getOwnPropertyDescriptor(proto, "scrollHeight");
  const view = mount();
  try {
    view.render(props({ plan }));
    assert.equal(view.button("Expand the decision box"), undefined);

    Object.defineProperty(proto, "scrollHeight", { configurable: true, get() { return (this as HTMLElement).classList.contains("plan-body") ? 400 : 0; } });
    view.render(props({ plan, planError: "" , planBusy: false }));
    const expand = view.button("Expand the decision box");
    assert.ok(expand);
    assert.equal(expand.getAttribute("aria-pressed"), "false");
    act(() => expand.click());
    assert.ok(view.container.querySelector(".decision-dock.is-expanded"));
    const shrink = view.button("Shrink the decision box");
    assert.equal(shrink?.getAttribute("aria-pressed"), "true");
    act(() => shrink!.click());
    assert.equal(view.container.querySelector(".decision-dock.is-expanded"), null);
  } finally {
    if (original) Object.defineProperty(proto, "scrollHeight", original);
    else delete (proto as { scrollHeight?: number }).scrollHeight;
    act(() => view.root.unmount());
    view.container.remove();
  }
});

test("a question set names its count once in the heading", () => {
  const view = mount();
  try {
    const question = { id: "q1", session: "s1", created_at: Date.now(), questions: [{ question: "Which file?" }, { question: "Which test?" }] };
    view.render(props({ questions: [question], onQuestionAnswer: async () => {} } as Partial<Parameters<typeof DecisionDock>[0]>));
    assert.match(view.head(), /^Questions ?· 0 of 2 answered/);
    assert.doesNotMatch(view.head(), /2 questions/);
  } finally { view.close(); }
});

test("a tool approval names its target, keeps the run ID for the expanded box and offers Stop and revise", () => {
  const view = mount();
  const revised: string[] = [];
  try {
    view.render(props({ approvals: [{ ...approval("ap1", "glob"), args: '{"pattern":"*"}', reason_code: "repeated_tool_call" }], onApprovalRevise: (item) => revised.push(item.id) }));
    assert.match(view.head(), /Tool approval · glob/);
    assert.equal(view.container.querySelector(".approval-dock-target code")?.textContent, "pattern *");
    assert.equal(view.container.querySelector(".approval-dock-run"), null, "the run ID waits for the expanded box");
    assert.match(view.container.textContent || "", /stop the run and revise/i);
    act(() => view.buttonText("Stop and revise")!.click());
    assert.deepEqual(revised, ["ap1"]);
  } finally { view.close(); }
});
