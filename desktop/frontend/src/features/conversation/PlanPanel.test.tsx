import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { JSDOM } from "jsdom";
import { createRoot } from "react-dom/client";
import { act } from "react";
import { PlanApprovalCard, PlanStepsCard } from "./PlanPanel";
import type { Plan, PlanDecision, PlanStep } from "./planEvents";

const basePlan: Plan = {
  session_id: "session-a",
  version: 2,
  summary: "Draft the change",
  steps: ["Read the README", "Draft the change", "Run the tests"],
  files: ["src/App.tsx"],
  verification: ["npx tsc --noEmit"],
  status: "awaiting_approval",
  comment: "",
  decision: "submit",
  decided_by: "",
  created_at: 1,
  updated_at: 2,
  decided_at: 0,
};

function setup() {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  return { dom, root };
}

function bodyText(dom: JSDOM) {
  return dom.window.document.body.textContent || "";
}

function buttonByText(dom: JSDOM, text: string) {
  return [...dom.window.document.querySelectorAll("button")].find((node) => node.textContent?.trim() === text) as HTMLButtonElement | undefined;
}

function click(dom: JSDOM, element: Element) {
  element.dispatchEvent(new dom.window.MouseEvent("click", { bubbles: true }));
}

function typeInto(dom: JSDOM, textarea: HTMLTextAreaElement, value: string) {
  const node = textarea as HTMLTextAreaElement & { attachEvent?: () => void; detachEvent?: () => void };
  node.attachEvent = () => {};
  node.detachEvent = () => {};
  textarea.focus();
  Object.getOwnPropertyDescriptor(dom.window.HTMLTextAreaElement.prototype, "value")?.set?.call(textarea, value);
  textarea.dispatchEvent(new dom.window.Event("input", { bubbles: true }));
  textarea.dispatchEvent(new dom.window.KeyboardEvent("keyup", { bubbles: true, key: value.at(-1) || "a" }));
}

test("plan steps show progress, hidden status text, and toggle from expanded to collapsed", async () => {
  const { dom, root } = setup();
  const steps: PlanStep[] = [
    { step: "Read the README", status: "completed" },
    { step: "Draft the change", status: "in_progress" },
    { step: "Run the tests", status: "pending" },
  ];
  await act(async () => root.render(<PlanStepsCard steps={steps} />));
  assert.match(bodyText(dom), /Checklist · 1 of 3 done/);
  assert.match(bodyText(dom), /Completed/);
  // DESIGN 7 words: the step in progress reads "Running", the next one "Waiting".
  assert.match(bodyText(dom), /Running/);
  assert.match(bodyText(dom), /Waiting/);
  assert.doesNotMatch(bodyText(dom), /In progress|Pending/);
  assert.ok(dom.window.document.querySelector(".plan-step-running"));
  const heading = dom.window.document.querySelector<HTMLButtonElement>(".plan-steps-heading")!;
  assert.equal(heading.getAttribute("aria-expanded"), "true");
  await act(async () => click(dom, heading));
  assert.equal(heading.getAttribute("aria-expanded"), "false");
  assert.equal(dom.window.document.querySelector(".plan-steps-list"), null);
  await act(async () => root.unmount());
  dom.window.close();
});

test("a step left in progress after the run ended reads as stopped or outcome unknown, in words", async () => {
  const { dom, root } = setup();
  const steps: PlanStep[] = [
    { step: "Read the README", status: "completed" },
    { step: "Draft the change", status: "in_progress" },
    { step: "Run the tests", status: "pending" },
  ];
  await act(async () => root.render(<PlanStepsCard steps={steps} runStatus="completed" />));
  assert.match(bodyText(dom), /Checklist · 1 of 3 done · run ended/);
  assert.equal(dom.window.document.querySelector(".plan-step-running"), null);
  const unknown = dom.window.document.querySelector(".plan-step-unknown");
  assert.ok(unknown);
  // The word is visible text, not only a screen-reader label.
  assert.equal(unknown.querySelector(".plan-step-word")?.textContent, "Outcome unknown");
  await act(async () => root.render(<PlanStepsCard steps={steps} runStatus="cancelled" />));
  assert.equal(dom.window.document.querySelector(".plan-step-stopped .plan-step-word")?.textContent, "Stopped");
  await act(async () => root.render(<PlanStepsCard steps={steps} runStatus="running" />));
  assert.ok(dom.window.document.querySelector(".plan-step-running"));
  assert.doesNotMatch(bodyText(dom), /run ended/);
  await act(async () => root.unmount());
  dom.window.close();
});

