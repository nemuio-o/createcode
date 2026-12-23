import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import QuickSwitcher from "./QuickSwitcherDialog.tsx";
import { NOTHING_WAITING } from "./waiting";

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
function press(element: Element, key: string) {
  props(element).onKeyDown({ key, nativeEvent: { isComposing: false, keyCode: 0 }, preventDefault() {}, stopPropagation() {} } as never);
}

const sessions = [
  { id: "s1", title: "Fix login", cwd: "C:\\work\\web", updated_at: 900 },
  { id: "s2", title: "Add billing", cwd: "C:\\work\\shop", updated_at: 800 },
];
const projects = [{ path: "C:/Users/runner/mainhome/ws", name: "ws", last_used: 100 }];

test("quick switcher is a native modal dialog that should be opened with showModal", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(QuickSwitcher, {
      sessions, projects, currentId: "s1",
      onOpenSession() {}, onOpenProject() {}, onClose() {},
    })));
    const dialog = container.querySelector("dialog.app-switcher")!;
    assert.ok(dialog, "the switcher renders as a <dialog>");
    assert.equal(dialog.getAttribute("role"), null, "native dialog supplies its own role");
    assert.equal(dialog.hasAttribute("open"), true, "showModal opened the dialog");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("quick switcher keeps the combobox ARIA, highlights the first result and closes with Escape", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let closes = 0;
  const opened: string[] = [];
  try {
    await act(async () => root.render(createElement(QuickSwitcher, {
      sessions, projects, currentId: "s1",
      onOpenSession: (id: string) => opened.push(id), onOpenProject: (path: string) => opened.push(path),
      onClose: () => { closes++; },
    })));
    const input = container.querySelector('[role="combobox"]')!;
    const listbox = container.querySelector('[role="listbox"]')!;
    assert.equal(input.getAttribute("aria-controls"), listbox.id);
    assert.equal(input.getAttribute("aria-autocomplete"), "list");
    const options = [...container.querySelectorAll('[role="option"]')];
    assert.equal(options[0].getAttribute("aria-selected"), "true");
    assert.equal(options[1].getAttribute("aria-selected"), "false");
    assert.equal(input.getAttribute("aria-activedescendant"), options[0].id);

    await act(async () => { props(input).onChange({ target: { value: "billing" } } as never); });
    assert.equal(container.querySelectorAll('[role="option"]').length, 1, "the query filters the list");

    await act(async () => { press(container.querySelector("dialog")!, "Escape"); });
    assert.equal(closes, 1, "Escape closes the switcher");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("quick switcher shows a project saved with both slash styles only once", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(QuickSwitcher, {
      sessions: [], projects: [
        { path: "C:/Users/runner/mainhome/ws", name: "ws", last_used: 100 },
        { path: "C:\\Users\\runner\\mainhome\\ws", name: "ws", last_used: 90 },
      ],
      currentId: "", onOpenSession() {}, onOpenProject() {}, onClose() {},
    })));
    assert.equal(container.querySelectorAll('[role="option"]').length, 1);
    assert.match(container.querySelector('[role="option"]')!.textContent || "", /Project/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("quick switcher offers Add project at the end and when the query asks for it", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let added = 0;
  try {
    await act(async () => root.render(createElement(QuickSwitcher, {
      sessions, projects, currentId: "", onOpenSession() {}, onOpenProject() {}, onAddProject: () => { added++; }, onClose() {},
    })));
    const options = () => [...container.querySelectorAll('[role="option"]')];
    assert.match(options().at(-1)!.textContent || "", /Add project/);
    const input = container.querySelector('[role="combobox"]')!;
    await act(async () => { props(input).onChange({ target: { value: "billing" } } as never); });
    assert.equal(options().some((o) => /Add project/.test(o.textContent || "")), false, "an unrelated query hides it");
    await act(async () => { props(input).onChange({ target: { value: "add pro" } } as never); });
    const add = options().find((o) => /Add project/.test(o.textContent || ""))!;
    await act(async () => { props(add).onClick({} as never); });
    assert.equal(added, 1);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("quick switcher shows each thread's state, puts waiting threads first and labels rows by project", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(QuickSwitcher, {
      sessions, projects: [{ path: "C:\\work\\shop", name: "Shop" }],
      statusOf: (id: string) => id === "s2" ? { status: "waiting" as const, waiting: { ...NOTHING_WAITING, plan: 1 } } : { status: "idle" as const, waiting: NOTHING_WAITING },
      onOpenSession() {}, onOpenProject() {}, onClose() {},
    })));
    const rows = [...container.querySelectorAll('[role="option"]')];
    assert.equal(rows[0].querySelector(".app-switcher-title")?.textContent, "Add billing", "the thread waiting for a decision comes first");
    const mark = rows[0].querySelector(".session-status-icon.is-waiting");
    assert.ok(mark, "the same needs-decision mark as the tabs");
    assert.ok(mark!.getAttribute("aria-label"), "the mark names its state");
    assert.equal(rows[1].querySelector(".session-status-icon"), null, "an idle thread keeps the plain icon");
    const detail = rows[0].querySelector(".app-switcher-detail")!;
    assert.equal(detail.textContent, "Shop", "the column names the project");
    assert.equal(detail.getAttribute("title"), "C:\\work\\shop", "the full path is in the tooltip");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
