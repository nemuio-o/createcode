import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { readCloseMode, writeCloseMode, useCloseBehavior } from "./closeBehavior.ts";
import type { CloseBehaviorEvents } from "./closeBehavior.ts";
import { CloseBehaviorSetting } from "./CloseBehaviorSetting.tsx";
import { QuitConfirmBanner } from "./QuitConfirmBanner.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function fakeEvents() {
  const emitted: Array<{ name: string; data?: unknown }> = [];
  const listeners = new Map<string, Set<(event: { data: unknown }) => void>>();
  const events: CloseBehaviorEvents = {
    Emit(name, data) { emitted.push({ name, data }); },
    On(name, callback) {
      const set = listeners.get(name) ?? new Set();
      set.add(callback);
      listeners.set(name, set);
      return () => { set.delete(callback); };
    },
  };
  return {
    events,
    emitted,
    fire(name: string, data?: unknown) {
      for (const callback of listeners.get(name) ?? []) callback({ data });
    },
    listenerCount(name: string) { return listeners.get(name)?.size ?? 0; },
  };
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

function text(container: HTMLElement) {
  return container.textContent || "";
}

test("readCloseMode defaults to quit and ignores unknown values", () => {
  window.localStorage.clear();
  assert.equal(readCloseMode(), "quit");
  window.localStorage.setItem("createcode:close-mode", "tray");
  assert.equal(readCloseMode(), "tray");
  window.localStorage.setItem("createcode:close-mode", "banana");
  assert.equal(readCloseMode(), "quit");
  window.localStorage.clear();
});

test("writeCloseMode stores the mode in localStorage", () => {
  window.localStorage.clear();
  writeCloseMode("tray");
  assert.equal(window.localStorage.getItem("createcode:close-mode"), "tray");
  writeCloseMode("quit");
  assert.equal(window.localStorage.getItem("createcode:close-mode"), "quit");
  window.localStorage.clear();
});

function Harness({ events, activeRuns }: { events: CloseBehaviorEvents; activeRuns: number }) {
  const behavior = useCloseBehavior(activeRuns, events);
  return createElement("div", null,
    createElement("span", { className: "mode" }, behavior.mode),
    createElement("span", { className: "confirm" }, behavior.confirmOpen ? "open" : "closed"),
    createElement("span", { className: "native" }, behavior.nativeAvailable ? "yes" : "no"),
    createElement("button", { onClick: () => behavior.setMode("tray") }, "to-tray"),
    createElement("button", { onClick: () => behavior.confirmQuit() }, "confirm"),
    createElement("button", { onClick: () => behavior.cancelQuit() }, "cancel"),
  );
}

test("the hook emits window-state on mount and whenever the mode changes", async () => {
  window.localStorage.clear();
  const fake = fakeEvents();
  const view = setup();
  try {
    await act(async () => {
      view.root.render(createElement(Harness, { events: fake.events, activeRuns: 2 }));
    });
    const mounted = fake.emitted.filter((event) => event.name === "createcode:window-state");
    assert.equal(mounted.length, 1);
    assert.deepEqual(mounted[0].data, { closeMode: "quit", activeRuns: 2 });
    assert.equal(text(view.container.querySelector(".native")!), "yes");

    const trayButton = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "to-tray")!;
    await act(async () => { trayButton.click(); });
    const updates = fake.emitted.filter((event) => event.name === "createcode:window-state");
    assert.equal(updates.length, 2);
    assert.deepEqual(updates[1].data, { closeMode: "tray", activeRuns: 2 });
    assert.equal(window.localStorage.getItem("createcode:close-mode"), "tray");
  } finally { view.cleanup(); window.localStorage.clear(); }
});

