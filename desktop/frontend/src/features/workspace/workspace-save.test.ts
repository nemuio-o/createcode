import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import test from "node:test";
import { JSDOM } from "jsdom";
import { join, relative, resolve, sep } from "node:path";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import Workspace from "./Workspace.tsx";
import { diffForPath } from "./diffUtils";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  HTMLTextAreaElement: dom.window.HTMLTextAreaElement,
  Node: dom.window.Node,
  InputEvent: dom.window.InputEvent,
  MouseEvent: dom.window.MouseEvent,
  Event: dom.window.Event,
  IS_REACT_ACT_ENVIRONMENT: true,
});
Object.defineProperty(globalThis, "navigator", { configurable: true, value: dom.window.navigator });
Object.defineProperty(globalThis, "localStorage", { configurable: true, value: dom.window.localStorage });
// These tests start with the panels already open; an unsaved layout is read from the empty key.
localStorage.setItem("", JSON.stringify({ panels: ["Files", "Git", "Shell", "Diff:*"], tab: "Files" }));

type Backend = {
  files: Map<string, { text: string; etag: string }>;
  recovery?: Array<{ version: number; id: string; server: string; workspace: string; path: string; base: string; etag: string; draft: string; updatedAt: string }>;
  recoveryUnavailable?: boolean;
  putResults: Array<number | "drop">;
  putCount: number;
  holdPut?: { promise: Promise<void>; resolve: () => void };
  holdTree?: Promise<void>;
  fsReadPaths?: string[];
  failTree?: boolean;
  holdGitAction?: { promise: Promise<void>; resolve: () => void };
  gitActionCount?: number;
  gitActionResultUnknown?: boolean;
  gitStatusFailures?: number;
  gitState?: string;
  folders?: Set<string>;
  fileOperations?: Array<{ action: string; path: string; new_path?: string }>;
  failFileOperationStatus?: number;
  dropFileOperationResponse?: boolean;
};

