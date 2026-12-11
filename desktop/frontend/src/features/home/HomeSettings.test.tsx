import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import HomeSettings, { UISettingsConflictError, defaultUISettings } from "./HomeSettings.tsx";
import { SettingsConnectionChangedError } from "./settingsSave.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>");
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return key ? (element as unknown as Record<string, Record<string, (event: never) => void>>)[key] : {};
}
test("ETag conflict retains edits and requires an explicit server/local choice", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const latest = { ...defaultUISettings, homeSections: ["projects", "tasks"] };
  let saves = 0;
  const render = (value = defaultUISettings) => createElement(HomeSettings, { value, onSave: async () => { saves++; if (saves === 1) throw new UISettingsConflictError(latest); } });
  try {
    await act(async () => root.render(render()));
    const retention = container.querySelector<HTMLInputElement>('input[type="number"]')!;
    await act(async () => props(retention).onChange({ target: { value: "45" } } as never));
    await act(async () => props(container.querySelector("form")!).onSubmit({ preventDefault() {} } as never));
    await act(async () => root.render(render(latest)));
    assert.equal(container.querySelector<HTMLInputElement>('input[type="number"]')?.value, "45");
    assert.match(container.textContent || "", /newer version/i);
    const localChoice = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Keep my edits"));
    assert.ok(localChoice);
    await act(async () => props(localChoice!).onClick({} as never));
    assert.equal(saves, 2);
    assert.match(container.textContent || "", /Preferences saved/);
  } finally { await act(async () => root.unmount()); container.remove(); }
});

test("a connection change during save keeps the user's newer settings draft", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let failSave!: (error: Error) => void;
  const latest = { ...defaultUISettings, homeSections: ["tasks", "projects"] };
  const render = (value = defaultUISettings) => createElement(HomeSettings, {
    value,
    onSave: () => new Promise<void>((_resolve, reject) => { failSave = reject; }),
  });
  try {
    await act(async () => root.render(render()));
    const retention = container.querySelector<HTMLInputElement>('input[type="number"]')!;
    await act(async () => props(retention).onChange({ target: { value: "45" } } as never));
    let pending!: Promise<void>;
    await act(async () => {
      const submit = props(container.querySelector("form")!).onSubmit as unknown as (event: never) => Promise<void>;
      pending = submit({ preventDefault() {} } as never);
      await Promise.resolve();
    });
    await act(async () => root.render(render(latest)));
    await act(async () => { failSave(new SettingsConnectionChangedError()); await pending; });
    assert.equal(container.querySelector<HTMLInputElement>('input[type="number"]')?.value, "45");
    assert.match(container.textContent || "", /edits are retained/i);
    assert.doesNotMatch(container.textContent || "", /Preferences saved/);
  } finally { await act(async () => root.unmount()); container.remove(); }
});
