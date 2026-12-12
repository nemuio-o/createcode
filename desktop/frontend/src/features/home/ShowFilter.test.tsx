import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import ShowFilter from "./ShowFilter";
import type { ShowFilter as ShowFilterValue } from "./sessionStatus";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, HTMLSelectElement: dom.window.HTMLSelectElement, localStorage: dom.window.localStorage, IS_REACT_ACT_ENVIRONMENT: true });

function setSelectValue(select: HTMLSelectElement, value: string) {
  const key = Object.keys(select).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (select as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ target: { value } } as never);
}

function setup(value: ShowFilterValue, onChange: (next: ShowFilterValue) => void = () => {}) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(ShowFilter, { value, onChange })));
  const select = container.querySelector("select")!;
  return { container, root, select, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

test("render the Show label and the five filter options with the current value selected", () => {
  const view = setup("running");
  try {
    assert.match(view.container.textContent || "", /Show/);
    const options = [...view.select.options].map((option) => [option.value, option.textContent]);
    assert.deepEqual(options, [
      ["all", "All"],
      ["approval", "Waiting for approval"],
      ["error", "Errors"],
      ["running", "Running"],
      ["unread", "Unread"],
    ]);
    assert.equal(view.select.value, "running");
  } finally {
    view.cleanup();
  }
});

test("choosing a filter reports the chosen value", () => {
  const changes: ShowFilterValue[] = [];
  const view = setup("all", (next) => changes.push(next));
  try {
    setSelectValue(view.select, "approval");
    assert.deepEqual(changes, ["approval"]);
  } finally {
    view.cleanup();
  }
});