function installBackend(backend: Backend) {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    if (String(_input).startsWith("/desktop-api/drafts")) {
      if (backend.recoveryUnavailable) return new Response("secure recovery unavailable", { status: 501 });
      const url = new URL(String(_input), "http://localhost");
      if (init?.method === "POST") {
        const record = JSON.parse(String(init.body));
        const stored = { ...record, version: 1, id: "recovery-" + record.path, updatedAt: new Date().toISOString() };
        backend.recovery = (backend.recovery || []).filter((value) => value.path !== record.path).concat(stored);
        return new Response(JSON.stringify({ id: stored.id }), { status: 200 });
      }
      if (init?.method === "DELETE") {
        backend.recovery = (backend.recovery || []).filter((record) => record.id !== url.searchParams.get("id") && !(record.server === url.searchParams.get("server") && record.workspace === url.searchParams.get("workspace") && record.path === url.searchParams.get("path")));
        return new Response(null, { status: 204 });
      }
      return new Response(JSON.stringify((backend.recovery || []).filter((record) => record.server === url.searchParams.get("server") && record.workspace === url.searchParams.get("workspace"))), { status: 200 });
    }
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string };
    const url = new URL(request.path, "http://test");
    const cwd = url.searchParams.get("cwd") || "";
    const path = url.searchParams.get("path") || "";
    if (request.path.startsWith("/api/v1/fs/tree")) {
      if (backend.holdTree) await backend.holdTree;
      if (backend.failTree) return new Response(JSON.stringify({ status: 503, body: JSON.stringify({ detail: "tree unavailable" }), headers: {} }), { status: 200 });
      const prefix = path ? path.replace(/[\\/]+$/, "") + "/" : "";
      const items = new Map<string, { path: string; name: string; directory: boolean }>();
      for (const key of backend.files.keys()) {
        if (!key.startsWith(cwd + "|")) continue;
        const relative = key.slice(cwd.length + 1);
        if (!relative.startsWith(prefix)) continue;
        const remainder = relative.slice(prefix.length);
        if (!remainder) continue;
        const [name, ...rest] = remainder.split("/");
        const entryPath = prefix + name;
        items.set(entryPath, { path: entryPath, name, directory: rest.length > 0 });
      }
      for (const folderKey of backend.folders || []) {
        if (!folderKey.startsWith(cwd + "|")) continue;
        const folder = folderKey.slice(cwd.length + 1);
        if (!folder.startsWith(prefix)) continue;
        const remainder = folder.slice(prefix.length);
        if (!remainder) continue;
        const [name, ...rest] = remainder.split("/");
        const entryPath = prefix + name;
        items.set(entryPath, { path: entryPath, name, directory: true });
      }
      const body = JSON.stringify({ items: [...items.values()] });
      return new Response(JSON.stringify({ status: 200, body, headers: {} }), { status: 200 });
    }
    if (url.pathname === "/api/v1/fs/operations" && request.method === "POST") {
      const operation = JSON.parse(request.body || "{}") as { action: string; path: string; new_path?: string };
      backend.fileOperations ||= [];
      backend.fileOperations.push(operation);
      if (backend.dropFileOperationResponse) {
        if (operation.action === "create-file") backend.files.set(`${cwd}|${operation.path}`, { text: "", etag: '"1"' });
        throw new TypeError("injected file operation response loss");
      }
      if (backend.failFileOperationStatus) return new Response(JSON.stringify({ status: backend.failFileOperationStatus, body: JSON.stringify({ title: "path exists", detail: "already exists" }), headers: {} }), { status: 200 });
      if (operation.action === "create-folder") {
        backend.folders ||= new Set();
        if (backend.folders.has(`${cwd}|${operation.path}`)) return new Response(JSON.stringify({ status: 409, body: JSON.stringify({ detail: "already exists" }), headers: {} }), { status: 200 });
        backend.folders.add(`${cwd}|${operation.path}`);
      } else if (operation.action === "create-file") {
        const key = `${cwd}|${operation.path}`;
        if (backend.files.has(key)) return new Response(JSON.stringify({ status: 409, body: JSON.stringify({ detail: "already exists" }), headers: {} }), { status: 200 });
        backend.files.set(key, { text: "", etag: '"1"' });
      } else if (operation.action === "rename-file" && operation.new_path) {
        const sourceKey = `${cwd}|${operation.path}`;
        const targetKey = `${cwd}|${operation.new_path}`;
        const source = backend.files.get(sourceKey);
        if (!source) return new Response(JSON.stringify({ status: 404, body: JSON.stringify({ detail: "missing" }), headers: {} }), { status: 200 });
        if (backend.files.has(targetKey)) return new Response(JSON.stringify({ status: 409, body: JSON.stringify({ detail: "already exists" }), headers: {} }), { status: 200 });
        backend.files.delete(sourceKey);
        backend.files.set(targetKey, source);
      }
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify(operation), headers: {} }), { status: 200 });
    }
    if (request.path.startsWith("/api/v1/git/status")) {
      if ((backend.gitStatusFailures || 0) > 0) {
        backend.gitStatusFailures!--;
        throw new TypeError("injected Git status transport loss");
      }
      const branch = backend.gitState === "git-state-b" ? "feature" : "main";
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ state: backend.gitState || "git-state-a", Branch: branch, Upstream: `origin/${branch}`, Ahead: 0, Behind: 0, Files: [] }), headers: {} }), { status: 200 });
    }
    if (request.path.startsWith("/api/v1/git/branches"))
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: ["main", "feature"] }), headers: {} }), { status: 200 });
    if (request.path.startsWith("/api/v1/git/history"))
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ items: [], nextCursor: "" }), headers: {} }), { status: 200 });
    if (request.path === "/api/v1/git/action") {
      backend.gitActionCount = (backend.gitActionCount || 0) + 1;
      if (backend.holdGitAction) await backend.holdGitAction.promise;
      backend.gitState = "git-state-b";
      if (backend.gitActionResultUnknown) {
        backend.gitStatusFailures = 2;
        throw new TypeError("injected Git action response loss");
      }
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify({ status: { state: backend.gitState, Branch: "feature", Upstream: "origin/feature", Ahead: 0, Behind: 0, Files: [] }, output: "switched" }), headers: {} }), { status: 200 });
    }
    if (request.method === "GET" && url.pathname === "/api/v1/fs") { backend.fsReadPaths ||= []; backend.fsReadPaths.push(path); }
    const fileKey = `${cwd}|${path}`;
    if (request.method === "GET") {
      const file = backend.files.get(fileKey);
      if (!file) return new Response(JSON.stringify({ status: 404, body: "missing", headers: {} }), { status: 200 });
      return new Response(JSON.stringify({ status: 200, body: file.text, headers: { ETag: file.etag } }), { status: 200 });
    }
    if (request.method === "PUT") {
      backend.putCount++;
      if (backend.holdPut) await backend.holdPut.promise;
      const result = backend.putResults.shift() || 200;
      if (result === "drop") {
        backend.files.set(fileKey, { text: request.body || "", etag: '"2"' });
        throw new TypeError("injected response loss after commit");
      }
      if (result !== 200) {
        if (result === 412) backend.files.set(fileKey, { text: "remote\n", etag: '"2"' });
        return new Response(JSON.stringify({ status: result, body: "injected failure", headers: {} }), { status: 200 });
      }
      const etag = `"${backend.putCount + 1}"`;
      backend.files.set(fileKey, { text: request.body || "", etag });
      return new Response(JSON.stringify({ status: 200, body: "", headers: { ETag: etag } }), { status: 200 });
    }
    return new Response(JSON.stringify({ status: 200, body: "{}", headers: {} }), { status: 200 });
  };
  return () => (globalThis.fetch = originalFetch);
}

function props(cwd = "/repo", overrides: { changes?: Array<{ status: string; path: string }>; diff?: string; onRefresh?: () => void } = {}) {
  return {
    sessionID: "session-a", onReply: () => {}, connected: true, server: "http://server",
    cwd, version: 0, restore: false, visible: true, changes: overrides.changes || [], diff: overrides.diff || "", events: [],
    error: null, loading: false, onRefresh: overrides.onRefresh || (() => {}), onHide: () => {}, width: 400, onWidth: () => {},
  };
}

