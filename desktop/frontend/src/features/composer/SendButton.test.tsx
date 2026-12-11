import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { SendButton } from "./SendButton.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

test("idle send button calls onSend", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let sends = 0;
  let stops = 0;
  try {
    await act(async () => root.render(createElement(SendButton, { state: "idle", label: "Send message", stopLabel: "Stop", onSend: () => { sends++; }, onStop: () => { stops++; } })));
    const button = container.querySelector<HTMLButtonElement>("button.send")!;
    assert.equal(button.getAttribute("aria-label"), "Send message");
    assert.equal(button.disabled, false);
    assert.equal(button.type, "button");
    await act(async () => { button.click(); });
    assert.equal(sends, 1);
    assert.equal(stops, 0);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("running send button calls onStop even when disabled and always exposes the stop label", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let sends = 0;
  let stops = 0;
  try {
    await act(async () => root.render(createElement(SendButton, { state: "running", label: "Send message", stopLabel: "Stop", disabled: true, onSend: () => { sends++; }, onStop: () => { stops++; } })));
    const button = container.querySelector<HTMLButtonElement>("button.send")!;
    assert.ok(button.className.includes("is-running"));
    assert.equal(button.getAttribute("aria-label"), "Stop");
    assert.equal(button.disabled, false);
    assert.equal(button.querySelector(".spinning"), null, "a running run shows the stop square, not a spinner");
    assert.ok(button.querySelector(".send-stop"));
    await act(async () => { button.click(); });
    assert.equal(stops, 1);
    assert.equal(sends, 0);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("sending send button is disabled", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let sends = 0;
  try {
    await act(async () => root.render(createElement(SendButton, { state: "sending", label: "Send message", stopLabel: "Stop", onSend: () => { sends++; }, onStop: () => {} })));
    const button = container.querySelector<HTMLButtonElement>("button.send")!;
    assert.equal(button.disabled, true);
    assert.ok(button.querySelector("svg"));
    await act(async () => { button.click(); });
    assert.equal(sends, 0);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
