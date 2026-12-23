import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { renderToStaticMarkup } from "react-dom/server";
import type { Approval, Notice, PendingQuestion } from "../../../../api";
import type { Cells } from "../gridLayout";
import type { NextHomeActions, NextHomeData, WidgetView } from "../widgetTypes";
import { IMPLS, failureReason, openFailures, shortenPaths } from "./decisions";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, Node: dom.window.Node, MouseEvent: dom.window.MouseEvent, IS_REACT_ACT_ENVIRONMENT: true });

const t = (english: string) => english;
const now = Date.UTC(2026, 11, 15, 12);
const sec = (offset: number) => Math.floor((now + offset) / 1000);
const MIN = 60 * 1000;

const ledgerThread = "AcmeLedger の請求 API に、キャンセル理由の記録と Webhook 通知を追加し、既存テストをすべて通す";
const sessions = [
  { id: "s-ledger", title: ledgerThread, cwd: "C:\\work\\acme-ledger", updated_at: sec(-2 * MIN), archived: false },
  { id: "s-docs", title: "Rewrite the onboarding guide for the billing dashboard", cwd: "/home/dev/docs-site", updated_at: sec(-20 * MIN), archived: false },
  { id: "s-web", title: "", cwd: "/home/dev/docs-site", updated_at: sec(-30 * MIN), archived: false },
];
const projects = [
  { name: "AcmeLedger", path: "C:\\work\\acme-ledger" },
  { name: "Docs site", path: "/home/dev/docs-site" },
];
const approvals: Approval[] = [
  { id: "a1", run_id: "r1", session: "s-ledger", tool: "Bash", args: JSON.stringify({ command: "pnpm --filter api run test" }), status: "pending", requested_at: sec(-220 * 1000), expires_at: sec(80 * 1000) },
  { id: "a2", run_id: "r2", session: "s-docs", tool: "Edit", args: JSON.stringify({ file_path: "apps/api/migrations/0012_cancel_reason.sql" }), status: "pending", requested_at: sec(-40 * 1000) },
  { id: "a3", run_id: "r3", session: "s-docs", tool: "Bash", args: "{}", status: "approved", requested_at: sec(-50 * MIN) },
];
const questions: PendingQuestion[] = [
  { id: "q1", session: "s-web", run_id: "r4", questions: [{ header: "Webhook retries", question: "Should failed webhook deliveries be retried three times or five times?" }], created_at: sec(-75 * MIN), expires_at: sec(-75 * MIN + 2 * 60 * MIN) },
];
const notices: Notice[] = [
  { id: 11, session: "s-ledger", type: "run.failed", category: "run_failure", payload: "Command failed: C:\\work\\acme-ledger\\apps\\api\\src\\routes\\invoices.ts:42 type error\nstack...", created_at: now - 5 * MIN, read_at: 0, incident_id: "run:r9" },
  { id: 10, session: "s-ledger", type: "run.failed", category: "run_failure", payload: "older duplicate of the same incident", created_at: now - 9 * MIN, read_at: 0, incident_id: "run:r9" },
  { id: 12, session: "s-docs", type: "run.interrupted", category: "run_failure", payload: "The run stopped before its result was saved. Check the thread before sending similar work.", created_at: now - 60 * MIN, read_at: 0, incident_id: "run:r8" },
  { id: 13, session: "s-docs", type: "run.failed", category: "run_failure", payload: "resolved already", created_at: now - 2 * MIN, read_at: 0, incident_id: "run:r7", resolved_at: now - MIN },
  { id: 14, session: "s-docs", type: "run.completed", category: "run_completion", payload: "done", created_at: now - MIN, read_at: 0 },
];

function makeData(over: Partial<NextHomeData> = {}): NextHomeData {
  return {
    approvals, questions, runs: [], sessions, projects, notices, approvalsState: "ready", questionsState: "ready", noticesState: "ready",
    loading: false, runState: "ready", connected: true, now,
    git: {}, gitFor: () => ({ state: "not-git" }), github: { state: "none" }, githubFor: () => ({ state: "none" }), feeds: {}, project: "", changesProject: "", server: "http://127.0.0.1:8090",
    ...over,
  } as NextHomeData;
}

function makeActions(log: string[] = [], over: Partial<NextHomeActions> = {}): NextHomeActions {
  return { openSession: (id) => log.push(`open:${id}`), newSection: () => {}, refresh: () => log.push("refresh"), ...over };
}

function view(kind: "approvals" | "decision-wait" | "needs-check", cells: Cells, data = makeData(), actions = makeActions()): WidgetView {
  return IMPLS[kind]!.view({ cells, data, actions, t, language: "en" });
}
const html = (node: ReactNode) => renderToStaticMarkup(<>{node}</>);
const c = (w: number, h: number): Cells => ({ w, h });

