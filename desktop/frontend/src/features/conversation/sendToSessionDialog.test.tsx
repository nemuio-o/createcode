import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { SendToSessionDialog } from "./sendToSessionDialog.tsx";
import type { Session } from "../../api";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  localStorage: dom.window.localStorage,
  IS_REACT_ACT_ENVIRONMENT: true,
});
dom.window.HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
Object.defineProperties(dom.window.HTMLElement.prototype, {
  attachEvent: { configurable: true, value() {} },
  detachEvent: { configurable: true, value() {} },
});

function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return key ? (element as unknown as Record<string, Record<string, (event: never) => void>>)[key] : {};
}

const session = (id: string, title: string, cwd: string, extra: Partial<Session> = {}): Session => ({
  id, title, cwd, model: "", mode: "build", pinned: false, archived: false, updated_at: 0, ...extra,
});

test("send-to-session dialog is a native modal dialog opened with showModal", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(SendToSessionDialog, {
      text: "hello", fromTitle: "Source",
      sessions: [session("a", "Alpha", "C:/work"), session("b", "Beta", "C:/other")],
      currentID: "a", onPick() {}, onClose() {},
    })));
    const dialog = container.querySelector("dialog.send-session-dialog")!;
    assert.ok(dialog, "the dialog renders as a <dialog>");
    assert.equal(dialog.getAttribute("role"), null, "native dialog supplies its own role");
    assert.equal(dialog.hasAttribute("open"), true, "showModal opened the dialog");
    assert.equal(dialog.getAttribute("aria-labelledby"), "send-session-title");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("send-to-session keeps the combobox pattern, highlights the first target and Escape closes", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let closes = 0;
  const picked: string[] = [];
  try {
    await act(async () => root.render(createElement(SendToSessionDialog, {
      text: "hello", fromTitle: "Source",
      sessions: [session("a", "Alpha", "C:/work"), session("b", "Beta", "C:/other"), session("c", "Gamma", "C:/third")],
      currentID: "a", onPick: (target: Session) => picked.push(target.id), onClose: () => { closes++; },
    })));
    const dialog = container.querySelector("dialog")!;
    assert.match(container.textContent || "", /Nothing is sent/);
    const input = container.querySelector('[role="combobox"]')!;
    const options = [...container.querySelectorAll('[role="option"]')];
    assert.equal(options.length, 2, "the current session is excluded");
    assert.equal(options[0].getAttribute("aria-selected"), "true");
    assert.equal(input.getAttribute("aria-activedescendant"), options[0].id);

    await act(async () => {
      props(input).onKeyDown({ key: "Enter", nativeEvent: { isComposing: false, keyCode: 0 }, preventDefault() {} } as never);
    });
    assert.deepEqual(picked, ["b"], "Enter picks the highlighted target");
    assert.equal(closes, 1);

    await act(async () => {
      props(dialog).onCancel({ preventDefault() {} } as never);
    });
    assert.equal(closes, 2, "Escape (cancel) closes the dialog");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
