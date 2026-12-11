import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { Conversation, MessageContent } from "./Conversation.tsx";
import type { EventRow, Run, RunDetail, StoredMessage } from "../../api";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, Event: dom.window.Event, MouseEvent: dom.window.MouseEvent, IS_REACT_ACT_ENVIRONMENT: true });
dom.window.HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };

const message = (seq: number, role: string, content: string): StoredMessage => ({ Seq: seq, Message: { role, content } });
const event = (id: number, session: string, type = "tool", payload = "{\"name\":\"read\"}"): EventRow => ({ id, session, type, payload, ts: id });
const props = (sessionID: string, messages: StoredMessage[], events: EventRow[]) => ({ sessionID, messages, events, eventHistoryState: "complete" as const, runs: [], loading: false, pendingPrompt: "", empty: createElement("p", null, "empty") });

test("conversation lazy-loads the safe markdown renderer without dropping messages", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  await act(async () => {
    root.render(createElement(Conversation, props("markdown", [message(1, "assistant", "# Preserved answer")], [])));
    await new Promise((resolve) => setTimeout(resolve, 30));
  });
  assert.equal(container.querySelector("h1")?.textContent, "Preserved answer");
  act(() => root.unmount()); container.remove();
});

test("persisted browser-upload images appear as previews in conversation history", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const originalFetch = globalThis.fetch;
  const originalObserver = Object.getOwnPropertyDescriptor(globalThis, "IntersectionObserver");
  Object.defineProperty(globalThis, "IntersectionObserver", { configurable: true, value: undefined });
  let requestedPath = "";
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body));
    requestedPath = request.path;
    return new Response(JSON.stringify({
      status: 200,
      headers: {},
      body: JSON.stringify({ inlineImages: [{ index: 0, mediaType: "image/png", data: "aW1hZ2U=" }] }),
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const imageMessage: StoredMessage = { Seq: 4, Attachments: ["browser-upload/opaque-id/reference.png"], Message: { role: "user", content: "inspect this" } };
    await act(async () => {
      root.render(createElement(Conversation, props("image-session", [imageMessage], [])));
      await new Promise((resolve) => setTimeout(resolve, 100));
    });
    assert.equal(requestedPath, "/api/v1/sessions/image-session/messages/4?includeInlineImages=1");
    const preview = container.querySelector<HTMLImageElement>(".message-attachment-preview img");
    assert.equal(preview?.alt, "reference.png");
    assert.equal(preview?.getAttribute("src"), "data:image/png;base64,aW1hZ2U=");
  } finally {
    globalThis.fetch = originalFetch;
    if (originalObserver) Object.defineProperty(globalThis, "IntersectionObserver", originalObserver);
    else Reflect.deleteProperty(globalThis, "IntersectionObserver");
    act(() => root.unmount()); container.remove();
  }
});

