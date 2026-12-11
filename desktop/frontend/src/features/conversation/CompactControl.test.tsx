import assert from "node:assert/strict";
import test from "node:test";
import React from "react";
import { JSDOM } from "jsdom";
import { createRoot } from "react-dom/client";
import { act } from "react";
import { APIError } from "../../api";
import { CompactControl } from "./CompactControl";
import type { CompactResult } from "./CompactControl";

function setup() {
  const dom = new JSDOM("<div id='root'></div>", { url: "http://localhost" });
  Object.assign(globalThis, { window: dom.window, document: dom.window.document, IS_REACT_ACT_ENVIRONMENT: true });
  Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
  const root = createRoot(dom.window.document.getElementById("root")!);
  return { dom, root };
}

function bodyText(dom: JSDOM) {
  return dom.window.document.body.textContent || "";
}

function buttonByText(dom: JSDOM, text: string) {
  return [...dom.window.document.querySelectorAll("button")].find((node) => node.textContent?.trim() === text) as HTMLButtonElement | undefined;
}

function click(dom: JSDOM, element: Element) {
  element.dispatchEvent(new dom.window.MouseEvent("click", { bubbles: true }));
}

function typeInto(dom: JSDOM, input: HTMLInputElement, value: string) {
  const node = input as HTMLInputElement & { attachEvent?: () => void; detachEvent?: () => void };
  node.attachEvent = () => {};
  node.detachEvent = () => {};
  input.focus();
  Object.getOwnPropertyDescriptor(dom.window.HTMLInputElement.prototype, "value")?.set?.call(input, value);
  input.dispatchEvent(new dom.window.Event("input", { bubbles: true }));
  input.dispatchEvent(new dom.window.KeyboardEvent("keyup", { bubbles: true, key: value.at(-1) || "a" }));
}

const summaryResult: CompactResult = { summary: "Kept the API decisions.", through_seq: 42, dropped_messages: 12 };

test("renders the heading, explanation and focus input", async () => {
  const { dom, root } = setup();
  await act(async () => root.render(<CompactControl sessionID="s1" compact={async () => summaryResult} />));
  assert.match(bodyText(dom), /Compact conversation/);
  assert.match(bodyText(dom), /Replace older messages with a summary the agent keeps using/);
  const input = dom.window.document.querySelector<HTMLInputElement>(".compact-control-focus input");
  assert.ok(input);
  assert.equal(input.placeholder, "For example: keep the API decisions");
  assert.ok(buttonByText(dom, "Compact now"));
  await act(async () => root.unmount());
  dom.window.close();
});

test("guards against double clicks while running and shows the progress status", async () => {
  const { dom, root } = setup();
  let resolve: (value: CompactResult) => void = () => {};
  let calls = 0;
  const pending = new Promise<CompactResult>((done) => { resolve = done; });
  const compact = async () => { calls += 1; return pending; };
  await act(async () => root.render(<CompactControl sessionID="s1" compact={compact} />));
  const button = buttonByText(dom, "Compact now")!;
  await act(async () => { click(dom, button); click(dom, button); });
  assert.equal(calls, 1);
  const busyButton = dom.window.document.querySelector<HTMLButtonElement>(".compact-control-run")!;
  assert.equal(busyButton.disabled, true);
  assert.equal(busyButton.textContent?.trim(), "Compacting…");
  assert.match(bodyText(dom), /Summarizing the conversation\. This can take a minute\./);
  await act(async () => { resolve(summaryResult); await pending; });
  await act(async () => { click(dom, dom.window.document.querySelector(".compact-control-run")!); });
  assert.equal(calls, 2);
  await act(async () => root.unmount());
  dom.window.close();
});

test("sends the trimmed focus and success shows the count plus an expandable summary", async () => {
  const { dom, root } = setup();
  const seen: Array<[string, string]> = [];
  const compact = async (sessionID: string, focus: string) => { seen.push([sessionID, focus]); return summaryResult; };
  await act(async () => root.render(<CompactControl sessionID="s7" compact={compact} />));
  const input = dom.window.document.querySelector<HTMLInputElement>(".compact-control-focus input")!;
  await act(async () => typeInto(dom, input, "  keep the API decisions  "));
  await act(async () => { click(dom, buttonByText(dom, "Compact now")!); await Promise.resolve(); });
  assert.deepEqual(seen, [["s7", "keep the API decisions"]]);
  const status = dom.window.document.querySelector('[role="status"]');
  assert.equal(status?.textContent, "Compacted 12 messages into a summary.");
  const toggle = buttonByText(dom, "Show summary")!;
  assert.equal(toggle.getAttribute("aria-expanded"), "false");
  assert.equal(dom.window.document.querySelector(".compact-control-summary"), null);
  await act(async () => click(dom, toggle));
  assert.equal(toggle.getAttribute("aria-expanded"), "true");
  assert.equal(dom.window.document.querySelector(".compact-control-summary")?.textContent, "Kept the API decisions.");
  await act(async () => click(dom, buttonByText(dom, "Hide summary")!));
  assert.equal(dom.window.document.querySelector(".compact-control-summary"), null);
  await act(async () => root.unmount());
  dom.window.close();
});

test("disabled reason disables the button and explains why", async () => {
  const { dom, root } = setup();
  let calls = 0;
  const compact = async () => { calls += 1; return summaryResult; };
  await act(async () => root.render(<CompactControl sessionID="s1" disabledReason="Wait for the current Run to finish." compact={compact} />));
  const button = buttonByText(dom, "Compact now")!;
  assert.equal(button.disabled, true);
  assert.match(bodyText(dom), /Wait for the current Run to finish\./);
  await act(async () => click(dom, button));
  assert.equal(calls, 0);
  await act(async () => root.unmount());
  dom.window.close();
});

test("a 400 nothing-to-compact response shows the dedicated message", async () => {
  const { dom, root } = setup();
  const compact = async () => { throw new APIError("nothing to compact", 400, { title: "nothing to compact" }); };
  await act(async () => root.render(<CompactControl sessionID="s1" compact={compact} />));
  await act(async () => { click(dom, buttonByText(dom, "Compact now")!); await Promise.resolve(); });
  const alert = dom.window.document.querySelector('[role="alert"]');
  assert.equal(alert?.textContent, "There is not enough conversation to compact yet (at least 4 messages).");
  await act(async () => root.unmount());
  dom.window.close();
});

test("other errors report that nothing was changed", async () => {
  const { dom, root } = setup();
  const compact = async () => { throw new APIError("The model returned no summary", 502); };
  await act(async () => root.render(<CompactControl sessionID="s1" compact={compact} />));
  await act(async () => { click(dom, buttonByText(dom, "Compact now")!); await Promise.resolve(); });
  const alert = dom.window.document.querySelector('[role="alert"]');
  assert.equal(alert?.textContent, "Compaction failed: The model returned no summary. Nothing was changed.");
  await act(async () => root.unmount());
  dom.window.close();
});

test("changing the session resets the result", async () => {
  const { dom, root } = setup();
  const compact = async () => summaryResult;
  await act(async () => root.render(<CompactControl sessionID="s1" compact={compact} />));
  await act(async () => { click(dom, buttonByText(dom, "Compact now")!); await Promise.resolve(); });
  assert.match(bodyText(dom), /Compacted 12 messages into a summary\./);
  await act(async () => root.render(<CompactControl sessionID="s2" compact={compact} />));
  assert.doesNotMatch(bodyText(dom), /Compacted 12 messages into a summary\./);
  assert.equal(dom.window.document.querySelector(".compact-control-summary-toggle"), null);
  await act(async () => root.unmount());
  dom.window.close();
});
