import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { RewindToHereButton } from "./messageActionControls.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

const response = (payload: unknown) => new Response(JSON.stringify(payload), { status: 200 });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }
const button = (container: HTMLElement, text: string) =>
  [...container.querySelectorAll<HTMLButtonElement>("button")].find((node) => node.textContent?.includes(text));

test("Rewind to here opens the preview and rewinds to just before the message", async () => {
  const originalFetch = globalThis.fetch;
  const posts: Array<{ path: string; body: unknown }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    if (request.method === "POST" && request.path.endsWith("/rewind")) {
      const body = JSON.parse(request.body || "{}");
      posts.push({ path: request.path, body });
      if (body.dryRun)
        return response({ status: 200, body: JSON.stringify({ removed_messages: 2, changed_files: [{ path: "src/a.ts", action: "modified" }], conversation_only: false, dry_run: true }), headers: {} });
      return response({ status: 200, body: JSON.stringify({ removed_messages: 2, files_skipped: true, conversation_only: true, dry_run: false }), headers: {} });
    }
    return response({ status: 200, body: "{}", headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let rewound = 0;
  try {
    await act(async () => root.render(createElement(RewindToHereButton, { sessionID: "s1", targetSeq: 3, onRewound: () => { rewound += 1; } })));
    const open = container.querySelector<HTMLButtonElement>('[aria-label="Rewind to here"]');
    assert.ok(open, "the rewind action is an icon button with an aria-label");
    await act(async () => open!.click());
    await flush();
    assert.match(container.textContent || "", /2 message\(s\) will be removed/);
    assert.deepEqual(posts[0].body, { message: 3, dryRun: true, mode: "both" });
    const only = button(container, "Conversation only");
    assert.ok(only);
    await act(async () => only!.click());
    await flush();
    assert.deepEqual(posts[1].body, { message: 3, mode: "conversation" });
    assert.equal(rewound, 1, "onRewound runs after the rewind completes");
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("Rewind to here cancels without making a real rewind request", async () => {
  const originalFetch = globalThis.fetch;
  const posts: Array<{ body: unknown }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string; body?: string };
    if (request.path.endsWith("/rewind")) {
      const body = JSON.parse(request.body || "{}");
      posts.push({ body });
      return response({ status: 200, body: JSON.stringify({ removed_messages: 3, conversation_only: false, dry_run: Boolean((body as { dryRun?: boolean }).dryRun) }), headers: {} });
    }
    return response({ status: 200, body: "{}", headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let rewound = 0;
  try {
    await act(async () => root.render(createElement(RewindToHereButton, { sessionID: "s1", targetSeq: 5, onRewound: () => { rewound += 1; } })));
    const open = container.querySelector<HTMLButtonElement>('[aria-label="Rewind to here"]');
    assert.ok(open);
    await act(async () => open!.click());
    await flush();
    const cancel = button(container, "Cancel");
    assert.ok(cancel);
    await act(async () => cancel!.click());
    assert.equal(posts.length, 1, "only the dry run was sent");
    assert.equal(rewound, 0);
    const opener = () => container.querySelector<HTMLButtonElement>('[aria-label="Rewind to here"]');
    assert.ok(opener(), "the icon button is shown again");
    assert.equal(document.activeElement, opener(), "and has the focus");
    await act(async () => opener()!.click());
    await flush();
    (document.activeElement as HTMLElement).blur();
    await act(async () => { document.body.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })); });
    assert.equal(document.activeElement, opener(), "Escape cancels wherever the focus is");
    assert.equal(rewound, 0);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