// approvals

test("approvals 1x1 shows the count and opens the oldest waiting thread", () => {
  const log: string[] = [];
  const result = view("approvals", c(1, 1), makeData(), makeActions(log));
  assert.equal(result.state, "ready");
  assert.equal(result.answer, "3");
  assert.equal(result.tone, "needs");
  const markup = html(result.children);
  assert.match(markup, /waiting/);
  assert.match(markup, /aria-label="Open the oldest waiting thread: Untitled thread"/);
});

test("approvals 3x1 shows the kind, title and thread of the oldest item", () => {
  const markup = html(view("approvals", c(3, 1)).children);
  assert.match(markup, /Question: Webhook retries/);
  assert.match(markup, /Untitled thread · Docs site/);
  assert.doesNotMatch(markup, /Edit:/, "only one row at a single row height");
});

test("approvals 3x2 opens with the oldest one, what it wants to do and the way to it; the next one is named", () => {
  const card = view("approvals", c(3, 2));
  assert.equal(card.lead, "count");
  assert.equal(card.tint, "needs");
  const markup = html(card.children);
  assert.match(markup, /Docs site · Question/);
  assert.match(markup, /Should failed webhook deliveries be retried/);
  assert.match(markup, /class="primary"[^>]*>Review and decide</);
  assert.match(markup, /Next: [^<]* · 1 more</);
  const tall = html(view("approvals", c(3, 4)).children);
  const order = ["Review and decide", "Approval: Bash", "Approval: Edit"].map((text) => tall.lastIndexOf(text));
  assert.ok(order.every((index) => index >= 0) && order[0] < order[1] && order[1] < order[2], tall);
  assert.match(markup, /AcmeLedger · AcmeLedger|AcmeLedger の請求 API/);
  assert.doesNotMatch(markup, /acme-ledger|docs-site|C:\\\\/);
  assert.doesNotMatch(markup, /\d+:\d\d/, "no wait times in the approvals list");
  assert.doesNotMatch(markup.replace(/ title="[^"]*"/g, ""), /pnpm --filter/, "only the oldest one says what it wants to do");
});

test("approvals 6x4 says what the oldest one wants to do, in full words, and never decides inline", () => {
  const markup = html(view("approvals", c(6, 4)).children);
  const command = html(view("approvals", c(6, 4), makeData({ questions: [] })).children);
  assert.match(command, /<code[^>]*>[^<]*pnpm --filter api run test/);
  assert.match(markup, /Should failed webhook deliveries be retried/);
  assert.doesNotMatch(markup, /Allow|Deny/, "no inline approve or deny");
});

test("approvals empty, loading, failed, partial and unavailable states", () => {
  const empty = view("approvals", c(3, 2), makeData({ approvals: [], questions: [] }));
  assert.equal(empty.state, "empty");
  assert.equal(empty.answer, "0");
  assert.equal(view("approvals", c(3, 2), makeData({ approvalsState: "loading" })).state, "loading");
  const log: string[] = [];
  const failed = view("approvals", c(3, 2), makeData({ approvalsState: "failed", questionsState: "failed" }), makeActions(log));
  assert.equal(failed.state, "failed");
  assert.equal(failed.answer, undefined);
  failed.retry?.();
  assert.deepEqual(log, ["refresh"]);
  const partial = view("approvals", c(3, 2), makeData({ questionsState: "failed", questions: [] }));
  assert.equal(partial.state, "ready");
  assert.match(partial.partial ?? "", /Questions could not be read/);
  assert.equal(view("approvals", c(3, 2), makeData({ connected: false })).state, "unavailable");
});

// decision-wait

test("decision-wait 1x1 shows the longest wait as a clock", () => {
  const result = view("decision-wait", c(1, 1));
  assert.equal(result.answer, "1:15", "75 minutes is shown as h:mm");
  assert.match(html(result.children), /waited 1:15 of 2:00/);
});

test("decision-wait 2x1 shows the longest wait with its thread name", () => {
  const markup = html(view("decision-wait", c(2, 1)).children);
  assert.match(markup, /Untitled thread/);
  assert.match(markup, /1:15 \/ 2:00/);
});

test("decision-wait 2x2 draws a dial per decision, longest first, each against its own window", () => {
  const markup = html(view("decision-wait", c(2, 2)).children);
  assert.equal((markup.match(/class="nh-dial"/g) || []).length, 2);
  assert.match(markup, /aria-label="How long each decision has waited, against its time limit"/);
  assert.match(markup, /waited 1:15 of 2:00/);
  assert.ok(markup.indexOf("waited 1:15") < markup.indexOf("waited 3:40"));
  assert.match(markup, /stroke-dasharray="62\.5 100"/, "75 of 120 minutes");
  assert.match(markup, /stroke-dasharray="73\.3\d* 100"/, "220 of 300 seconds");
  assert.match(markup, /1 more/);
  assert.doesNotMatch(markup, /pnpm|Webhook retries/);
});

test("decision-wait 6x4 shows every decision, one with no known limit as unknown", () => {
  const markup = html(view("decision-wait", c(6, 4)).children);
  assert.match(markup, /Approval · AcmeLedger/);
  assert.match(markup, /Question · Docs site/);
  assert.match(markup, /No time limit known/);
  assert.match(markup, /data-unknown="true"/);
});

test("decision-wait empty and failed", () => {
  const empty = view("decision-wait", c(2, 2), makeData({ approvals: [], questions: [] }));
  assert.equal(empty.state, "empty");
  assert.equal(empty.answer, "—");
  assert.equal(view("decision-wait", c(2, 2), makeData({ approvalsState: "failed", questionsState: "failed" })).state, "failed");
});

// needs-check

test("open failures keep unresolved run failures, newest first, one per incident", () => {
  assert.deepEqual(openFailures(notices).map((notice) => notice.id), [11, 12]);
  assert.equal(shortenPaths("failed at C:\\work\\acme-ledger\\src\\a.ts and /home/dev/x/b.go, see https://example.com/a/b and src/c.ts"),
    "failed at a.ts and b.go, see https://example.com/a/b and src/c.ts");
  assert.equal(failureReason(notices[0], t), "Command failed: invoices.ts:42 type error");
  assert.equal(failureReason(notices[2], t), "The run stopped before its result was saved.");
});

test("needs-check 1x1 shows the count with a warning chip", () => {
  const result = view("needs-check", c(1, 1));
  assert.equal(result.answer, "2");
  assert.equal(result.tone, "warn");
  assert.match(html(result.children), /need checking/);
});

test("needs-check 3x2 shows what failed and why without resolve controls", () => {
  const rows = html(view("needs-check", c(3, 2), makeData(), makeActions([], { resolveNotice: async () => {} })).children);
  assert.match(rows, /Outcome unknown<\/strong><small>Rewrite the onboarding/);
  assert.match(rows, /Command failed: invoices\.ts:42 type error<\/strong><small>Failed · /);
  assert.doesNotMatch(rows, /Mark checked/);
});

test("needs-check 6x4 shows the reason line and resolves with a two-step control", async () => {
  const resolved: string[] = [];
  let fail = true;
  const actions = makeActions([], { resolveNotice: async (id) => { if (fail) { fail = false; throw new Error("503"); } resolved.push(id); } });
  const result = view("needs-check", c(6, 4), makeData(), actions);
  const markup = html(result.children);
  assert.match(markup, /Command failed: invoices\.ts:42 type error<\/strong><small>Failed · AcmeLedger/);
  assert.match(markup, /The run stopped before its result was saved\./);
  assert.doesNotMatch(markup, /acme-ledger\\|older duplicate|resolved already/);

  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  await act(async () => { root.render(<>{result.children}</>); });
  const mark = () => container.querySelector<HTMLButtonElement>(`button[aria-label^="Mark Rewrite"], button[aria-label^="Try again to mark Rewrite"]`)!;
  await act(async () => { mark().click(); });
  const confirm = container.querySelector<HTMLButtonElement>(`button[aria-label^="Confirm Rewrite"]`)!;
  assert.equal(confirm.textContent, "Confirm");
  assert.equal(document.activeElement, confirm, "focus moves to Confirm");
  assert.deepEqual(resolved, [], "nothing is resolved before Confirm");
  await act(async () => { confirm.click(); });
  assert.equal(mark().textContent, "Try again");
  assert.match(container.innerHTML, /role="alert">Could not mark Rewrite/);
  await act(async () => { mark().click(); });
  await act(async () => { container.querySelector<HTMLButtonElement>(`button[aria-label^="Confirm Rewrite"]`)!.click(); });
  assert.deepEqual(resolved, ["12"]);
  act(() => root.unmount()); container.remove();
});

test("needs-check empty, loading, failed and unavailable", () => {
  const empty = view("needs-check", c(3, 2), makeData({ notices: notices.slice(3) }));
  assert.equal(empty.state, "empty");
  assert.equal(empty.answer, "0");
  assert.equal(view("needs-check", c(3, 2), makeData({ noticesState: "loading" })).state, "loading");
  const log: string[] = [];
  const failed = view("needs-check", c(3, 2), makeData({ noticesState: "failed" }), makeActions(log));
  assert.equal(failed.state, "failed");
  failed.retry?.();
  assert.deepEqual(log, ["refresh"]);
  assert.equal(view("needs-check", c(3, 2), makeData({ connected: false })).state, "unavailable");
});