test("diffForPath matches Git path markers for renames, quoted names, and deleted files", () => {
  const renamed = [
    "diff --git a/old name.txt b/new name.txt",
    "similarity index 80%",
    "rename from old name.txt",
    "rename to new name.txt",
    "--- a/old name.txt\t",
    "+++ b/new name.txt\t",
    "@@ -1 +1 @@",
    "-old",
    "+new",
    "",
  ].join("\n");
  assert.equal(diffForPath(renamed, "new name.txt"), renamed);
  assert.equal(diffForPath(renamed, "old name.txt"), renamed);

  const quoted = [
    'diff --git "a/caf\\303\\251.txt" "b/caf\\303\\251.txt"',
    "index 1234567..89abcde 100644",
    '--- "a/caf\\303\\251.txt"',
    '+++ "b/caf\\303\\251.txt"',
    "@@ -1 +1 @@",
    "-old",
    "+new",
    "",
  ].join("\n");
  assert.equal(diffForPath(quoted, "café.txt"), quoted);

  const deleted = "diff --git a/deleted.txt b/deleted.txt\n--- a/deleted.txt\t\n+++ /dev/null\n@@ -1 +0,0 @@\n-gone\n";
  assert.equal(diffForPath(deleted, "deleted.txt"), deleted);
  const binary = "diff --git a/image file.png b/image file.png\r\nindex 1234567..89abcde 100644\r\nGIT binary patch\r\n";
  assert.equal(diffForPath(binary, "image file.png"), binary);
  assert.equal(diffForPath(renamed, "unrelated.txt"), "");
});

