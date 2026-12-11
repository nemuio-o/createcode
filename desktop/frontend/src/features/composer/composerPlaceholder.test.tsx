import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { composerPlaceholder } from "./composerPlaceholder.ts";
import { ModelOverrideNote } from "./ModelOverrideNote.tsx";

const en = (value: string) => value;
const ja = (_en: string, value: string) => value;

test("the message box hint is short and says where the text goes", () => {
  assert.equal(composerPlaceholder({ addsToRun: false, questionWaiting: false }, en), "Ask or describe a task");
  assert.equal(composerPlaceholder({ addsToRun: true, questionWaiting: false }, en), "Add an instruction to this run");
  assert.equal(composerPlaceholder({ addsToRun: true, questionWaiting: true }, en), "Answer above, or add context here");
  assert.equal(composerPlaceholder({ addsToRun: false, questionWaiting: false }, ja), "頼みたいことを書く");
  assert.equal(composerPlaceholder({ addsToRun: true, questionWaiting: false }, ja), "実行中の作業に指示を追加");
  for (const hint of [composerPlaceholder({ addsToRun: false, questionWaiting: false }, en), composerPlaceholder({ addsToRun: true, questionWaiting: false }, en)]) {
    assert.ok(hint.length <= 30, `"${hint}" fits a phone-width box`);
  }
});

test("the server model mark opens its explanation on click and closes with Escape", async () => {
  const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(ModelOverrideNote, { explanation: "The server env override is active: fake-model." })));
    const button = container.querySelector<HTMLButtonElement>("button.composer-override-note")!;
    assert.equal(button.textContent, "Model fixed by server");
    assert.equal(button.getAttribute("aria-expanded"), "false");
    assert.equal(button.getAttribute("title"), null, "the explanation is not tooltip-only");
    await act(async () => { button.click(); });
    assert.equal(button.getAttribute("aria-expanded"), "true");
    const popover = container.querySelector(".composer-override-popover")!;
    assert.equal(popover.textContent, "The server env override is active: fake-model.");
    assert.equal(button.getAttribute("aria-controls"), popover.id);
    await act(async () => { document.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape" })); });
    assert.equal(container.querySelector(".composer-override-popover"), null);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
