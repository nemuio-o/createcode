import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { appendTaskStarterPrompt, TaskStarterMenu, type TaskStarter } from "./TaskStarterMenu.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

test("task starter options render outside the scroll-clipped composer and close after selection", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const selected: TaskStarter[] = [];
  try {
    await act(async () => root.render(createElement(TaskStarterMenu, { onSelect: (starter) => selected.push(starter) })));
    const trigger = container.querySelector<HTMLButtonElement>("button.task-starter-trigger")!;
    await act(async () => { trigger.click(); });
    assert.equal(trigger.getAttribute("aria-expanded"), "true");
    const menu = document.body.querySelector('[aria-label="Choose a task starter"]')!;
    assert.ok(menu, "menu is portaled outside the composer scroll container");
    const option = [...menu.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent?.startsWith("Dependency update review"))!;
    await act(async () => { option.click(); });
    assert.deepEqual(selected, ["dependency-update"]);
    assert.equal(trigger.getAttribute("aria-expanded"), "false");
    assert.equal(document.body.querySelector('[aria-label="Choose a task starter"]'), null);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("task starter prompts preserve the current draft and switch proposal language", () => {
  const japanese = appendTaskStarterPrompt("keep this draft", "migration-refactor", true);
  assert.ok(japanese.startsWith("keep this draft\n\n次の対象について"));
  assert.ok(japanese.includes("まだファイルを変更せず"));

  const english = appendTaskStarterPrompt("", "dependency-update", false);
  assert.ok(english.startsWith("Review this project's dependencies"));
  assert.ok(english.includes("Do not edit files or run install/update commands yet."));
});