test("persisted image previews load when they enter the conversation scroll root", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const originalFetch = globalThis.fetch;
  const originalObserver = Object.getOwnPropertyDescriptor(globalThis, "IntersectionObserver");
  let observeCallback: IntersectionObserverCallback | undefined;
  let observedRoot: Element | Document | null | undefined;
  let requestedPath = "";
  class VisibleMessageObserver {
    constructor(callback: IntersectionObserverCallback, options?: IntersectionObserverInit) {
      observeCallback = callback;
      observedRoot = options?.root;
    }
    observe() {}
    disconnect() {}
    unobserve() {}
    takeRecords() { return []; }
  }
  Object.defineProperty(globalThis, "IntersectionObserver", { configurable: true, value: VisibleMessageObserver });
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body));
    requestedPath = request.path;
    return new Response(JSON.stringify({
      status: 200,
      headers: {},
      body: JSON.stringify({ inlineImages: [{ index: 0, mediaType: "image/png", data: "c2Nyb2xsLXJvb3Q=" }] }),
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const imageMessage: StoredMessage = { Seq: 6, Attachments: ["browser-upload/scroll-root/reference.png"], Message: { role: "user", content: "inspect after scroll" } };
    await act(async () => {
      root.render(createElement(Conversation, props("scroll-root-session", [imageMessage], [])));
      await Promise.resolve();
    });
    assert.equal(observedRoot, container.querySelector(".messages"));
    assert.equal(requestedPath, "");
    await act(async () => {
      observeCallback?.([{ isIntersecting: true } as IntersectionObserverEntry], {} as IntersectionObserver);
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    assert.equal(requestedPath, "/api/v1/sessions/scroll-root-session/messages/6?includeInlineImages=1");
    assert.equal(container.querySelector<HTMLImageElement>(".message-attachment-preview img")?.getAttribute("src"), "data:image/png;base64,c2Nyb2xsLXJvb3Q=");
  } finally {
    globalThis.fetch = originalFetch;
    if (originalObserver) Object.defineProperty(globalThis, "IntersectionObserver", originalObserver);
    else Reflect.deleteProperty(globalThis, "IntersectionObserver");
    act(() => root.unmount()); container.remove();
  }
});

test("conversation identifies legacy image references that have no stored bytes", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const originalFetch = globalThis.fetch;
  const originalObserver = Object.getOwnPropertyDescriptor(globalThis, "IntersectionObserver");
  Object.defineProperty(globalThis, "IntersectionObserver", { configurable: true, value: undefined });
  globalThis.fetch = async () => new Response(JSON.stringify({
    status: 200,
    headers: {},
    body: JSON.stringify({ inlineImages: [] }),
  }), { status: 200, headers: { "Content-Type": "application/json" } });
  try {
    const imageMessage: StoredMessage = { Seq: 5, Attachments: ["browser-upload/legacy/reference.png"], Message: { role: "user", content: "legacy image" } };
    await act(async () => {
      root.render(createElement(Conversation, props("legacy-session", [imageMessage], [])));
      await new Promise((resolve) => setTimeout(resolve, 100));
    });
    assert.match(container.textContent || "", /Image bytes unavailable/);
    assert.match(container.textContent || "", /reference.png/);
  } finally {
    globalThis.fetch = originalFetch;
    if (originalObserver) Object.defineProperty(globalThis, "IntersectionObserver", originalObserver);
    else Reflect.deleteProperty(globalThis, "IntersectionObserver");
    act(() => root.unmount()); container.remove();
  }
});

test("a failed markdown chunk retains the original text and can retry", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let attempts = 0;
  const loader = async () => {
    attempts++;
    if (attempts === 1) throw new Error("chunk unavailable");
    return { MarkdownMessage: ({ content }: { content: string }) => createElement("p", null, `formatted: ${content}`) };
  };
  await act(async () => {
    root.render(createElement(MessageContent, { content: "unsent-safe response", loader }));
    await Promise.resolve();
  });
  assert.match(container.textContent || "", /original text is retained/);
  assert.equal(container.querySelector("pre")?.textContent, "unsent-safe response");
  await act(async () => {
    container.querySelector<HTMLButtonElement>("button")?.click();
    await Promise.resolve();
  });
  assert.equal(container.textContent, "formatted: unsent-safe response");
  assert.equal(attempts, 2);
  act(() => root.unmount()); container.remove();
});

test("activity details stay session scoped and preserve a reader's scroll position", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  Object.defineProperty(HTMLElement.prototype, "scrollHeight", { configurable: true, get() { return 500; } });
  Object.defineProperty(HTMLElement.prototype, "clientHeight", { configurable: true, get() { return 100; } });
  act(() => root.render(createElement(Conversation, props("a", [message(1, "assistant", "hello")], [event(3, "a"), event(1, "a"), event(2, "b")]))));
  const scroller = container.querySelector(".messages") as HTMLDivElement;
  assert.equal(container.querySelectorAll(".activity-row").length, 2);
  assert.match(container.querySelector(".activity-row summary")?.textContent || "", /Tool · read/);
  const details = container.querySelector(".activity-row") as HTMLDetailsElement;
  assert.equal(details.open, false);
  details.open = true;
  assert.ok(details.querySelector("pre"));
  assert.equal(scroller.scrollTop, 500);
  scroller.scrollTop = 0;
  act(() => scroller.dispatchEvent(new Event("scroll")));
  act(() => root.render(createElement(Conversation, props("a", [message(1, "assistant", "hello"), message(2, "assistant", "new")], [event(1, "a")]))));
  assert.equal(scroller.scrollTop, 0);
  const latest = container.querySelector<HTMLButtonElement>(".latest-message-button");
  assert.ok(latest);
  act(() => latest.click());
  assert.equal(scroller.scrollTop, 500);
  act(() => root.unmount()); container.remove();
});

