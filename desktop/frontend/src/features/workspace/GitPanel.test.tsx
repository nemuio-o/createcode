import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import GitPanel from "./GitPanel.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  MouseEvent: dom.window.MouseEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
});

const cleanStatus = { state: "state-a", Branch: "main", Upstream: "origin/main", Ahead: 1, Behind: 0, Files: [] };
const response = (body: unknown) => new Response(JSON.stringify({ status: 200, body: JSON.stringify(body), headers: {} }), { status: 200 });
async function flush() {
  await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
}

test("Git shows readable file states and disables Pull without an upstream", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    return response(request.path.startsWith("/api/v1/git/status") ? {
      ...cleanStatus, Upstream: "", Files: [
        { Path: "new.txt", Index: 63, Worktree: 63 },
        { Path: "changed.txt", Index: 32, Worktree: 77 },
        { Path: "staged.txt", Index: 65, Worktree: 32 },
      ],
    } : { items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(GitPanel, { server: "http://git-label-test", cwd: "/repo", sessionID: "s", version: 0, visible: true, hasDirty: false, hasSaving: false, onChanged() {} })));
    await flush();
    assert.deepEqual([...container.querySelectorAll(".git-file code")].map((node) => node.textContent), ["Untracked", "Modified", "Staged added"]);
    const buttons = [...container.querySelectorAll("button")];
    assert.equal(buttons.find((button) => button.textContent === "Pull")?.disabled, true);
    assert.equal(buttons.find((button) => button.textContent === "Fetch")?.disabled, false);
  } finally { act(() => root.unmount()); container.remove(); globalThis.fetch = originalFetch; }
});

test("Git explains when the selected workspace is not a repository", async () => {
  const { setLanguage } = await import("../../i18n.ts");
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    if (["/api/v1/git/status", "/api/v1/git/branches", "/api/v1/git/history"].some((path) => request.path.startsWith(path)))
      return new Response(JSON.stringify({ status: 400, body: JSON.stringify({ title: "not a git repository", detail: "this workspace is not a git repository", status: 400 }), headers: {} }), { status: 200 });
    return response({ items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(GitPanel, { server: "http://git-nonrepo-test", cwd: "/workspace", sessionID: "s", version: 0, visible: true, hasDirty: false, hasSaving: false, onChanged() {} })));
    await flush();
    assert.match(container.textContent || "", /This workspace is not a Git repository\./);
    assert.doesNotMatch(container.textContent || "", /the operation failed/i);
    await act(async () => { setLanguage("ja"); });
    assert.match(container.textContent || "", /この作業フォルダはGitリポジトリではありません。/);
  } finally { act(() => { setLanguage("en"); root.unmount(); }); container.remove(); globalThis.fetch = originalFetch; }
});

