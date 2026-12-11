import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import CheckpointRestoreDialog from "./CheckpointRestoreDialog.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
dom.window.HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
const response = (payload: unknown) => new Response(JSON.stringify(payload), { status: 200 });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }

test("previews exact file actions and applies only the reviewed revision", async () => {
  const originalFetch = globalThis.fetch;
  const requests: { method: string; path: string; body?: string }[] = [];
  const preview = { revision: "revision-1", items: [
    { path: "src/app.ts", existed: true, action: "modified" },
    { path: "new.txt", existed: false, action: "deleted" },
  ] };
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    requests.push(request);
    if (request.method === "POST") return response({ status: 200, body: JSON.stringify({ restored: 1, deleted: 1 }), headers: {} });
    return response({ status: 200, body: JSON.stringify(preview), headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let applied = 0;
  try {
    await act(async () => root.render(createElement(CheckpointRestoreDialog, { sessionID: "session/1", cwd: "C:/work/demo", onClose() {}, onApplied() { applied++; } })));
    await flush();
    assert.match(container.textContent || "", /src\/app\.ts/);
    assert.match(container.textContent || "", /Delete file created by this session/);
    assert.match(container.textContent || "", /Files changed directly by shell commands are not included/);
    const apply = container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply")!;
    assert.equal(apply.disabled, false);
    await act(async () => apply.click());
    assert.equal(applied, 1);
    assert.equal(requests.filter((request) => request.method === "POST").length, 1);
    const post = requests.find((request) => request.method === "POST")!;
    assert.equal(post.path, "/api/v1/sessions/session%2F1/revert");
    assert.deepEqual(JSON.parse(post.body || "{}"), { cwd: "C:/work/demo", expectedRevision: "revision-1", selectedPaths: ["src/app.ts", "new.txt"] });
    assert.match(container.textContent || "", /Restore completed/);
    assert.match(container.textContent || "", /1 file\(s\) restored; 1 created file\(s\) deleted\./);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("restores only checked files and leaves other previewed files untouched", async () => {
  const originalFetch = globalThis.fetch;
  let posted: { body?: string } | undefined;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    if (request.method === "POST") { posted = request; return response({ status: 200, body: JSON.stringify({ restored: 1, deleted: 0 }), headers: {} }); }
    return response({ status: 200, body: JSON.stringify({ revision: "r1", items: [
      { path: "keep.txt", existed: true, action: "modified" },
      { path: "restore.txt", existed: true, action: "modified" },
    ] }), headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(CheckpointRestoreDialog, { sessionID: "s1", cwd: "/repo", onClose() {}, onApplied() {} })));
    await flush();
    const checkboxes = [...container.querySelectorAll<HTMLInputElement>(".checkpoint-restore-file input")];
    assert.equal(checkboxes.length, 2);
    await act(async () => checkboxes[0].click());
    assert.match(container.textContent || "", /1 of 2 file\(s\) selected/);
    const apply = container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply")!;
    assert.match(apply.textContent || "", /Restore 1 selected file/);
    await act(async () => apply.click());
    assert.deepEqual(JSON.parse(posted?.body || "{}"), { cwd: "/repo", expectedRevision: "r1", selectedPaths: ["restore.txt"] });
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("a partial restore is never retried automatically and shows only the remaining file", async () => {
  const originalFetch = globalThis.fetch;
  const methods: string[] = [];
  let getCount = 0;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string };
    methods.push(request.method);
    if (request.method === "POST") return response({ status: 500, body: JSON.stringify({ detail: "Restore stopped after restoring 1 and deleting 0 file(s). Review the refreshed preview before trying again." }), headers: {} });
    getCount++;
    return response({ status: 200, body: JSON.stringify(getCount === 1
      ? { revision: "revision-1", items: [
          { path: "a.txt", existed: true, action: "modified" },
          { path: "z/blocked.txt", existed: true, action: "restored" },
        ] }
      : { revision: "revision-2", items: [{ path: "z/blocked.txt", existed: true, action: "restored" }] }), headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(CheckpointRestoreDialog, { sessionID: "s1", cwd: "/repo", onClose() {}, onApplied() {} })));
    await flush();
    await act(async () => container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply")!.click());
    assert.match(container.textContent || "", /z\/blocked\.txt/);
    assert.match(container.textContent || "", /may be partial or unknown/);
    assert.equal(container.querySelectorAll(".checkpoint-restore-warning").length, 1, "the incident warning replaces the general multi-file caution");
    assert.doesNotMatch(container.textContent || "", /Files are restored one at a time/);
    assert.deepEqual(Array.from(container.querySelectorAll(".checkpoint-restore-list code")).map((node) => node.textContent), ["z/blocked.txt"]);
    assert.equal(methods.filter((method) => method === "POST").length, 1);
    assert.deepEqual(methods, ["GET", "POST", "GET"]);
    assert.equal(container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply")?.disabled, false);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("a lost response refreshes the committed state without replaying restore", async () => {
  const originalFetch = globalThis.fetch;
  const methods: string[] = [];
  let getCount = 0;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string };
    methods.push(request.method);
    if (request.method === "POST") throw new TypeError("connection lost after restore commit");
    getCount++;
    return response({ status: 200, body: JSON.stringify(getCount === 1
      ? { revision: "revision-1", items: [{ path: "a.txt", existed: true, action: "modified" }] }
      : { revision: "revision-2", items: [{ path: "a.txt", existed: true, action: "" }] }), headers: {} });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  let applied = 0;
  try {
    await act(async () => root.render(createElement(CheckpointRestoreDialog, { sessionID: "s1", cwd: "/repo", onClose() {}, onApplied() { applied++; } })));
    await flush();
    await act(async () => container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply")!.click());
    assert.match(container.textContent || "", /connection lost after restore commit/);
    assert.match(container.textContent || "", /may be partial or unknown/);
    assert.match(container.textContent || "", /No saved file changes need restoring/);
    assert.deepEqual(methods, ["GET", "POST", "GET"]);
    assert.equal(applied, 0);
    assert.equal(container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply")?.disabled, true);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("unsaved editor state blocks the restore action while keeping the preview visible", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => response({ status: 200, body: JSON.stringify({ revision: "r", items: [{ path: "a.txt", existed: true, action: "modified" }] }), headers: {} });
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(CheckpointRestoreDialog, { sessionID: "s1", cwd: "/repo", blockedReason: "Save editor changes first.", onClose() {}, onApplied() {} })));
    await flush();
    assert.match(container.textContent || "", /Save editor changes first/);
    assert.equal(container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply")?.disabled, true);
    assert.match(container.textContent || "", /a\.txt/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