test("session cancellation events appear in the activity stream", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Conversation, props("a", [], [event(4, "a", "cancel", "{\"session\":\"a\"}")]))));
  assert.equal(container.querySelectorAll('.activity-row[data-event-id="4"]').length, 1);
  assert.match(container.querySelector('.activity-row[data-event-id="4"] summary')?.textContent || "", /Run cancellation requested/);
  act(() => root.unmount()); container.remove();
});

test("completed, failed, and interrupted runs are distinct", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const run = (status: string): Run => ({ ID: status, SessionID: "a", Status: status, Prompt: "p", CWD: "/repo", Error: status === "failed" ? "provider rejected" : "", UpdatedAt: 1 });
  // A quiet completion has no card in the thread: the heading already says so.
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), runs: [run("completed")] })));
  assert.equal(container.querySelector(".run-state"), null);
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), runs: [run("failed")] })));
  assert.match(container.textContent || "", /Failed/);
  assert.match(container.textContent || "", /retryability is not reported/);
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), runs: [run("interrupted_unknown")] })));
  assert.match(container.textContent || "", /Outcome unknown/);
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), runs: [run("cancelled")] })));
  assert.equal(container.querySelector(".run-state strong")?.textContent, "Stopped");
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), runs: [run("pending")] })));
  assert.equal(container.querySelector(".run-state strong")?.textContent, "Waiting");
  act(() => root.unmount()); container.remove();
});

test("a running run waiting on the user's answer says so in the thread", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const run: Run = { ID: "r", SessionID: "a", Status: "running", Prompt: "p", CWD: "/repo", Error: "", UpdatedAt: 1 };
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), runs: [run], waitingForYou: true })));
  const card = container.querySelector(".run-state");
  assert.ok(card?.classList.contains("needs-you"));
  assert.equal(card?.querySelector("strong")?.textContent, "Waiting for you");
  assert.ok(container.querySelector("button.run-cancel"), "the run can still be stopped");
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), runs: [run] })));
  assert.equal(container.querySelector(".run-state strong")?.textContent, "Running");
  act(() => root.unmount()); container.remove();
});

test("counts use the singular for one, and the latest-message button is translated and labelled", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const call: StoredMessage = { Seq: 1, Message: { role: "assistant", content: "", tool_calls: [{ id: "c1", type: "function", function: { name: "read", arguments: "{}" } }] } };
  await act(async () => {
    root.render(createElement(Conversation, props("plural", [call], [event(9, "plural")])));
    await new Promise((resolve) => setTimeout(resolve, 10));
  });
  assert.equal(container.querySelector(".message-tool-batch-count")?.textContent, "1 tool");
  assert.equal(container.querySelector(".activity-log-details summary small")?.textContent, "1 record");
  const scroller = container.querySelector<HTMLElement>(".messages")!;
  Object.defineProperty(scroller, "scrollHeight", { configurable: true, value: 1000 });
  Object.defineProperty(scroller, "clientHeight", { configurable: true, value: 100 });
  scroller.scrollTop = 0;
  await act(async () => { scroller.dispatchEvent(new Event("scroll")); });
  const latest = container.querySelector<HTMLButtonElement>(".latest-message-button");
  assert.ok(latest);
  assert.equal(latest.getAttribute("aria-label"), "Scroll to the latest message");
  assert.equal(latest.querySelector(".latest-message-label")?.textContent, "Latest");
  assert.equal(latest.querySelector("svg")?.getAttribute("aria-hidden"), "true");
  act(() => root.unmount()); container.remove();
});

