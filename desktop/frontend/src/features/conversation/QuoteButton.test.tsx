import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { Conversation } from "./Conversation.tsx";
import type { StoredMessage } from "../../api";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, Event: dom.window.Event, MouseEvent: dom.window.MouseEvent, IS_REACT_ACT_ENVIRONMENT: true });

const message = (seq: number, role: string, content: string): StoredMessage => ({ Seq: seq, Message: { role, content } });
const props = (messages: StoredMessage[]) => ({ sessionID: "q", messages, events: [], eventHistoryState: "complete" as const, runs: [], loading: false, pendingPrompt: "", empty: createElement("p", null, "empty") });

function mount() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root };
}

test("Quote appears on user and assistant messages but not tool results", async () => {
  const { container, root } = mount();
  const messages = [message(1, "user", "user text"), message(2, "assistant", "answer text"), message(3, "tool", "tool output")];
  await act(async () => {
    root.render(createElement(Conversation, { ...props(messages), onQuote: () => {} }));
    await new Promise((resolve) => setTimeout(resolve, 30));
  });
  assert.ok(container.querySelector('[data-message-seq="1"] .message-quote-button'));
  assert.ok(container.querySelector('[data-message-seq="2"] .message-quote-button'));
  assert.equal(container.querySelector('[data-message-seq="3"] .message-quote-button'), null);
  act(() => root.unmount());
  container.remove();
});

test("Quote without a selection quotes the whole message", async () => {
  const { container, root } = mount();
  let quoted = "";
  await act(async () => {
    root.render(createElement(Conversation, { ...props([message(1, "assistant", "full answer")]), onQuote: (text: string) => { quoted = text; } }));
    await new Promise((resolve) => setTimeout(resolve, 30));
  });
  const button = container.querySelector<HTMLButtonElement>('[data-message-seq="1"] .message-quote-button');
  assert.ok(button);
  await act(async () => { button.click(); });
  assert.equal(quoted, "full answer");
  act(() => root.unmount());
  container.remove();
});

test("Quote uses the selection anchored inside the message", async () => {
  const { container, root } = mount();
  let quoted = "";
  await act(async () => {
    root.render(createElement(Conversation, { ...props([message(1, "assistant", "alpha beta gamma")]), onQuote: (text: string) => { quoted = text; } }));
    await new Promise((resolve) => setTimeout(resolve, 30));
  });
  const article = container.querySelector('[data-message-seq="1"]');
  const content = article?.querySelector(".markdown-content");
  const textNode = content?.firstChild?.firstChild || content?.firstChild;
  assert.ok(textNode);
  const range = document.createRange();
  range.setStart(textNode, 6);
  range.setEnd(textNode, 10);
  const selection = window.getSelection()!;
  selection.removeAllRanges();
  selection.addRange(range);
  const button = article?.querySelector<HTMLButtonElement>(".message-quote-button");
  assert.ok(button);
  await act(async () => { button.click(); });
  assert.equal(quoted, "beta");
  selection.removeAllRanges();
  act(() => root.unmount());
  container.remove();
});