test("plan steps start folded to the summary line in a low window and open on request", async () => {
  const { dom, root } = setup();
  const steps: PlanStep[] = [
    { step: "Read the README", status: "completed" },
    { step: "Draft the change", status: "in_progress" },
  ];
  await act(async () => root.render(<PlanStepsCard steps={steps} folded />));
  const heading = dom.window.document.querySelector<HTMLButtonElement>(".plan-steps-heading")!;
  assert.equal(heading.getAttribute("aria-expanded"), "false");
  assert.match(bodyText(dom), /Checklist · 1 of 2 done/);
  await act(async () => click(dom, heading));
  assert.equal(heading.getAttribute("aria-expanded"), "true");
  assert.ok(dom.window.document.querySelector(".plan-steps-list"));
  await act(async () => root.unmount());
  dom.window.close();
});

test("plan steps start collapsed when every step is completed", async () => {
  const { dom, root } = setup();
  const steps: PlanStep[] = [
    { step: "Read the README", status: "completed" },
    { step: "Run the tests", status: "completed" },
  ];
  await act(async () => root.render(<PlanStepsCard steps={steps} />));
  assert.equal(dom.window.document.querySelector(".plan-steps-heading")!.getAttribute("aria-expanded"), "false");
  assert.match(bodyText(dom), /Checklist · 2 of 2 done/);
  await act(async () => root.unmount());
  dom.window.close();
});

test("plan steps are hidden when there are none", async () => {
  const { dom, root } = setup();
  await act(async () => root.render(<PlanStepsCard steps={[]} />));
  assert.equal(dom.window.document.querySelector('[aria-label="Checklist"]'), null);
  await act(async () => root.unmount());
  dom.window.close();
});

function approvalProps(decisions: Array<[PlanDecision, string]>) {
  return {
    plan: basePlan,
    busy: false,
    error: "",
    onDecide: async (decision: PlanDecision, comment: string) => { decisions.push([decision, comment]); },
    onSwitchToBuild: () => {},
    canSwitchToBuild: false,
    onAskForRevision: (_comment: string) => {},
  };
}

test("awaiting approval shows the plan details and approves exactly once", async () => {
  const { dom, root } = setup();
  const decisions: Array<[PlanDecision, string]> = [];
  await act(async () => root.render(<PlanApprovalCard {...approvalProps(decisions)} />));
  assert.match(bodyText(dom), /Plan v2/);
  assert.match(bodyText(dom), /Awaiting your approval/);
  assert.match(bodyText(dom), /Draft the change/);
  assert.match(bodyText(dom), /Steps/);
  assert.match(bodyText(dom), /Read the README/);
  assert.match(bodyText(dom), /src\/App\.tsx/);
  assert.match(bodyText(dom), /npx tsc --noEmit/);
  assert.equal(dom.window.document.querySelector('[aria-label="Plan approval"]')?.getAttribute("aria-label"), "Plan approval");
  const approve = buttonByText(dom, "Approve plan")!;
  await act(async () => { click(dom, approve); await Promise.resolve(); });
  assert.deepEqual(decisions, [["approve", ""]]);
  await act(async () => root.unmount());
  dom.window.close();
});

test("request changes reveals a labelled textarea and sends the comment", async () => {
  const { dom, root } = setup();
  const decisions: Array<[PlanDecision, string]> = [];
  await act(async () => root.render(<PlanApprovalCard {...approvalProps(decisions)} />));
  await act(async () => click(dom, buttonByText(dom, "Request changes")!));
  assert.match(bodyText(dom), /What should change\?/);
  const textarea = dom.window.document.querySelector<HTMLTextAreaElement>("#plan-change-comment")!;
  assert.ok(textarea);
  assert.equal(dom.window.document.querySelector('label[for="plan-change-comment"]')?.textContent, "What should change?");
  assert.equal(buttonByText(dom, "Send")!.disabled, true);
  await act(async () => { typeInto(dom, textarea, "Add tests"); await Promise.resolve(); });
  assert.equal(buttonByText(dom, "Send")!.disabled, false);
  await act(async () => { click(dom, buttonByText(dom, "Send")!); await Promise.resolve(); });
  assert.deepEqual(decisions, [["revise", "Add tests"]]);
  await act(async () => root.unmount());
  dom.window.close();
});

