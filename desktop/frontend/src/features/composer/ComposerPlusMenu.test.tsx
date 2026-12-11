import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { ComposerPlusMenu } from "./ComposerPlusMenu.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperty(dom.window, "innerWidth", { configurable: true, value: 1024 });
Object.defineProperty(dom.window, "innerHeight", { configurable: true, value: 768 });

const groups = () => [
  [
    { id: "attach", label: "Add files", icon: createElement("span"), onSelect: () => {} },
    { id: "video", label: "Video", icon: createElement("span"), onSelect: () => {} },
  ],
  [
    { id: "disabled", label: "Disabled action", icon: createElement("span"), onSelect: () => {}, disabled: true },
    { id: "goal", label: "Goal", icon: createElement("span"), onSelect: () => {}, checked: true },
  ],
];

function item(label: string) {
  return [...document.querySelectorAll<HTMLButtonElement>(".composer-plus-menu [role='menuitem'], .composer-plus-menu [role='menuitemcheckbox']")]
    .find((button) => button.textContent?.includes(label))!;
}

test("plus menu opens, focuses the first item, and moves with ArrowDown", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(ComposerPlusMenu, { groups: groups() })));
    const trigger = container.querySelector<HTMLButtonElement>(".composer-plus-trigger")!;
    await act(async () => { trigger.click(); });
    assert.equal(trigger.getAttribute("aria-expanded"), "true");
    assert.equal(trigger.getAttribute("aria-haspopup"), "menu");
    const menu = document.querySelector(".composer-plus-menu")!;
    assert.ok(menu, "menu is portaled to the body");
    assert.equal(menu.getAttribute("role"), "menu");
    assert.equal(document.activeElement, item("Add files"));
    await act(async () => { menu.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true })); });
    assert.equal(document.activeElement, item("Video"));
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("plus menu Escape closes it and refocuses the trigger", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(ComposerPlusMenu, { groups: groups() })));
    const trigger = container.querySelector<HTMLButtonElement>(".composer-plus-trigger")!;
    await act(async () => { trigger.click(); });
    await act(async () => { document.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true })); });
    assert.equal(trigger.getAttribute("aria-expanded"), "false");
    assert.equal(document.querySelector(".composer-plus-menu"), null);
    assert.equal(document.activeElement, trigger);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("plus menu selecting an item calls onSelect and closes", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const selected: string[] = [];
  try {
    const data = [
      [
        { id: "first", label: "First action", icon: createElement("span"), onSelect: () => selected.push("first") },
      ],
    ];
    await act(async () => root.render(createElement(ComposerPlusMenu, { groups: data })));
    const trigger = container.querySelector<HTMLButtonElement>(".composer-plus-trigger")!;
    await act(async () => { trigger.click(); });
    await act(async () => { item("First action").click(); });
    assert.deepEqual(selected, ["first"]);
    assert.equal(document.querySelector(".composer-plus-menu"), null);
    assert.equal(document.activeElement, trigger);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("plus menu skips disabled items and marks checked entries", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(ComposerPlusMenu, { groups: groups() })));
    const trigger = container.querySelector<HTMLButtonElement>(".composer-plus-trigger")!;
    await act(async () => { trigger.click(); });
    const menu = document.querySelector(".composer-plus-menu")!;
    // End focuses the last enabled item, skipping the disabled one above it.
    await act(async () => { menu.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "End", bubbles: true })); });
    assert.equal(document.activeElement, item("Goal"));
    const goal = item("Goal");
    assert.equal(goal.getAttribute("role"), "menuitemcheckbox");
    assert.equal(goal.getAttribute("aria-checked"), "true");
    assert.equal(item("Disabled action").disabled, true);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("plus menu marked shows a dot and a label suffix", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(ComposerPlusMenu, { groups: groups(), marked: true, markLabel: "2 scheduled, 1 file triggers" })));
    const trigger = container.querySelector<HTMLButtonElement>(".composer-plus-trigger")!;
    assert.equal(trigger.getAttribute("aria-label"), "Add files and tools, 2 scheduled, 1 file triggers");
    assert.ok(trigger.querySelector(".composer-plus-mark"), "marked trigger renders the dot");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("plus menu is disabled without marking", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(ComposerPlusMenu, { groups: groups(), disabled: true })));
    const trigger = container.querySelector<HTMLButtonElement>(".composer-plus-trigger")!;
    assert.equal(trigger.disabled, true);
    assert.equal(trigger.getAttribute("aria-label"), "Add files and tools");
    assert.equal(trigger.querySelector(".composer-plus-mark"), null);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