test("diffForPath reads the real unstaged Git diff for a spaced Unicode path", () => {
  const temporaryBase = resolve(tmpdir());
  const fixtureRoot = resolve(mkdtempSync(join(temporaryBase, "createcode-diff-path-")));
  const path = "日本語 file name.txt";
  const original = Array.from({ length: 12 }, (_, index) => `line-${index} unchanged`).join("\n") + "\n";
  const runGit = (...args: string[]) => execFileSync("git", ["-C", fixtureRoot, ...args], { encoding: "utf8" });
  try {
    assert.ok(relative(temporaryBase, fixtureRoot).split(sep)[0] !== "..", "fixture is contained in the OS temp directory");
    runGit("init", "-q");
    runGit("config", "user.name", "CreateCode Test");
    runGit("config", "user.email", "createcode-test@example.invalid");
    runGit("config", "core.quotePath", "true");
    runGit("config", "core.autocrlf", "false");
    writeFileSync(join(fixtureRoot, path), original, "utf8");
    runGit("add", "--", path);
    runGit("commit", "-q", "-m", "fixture base");
    writeFileSync(join(fixtureRoot, path), original.replace("line-6 unchanged", "line-6 updated"), "utf8");

    const actualGitDiff = runGit("--no-pager", "diff", "--no-color");
    assert.match(actualGitDiff, /diff --git "a\//, "Git quotes paths with spaces and non-ASCII characters");
    assert.match(actualGitDiff, /\+\+\+ "b\//, "unified diff carries the quoted destination marker");
    assert.equal(diffForPath(actualGitDiff, path), actualGitDiff);
    assert.equal(diffForPath(actualGitDiff, "unrelated.txt"), "");
  } finally {
    assert.ok(fixtureRoot.startsWith(`${temporaryBase}${sep}`), "cleanup target remains inside the OS temp directory");
    rmSync(fixtureRoot, { recursive: true, force: true });
  }
});

async function flush() {
  await act(async () => new Promise((resolve) => setTimeout(resolve, 0)));
}

function setEditor(container: HTMLElement, value: string) {
  const editor = container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement;
  assert.ok(editor);
  const reactProps = Object.keys(editor).find((key) => key.startsWith("__reactProps$"));
  assert.ok(reactProps);
  const props = (editor as unknown as Record<string, { onChange: (event: unknown) => void }>)[reactProps];
  act(() => props.onChange({ target: { value } }));
  return editor;
}

function setInput(container: HTMLElement, selector: string, value: string) {
  const input = container.querySelector<HTMLInputElement>(selector);
  assert.ok(input, `input exists: ${selector}`);
  const reactProps = Object.keys(input).find((key) => key.startsWith("__reactProps$"));
  assert.ok(reactProps);
  const props = (input as unknown as Record<string, { onChange: (event: unknown) => void }>)[reactProps];
  act(() => props.onChange({ target: { value } }));
}

async function submitForm(container: HTMLElement, selector: string) {
  const form = container.querySelector<HTMLFormElement>(selector);
  assert.ok(form, `form exists: ${selector}`);
  await act(async () => {
    form.dispatchEvent(new dom.window.Event("submit", { bubbles: true, cancelable: true }));
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

async function openFile(container: HTMLElement) {
  await flush();
  const file = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("file.txt"));
  assert.ok(file, `file appears in tree: ${container.textContent}`);
  act(() => file.click());
  await flush();
  assert.ok(container.querySelector("textarea[aria-label^='Edit ']"), "editor opens");
}

test("untracked files show safe current content in Diff without writing the file", async () => {
  const backend: Backend = { files: new Map([["/repo|new.txt", { text: "<script>unsafe()</script>\nNew content", etag: '"1"' }]]), putResults: [], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props("/repo", { changes: [{ status: "??", path: "new.txt" }] }))));
  try {
    await flush();
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Diff:*"]')?.click());
    await flush();
    const preview = container.querySelector('[aria-label="Untracked file new.txt"]');
    assert.ok(preview);
    assert.match(preview.textContent || "", /<script>unsafe\(\)<\/script>/);
    assert.equal(preview.querySelector("script"), null);
    assert.doesNotMatch(container.textContent || "", /No unstaged changes to display/);
    assert.equal(backend.putCount, 0);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("saving a file refreshes the workspace changes and diff", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [200], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  let refreshCount = 0;
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props("/repo", { onRefresh: () => { refreshCount++; } }))));
  try {
    await openFile(container);
    setEditor(container, "edited\n");
    const save = container.querySelector<HTMLButtonElement>('button[aria-label="Save file"]');
    assert.ok(save);
    await act(async () => {
      save.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.equal(backend.putCount, 1);
    assert.equal(backend.files.get("/repo|file.txt")?.text, "edited\n");
    assert.equal(refreshCount, 1, "a confirmed save asks the parent to reload /changes and /diff");
    assert.match(container.querySelector('[role="status"]')?.textContent || "", /Saved/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("file tree creates files and folders in the selected location and renames without losing a clean open editor", async () => {
  const backend: Backend = { files: new Map([["/repo|existing.txt", { text: "safe\n", etag: '"1"' }]]), putResults: [], putCount: 0, folders: new Set() };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props())));
  try {
    await flush();
    act(() => container.querySelector<HTMLButtonElement>('[aria-label="File actions"] button[aria-label="New folder"]')?.click());
    setInput(container, 'input[aria-label="New folder name"]', "notes");
    await submitForm(container, ".file-operation-form");
    assert.ok(backend.folders?.has("/repo|notes"));
    const notes = [...container.querySelectorAll<HTMLButtonElement>(".tree-entry")].find((button) => button.textContent?.includes("notes"));
    assert.ok(notes);
    act(() => notes.click());
    await flush();
    act(() => container.querySelector<HTMLButtonElement>('[aria-label="File actions"] button[aria-label="New file"]')?.click());
    setInput(container, 'input[aria-label="New file name"]', "draft.txt");
    await submitForm(container, ".file-operation-form");
    await flush();
    assert.equal(backend.files.get("/repo|notes/draft.txt")?.text, "");
    assert.ok(container.querySelector('textarea[aria-label="Edit notes/draft.txt"]'));
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Files"]')?.click());
    act(() => container.querySelector<HTMLButtonElement>('[aria-label="File actions"] button[aria-label="Rename file"]')?.click());
    setInput(container, 'input[aria-label="New file name"]', "final.txt");
    await submitForm(container, ".file-operation-form");
    await flush();
    assert.equal(backend.files.has("/repo|notes/draft.txt"), false);
    assert.equal(backend.files.get("/repo|notes/final.txt")?.text, "");
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Editor:notes/final.txt"]')?.click());
    assert.ok(container.querySelector('textarea[aria-label="Edit notes/final.txt"]'));
    assert.deepEqual(backend.fileOperations?.map((operation) => operation.action), ["create-folder", "create-file", "rename-file"]);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("file tree blocks rename while the selected editor has unsaved changes", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props())));
  try {
    await openFile(container);
    setEditor(container, "unsaved draft\n");
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Files"]')?.click());
    act(() => container.querySelector<HTMLButtonElement>('[aria-label="File actions"] button[aria-label="Rename file"]')?.click());
    setInput(container, 'input[aria-label="New file name"]', "renamed.txt");
    await submitForm(container, ".file-operation-form");
    assert.equal(backend.fileOperations?.length || 0, 0);
    assert.equal(backend.files.has("/repo|file.txt"), true);
    assert.match(container.textContent || "", /Save or close the file after resolving its edits/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("unknown file operation response is not retried automatically", async () => {
  const backend: Backend = { files: new Map(), putResults: [], putCount: 0, dropFileOperationResponse: true };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props())));
  try {
    await flush();
    act(() => container.querySelector<HTMLButtonElement>('[aria-label="File actions"] button[aria-label="New file"]')?.click());
    setInput(container, 'input[aria-label="New file name"]', "possibly-created.txt");
    await submitForm(container, ".file-operation-form");
    assert.equal(backend.fileOperations?.length, 1);
    assert.equal(backend.files.has("/repo|possibly-created.txt"), true);
    assert.match(container.textContent || "", /Refresh the directory and inspect it before retrying/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace keeps Editor and file Diff in independent, deduplicated panel tabs", async () => {
  const diff = "diff --git a/file.txt b/file.txt\n--- a/file.txt\n+++ b/file.txt\n@@ -1 +1 @@\n-old\n+new\n";
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [200], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props("/repo", { changes: [{ status: "M", path: "file.txt" }], diff }))));
  try {
    await openFile(container);
    const editorTab = [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent?.trim() === "Edit · file.txt");
    assert.ok(editorTab, "opening a file creates an Editor tab");
    assert.equal(editorTab.getAttribute("aria-selected"), "true");
    act(() => container.querySelector<HTMLButtonElement>('[role="tab"]')?.click());
    await openFile(container);
    assert.equal([...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].filter((tab) => tab.textContent?.trim() === "Edit · file.txt").length, 1, "reopening selects the existing Editor tab");
    const diffTab = [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent?.trim() === "Diff");
    assert.ok(diffTab);
    act(() => diffTab.click());
    const fileDiff = [...container.querySelectorAll<HTMLButtonElement>(".diff-file-tabs button")].find((button) => button.textContent === "file.txt");
    assert.ok(fileDiff);
    act(() => fileDiff.click());
    const fileDiffTab = [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab.textContent?.trim() === "Diff · file.txt");
    assert.ok(fileDiffTab, "file Diff has its own dynamic tab");
    assert.equal(fileDiffTab.getAttribute("aria-selected"), "true");
    act(() => editorTab.click());
    assert.equal(container.querySelector("textarea[aria-label='Edit file.txt']")?.getAttribute("readonly"), null);
    assert.equal([...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((tab) => tab === editorTab)?.getAttribute("aria-selected"), "true");
    const editorCloser = editorTab.parentElement?.querySelector<HTMLButtonElement>('button[aria-label="Close Edit · file.txt tab"]');
    assert.ok(editorCloser);
    act(() => editorCloser.click());
    await flush();
    assert.equal(container.querySelector('[data-panel-tab-id="Editor:file.txt"]'), null);
    assert.equal(container.querySelector('[role="tab"][aria-selected="true"]')?.getAttribute("data-panel-tab-id"), "Diff:file.txt");
    assert.equal(document.activeElement?.getAttribute("data-panel-tab-id"), "Diff:file.txt");
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace shows the destination diff for a renamed file whose path contains spaces", async () => {
  const path = "new name.txt";
  const diff = [
    "diff --git a/old name.txt b/new name.txt",
    "similarity index 80%",
    "rename from old name.txt",
    "rename to new name.txt",
    "index 1234567..89abcde 100644",
    "--- a/old name.txt\t",
    "+++ b/new name.txt\t",
    "@@ -1 +1 @@",
    "-old content",
    "+new content",
    "",
  ].join("\n");
  const backend: Backend = { files: new Map(), putResults: [], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props("/repo", { changes: [{ status: "R", path }], diff }))));
  try {
    await flush();
    const allChanges = container.querySelector<HTMLButtonElement>('[role="tab"][data-panel-tab-id="Diff:*"]');
    assert.ok(allChanges, "all changes diff tab is available");
    act(() => allChanges.click());
    const fileDiff = [...container.querySelectorAll<HTMLButtonElement>(".diff-file-tabs button")].find((button) => button.textContent === path);
    assert.ok(fileDiff, "renamed destination is listed as a file diff");
    act(() => fileDiff.click());
    await flush();
    assert.match(container.querySelector(".review-diff")?.textContent || "", /new content/);
    assert.doesNotMatch(container.textContent || "", /No unstaged changes to display/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Git working-tree lock survives GitPanel unmount and unlocks only after its result", async () => {
  let resolveAction!: () => void;
  const actionPending = new Promise<void>((resolve) => { resolveAction = resolve; });
  const backend: Backend = {
    files: new Map([["/repo|file.txt", { text: "saved\n", etag: '"1"' }]]),
    putResults: [200], putCount: 0,
    holdGitAction: { promise: actionPending, resolve: resolveAction },
  };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await openFile(container);
    const gitTab = container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Git"]');
    assert.ok(gitTab); act(() => gitTab.click()); await flush();
    const branch = container.querySelector<HTMLSelectElement>('select[aria-label="Switch branch"]');
    assert.ok(branch);
    const reactProps = Object.keys(branch).find((key) => key.startsWith("__reactProps$"));
    assert.ok(reactProps);
    const handlers = (branch as unknown as Record<string, { onChange: (event: unknown) => void }>)[reactProps];
    await act(async () => handlers.onChange({ target: { value: "feature" } })); await flush();
    const confirm = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Confirm switch"));
    assert.ok(confirm); act(() => confirm.click());
    for (let attempt = 0; attempt < 20 && !backend.gitActionCount; attempt++) await flush();
    assert.equal(backend.gitActionCount, 1);
    const editorTab = container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Editor:file.txt"]');
    assert.ok(editorTab); act(() => editorTab.click()); await flush();
    let editor = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Edit file.txt"]');
    assert.ok(editor);
    assert.equal(editor.readOnly, true, "switching panels must not release the operation's editor lock");
    assert.match(container.textContent || "", /Git operation in progress/i);
    resolveAction();
    for (let attempt = 0; attempt < 20; attempt++) await flush();
    editor = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Edit file.txt"]');
    assert.ok(editor);
    assert.equal(editor.readOnly, false, "a confirmed result releases the matching lock");
    assert.equal(backend.gitState, "git-state-b");
  } finally { resolveAction(); act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("unknown Git result keeps the unmounted workspace locked until status is rechecked", async () => {
  const backend: Backend = {
    files: new Map([["/repo|file.txt", { text: "saved\n", etag: '"1"' }]]),
    putResults: [200], putCount: 0, gitActionResultUnknown: true,
  };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await openFile(container);
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Git"]')?.click()); await flush();
    const branch = container.querySelector<HTMLSelectElement>('select[aria-label="Switch branch"]'); assert.ok(branch);
    const reactProps = Object.keys(branch).find((key) => key.startsWith("__reactProps$")); assert.ok(reactProps);
    const handlers = (branch as unknown as Record<string, { onChange: (event: unknown) => void }>)[reactProps];
    await act(async () => handlers.onChange({ target: { value: "feature" } })); await flush();
    const confirm = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Confirm switch")); assert.ok(confirm);
    act(() => confirm.click());
    for (let attempt = 0; attempt < 20 && !backend.gitActionCount; attempt++) await flush();
    for (let attempt = 0; attempt < 10; attempt++) await flush();
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Editor:file.txt"]')?.click()); await flush();
    const editor = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Edit file.txt"]'); assert.ok(editor);
    assert.equal(editor.readOnly, true);
    assert.match(container.textContent || "", /Git operation result unknown/i);
    const recheck = [...container.querySelectorAll("button")].find((button) => button.textContent === "Recheck Git status"); assert.ok(recheck);
    act(() => recheck.click()); await flush(); await flush();
    assert.equal(editor.readOnly, false);
    assert.match(container.textContent || "", /Current branch: feature/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

function mount(container: HTMLElement, cwd = "/repo") {
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props(cwd))));
  return root;
}

test("Workspace retries a 503 and confirms the committed file and ETag", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [503, 200], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await openFile(container);
    setEditor(container, "edited\n");
    const autosave = container.querySelector("input[type=checkbox]") as HTMLInputElement;
    act(() => autosave.click());
    for (let attempt = 0; attempt < 4; attempt++) {
      await act(async () => new Promise((resolve) => setTimeout(resolve, 1300)));
    }
    assert.equal(backend.putCount, 2);
    assert.equal(backend.files.get("/repo|file.txt")?.text, "edited\n");
    assert.equal(backend.files.get("/repo|file.txt")?.etag, '"3"');
    assert.equal(container.querySelector('[role="status"]')?.textContent?.includes("Saved"), true);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace stops after three transient retries and leaves manual save enabled", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [503, 503, 503, 200], putCount: 0 };
  const restoreFetch = installBackend(backend); const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await openFile(container); setEditor(container, "manual retry\n");
    act(() => (container.querySelector("input[type=checkbox]") as HTMLInputElement).click());
    for (let attempt = 0; attempt < 5; attempt++)
      await act(async () => new Promise((resolve) => setTimeout(resolve, 1300)));
    assert.equal(backend.putCount, 3);
    assert.match(container.querySelector('[role="status"]')?.textContent || "", /paused after 3 attempts/);
    const retry = container.querySelector('button[aria-label="Retry save file"]') as HTMLButtonElement;
    assert.ok(retry); assert.equal(retry.disabled, false);
    act(() => retry.click()); await flush();
    assert.equal(backend.putCount, 4);
    assert.equal(backend.files.get("/repo|file.txt")?.text, "manual retry\n");
    assert.equal(backend.files.get("/repo|file.txt")?.etag, '"5"');
    assert.match(container.querySelector('[role="status"]')?.textContent || "", /Saved/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("a saved file reports unavailable recovery without claiming a copy exists", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [200], putCount: 0, recoveryUnavailable: true };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await openFile(container);
    assert.match(container.textContent || "", /Secure crash recovery is unavailable/);
    setEditor(container, "edited\n");
    act(() => (container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement).click());
    await flush(); await flush();
    assert.equal(backend.files.get("/repo|file.txt")?.text, "edited\n");
    assert.match(container.textContent || "", /file was saved, but secure recovery is unavailable\. Existing recovery copies could not be checked or removed/);
    setEditor(container, "edited again\n");
    act(() => (container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement).click());
    await flush(); await flush();
    assert.equal(backend.files.get("/repo|file.txt")?.text, "edited again\n");
    assert.match(container.textContent || "", /file was saved, but secure recovery is unavailable\. Existing recovery copies could not be checked or removed/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace verifies a lost PUT response by rereading without a second write", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: ["drop"], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await openFile(container); setEditor(container, "edited\n");
    const save = container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement;
    act(() => save.click()); await flush();
    assert.equal(backend.putCount, 1);
    const retry = container.querySelector('button[aria-label="Retry save file"]') as HTMLButtonElement;
    assert.ok(retry);
    act(() => retry.click()); await flush();
    assert.equal(backend.files.get("/repo|file.txt")?.text, "edited\n");
    assert.equal(backend.files.get("/repo|file.txt")?.etag, '"2"');
    assert.equal(backend.putCount, 1);
    assert.match(container.querySelector('[role="status"]')?.textContent || "", /Saved/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace preserves a newer edit when an in-flight save fails", async () => {
  let resolve!: () => void;
  const pending = new Promise<void>((res) => { resolve = res; });
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [503], putCount: 0, holdPut: { promise: pending, resolve } };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await openFile(container); setEditor(container, "first edit\n");
    act(() => (container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement).click());
    await flush(); setEditor(container, "newer edit\n");
    backend.holdPut = undefined;
    resolve(); await flush(); await flush();
    assert.equal((container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement).value, "newer edit\n");
    assert.equal(backend.putCount, 1);
    assert.match(container.querySelector('[role="status"]')?.textContent || "", /newer edit was kept/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace rereads and three-way merges after a 412 before showing conflicts", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [412], putCount: 0 };
  const restoreFetch = installBackend(backend); const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await openFile(container); setEditor(container, "local\n");
    act(() => (container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement).click());
    await flush();
    assert.equal(backend.putCount, 1);
    assert.equal((container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement).value, "<<<<<<< Your edit (1)\nlocal\n=======\nremote\n>>>>>>> Server update (1)\n");
    assert.match(container.textContent || "", /Resolve conflicting edits/);
    assert.equal((container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement).readOnly, true);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace does not retry 401 and preserves drafts when the file disappears", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [401], putCount: 0 };
  const restoreFetch = installBackend(backend); const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await openFile(container); setEditor(container, "retained\n");
    act(() => (container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement).click()); await flush();
    assert.equal(backend.putCount, 1);
    backend.files.delete("/repo|file.txt");
    act(() => (container.querySelector("button[aria-label='Refresh workspace']") as HTMLButtonElement).click()); await flush();
    assert.equal((container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement).readOnly, true);
    assert.equal((container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement).value, "retained\n");
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("a late save response is stored only under its original project", async () => {
  let resolve!: () => void;
  const pending = new Promise<void>((res) => { resolve = res; });
  const backend: Backend = {
    files: new Map([
      ["/repo-a|file.txt", { text: "project A\n", etag: '"1"' }],
      ["/repo-b|file.txt", { text: "project B\n", etag: '"1"' }],
    ]),
    putResults: [200],
    putCount: 0,
    holdPut: { promise: pending, resolve },
  };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props("/repo-a"))));
  try {
    await openFile(container);
    setEditor(container, "saved to A\n");
    act(() => (container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement).click());
    await flush();
    backend.holdPut = undefined;
    act(() => root.render(createElement(Workspace, props("/repo-b"))));
    await openFile(container);
    resolve();
    await flush(); await flush();
    assert.equal(backend.putCount, 1);
    assert.equal(backend.files.get("/repo-a|file.txt")?.text, "saved to A\n");
    assert.equal(backend.files.get("/repo-b|file.txt")?.text, "project B\n");
    assert.equal((container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement).value, "project B\n");
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace requires explicit recovery, merges against the latest file, and deletes recovery after confirmed save", async () => {
  const backend: Backend = {
    files: new Map([["/repo|file.txt", { text: "base\nserver\n", etag: '"2"' }]]),
    putResults: [200], putCount: 0,
    recovery: [{ version: 1, id: "recovery-file.txt", server: "http://server", workspace: "/repo", path: "file.txt", base: "base\nkeep\n", etag: '"1"', draft: "local\nkeep\n", updatedAt: new Date().toISOString() }],
  };
  let releaseSave = () => {};
  const saveHold = new Promise<void>((resolve) => { releaseSave = resolve; });
  backend.holdPut = { promise: saveHold, resolve: releaseSave };
  const restoreFetch = installBackend(backend); const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await flush();
    const review = [...container.querySelectorAll("button")].find((button) => button.textContent === "Review");
    assert.ok(review, "encrypted recovery candidate is listed");
    act(() => review.click()); await flush();
    const editor = container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement;
    assert.ok(editor);
    assert.equal(editor.value, "base\nserver\n", "candidate is not silently applied");
    const recover = [...container.querySelectorAll("button")].find((button) => button.textContent === "Recover and merge");
    assert.ok(recover);
    act(() => recover.click()); await flush();
    assert.equal(editor.value, "local\nserver\n");
    assert.equal(backend.putCount, 0, "recovery does not auto-write to the server");
    const save = container.querySelector('button[aria-label="Save file"]') as HTMLButtonElement;
    assert.ok(save); act(() => save.click());
    for (let attempt = 0; attempt < 20 && backend.putCount === 0; attempt++)
      await act(async () => new Promise((resolve) => setTimeout(resolve, 10)));
    assert.equal(backend.recovery?.length, 1, "recovery remains until the server confirms the write");
    releaseSave();
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    assert.equal(backend.files.get("/repo|file.txt")?.text, "local\nserver\n");
    assert.equal(backend.recovery?.length, 0, "recovery record is removed only after confirmed save");
  } finally { releaseSave(); act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace keeps unresolved conflicts from a recovered draft read-only", async () => {
  const backend: Backend = {
    files: new Map([["/repo|file.txt", { text: "server\n", etag: '"2"' }]]),
    putResults: [200], putCount: 0,
    recovery: [{ version: 1, id: "recovery-file.txt", server: "http://server", workspace: "/repo", path: "file.txt", base: "base\n", etag: '"1"', draft: "local\n", updatedAt: new Date().toISOString() }],
  };
  const restoreFetch = installBackend(backend); const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await flush();
    const review = [...container.querySelectorAll("button")].find((button) => button.textContent === "Review");
    assert.ok(review); act(() => review.click()); await flush();
    const recover = [...container.querySelectorAll("button")].find((button) => button.textContent === "Recover and merge");
    assert.ok(recover); act(() => recover.click()); await flush();
    const actualEditor = container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement;
    assert.ok(actualEditor);
    assert.equal(actualEditor.readOnly, true);
    assert.match(container.textContent || "", /Resolve recovered draft conflicts/);
    assert.equal(backend.putCount, 0);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace can explicitly discard a recovery candidate without applying it", async () => {
  const backend: Backend = {
    files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]),
    putResults: [200], putCount: 0,
    recovery: [{ version: 1, id: "recovery-file.txt", server: "http://server", workspace: "/repo", path: "file.txt", base: "base\n", etag: '"1"', draft: "private unsaved text\n", updatedAt: new Date().toISOString() }],
  };
  const restoreFetch = installBackend(backend); const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await flush();
    const review = [...container.querySelectorAll("button")].find((button) => button.textContent === "Review");
    assert.ok(review); act(() => review.click()); await flush();
    const discard = [...container.querySelectorAll("button")].find((button) => button.textContent === "Discard recovery draft");
    assert.ok(discard); act(() => discard.click()); await flush();
    assert.equal((container.querySelector("textarea[aria-label^='Edit ']") as HTMLTextAreaElement).value, "base\n");
    assert.equal(backend.recovery?.length, 0);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("Workspace protects unsaved text when a branch removes the open file", async () => {
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [200], putCount: 0 };
  const restoreFetch = installBackend(backend); const container = document.createElement("div"); document.body.append(container); const root = mount(container);
  try {
    await openFile(container); const editor = setEditor(container, "branch-local draft\n");
    backend.files.delete("/repo|file.txt");
    act(() => root.render(createElement(Workspace, { ...props(), version: 1 })));
    await flush(); await flush();
    assert.equal(editor.value, "branch-local draft\n");
    assert.equal(editor.readOnly, true);
    assert.match(container.textContent || "", /missing on the current branch/);
    assert.equal(backend.putCount, 0);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("switching workspace language preserves an open unsaved file", async () => {
  const { setLanguage } = await import("../../i18n.ts");
  const backend: Backend = { files: new Map([["/repo|file.txt", { text: "base\n", etag: '"1"' }]]), putResults: [200], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await openFile(container);
    setEditor(container, "unsaved content");
    await act(async () => { setLanguage("ja"); });
    const editor = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="file.txtを編集"]');
    assert.equal(editor?.value, "unsaved content");
    assert.match(container.textContent || "", /編集 · file.txt/);
    assert.match(container.textContent || "", /未保存の編集/);
    assert.equal(backend.putCount, 0);
    await act(async () => { setLanguage("en"); });
    assert.equal(container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Edit file.txt"]')?.value, "unsaved content");
  } finally { act(() => { setLanguage("en"); root.unmount(); }); container.remove(); restoreFetch(); }
});

test("file tree distinguishes loading, failure, retry and an empty directory", async () => {
  let release!: () => void;
  const backend: Backend = { files: new Map(), putResults: [], putCount: 0, failTree: true, holdTree: new Promise<void>((resolve) => { release = resolve; }) };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = mount(container);
  try {
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /Loading files/);
    assert.doesNotMatch(container.textContent || "", /No files in this directory/);
    backend.holdTree = undefined;
    await act(async () => { release(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /Could not load the file list/);
    assert.doesNotMatch(container.textContent || "", /No files in this directory/);
    backend.failTree = false;
    await act(async () => { ([...container.querySelectorAll("button")].find((button) => button.textContent === "Retry") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /No files in this directory/);
  } finally { if (release) release(); act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("with many untracked files only the first ones are read; the rest are read when asked", async () => {
  const names = Array.from({ length: 12 }, (_, index) => `src/new ${String(index).padStart(2, "0")}.ts`);
  const backend: Backend = { files: new Map(names.map((name) => [`/repo|${name}`, { text: `content of ${name}`, etag: '"1"' }])), putResults: [], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props("/repo", { changes: names.map((path) => ({ status: "??", path })) }))));
  try {
    await flush();
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Diff:*"]')?.click());
    await flush();
    assert.equal((container.textContent?.match(/content of src/g) || []).length, 10);
    const last = container.querySelector(`[aria-label="Untracked file ${names[11]}"]`);
    assert.ok(last, "every new file is named");
    act(() => (last.querySelector("button") as HTMLButtonElement).click());
    await flush();
    assert.match(last.textContent || "", /content of src\/new 11\.ts/);
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

test("untracked directories are opened in the file tree, not fetched as files", async () => {
  const backend: Backend = { files: new Map(), putResults: [], putCount: 0 };
  const restoreFetch = installBackend(backend);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(Workspace, props("/repo", { changes: [{ status: "??", path: "new-folder/" }] }))));
  try {
    await flush();
    act(() => container.querySelector<HTMLButtonElement>('[data-panel-tab-id="Diff:*"]')?.click());
    await flush();
    const preview = container.querySelector('[aria-label="Untracked folder new-folder/"]');
    assert.ok(preview);
    assert.match(preview.textContent || "", /Untracked folder/);
    assert.equal((backend.fsReadPaths || []).includes("new-folder/"), false);
    await act(async () => { (preview.querySelector("button") as HTMLButtonElement).click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(container.querySelector('[data-panel-tab-id="Files"]')?.getAttribute("aria-selected"), "true");
  } finally { act(() => root.unmount()); container.remove(); restoreFetch(); }
});

