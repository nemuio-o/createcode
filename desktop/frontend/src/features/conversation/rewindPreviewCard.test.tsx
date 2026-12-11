import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import RewindPreviewCard from "./rewindPreviewCard.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

const response = (payload: unknown) => new Response(JSON.stringify(payload), { status: 200 });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }
const button = (container: HTMLElement, text: string) =>
  [...container.querySelectorAll<HTMLButtonElement>("button")].find((node) => node.textContent?.includes(text));

test("the preview lists removed messages and changed files, then rewinds messages only", async () => {
  const originalFetch = globalThis.fetch;
  const posts: Array<{ path: string; body: unknown }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    if (request.method === "POST" && request.path.endsWith("/rewind")) {
      const body = JSON.parse(request.body || "{}");
      posts.push({ path: request.path, body });
      if (body.dryRun) {
        return response({ status: 200, body: JSON.stringify({
          removed_messages: 3,
          changed_files: [{ path: "src/a.ts", action: "modified" }, { path: "scratch.txt", action: "deleted" }],
          conversation_only: false,
          dry_run: true,
        }), headers: {} });
      }
      return response({ status: 200, body: JSON.stringify({
        removed_messages: 3, files_skipped: true, conversation_only: true, dry_run: false,
      }), headers: {} });
    }
    return response({ status: 200, body: "{}", headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let done: unknown;
  try {
    await act(async () => root.render(createElement(RewindPreviewCard, { sessionID: "s/1", message: 4, onCancel() {}, onDone(value: unknown) { done = value; } })));
    await flush();
    assert.match(container.textContent || "", /3 message\(s\) will be removed/);
    assert.match(container.textContent || "", /src\/a\.ts/);
    assert.match(container.textContent || "", /scratch\.txt/);
    assert.deepEqual(posts[0].body, { message: 4, dryRun: true, mode: "both" });
    assert.equal(posts[0].path, "/api/v1/sessions/s%2F1/rewind");

    await act(async () => button(container, "Conversation only")!.click());
    await flush();
    assert.deepEqual(posts[1].body, { message: 4, mode: "conversation" });
    assert.ok(done, "onDone runs after the real rewind");
    assert.match(container.textContent || "", /Rewind completed/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("a dry-run failure shows retry instead of the choices", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => response({ status: 500, body: JSON.stringify({ detail: "session busy" }), headers: {} });
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(RewindPreviewCard, { sessionID: "s", message: 0, onCancel() {}, onDone() {} })));
    await flush();
    assert.match(container.textContent || "", /session busy/);
    assert.ok(button(container, "Retry"));
    assert.equal(button(container, "Conversation only"), undefined);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
