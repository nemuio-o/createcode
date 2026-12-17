import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { ModelPicker, type ModelChoice } from "./ModelPicker.tsx";
import { ModelOptions } from "./ModelOptions.tsx";
import { contextLabel } from "../settings/modelSettings.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  KeyboardEvent: dom.window.KeyboardEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
});

const models: ModelChoice[] = [
  { id: "alpha/one", name: "Alpha One", group: "alpha", free: false, vision: false },
  { id: "beta/one", name: "Beta One", group: "beta", free: true, vision: true },
  { id: "alpha/two", name: "Alpha Two", group: "alpha", free: false, vision: true },
];

function setup(element: ReturnType<typeof createElement>) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(element));
  return { container, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

function setInputValue(input: HTMLInputElement, value: string) {
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ currentTarget: { value } } as never);
}

test("model picker groups models and opens on the current choice", () => {
  let selected = "";
  let closed = false;
  const view = setup(createElement(ModelPicker, {
    open: true,
    models,
    current: "beta/one",
    onSelect: (model: ModelChoice) => { selected = model.id; },
    onClose: () => { closed = true; },
  }));
  try {
    const text = view.container.textContent || "";
    assert.match(text, /alpha/);
    assert.match(text, /beta/);
    const current = view.container.querySelector<HTMLButtonElement>('[data-model-id="beta/one"]')!;
    assert.equal(current.getAttribute("aria-selected"), "true");
    assert.equal(current.classList.contains("is-current"), true);
    assert.equal(selected, "");
    assert.equal(closed, false);
  } finally {
    view.cleanup();
  }
});

test("model picker filters and selects", () => {
  const picked: string[] = [];
  const view = setup(createElement(ModelPicker, {
    open: true,
    models,
    current: "alpha/one",
    onSelect: (model: ModelChoice) => picked.push(model.id),
    onClose: () => {},
  }));
  try {
    const search = view.container.querySelector<HTMLInputElement>('input[aria-label="Search models"]')!;
    act(() => setInputValue(search, "two"));
    const visible = [...view.container.querySelectorAll<HTMLElement>("[data-model-id]")].map((node) => node.dataset.modelId);
    assert.deepEqual(visible, ["alpha/two"]);
    act(() => view.container.querySelector<HTMLButtonElement>('[data-model-id="alpha/two"]')!.click());
    assert.deepEqual(picked, ["alpha/two"]);
  } finally {
    view.cleanup();
  }
});

test("model picker closes on Escape and selects active on Enter", () => {
  let picked = "";
  let closed = 0;
  const view = setup(createElement(ModelPicker, {
    open: true,
    models,
    current: "alpha/two",
    onSelect: (model: ModelChoice) => { picked = model.id; },
    onClose: () => { closed += 1; },
  }));
  try {
    const dialog = view.container.querySelector<HTMLElement>('[role="dialog"]')!;
    act(() => dialog.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
    assert.equal(picked, "alpha/two");
    act(() => dialog.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    assert.equal(closed, 1);
  } finally {
    view.cleanup();
  }
});

test("with several providers the groups are the providers, and ids are shown without the prefix", () => {
  const several: ModelChoice[] = [
    { id: "deepseek/flash", name: "Flash", group: "deepseek", free: false, vision: false, provider: "commandcode", providerName: "CreateCode" },
    { id: "openrouter::anthropic/claude", name: "Claude", group: "OpenRouter", free: false, vision: true, provider: "openrouter", providerName: "OpenRouter", contextWindow: 200000 },
  ];
  const view = setup(createElement(ModelPicker, { open: true, models: several, current: "deepseek/flash", onSelect() {}, onClose() {} }));
  try {
    assert.deepEqual([...view.container.querySelectorAll(".model-picker-group-title")].map((item) => item.textContent), ["CreateCode", "OpenRouter"]);
    const row = view.container.querySelector('[data-model-id="openrouter::anthropic/claude"]')!;
    assert.match(row.textContent || "", /Claudeanthropic\/claude200K/);
  } finally { view.cleanup(); }
  const select = setup(createElement("select", null, createElement(ModelOptions, { models: several })));
  try {
    assert.deepEqual([...select.container.querySelectorAll("optgroup")].map((item) => item.label), ["CreateCode", "OpenRouter"]);
  } finally { select.cleanup(); }
});

test("a thread whose model is gone shows that model, not the first option", () => {
  const view = setup(createElement("select", null, createElement(ModelOptions, { models, selected: "gone::some-model" })));
  try {
    const first = view.container.querySelector("option")!;
    assert.equal(first.value, "gone::some-model");
    assert.equal(first.textContent, "some-model · Not in the list");
  } finally { view.cleanup(); }
});

test("context sizes read like the providers write them", () => {
  assert.deepEqual([1048576, 1000000, 262144, 200000, 131072, 128000, 0, undefined].map(contextLabel), ["1M", "1M", "256K", "200K", "128K", "128K", "", ""]);
});
