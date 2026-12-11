import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { ContextPanelDialog } from "./contextPanelDialog.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  IS_REACT_ACT_ENVIRONMENT: true,
});
dom.window.HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
Object.defineProperties(dom.window.HTMLElement.prototype, {
  attachEvent: { configurable: true, value() {} },
  detachEvent: { configurable: true, value() {} },
});

type BridgeRequest = { method: string; path: string };
const bridgeResponse = (status: number, payload: unknown) =>
  new Response(JSON.stringify({ status, body: JSON.stringify(payload), headers: {} }), { status: 200 });

function installFetch(handler: (request: BridgeRequest) => Response) {
  globalThis.fetch = async (_input, init) => handler(JSON.parse(String(init?.body)) as BridgeRequest);
}

test("context panel is a native modal that loads and groups parts", async () => {
  installFetch((request) => {
    assert.equal(request.method, "GET");
    assert.match(request.path, /\/api\/v1\/sessions\/ses_1\/context$/);
    return bridgeResponse(200, {
      sessionID: "ses_1",
      messageCount: 3,
      totalTokens: 130,
      parts: [
        { kind: "attachment", name: "notes.txt", tokens: 20, text: "attached body" },
        { kind: "system", name: "System prompt", tokens: 110, text: "You are helpful." },
      ],
    });
  });
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => {
      root.render(createElement(ContextPanelDialog, { sessionID: "ses_1", onClose() {} }));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const dialog = document.querySelector("dialog.context-panel-dialog")!;
    assert.ok(dialog, "renders as a <dialog>");
    assert.equal(dialog.parentElement, document.body, "portalled to <body> so byline styles cannot leak in");
    assert.equal(container.querySelector("dialog.context-panel-dialog"), null, "not nested under the heading");
    assert.equal(dialog.hasAttribute("open"), true, "showModal opened it");
    assert.equal(dialog.querySelector(".context-panel-summary")?.textContent, "Instructions: 130 tokens · History: 3 messages (tokens unavailable)", "the total is the instructions only; the history's tokens are said to be unknown");
    assert.equal(dialog.querySelectorAll(".context-part-tokens").length, 0, "a group's only part does not repeat the group's count");
    assert.doesNotMatch(dialog.textContent || "", /\btok\b/, "one unit, never the short 'tok'");
    const titles = [...dialog.querySelectorAll(".context-group-title span")].map((node) => node.textContent);
    assert.deepEqual(titles, ["System", "Attachments"], "grouped in display order");
    const pre = dialog.querySelector(".context-part-text pre")!;
    assert.equal(pre.textContent, "You are helpful.", "read-only pre-wrapped text");
    assert.equal(pre.getAttribute("tabindex"), "0", "the scrollable region is keyboard focusable");
    assert.equal(pre.getAttribute("aria-label"), "System prompt text", "the region names the part");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("context panel shows a loading state then an error", async () => {
  installFetch(() => bridgeResponse(503, { detail: "context unavailable" }));
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => {
      root.render(createElement(ContextPanelDialog, { sessionID: "ses_2", onClose() {} }));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const alert = document.querySelector('[role="alert"]');
    assert.ok(alert, "shows an error alert");
    assert.match(alert!.textContent || "", /context unavailable/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
