import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { ApprovalDock } from "./ApprovalDock.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
const approval = { id: "ap1", run_id: "run1", session: "s1", tool: "bash", args: "echo safe", status: "pending", reason_code: "policy_explicit_ask" };

test("approval actions disable duplicate dispatch and unknown results require verification", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let resolve = () => {};
  let actions = 0;
  const pending = new Promise<void>((done) => { resolve = done; });
  const onDecide = async () => { actions++; await pending; };
  const props = { approvals: [approval], onDecide, onVerify: async () => {}, busyID: "", uncertainID: "" };
  act(() => root.render(createElement(ApprovalDock, props)));
  const allow = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Allow once"));
  const allowSession = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Allow for this session"));
  const allowAlways = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Always allow this tool"));
  assert.ok(allow);
  assert.ok(allowSession);
  assert.ok(allowAlways);
  assert.match(container.textContent || "", /project policy asks you to confirm/i);
  assert.match(container.textContent || "", /every future call of this tool in this project/i);
  act(() => { allow.click(); allow.click(); });
  assert.equal(actions, 1);
  await act(async () => { resolve(); await pending; });
  act(() => root.render(createElement(ApprovalDock, { ...props, uncertainID: "ap1" })));
  assert.match(container.textContent || "", /Verify status/);
  act(() => root.unmount()); container.remove();
});

test("allow-for-this-session calls onDecide with allow-session and stays disabled while busy", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const calls: Array<[string, string]> = [];
  const onDecide = async (id: string, action: string) => { calls.push([id, action]); };
  const props = { approvals: [approval], onDecide, onVerify: async () => {}, busyID: "", uncertainID: "" };
  try {
    act(() => root.render(createElement(ApprovalDock, props)));
    const allowSession = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Allow for this session"));
    assert.ok(allowSession);
    assert.match(allowSession.getAttribute("title") || "", /until CreateCode restarts/i);
    const note = document.getElementById(allowSession.getAttribute("aria-describedby") || "");
    assert.match(note?.textContent || "", /not saved/i, "the button is described by the not-saved note");
    await act(async () => { allowSession.click(); });
    assert.deepEqual(calls, [["ap1", "allow-session"]]);
    act(() => root.render(createElement(ApprovalDock, { ...props, busyID: "ap1" })));
    const busySession = [...container.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.includes("Allow for this session"));
    assert.ok(busySession?.disabled);
  } finally { act(() => root.unmount()); container.remove(); }
});

test("Japanese approval actions clearly distinguish allow and deny", async () => {
  const { setLanguage } = await import("../../i18n.ts");
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => { setLanguage("ja"); root.render(createElement(ApprovalDock, { approvals: [approval], onDecide: async () => {}, onVerify: async () => {}, busyID: "", uncertainID: "" })); });
    assert.match(container.textContent || "", /今回のみ許可/);
    assert.match(container.textContent || "", /このセッションの間は許可/);
    assert.match(container.textContent || "", /このプロジェクトでこのツールを常に許可/);
    assert.match(container.textContent || "", /拒否/);
    assert.match(container.textContent || "", /プロジェクトのポリシーにより/);
    assert.match(container.textContent || "", /今後のこのツール呼び出しすべてに適用/);
    assert.doesNotMatch(container.textContent || "", /Allow once/);
  } finally { act(() => { root.unmount(); setLanguage("en"); }); container.remove(); }
});

test("formats JSON arguments for review and leaves non-JSON arguments intact", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const props = { approvals: [{ ...approval, args: '{"command":"git status","options":{"cwd":"C:/work","env":{"SAFE":"<value>"}}}' }], onDecide: async () => {}, onVerify: async () => {}, busyID: "", uncertainID: "" };
  try {
    act(() => root.render(createElement(ApprovalDock, props)));
    const args = container.querySelector("pre[aria-label='Requested arguments']");
    assert.ok(args);
    assert.equal(args.textContent, JSON.stringify(JSON.parse(props.approvals[0].args), null, 2));
    assert.equal(args.getAttribute("tabindex"), "0");
    assert.match(args.textContent || "", /<value>/);
    act(() => root.render(createElement(ApprovalDock, { ...props, approvals: [{ ...approval, args: "legacy plain argument" }] })));
    assert.equal(container.querySelector("pre")?.textContent, "legacy plain argument");
  } finally { act(() => root.unmount()); container.remove(); }
});

