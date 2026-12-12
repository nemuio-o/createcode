import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { SandboxFallbackNotice, sandboxFallback, sandboxOffReason, sandboxStatus } from "./SandboxNotice.tsx";
import { approvalReasonText } from "./ApprovalDock.tsx";
import { contractScopeText } from "./PlanPanel.tsx";
import type { Plan } from "./planEvents.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
const t = (english: string) => english;

test("sandbox status parsing never turns a malformed answer into 'on'", () => {
  assert.equal(sandboxStatus(null), null);
  assert.equal(sandboxStatus({ mode: "sandbox" }), null);
  assert.equal(sandboxStatus({ mode: "sandbox", shellSandboxed: "yes" }), null);
  const parsed = sandboxStatus({ mode: "sandbox", shellSandboxed: true, platform: "windows", trusted: true, protectedPaths: [".git", 3] });
  assert.ok(parsed);
  assert.equal(parsed.shellSandboxed, true);
  assert.deepEqual(parsed.protectedPaths, [".git"]);
  assert.equal(parsed.reason, "");
});

test("the fallback notice shows only in sandbox mode when commands cannot be sandboxed", () => {
  const base = { platform: "linux", trusted: true, autoAllowDomains: 0, protectedPaths: [] };
  assert.equal(sandboxFallback(null), false);
  assert.equal(sandboxFallback({ ...base, mode: "sandbox", shellSandboxed: true, reason: "" }), false);
  assert.equal(sandboxFallback({ ...base, mode: "ask", shellSandboxed: false, reason: "mode" }), false);
  assert.equal(sandboxFallback({ ...base, mode: "sandbox", shellSandboxed: false, reason: "unsupported_os" }), true);
});

test("the fallback notice names the reason and that commands ask first", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let reviewed = 0;
  const status = { mode: "sandbox", shellSandboxed: false, platform: "linux", reason: "unsupported_os", trusted: true, autoAllowDomains: 0, protectedPaths: [] };
  act(() => root.render(createElement(SandboxFallbackNotice, { status, onReview: () => { reviewed++; } })));
  assert.match(container.textContent || "", /not available on this system/);
  assert.match(container.textContent || "", /Commands ask before they run/);
  assert.equal(container.querySelector('[role="status"]') !== null, true);
  const review = [...container.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Review sandbox");
  assert.ok(review);
  act(() => review.click());
  assert.equal(reviewed, 1);
  act(() => root.unmount()); container.remove();
  assert.match(sandboxOffReason({ ...status, reason: "disabled" }, t), /CREATECODE_SANDBOX/);
  assert.match(sandboxOffReason({ ...status, reason: "config_error" }, t), /sandbox\.json/);
});

test("every sandbox risk code has its own approval reason", () => {
  const codes = ["risk_network", "risk_destructive", "risk_outside_workspace", "risk_protected_path", "risk_outside_plan", "risk_unsandboxed", "risk_untrusted_workspace"];
  const fallback = approvalReasonText("something_new", t);
  const texts = codes.map((code) => approvalReasonText(code, t));
  for (const text of texts) assert.notEqual(text, fallback);
  assert.equal(new Set(texts).size, codes.length);
  assert.match(approvalReasonText("risk_outside_plan", t), /approved plan/);
  assert.match(approvalReasonText("policy_explicit_ask", t), /project policy/);
});

test("a contract plan says what its file list limits", () => {
  const plan = (status: Plan["status"], files: string[]): Plan => ({ version: 1, status, summary: "s", steps: ["a"], files, verification: [], comment: "" } as unknown as Plan);
  assert.match(contractScopeText(plan("awaiting_approval", ["src/"]), t), /Once approved, edits outside its files stop/);
  assert.match(contractScopeText(plan("approved", ["src/"]), t), /^Contract plan\. Edits outside its files stop/);
  assert.match(contractScopeText(plan("approved", []), t), /does not limit edits/);
});