test("editing the latest prompt is an action on that prompt, and a continued reply drops its second name line", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const edits: string[] = [];
  await act(async () => {
    root.render(createElement(Conversation, {
      ...props("edit", [message(1, "user", "first"), message(2, "assistant", "one"), message(3, "user", "second"), message(4, "assistant", "two"), message(5, "assistant", "three")], []),
      onEditResend: (text: string) => { edits.push(text); },
    }));
    await new Promise((resolve) => setTimeout(resolve, 10));
  });
  assert.equal(container.querySelector(".message-edit"), null);
  const buttons = container.querySelectorAll<HTMLButtonElement>("button[aria-label='Edit latest prompt']");
  assert.equal(buttons.length, 1);
  assert.equal(buttons[0].closest("article")?.getAttribute("data-message-seq"), "3");
  act(() => buttons[0].click());
  assert.deepEqual(edits, ["second"]);
  const names = (seq: number) => container.querySelector(`[data-message-seq="${seq}"] .message-byline > span`);
  assert.equal(names(4)?.classList.contains("sr-only"), false);
  assert.equal(names(5)?.classList.contains("sr-only"), true);
  act(() => root.unmount()); container.remove();
});

test("running runs expose a stop action and settled runs do not", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const cancelCalls: string[] = [];
  const run: Run = { ID: "run-active", SessionID: "a", Status: "running", Prompt: "p", CWD: "/repo", Error: "", UpdatedAt: 1 };
  act(() => root.render(createElement(Conversation, {
    ...props("a", [], []),
    runs: [run],
    onCancelRun(runID: string) { cancelCalls.push(runID); },
  })));
  const stop = container.querySelector<HTMLButtonElement>("button.run-cancel");
  assert.ok(stop);
  assert.equal(stop.textContent, "Stop current run");
  assert.equal(stop.type, "button");
  act(() => stop.click());
  assert.deepEqual(cancelCalls, ["run-active"]);

  act(() => root.render(createElement(Conversation, {
    ...props("a", [], []),
    runs: [{ ...run, Status: "cancelled" }],
    onCancelRun(runID: string) { cancelCalls.push(runID); },
  })));
  assert.equal(container.querySelector("button.run-cancel"), null);
  act(() => root.unmount()); container.remove();
});

test("only a safely bounded failed goal exposes an explicit resume action", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const resumed: string[] = [];
  const resumable: Run = { ID: "run-limited", SessionID: "a", Status: "failed", Prompt: "goal", Goal: "finish the goal", DoneCmd: "test -f ready.txt", StopReason: "max-turns", MaxTurns: 2, CWD: "/repo", Error: "turn limit", UpdatedAt: 2 };
  act(() => root.render(createElement(Conversation, {
    ...props("a", [], []),
    runs: [resumable],
    onResumeRun(runID: string) { resumed.push(runID); },
  })));
  const resume = container.querySelector<HTMLButtonElement>("button.run-resume");
  assert.ok(resume);
  assert.equal(resume.textContent, "Resume goal");
  act(() => resume.click());
  assert.deepEqual(resumed, ["run-limited"]);

  act(() => root.render(createElement(Conversation, {
    ...props("a", [], []),
    runs: [{ ...resumable, ID: "unknown", StopReason: "cancelled" }],
  })));
  assert.equal(container.querySelector("button.run-resume"), null);
  act(() => root.render(createElement(Conversation, {
    ...props("a", [], []),
    runs: [{ ...resumable, ID: "missing-plan", DoneCmd: "" }],
  })));
  assert.equal(container.querySelector("button.run-resume"), null);
  act(() => root.unmount()); container.remove();
});

