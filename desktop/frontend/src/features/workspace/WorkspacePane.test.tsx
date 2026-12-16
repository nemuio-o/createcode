import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import Workspace from "./Workspace.tsx";
import type { WorkspaceFailure } from "./workspaceFailure";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  IS_REACT_ACT_ENVIRONMENT: true,
});

function envelope(value: unknown) {
  return new Response(JSON.stringify({ status: 200, body: JSON.stringify(value), headers: {} }), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}
async function flush() {
  await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
}

async function render(overrides: { connected?: boolean; error?: WorkspaceFailure | null; onConnect?: () => void; onRefresh?: () => void }) {
  // These tests start with the panels already open; an unsaved layout is read from the empty key.
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: dom.window.localStorage });
  localStorage.setItem("", JSON.stringify({ panels: ["Files", "Git", "Shell", "Diff:*"], tab: "Files" }));
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (input, init) => {
    const url = new URL(String(input), "http://localhost");
    if (url.pathname === "/desktop-api/drafts")
      return new Response("[]", { status: 200, headers: { "Content-Type": "application/json" } });
    if (url.pathname === "/desktop-api/request") {
      const request = JSON.parse(String(init?.body)) as { method: string; path: string };
      const path = request.path.split("?", 1)[0];
      const dir = new URL(request.path, "http://x").searchParams.get("path") || "";
      if (path === "/api/v1/fs/tree")
        return envelope({ items: dir === "src"
          ? [{ path: "src/main.ts", name: "main.ts", directory: false }]
          : [{ path: "src", name: "src", directory: true }, { path: "notes.txt", name: "notes.txt", directory: false }] });
      return envelope({});
    }
    return new Response("Not found", { status: 404 });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  await act(async () => root.render(createElement(Workspace, {
    sessionID: "session-1",
    onReply() {},
    connected: overrides.connected ?? true,
    server: "http://isolated.test",
    cwd: "/synthetic-workspace",
    version: 1,
    restore: false,
    visible: true,
    changes: [],
    diff: "",
    events: [],
    error: overrides.error ?? null,
    loading: false,
    onRefresh: overrides.onRefresh ?? (() => {}),
    onHide() {},
    onConnect: overrides.onConnect,
    width: 420,
    onWidth() {},
  })));
  await flush();
  return {
    container,
    async cleanup() {
      await act(async () => root.unmount());
      container.remove();
      globalThis.fetch = originalFetch;
      dom.window.localStorage.clear();
    },
  };
}

test("a disconnected pane offers the connect action and shows no error banner", async () => {
  let connects = 0;
  const view = await render({ connected: false, error: { kind: "unreachable" }, onConnect: () => { connects++; } });
  try {
    assert.equal(view.container.querySelector(".workspace-error"), null, "the empty state alone says the server is not connected");
    const connect = [...view.container.querySelectorAll<HTMLButtonElement>(".workspace-empty button")]
      .find((button) => button.textContent === "Connect a server");
    assert.ok(connect, "the empty state carries the next step");
    await act(async () => { connect.click(); });
    assert.equal(connects, 1);
  } finally {
    await view.cleanup();
  }
});

test("a load failure is a translated sentence with a retry", async () => {
  let refreshes = 0;
  const view = await render({ error: { kind: "rate-limited" }, onRefresh: () => { refreshes++; } });
  try {
    const banner = view.container.querySelector(".workspace-failure");
    assert.ok(banner);
    assert.match(banner.textContent || "", /too many requests\. Wait a moment, then retry/);
    const retry = banner.querySelector<HTMLButtonElement>("button");
    assert.equal(retry?.textContent, "Retry");
    await act(async () => { retry!.click(); });
    assert.ok(refreshes >= 1);
  } finally {
    await view.cleanup();
  }
});

test("the tree leads each folder with its open mark and steps nested rows in", async () => {
  const view = await render({});
  try {
    const folder = [...view.container.querySelectorAll<HTMLButtonElement>(".tree-entry")].find((row) => row.textContent === "src");
    assert.ok(folder);
    assert.ok(folder.firstElementChild?.classList.contains("tree-chevron"), "the open mark comes first");
    assert.equal(folder.style.getPropertyValue("--depth"), "0");
    await act(async () => { folder.click(); });
    await flush();
    const nested = [...view.container.querySelectorAll<HTMLButtonElement>(".tree-entry")].find((row) => row.textContent === "main.ts");
    assert.ok(nested, "the folder opened");
    assert.equal(nested.style.getPropertyValue("--depth"), "1");
    assert.equal(nested.getAttribute("style")?.includes("padding"), false, "indent is a token step in CSS, not a raw padding");
  } finally {
    await view.cleanup();
  }
});

test("Rename file appears only once a file is chosen", async () => {
  const view = await render({});
  try {
    const rename = () => view.container.querySelector('[aria-label="File actions"] button[aria-label="Rename file"]');
    assert.equal(rename(), null);
    assert.match(view.container.textContent || "", /Choose a file to open it in its own tab\./);
    const notes = [...view.container.querySelectorAll<HTMLButtonElement>(".tree-entry")].find((row) => row.textContent === "notes.txt");
    await act(async () => { notes!.click(); });
    await flush();
    const filesTab = [...view.container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent === "Files");
    await act(async () => { filesTab!.click(); });
    assert.ok(rename(), "choosing a file shows Rename file");
  } finally {
    await view.cleanup();
  }
});