test("Git confirmation rechecks editor dirtiness and repository state before changing branches", async () => {
  const originalFetch = globalThis.fetch;
  let status = cleanStatus;
  let actionCalls = 0;
  const workspacePaths: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (request.path.startsWith("/api/v1/git/")) workspacePaths.push(request.path);
    if (request.path.startsWith("/api/v1/git/status")) return response(status);
    if (request.path.startsWith("/api/v1/git/branches")) return response({ items: ["main", "feature"] });
    if (request.path.startsWith("/api/v1/git/history")) return response({ items: [], nextCursor: "" });
    if (request.path === "/api/v1/git/action") {
      actionCalls++;
      return response({ status, output: "switched" });
    }
    return response({});
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const render = (hasDirty: boolean, hasSaving = false) => act(() => root.render(createElement(GitPanel, {
    server: "http://git-panel-test", cwd: "/repo", sessionID: "session-a", version: 0, visible: true, hasDirty, hasSaving, onChanged: () => {},
  })));
  const chooseFeature = async () => {
    const branch = container.querySelector<HTMLSelectElement>('select[aria-label="Switch branch"]');
    assert.ok(branch);
    const key = Object.keys(branch).find((value) => value.startsWith("__reactProps$"));
    assert.ok(key);
    const props = (branch as unknown as Record<string, { onChange: (event: unknown) => void }>)[key];
    await act(async () => props.onChange({ target: { value: "feature" } }));
    await flush();
  };
  try {
    render(false);
    await flush();
    assert.ok(workspacePaths.length >= 3 && workspacePaths.every((path) => path.includes("sessionID=session-a")));
    await chooseFeature();
    assert.match(container.textContent || "", /Review switch/);

    render(true);
    const confirm = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Confirm switch"));
    assert.ok(confirm);
    await act(async () => confirm.click());
    await flush();
    assert.equal(actionCalls, 0, "the branch change must be blocked after a new editor draft appears");
    assert.match(container.textContent || "", /unsaved editor changes/i);

    render(false);
    await chooseFeature();
    const savingConfirm = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Confirm switch"));
    assert.ok(savingConfirm);
    render(false, true);
    await act(async () => savingConfirm.click());
    await flush();
    assert.equal(actionCalls, 0, "branch changes must wait for an in-flight file save");
    assert.match(container.textContent || "", /file save is still in progress/i);

    render(false);
    status = { ...cleanStatus, state: "state-b" };
    const refresh = [...container.querySelectorAll("button")].find((button) => button.getAttribute("aria-label") === "Refresh Git status");
    assert.ok(refresh);
    await act(async () => refresh.click());
    await flush();
    await chooseFeature();
    assert.match(container.textContent || "", /Review switch/);
    status = { ...cleanStatus, state: "state-c" };
    const confirmAgain = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Confirm switch"));
    assert.ok(confirmAgain);
    await act(async () => confirmAgain.click());
    await flush();
    assert.equal(actionCalls, 0);
    assert.match(container.textContent || "", /repository changed after review/i);
  } finally {
    act(() => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

 test("Git controls switch language without altering filenames or confirmation semantics", async () => {
  const { setLanguage } = await import("../../i18n.ts");
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    return response(request.path.startsWith("/api/v1/git/status") ? { ...cleanStatus, Upstream: "", Files: [{ Path: "Readme.txt", Index: 32, Worktree: 77 }] } : { items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(GitPanel, { server: "http://git-language", cwd: "/repo", sessionID: "s", version: 0, visible: true, hasDirty: false, hasSaving: false, onChanged() {} })));
    await flush();
    await act(async () => { setLanguage("ja"); });
    assert.match(container.textContent || "", /作業ツリー/);
    assert.match(container.textContent || "", /Readme.txt/);
    assert.equal(container.querySelector(".git-file code")?.textContent, "変更");
    assert.ok(container.querySelector('[aria-label="コミットメッセージ"]'));
    await act(async () => { setLanguage("en"); });
    assert.equal(container.querySelector(".git-file code")?.textContent, "Modified");
    assert.ok(container.querySelector('[aria-label="Commit message"]'));
  } finally { act(() => { setLanguage("en"); root.unmount(); }); container.remove(); globalThis.fetch = originalFetch; }
});

test("Git hunk staging previews unstaged changes, confirms exact hunks and posts one idempotent operation", async () => {
  const originalFetch = globalThis.fetch;
  let status = {
    ...cleanStatus,
    Files: [{ Path: "src/app.ts", OrigPath: "", Index: 32, Worktree: 77 }],
  };
  let stageRequest: { method: string; path: string; body?: string; headers?: Record<string, string> } | undefined;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string; headers?: Record<string, string> };
    if (request.path.startsWith("/api/v1/git/status")) return response(status);
    if (request.path.startsWith("/api/v1/git/branches")) return response({ items: ["main"] });
    if (request.path.startsWith("/api/v1/git/history")) return response({ items: [], nextCursor: "" });
    if (request.path.startsWith("/api/v1/git/stage-preview")) return response({
      Available: true,
      Path: "src/app.ts",
      Layer: request.path.includes("layer=index") ? "index" : "worktree",
      State: "state-a",
      Hunks: [
        { Header: "@@ -2,1 +2,1 @@", Lines: [{ Kind: "delete", Text: "old first" }, { Kind: "add", Text: "new first" }] },
        { Header: "@@ -20,1 +20,1 @@", Lines: [{ Kind: "delete", Text: "old second" }, { Kind: "add", Text: "new second" }] },
      ],
    });
    if (request.path === "/api/v1/git/stage-hunks") {
      stageRequest = request;
      status = { ...status, state: "state-b", Files: [{ Path: "src/app.ts", OrigPath: "", Index: 77, Worktree: 32 }] };
      return response({ status, output: "Staged 1 selected hunk(s) from src/app.ts." });
    }
    return response({});
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(GitPanel, {
      server: "http://git-hunk-stage-test", cwd: "/repo", sessionID: "session-a", version: 0,
      visible: true, hasDirty: false, hasSaving: false, onChanged() {},
    })));
    await flush();
    const preview = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Review unstaged hunks"));
    assert.ok(preview);
    await act(async () => preview.click());
    await flush();
    assert.equal(container.querySelectorAll(".git-stage-hunk").length, 2);
    const firstHunk = container.querySelector<HTMLInputElement>(".git-stage-hunk input");
    assert.ok(firstHunk);
    await act(async () => firstHunk.click());
    const review = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Review 1 selected hunks"));
    assert.ok(review);
    await act(async () => review.click());
    await flush();
    assert.match(container.textContent || "", /Review stage-hunks/);
    assert.match(container.textContent || "", /@@ -2,1 \+2,1 @@/);
    assert.doesNotMatch(container.querySelector(".git-confirm")?.textContent || "", /@@ -20,1 \+20,1 @@/);
    const confirm = [...(container.querySelector(".git-confirm")?.querySelectorAll("button") || [])].find((button) => button.textContent?.includes("Confirm stage-hunks"));
    assert.ok(confirm);
    await act(async () => confirm.click());
    await flush();
    assert.ok(stageRequest);
    assert.equal(stageRequest.method, "POST");
    assert.ok(stageRequest.headers?.["Idempotency-Key"]);
    const payload = JSON.parse(stageRequest.body || "{}") as { cwd: string; sessionID: string; path: string; hunks: number[]; expectedState: string; confirmed: boolean };
    assert.deepEqual(payload, { cwd: "/repo", sessionID: "session-a", path: "src/app.ts", hunks: [0], expectedState: "state-a", confirmed: true });
    assert.match(container.textContent || "", /Staged 1 selected hunk/);
    const stagedReview = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Review staged hunks"));
    assert.ok(stagedReview);
    await act(async () => stagedReview.click());
    await flush();
    assert.match(container.textContent || "", /Read-only view of changes already in the Index/);
    assert.equal(container.querySelectorAll(".git-stage-hunk input").length, 0);
    assert.equal([...container.querySelectorAll("button")].some((button) => button.textContent?.includes("Review 0 selected hunks")), false);
  } finally {
    act(() => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("Git hunk staging is unavailable while the editor has unsaved changes", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    return response(request.path.startsWith("/api/v1/git/status")
      ? { ...cleanStatus, Files: [{ Path: "src/app.ts", OrigPath: "", Index: 32, Worktree: 77 }] }
      : { items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    act(() => root.render(createElement(GitPanel, {
      server: "http://git-hunk-dirty-test", cwd: "/repo", sessionID: "session-a", version: 0,
      visible: true, hasDirty: true, hasSaving: false, onChanged() {},
    })));
    await flush();
    const preview = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Review unstaged hunks"));
    assert.ok(preview?.disabled);
  } finally {
    act(() => root.unmount());
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