test("unknown event payloads remain inert text and tool calls stay collapsible", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const withToolCall: StoredMessage = { Seq: 2, Message: { role: "assistant", content: "", tool_calls: [{ id: "call1", type: "function", function: { name: "read_file", arguments: "{\"path\":\"main.go\"}" } }] } };
  const unknown = { ...event(8, "a"), type: "future-event", payload: "{\"html\":\"<script>window.pwned=1</script>\"}" };
  act(() => root.render(createElement(Conversation, { ...props("a", [withToolCall], [unknown]), messages: [withToolCall] })));
  assert.match(container.textContent || "", /future-event/);
  assert.equal(container.querySelector("script"), null);
  const toolDetails = container.querySelector("details.message-tool-call") as HTMLDetailsElement;
  assert.ok(toolDetails);
  assert.equal(toolDetails.open, false);
  toolDetails.open = true;
  assert.match(toolDetails.textContent || "", /main.go/);
  act(() => root.unmount()); container.remove();
});

test("history truncation and transport failure have different notices", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), eventHistoryState: "incomplete" })));
  assert.match(container.textContent || "", /10,000-row paging limit/);
  act(() => root.render(createElement(Conversation, { ...props("a", [], []), eventHistoryState: "failed" })));
  assert.match(container.textContent || "", /could not be loaded/);
  assert.doesNotMatch(container.textContent || "", /10,000-row paging limit/);
  act(() => root.unmount()); container.remove();
});

test("search opens the exact durable tool-intent metadata without inventing command output", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const handled: boolean[] = [];
  act(() => root.render(createElement(Conversation, {
    ...props("a", [], []),
    jumpTarget: { sessionId: "a", intentId: "intent-7", runId: "run-2", tool: "read_file", actor: "assistant", outcome: "completed", updatedAt: 10, snippet: "read_file completed", term: "read_file" },
    onJumpHandled(found: boolean) { handled.push(found); },
  })));
  assert.match(container.textContent || "", /Selected tool-intent record/);
  assert.match(container.textContent || "", /read_file/);
  assert.match(container.textContent || "", /Command output is not stored in this record/);
  assert.equal(container.querySelector(".conversation-search-match mark")?.textContent, "read_file");
  assert.equal(container.querySelector("[data-intent-id='intent-7']")?.classList.contains("search-target-highlight"), true);
  assert.deepEqual(handled, [true]);
  act(() => root.unmount()); container.remove();
});

test("search can focus the first stored message at sequence zero", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const handled: boolean[] = [];
  act(() => root.render(createElement(Conversation, {
    ...props("a", [message(0, "user", "first prompt")], []),
    jumpTarget: { sessionId: "a", seq: 0, snippet: "first prompt", term: "first" },
    onJumpHandled(found: boolean) { handled.push(found); },
  })));
  assert.equal(container.querySelector('[data-message-seq="0"]')?.classList.contains("search-target-highlight"), true);
  assert.deepEqual(handled, [true]);
  act(() => root.unmount()); container.remove();
});

test("search reveals only the matched tool result", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const assistant: StoredMessage = { Seq: 1, Message: { role: "assistant", content: "", tool_calls: [
    { id: "call-1", type: "function", function: { name: "read_file", arguments: "{}" } },
    { id: "call-2", type: "function", function: { name: "read_file", arguments: "{}" } },
  ] } };
  const matched: StoredMessage = { Seq: 2, Message: { role: "tool", name: "read_file", tool_call_id: "call-1", content: "matched output" } };
  const unrelated: StoredMessage = { Seq: 3, Message: { role: "tool", name: "read_file", tool_call_id: "call-2", content: "other output" } };
  act(() => root.render(createElement(Conversation, {
    ...props("a", [assistant, matched, unrelated], []),
    jumpTarget: { sessionId: "a", seq: 2, snippet: "matched output", term: "matched" }, onJumpHandled() {},
  })));
  const matchedResult = container.querySelector<HTMLElement>('[data-message-seq="2"]');
  assert.equal(matchedResult?.closest<HTMLDetailsElement>("details.message-tool-call")?.open, true);
  assert.equal(container.querySelector<HTMLDetailsElement>("details.message-tool-batch")?.open, true);
  assert.equal(container.querySelectorAll<HTMLDetailsElement>("details.message-tool-call")[1]?.open, false);
  act(() => root.unmount()); container.remove();
});

