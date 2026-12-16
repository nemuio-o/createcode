import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import Workspace from "./Workspace.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  IS_REACT_ACT_ENVIRONMENT: true,
});
dom.window.HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };

type APIRequest = { method: string; path: string; body?: string };
function envelope(value: unknown, headers: Record<string, string> = {}) {
  return new Response(JSON.stringify({ status: 200, body: JSON.stringify(value), headers }), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}
async function flush() {
  await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
}

test("Workspace blocks checkpoint restore while an editor has unsaved changes", async () => {
  const originalFetch = globalThis.fetch;
  const requests: APIRequest[] = [];
  globalThis.fetch = async (input, init) => {
    const url = new URL(String(input), "http://localhost");
    if (url.pathname === "/desktop-api/drafts")
      return new Response("[]", { status: 200, headers: { "Content-Type": "application/json" } });
    if (url.pathname === "/desktop-api/request") {
      const request = JSON.parse(String(init?.body)) as APIRequest;
      requests.push(request);
      const path = request.path.split("?", 1)[0];
      if (request.method === "GET" && path === "/api/v1/fs/tree")
        return envelope({ items: [{ path: "notes.txt", name: "notes.txt", directory: false }] });
      if (request.method === "GET" && path === "/api/v1/fs")
        return envelope({ body: "saved contents", headers: { ETag: "file-revision-1" } });
      if (request.method === "GET" && path === "/api/v1/sessions/session-1/checkpoints")
        return envelope({ revision: "checkpoint-revision-1", items: [
          { path: "notes.txt", existed: true, action: "modified" },
        ] });
      return envelope({});
    }
    return new Response("Not found", { status: 404 });
  };

  // These tests start with the panels already open; an unsaved layout is read from the empty key.
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: dom.window.localStorage });
  localStorage.setItem("", JSON.stringify({ panels: ["Files", "Git", "Shell", "Diff:*"], tab: "Files" }));
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(Workspace, {
      sessionID: "session-1",
      onReply() {},
      connected: true,
      server: "http://isolated.test",
      cwd: "/synthetic-workspace",
      version: 1,
      restore: false,
      visible: true,
      changes: [],
      diff: "",
      events: [],
      error: null,
      loading: false,
      onRefresh() {},
      onHide() {},
      width: 360,
      onWidth() {},
    })));
    await flush();

    const file = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("notes.txt"));
    assert.ok(file, "synthetic file is visible in the workspace tree");
    await act(async () => { file.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const editor = container.querySelector<HTMLTextAreaElement>('[aria-label="Edit notes.txt"]');
    assert.ok(editor, "opening the file displays its editor");
    const propsKey = Object.keys(editor).find((name) => name.startsWith("__reactProps$"));
    const props = propsKey ? (editor as unknown as Record<string, { onChange?: (event: { target: { value: string } }) => void }>)[propsKey] : undefined;
    assert.ok(props?.onChange, "editor exposes its React change handler");
    await act(async () => { props.onChange!({ target: { value: "unsaved edit" } }); });

    assert.equal(container.querySelector('[aria-label="Restore files to before this thread"]'), null,
      "the irreversible restore is not a tool button next to Refresh");
    const more = container.querySelector<HTMLButtonElement>('[aria-label="More workspace actions"]');
    assert.ok(more, "the caption has a menu for further actions");
    await act(async () => { more.click(); });
    assert.equal(more.getAttribute("aria-expanded"), "true");
    const restore = container.querySelector<HTMLButtonElement>('[role="menuitem"][aria-label="Restore files to before this thread"]');
    assert.ok(restore, "checkpoint restore is a menu item");
    assert.ok(restore.classList.contains("danger"), "the restore item uses the danger colour");
    await act(async () => { restore.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const apply = container.querySelector<HTMLButtonElement>(".checkpoint-restore-apply");
    assert.ok(apply, "checkpoint preview is open");
    assert.equal(apply.disabled, true, "restore remains blocked while editor changes are unsaved");
    assert.match(container.textContent || "", /Save or discard open editor changes|ファイルを復元する前に/);
    assert.equal(requests.filter((request) => request.method === "POST" && request.path.includes("/revert")).length, 0,
      "the dirty-editor guard prevents a restore request");

  } finally {
    await act(async () => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
    dom.window.localStorage.clear();
  }
});