test("reject asks for inline confirmation before rejecting", async () => {
  const { dom, root } = setup();
  const decisions: Array<[PlanDecision, string]> = [];
  await act(async () => root.render(<PlanApprovalCard {...approvalProps(decisions)} />));
  await act(async () => click(dom, buttonByText(dom, "Reject")!));
  assert.match(bodyText(dom), /Reject this plan\? Build mode stays blocked until a new plan is approved\./);
  assert.ok(buttonByText(dom, "Keep plan"));
  await act(async () => { click(dom, buttonByText(dom, "Reject plan")!); await Promise.resolve(); });
  assert.deepEqual(decisions, [["reject", ""]]);
  await act(async () => root.unmount());
  dom.window.close();
});

test("approved plan offers Switch to Build only when allowed", async () => {
  const { dom, root } = setup();
  let switched = 0;
  const props = approvalProps([]);
  await act(async () => root.render(<PlanApprovalCard {...props} plan={{ ...basePlan, status: "approved" }} onSwitchToBuild={() => { switched += 1; }} canSwitchToBuild />));
  assert.match(bodyText(dom), /Approved\. Switch to Build to carry it out\./);
  await act(async () => click(dom, buttonByText(dom, "Switch to Build")!));
  assert.equal(switched, 1);
  await act(async () => root.render(<PlanApprovalCard {...props} plan={{ ...basePlan, status: "approved" }} canSwitchToBuild={false} />));
  assert.equal(buttonByText(dom, "Switch to Build"), undefined);
  await act(async () => root.unmount());
  dom.window.close();
});

test("draft and rejected plans show the request state and comment", async () => {
  const { dom, root } = setup();
  const props = approvalProps([]);
  const asked: string[] = [];
  await act(async () => root.render(<PlanApprovalCard {...props} plan={{ ...basePlan, status: "draft", comment: "Please add tests" }} onAskForRevision={(comment) => asked.push(comment)} />));
  assert.match(bodyText(dom), /Changes requested\. Send your request in Plan mode so the agent revises the plan\./);
  assert.match(bodyText(dom), /Please add tests/);
  await act(async () => click(dom, buttonByText(dom, "Put the request in the message box")!));
  assert.deepEqual(asked, ["Please add tests"]);
  await act(async () => root.render(<PlanApprovalCard {...props} plan={{ ...basePlan, status: "rejected", comment: "Not now" }} />));
  assert.match(bodyText(dom), /Rejected\. Build mode stays blocked until a new plan is approved\./);
  assert.match(bodyText(dom), /Not now/);
  await act(async () => root.unmount());
  dom.window.close();
});

test("plan approval hides without a plan and reports busy and error state", async () => {
  const { dom, root } = setup();
  const props = approvalProps([]);
  await act(async () => root.render(<PlanApprovalCard {...props} plan={undefined} />));
  assert.equal(dom.window.document.querySelector('[aria-label="Plan approval"]'), null);
  await act(async () => root.render(<PlanApprovalCard {...props} plan={{ ...basePlan, status: "superseded" }} />));
  assert.equal(dom.window.document.querySelector('[aria-label="Plan approval"]'), null);
  await act(async () => root.render(<PlanApprovalCard {...props} plan={basePlan} busy error="Decision failed" />));
  assert.equal(dom.window.document.querySelector('[role="alert"]')?.textContent, "Decision failed");
  assert.match(bodyText(dom), /Saving…/);
  assert.equal(buttonByText(dom, "Approve plan")!.disabled, true);
  await act(async () => root.unmount());
  dom.window.close();
});

test("long plan lists reveal every item on request", async () => {
  const { dom, root } = setup();
  const props = approvalProps([]);
  const steps = Array.from({ length: 8 }, (_, index) => `Step ${index + 1}`);
  await act(async () => root.render(<PlanApprovalCard {...props} plan={{ ...basePlan, steps }} />));
  assert.match(bodyText(dom), /Show all 8/);
  assert.doesNotMatch(bodyText(dom), /Step 8/);
  await act(async () => click(dom, buttonByText(dom, "Show all 8")!));
  assert.match(bodyText(dom), /Step 8/);
  await act(async () => root.unmount());
  dom.window.close();
});
