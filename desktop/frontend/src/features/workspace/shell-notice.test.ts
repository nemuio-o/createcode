import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import {
  ShellDeliveryNotice,
  useShellInputBlocked,
} from "./ShellDeliveryNotice.ts";
import { unknownDeliveryLedger } from "./safety.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", {
  url: "http://localhost",
});
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  MouseEvent: dom.window.MouseEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
});

function NoticeAndInput({ identity }: { identity: string }) {
  return createElement(
    "div",
    null,
    createElement(ShellDeliveryNotice, { identity }),
    createElement("textarea", { disabled: useShellInputBlocked(identity) }),
  );
}
Object.defineProperty(globalThis, "navigator", {
  configurable: true,
  value: dom.window.navigator,
});

test("unknown delivery warning survives actual React unmount and remount", () => {
  const identity = JSON.stringify(["server", "cwd", "session", "terminal-a"]);
  const ledger = unknownDeliveryLedger();
  ledger.mark(identity, true);

  const container = document.createElement("div");
  document.body.append(container);
  let root = createRoot(container);
  act(() => {
    root.render(createElement(NoticeAndInput, { identity }));
  });
  const warning = () => container.querySelector('[role="alert"]')?.textContent || "";
  assert.match(warning(), /may have executed/);
  assert.match(warning(), /Additional queued input was discarded/);
  assert.equal(container.querySelectorAll("button").length, 1);
  assert.equal((container.querySelector("textarea") as HTMLTextAreaElement).disabled, true);
  act(() => root.unmount());

  root = createRoot(container);
  act(() => {
    root.render(createElement(NoticeAndInput, { identity }));
  });
  assert.equal(container.querySelectorAll('[role="alert"]').length, 1);
  assert.equal((container.querySelector("textarea") as HTMLTextAreaElement).disabled, true);
  act(() =>
    container.querySelector("button")?.dispatchEvent(
      new MouseEvent("click", { bubbles: true }),
    ),
  );
  assert.equal(container.querySelectorAll('[role="alert"]').length, 0);
  assert.equal((container.querySelector("textarea") as HTMLTextAreaElement).disabled, false);
  act(() => root.unmount());
  container.remove();
});

test("unknown delivery warning is isolated to its terminal", () => {
  const base = ["server", "cwd", "session"];
  const terminalA = JSON.stringify([...base, "terminal-a"]);
  const terminalB = JSON.stringify([...base, "terminal-b"]);
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  act(() => {
    root.render(createElement(ShellDeliveryNotice, { identity: terminalB }));
  });
  unknownDeliveryLedger().mark(terminalA);
  assert.equal(container.querySelectorAll('[role="alert"]').length, 0);
  act(() => root.unmount());
  container.remove();

  const terminalContainer = document.createElement("div");
  document.body.append(terminalContainer);
  const terminalRoot = createRoot(terminalContainer);
  act(() => {
    terminalRoot.render(
      createElement(ShellDeliveryNotice, { identity: terminalA }),
    );
  });
  assert.match(
    terminalContainer.querySelector('[role="alert"]')?.textContent || "",
    /may have executed/,
  );
  assert.doesNotMatch(
    terminalContainer.querySelector('[role="alert"]')?.textContent || "",
    /queued input was discarded/,
  );
  act(() => terminalRoot.unmount());
  terminalContainer.remove();

  const unavailableContainer = document.createElement("div");
  document.body.append(unavailableContainer);
  const unavailableRoot = createRoot(unavailableContainer);
  act(() => {
    unavailableRoot.render(
      createElement(ShellDeliveryNotice, {
        identity: terminalA,
        unavailable: true,
        terminalLabel: "terminal",
      }),
    );
  });
  assert.match(
    unavailableContainer.querySelector('[role="alert"]')?.textContent || "",
    /No completion is assumed/,
  );
  assert.equal(unavailableContainer.querySelectorAll("button").length, 1);
  act(() =>
    unavailableContainer.querySelector("button")?.dispatchEvent(
      new MouseEvent("click", { bubbles: true }),
    ),
  );
  assert.equal(unavailableContainer.querySelectorAll('[role="alert"]').length, 1);
  assert.equal(unknownDeliveryLedger().has(terminalA), true);
  assert.match(
    unavailableContainer.querySelector("button")?.textContent || "",
    /Confirm dismiss/,
  );
  act(() =>
    unavailableContainer.querySelector("button")?.dispatchEvent(
      new MouseEvent("click", { bubbles: true }),
    ),
  );
  assert.equal(unavailableContainer.querySelectorAll('[role="alert"]').length, 0);
  assert.equal(unknownDeliveryLedger().has(terminalA), false);
  assert.equal(
    window.localStorage.getItem("createcode.shell-delivery.v1"),
    null,
  );
  act(() => unavailableRoot.unmount());
  unavailableContainer.remove();
});