test("confirm-quit opens the banner, Quit anyway emits quit-confirmed, cancel hides it", async () => {
  const fake = fakeEvents();
  const view = setup();
  try {
    await act(async () => {
      view.root.render(createElement(Harness, { events: fake.events, activeRuns: 1 }));
    });
    assert.equal(text(view.container.querySelector(".confirm")!), "closed");

    await act(async () => { fake.fire("createcode:confirm-quit"); });
    assert.equal(text(view.container.querySelector(".confirm")!), "open");

    const confirm = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "confirm")!;
    await act(async () => { confirm.click(); });
    assert.ok(fake.emitted.some((event) => event.name === "createcode:quit-confirmed"));
    assert.equal(text(view.container.querySelector(".confirm")!), "closed");

    await act(async () => { fake.fire("createcode:confirm-quit"); });
    const cancel = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "cancel")!;
    await act(async () => { cancel.click(); });
    assert.equal(text(view.container.querySelector(".confirm")!), "closed");
  } finally { view.cleanup(); }
});

test("the hook unsubscribes from confirm-quit on unmount", async () => {
  const fake = fakeEvents();
  const view = setup();
  await act(async () => {
    view.root.render(createElement(Harness, { events: fake.events, activeRuns: 0 }));
  });
  assert.equal(fake.listenerCount("createcode:confirm-quit"), 1);
  view.cleanup();
  assert.equal(fake.listenerCount("createcode:confirm-quit"), 0);
});

test("QuitConfirmBanner names the count, quits, and cancels on Escape", async () => {
  const view = setup();
  let quit = 0;
  let cancel = 0;
  try {
    await act(async () => {
      view.root.render(createElement(QuitConfirmBanner, {
        activeRuns: 2,
        onQuit: () => { quit++; },
        onCancel: () => { cancel++; },
      }));
    });
    const banner = view.container.querySelector('[role="alertdialog"]')!;
    assert.ok(banner);
    assert.match(text(view.container), /Quit CreateCode\?/);
    assert.match(text(view.container), /2 Runs still working will stop\./);
    assert.equal(document.activeElement?.textContent, "Keep CreateCode open");

    const quitButton = [...view.container.querySelectorAll("button")].find((button) => button.textContent === "Quit anyway")!;
    await act(async () => { quitButton.click(); });
    assert.equal(quit, 1);

    await act(async () => {
      window.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape" }));
    });
    assert.equal(cancel, 1);
  } finally { view.cleanup(); }
});

test("QuitConfirmBanner uses the singular for one Run", async () => {
  const view = setup();
  try {
    await act(async () => {
      view.root.render(createElement(QuitConfirmBanner, { activeRuns: 1, onQuit: () => {}, onCancel: () => {} }));
    });
    assert.match(text(view.container), /1 Run still working will stop\./);
  } finally { view.cleanup(); }
});

test("the setting radios are disabled without native events", async () => {
  const view = setup();
  try {
    await act(async () => {
      view.root.render(createElement(CloseBehaviorSetting, { mode: "quit", onChange: () => {}, nativeAvailable: false }));
    });
    const radios = [...view.container.querySelectorAll<HTMLInputElement>('input[type="radio"]')];
    assert.equal(radios.length, 2);
    assert.ok(radios.every((radio) => radio.disabled));
    assert.match(text(view.container), /Available in the desktop app\./);
  } finally { view.cleanup(); }
});

test("the setting radios are enabled and report the chosen mode when native events exist", async () => {
  const view = setup();
  const picked: string[] = [];
  try {
    await act(async () => {
      view.root.render(createElement(CloseBehaviorSetting, { mode: "quit", onChange: (mode) => picked.push(mode), nativeAvailable: true }));
    });
    const radios = [...view.container.querySelectorAll<HTMLInputElement>('input[type="radio"]')];
    assert.ok(radios.every((radio) => radio.disabled === false));
    assert.equal(radios[0].checked, true);
    assert.doesNotMatch(text(view.container), /Available in the desktop app\./);

    const tray = radios.find((radio) => radio.value === "tray")!;
    await act(async () => { tray.click(); });
    assert.deepEqual(picked, ["tray"]);
  } finally { view.cleanup(); }
});