test("searching assistant prose keeps unrelated tool calls folded", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const assistant: StoredMessage = { Seq: 3, Message: { role: "assistant", content: "answer to find", tool_calls: [{ id: "c1", type: "function", function: { name: "read_file", arguments: "large input" } }] } };
  act(() => root.render(createElement(Conversation, { ...props("a", [assistant], []), jumpTarget: { sessionId: "a", seq: 3, snippet: "answer to find", term: "answer" }, onJumpHandled() {} })));
  assert.equal(container.querySelector<HTMLDetailsElement>('[data-message-seq="3"] details.message-tool-call')?.open, false);
  act(() => root.unmount()); container.remove();
});

test("Branch from here appears on user and assistant messages, not on tool results", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const forkButton = (seq: number) => container.querySelector(`[data-message-seq="${seq}"] button[aria-label="Branch from here"]`);
  await act(async () => {
    root.render(createElement(Conversation, {
      ...props("a", [message(1, "user", "ask"), message(2, "assistant", "answer"), message(3, "tool", "output")], []),
      onFork() {},
    }));
    await new Promise((resolve) => setTimeout(resolve, 30));
  });
  assert.ok(forkButton(1), "user message has the fork action");
  assert.ok(forkButton(2), "assistant message has the fork action");
  assert.equal(forkButton(3), null, "tool result has no fork action");
  act(() => root.unmount()); container.remove();
});

test("Rewind to here appears only on user messages that are not the first and when no run is active", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const rewindButton = (seq: number) => container.querySelector(`[data-message-seq="${seq}"] button[aria-label="Rewind to here"]`);
  const messages = [message(0, "user", "first request"), message(1, "assistant", "first answer"), message(2, "user", "second request"), message(3, "assistant", "second answer")];
  try {
    await act(async () => {
      root.render(createElement(Conversation, {
        ...props("a", messages, []),
        onRewindTo() {},
        canRegenerate: true,
      }));
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    assert.equal(rewindButton(0), null, "the first message cannot be rewound");
    assert.equal(rewindButton(3), null, "assistant messages have no rewind action");
    assert.ok(rewindButton(2), "a later user message offers Rewind to here");

    await act(async () => {
      root.render(createElement(Conversation, {
        ...props("a", messages, []),
        onRewindTo() {},
        canRegenerate: false,
      }));
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    assert.equal(rewindButton(2), null, "the action is hidden while a run is active");
  } finally {
    act(() => root.unmount()); container.remove();
  }
});

test("Second opinion appears only on assistant messages and posts the preceding request", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const originalFetch = globalThis.fetch;
  const posts: Array<{ path: string; body: string }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body));
    posts.push({ path: request.path, body: request.body });
    return new Response(JSON.stringify({ status: 200, headers: {}, body: JSON.stringify({ items: [{ model: "m2", content: "ok" }] }) }), { status: 200 });
  };
  try {
    const messages = [message(1, "user", "explain recursion"), message(2, "assistant", "A function that calls itself.")];
    await act(async () => {
      root.render(createElement(Conversation, {
        ...props("a", messages, []),
        onSecondOpinionQuote() {},
        opinionModels: [
          { id: "m1", name: "Current", group: "g" },
          { id: "m2", name: "Other", group: "g" },
        ],
        currentModel: "m1",
      }));
      await new Promise((resolve) => setTimeout(resolve, 30));
    });
    assert.equal(container.querySelector('[data-message-seq="1"] button[aria-label="Second opinion"]'), null, "user message has none");
    const trigger = container.querySelector<HTMLButtonElement>('[data-message-seq="2"] button[aria-label="Second opinion"]');
    assert.ok(trigger, "assistant message has the second-opinion action");
    await act(async () => { trigger.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const dialog = document.querySelector("dialog.opinion-dialog")!;
    assert.ok(dialog, "the dialog opens");
    assert.equal(container.querySelector("dialog.opinion-dialog"), null, "the dialog is portalled out of the message byline");
    assert.equal(dialog.closest(".message-byline"), null, "byline styles cannot leak into the dialog");
    const textarea = dialog.querySelector("textarea")!;
    assert.match(textarea.value, /explain recursion/, "the preceding request is included");
    assert.match(textarea.value, /A function that calls itself/, "the reply is included");
  } finally {
    globalThis.fetch = originalFetch;
    act(() => root.unmount()); container.remove();
  }
});

test("an answer the server marked as cut off shows a note and drafts a continue request", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const drafted: string[] = [];
  const answer: StoredMessage = { Seq: 2, Message: { role: "assistant", content: "partial" }, Meta: { finish_reason: "length", uncertain: [{ code: "truncated" }] } };
  await act(async () => {
    root.render(createElement(Conversation, { ...props("uncertain", [message(1, "user", "hi"), answer, message(3, "assistant", "fine")], []), onDraftPrompt: (text: string) => drafted.push(text) }));
  });
  const notes = container.querySelectorAll(".message-uncertain");
  assert.equal(notes.length, 1, "only the marked answer gets a note");
  assert.equal(notes[0].closest("article")?.getAttribute("data-message-seq"), "2");
  assert.match(notes[0].textContent ?? "", /May be cut off/);
  const button = [...notes[0].querySelectorAll("button")].find((item) => item.textContent === "Ask to continue");
  assert.ok(button);
  await act(async () => { button.dispatchEvent(new MouseEvent("click", { bubbles: true })); });
  assert.equal(drafted.length, 1);
  act(() => root.unmount()); container.remove();
});