test("expands when an approval arrives after the dock first rendered empty", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const props = { approvals: [] as (typeof approval)[], onDecide: async () => {}, onVerify: async () => {}, busyID: "", uncertainID: "" };
  try {
    act(() => root.render(createElement(ApprovalDock, props)));
    assert.equal(container.querySelector(".approval-dock"), null);
    act(() => root.render(createElement(ApprovalDock, { ...props, approvals: [approval] })));
    assert.equal(container.querySelector(".approval-dock-toggle")?.getAttribute("aria-expanded"), "true");
    assert.match(container.textContent || "", /Allow once/);
  } finally {
    act(() => root.unmount());
    container.remove();
  }
});

test("restricted folder: no standing rule is offered, and the note says why", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const props = { approvals: [approval], onDecide: async () => {}, onVerify: async () => {}, busyID: "", uncertainID: "", restricted: true };
  act(() => root.render(createElement(ApprovalDock, props)));
  assert.match(container.textContent || "", /not trusted, so a tool cannot be always allowed here/i);
  assert.doesNotMatch(container.textContent || "", /every future call of this tool in this project/i);
  assert.equal([...container.querySelectorAll("button")].some((button) => button.textContent?.includes("Always allow")), false);
  assert.ok([...container.querySelectorAll("button")].some((button) => button.textContent?.includes("Allow for this session")));
  act(() => root.unmount()); container.remove();
});

test("a destructive call needs a second, explicit confirmation before it is allowed", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const calls: Array<[string, string]> = [];
  const destructive = { ...approval, reason_code: "risk_destructive", args: '{"command":"rm -rf build"}' };
  const props = { approvals: [destructive], onDecide: async (id: string, action: string) => { calls.push([id, action]); }, onVerify: async () => {}, busyID: "", uncertainID: "" };
  const button = (text: string) => [...container.querySelectorAll<HTMLButtonElement>("button")].find((item) => item.textContent?.includes(text));
  try {
    act(() => root.render(createElement(ApprovalDock, props)));
    act(() => button("Allow once")!.click());
    assert.deepEqual(calls, [], "the first press only asks");
    assert.match(container.textContent || "", /cannot be rewound/);
    const confirm = button("Allow once, cannot be rewound");
    assert.ok(confirm);
    assert.equal(document.activeElement, confirm, "focus moves to the confirmation");
    assert.ok(confirm.classList.contains("danger"));
    act(() => button("Back")!.click());
    assert.ok(button("Allow once"), "Back returns to the normal choices");
    assert.deepEqual(calls, []);
    act(() => button("Always allow this tool")!.click());
    await act(async () => { button("Always allow, cannot be rewound")!.click(); });
    assert.deepEqual(calls, [["ap1", "allow-always"]]);
    act(() => button("Deny")!.click());
    assert.deepEqual(calls.at(-1), ["ap1", "deny"], "Deny never needs a second step");
  } finally { act(() => root.unmount()); container.remove(); }
});

test("phone order puts Deny and Allow once last, in thumb reach", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(ApprovalDock, { approvals: [approval], onDecide: async () => {}, onVerify: async () => {}, onRevise: () => {}, busyID: "", uncertainID: "" })));
    const labels = [...container.querySelectorAll(".approval-dock-actions > button")].map((item) => item.textContent?.trim());
    assert.deepEqual(labels, ["Stop and revise", "Allow for this session", "Deny", "Allow once"]);
  } finally { act(() => root.unmount()); container.remove(); }
});