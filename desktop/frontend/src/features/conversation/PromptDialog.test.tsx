import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { PromptDialog } from "./PromptDialog.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
let shown = 0;
dom.window.HTMLDialogElement.prototype.showModal = function () { shown++; this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); this.dispatchEvent(new dom.window.Event("close")); };

async function mounted(locked: boolean, run: (dialog: HTMLDialogElement, closed: () => number) => Promise<void>) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let count = 0;
  shown = 0;
  try {
    await act(async () => root.render(createElement(PromptDialog, { className: "box", labelledBy: "title", locked, onClose: () => { count++; }, children: createElement("h2", { id: "title" }, "Schedules") })));
    await run(container.querySelector("dialog")!, () => count);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
}

const mouse = (type: string) => new dom.window.MouseEvent(type, { bubbles: true });
const cancel = () => new dom.window.Event("cancel", { cancelable: true });

test("the dialog is a native modal with a name, and Escape or a press outside closes it", () => mounted(false, async (dialog, closed) => {
  assert.equal(shown, 1);
  assert.equal(dialog.getAttribute("aria-labelledby"), "title");
  await act(async () => { dialog.dispatchEvent(cancel()); });
  assert.equal(closed(), 1);
  const box = dialog.querySelector(".box")!;
  await act(async () => { box.dispatchEvent(mouse("mousedown")); box.dispatchEvent(mouse("click")); });
  assert.equal(closed(), 1, "a press inside leaves it open");
  // Selecting text and letting go outside: the browser sends the click to what holds both ends, the dialog.
  await act(async () => { box.dispatchEvent(mouse("mousedown")); dialog.dispatchEvent(mouse("click")); });
  assert.equal(closed(), 1, "a drag that starts inside leaves it open");
  await act(async () => { dialog.dispatchEvent(mouse("mousedown")); dialog.dispatchEvent(mouse("click")); });
  assert.equal(closed(), 2);
}));

test("a locked dialog stays, also when the browser closes it on a second Escape", () => mounted(true, async (dialog, closed) => {
  const first = cancel();
  await act(async () => { dialog.dispatchEvent(first); dialog.dispatchEvent(mouse("mousedown")); dialog.dispatchEvent(mouse("click")); });
  assert.equal(first.defaultPrevented, true);
  await act(async () => { dialog.close(); });
  assert.equal(dialog.open, true);
  assert.equal(shown, 2);
  assert.equal(closed(), 0);
}));

test("the focus goes back to the message box, not to a field above it", async () => {
  const area = document.createElement("div");
  area.className = "composer-area";
  area.innerHTML = '<textarea aria-label="Goal"></textarea><div class="composer-row"><textarea aria-label="Message"></textarea></div><div class="host"></div>';
  document.body.append(area);
  const root = createRoot(area.querySelector(".host")!);
  try {
    await act(async () => root.render(createElement(PromptDialog, { className: "box", labelledBy: "title", onClose() {}, children: null })));
    await act(async () => root.unmount());
    assert.equal(document.activeElement?.getAttribute("aria-label"), "Message");
  } finally { area.remove(); }
});