test("a failed tool result is labelled and the note opens it", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const call: StoredMessage = { Seq: 1, Message: { role: "assistant", content: "", tool_calls: [{ id: "c1", type: "function", function: { name: "bash", arguments: "{}" } }] } };
  const result: StoredMessage = { Seq: 2, Message: { role: "tool", content: "exit 1", tool_call_id: "c1", name: "bash" }, Meta: { is_error: true, exit_code: 1 } };
  const answer: StoredMessage = { Seq: 3, Message: { role: "assistant", content: "done" }, Meta: { uncertain: [{ code: "tool_failed" }] } };
  await act(async () => { root.render(createElement(Conversation, props("toolfail", [call, result, answer], []))); });
  const failed = container.querySelector("[data-tool-failed]");
  assert.equal(failed?.textContent, "Failed");
  const button = [...container.querySelectorAll(".message-uncertain button")].find((item) => item.textContent === "Show the failed tool");
  assert.ok(button);
  const callDetails = failed?.closest("details") as HTMLDetailsElement | null;
  assert.equal(callDetails?.open, false);
  dom.window.HTMLElement.prototype.scrollIntoView = function () {};
  await act(async () => { button.dispatchEvent(new MouseEvent("click", { bubbles: true })); });
  assert.equal(callDetails?.open, true);
  act(() => root.unmount()); container.remove();
});

test("the run footer follows the server's resume answer", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const failed: Run = { ID: "r1", SessionID: "a", Status: "failed", Prompt: "p", CWD: "/repo", Error: "goal completion condition was not met", UpdatedAt: 1 };
  const render = async (resume: RunDetail["resume"]) => {
    const onLoadRunDetail = async () => ({ run: failed, intents: [], duration_ms: 0, pending: 0, tool_counts: {}, resume }) as RunDetail;
    await act(async () => {
      root.render(createElement(Conversation, { ...props("a", [], []), runs: [{ ...failed, UpdatedAt: Math.random() }], onLoadRunDetail }));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
  };
  await render({ eligible: true });
  assert.ok(container.querySelector(".run-resume"), "an eligible run offers Resume goal even without the goal fields on the list row");
  assert.doesNotMatch(container.textContent || "", /retryability is not reported/);
  await render({ eligible: false, reason: "session_busy" });
  assert.equal(container.querySelector(".run-resume"), null);
  assert.match(container.textContent || "", /another run in this conversation/);
  await render({ eligible: false, reason: "not_turn_limit" });
  assert.equal(container.querySelector(".run-resume"), null);
  assert.equal(container.querySelector(".run-resume-why"), null);
  act(() => root.unmount()); container.remove();
});
