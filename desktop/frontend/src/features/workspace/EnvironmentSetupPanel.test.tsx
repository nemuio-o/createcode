import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import EnvironmentSetupPanel from "./EnvironmentSetupPanel.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

test("setup detection is read-only and stages a command without sending it", async () => {
  const originalFetch = globalThis.fetch;
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let requestPath = "";
  let shellInput = "";
  const staged: string[] = [];
  const renderPanel = () => createElement(EnvironmentSetupPanel, { cwd: "C:\\work\\demo", sessionID: "ses_setup", canUseCommand: true, shellInput, onUseCommand: (command) => { staged.push(command); shellInput = command; } });
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    requestPath = request.path;
    assert.equal(request.method, "GET");
    assert.equal(request.body, undefined);
    return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [{ name: "install node dependencies", command: "pnpm install" }] }), headers: {} }), { status: 200 });
  };
  try {
    await act(async () => {
      root.render(renderPanel());
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const parsed = new URL(requestPath, "http://localhost");
    assert.equal(parsed.pathname, "/api/v1/setup");
    assert.equal(parsed.searchParams.get("cwd"), "C:\\work\\demo");
    assert.equal(parsed.searchParams.get("sessionID"), "ses_setup");
    const button = [...container.querySelectorAll("button")].find((item) => item.textContent === "Use in shell");
    assert.ok(button);
    await act(async () => button.click());
    assert.deepEqual(staged, ["pnpm install"]);
    await act(async () => root.render(renderPanel()));
    assert.match(container.textContent || "", /has not been run/i);
    shellInput = "echo keep-this-draft";
    await act(async () => root.render(renderPanel()));
    assert.doesNotMatch(container.textContent || "", /Command placed in the shell input/i);
    assert.match(container.textContent || "", /Clear the shell input/i);
    shellInput = "";
    await act(async () => root.render(renderPanel()));
    assert.doesNotMatch(container.textContent || "", /Command placed in the shell input/i);
    assert.match(container.textContent || "", /Commands are suggestions only/i);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("setup detection does not query the server without a session workspace", async () => {
  const originalFetch = globalThis.fetch;
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let calls = 0;
  globalThis.fetch = async () => { calls++; throw new Error("unexpected request"); };
  try {
    await act(async () => root.render(createElement(EnvironmentSetupPanel, { cwd: "", sessionID: "", canUseCommand: false, shellInput: "", onUseCommand() {} })));
    assert.equal(calls, 0);
    assert.match(container.textContent || "", /after this section has a workspace/i);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("a suggested command cannot replace text already in the shell input", async () => {
  const originalFetch = globalThis.fetch;
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const staged: string[] = [];
  globalThis.fetch = async () => new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [{ name: "install node dependencies", command: "pnpm install" }] }), headers: {} }), { status: 200 });
  try {
    await act(async () => {
      root.render(createElement(EnvironmentSetupPanel, { cwd: "C:\\work\\demo", sessionID: "ses_setup", canUseCommand: true, shellInput: "draft command", onUseCommand: (command) => staged.push(command) }));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const button = [...container.querySelectorAll("button")].find((item) => item.textContent === "Use in shell");
    assert.ok(button?.disabled);
    assert.match(container.textContent || "", /Clear the shell input/i);
    await act(async () => button.click());
    assert.deepEqual(staged, []);
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});
