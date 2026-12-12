import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import GithubPanel from "./GithubPanel.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  IS_REACT_ACT_ENVIRONMENT: true,
});
const response = (payload: unknown) => new Response(JSON.stringify(payload), { status: 200 });
const envelope = (value: unknown) => response({ status: 200, body: JSON.stringify(value), headers: {} });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }

test("GitHub loads repository, pull requests, checks and releases when visible with a cwd", async () => {
  const originalFetch = globalThis.fetch;
  const requested: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    requested.push(request.path.split("?", 1)[0]);
    if (request.path.startsWith("/api/v1/github/prs"))
      return envelope({ items: [{ number: 7, title: "Fix login", state: "open", url: "https://github.com/o/r/pull/7", headRefName: "fix", baseRefName: "main", isDraft: false }] });
    if (request.path.startsWith("/api/v1/github/runs"))
      return envelope({ items: [{ databaseId: 1, workflowName: "CI", status: "completed", conclusion: "success", headBranch: "main", headSha: "abcdef1234", displayTitle: "ci", createdAt: "2026-01-01T00:00:00Z", url: "https://github.com/o/r/actions/runs/1" }] });
    if (request.path.startsWith("/api/v1/github/releases"))
      return envelope({ items: [{ name: "v1", tagName: "v1.0.0", publishedAt: "2026-01-01T00:00:00Z", isDraft: false, isPrerelease: false, url: "https://github.com/o/r/releases/tag/v1.0.0" }] });
    if (request.path.startsWith("/api/v1/github"))
      return envelope({ remote: "origin", branch: "main", repo: "o/r" });
    return envelope({ items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(GithubPanel, { cwd: "/work", sessionID: "s1", version: 0, visible: true })));
    await flush();
    assert.ok(requested.includes("/api/v1/github"), "repository request is sent");
    assert.ok(requested.includes("/api/v1/github/prs"), "pull request request is sent");
    assert.ok(requested.includes("/api/v1/github/runs"), "checks request is sent");
    assert.ok(requested.includes("/api/v1/github/releases"), "release request is sent");
    assert.match(container.textContent || "", /#7 Fix login/);
    assert.match(container.textContent || "", /CI/);
    assert.match(container.textContent || "", /v1\.0\.0/);
    assert.doesNotMatch(container.textContent || "", /Loading pull requests/);
  } finally { await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch; }
});

test("GitHub shows an explanatory empty state instead of loading when there is no workspace", async () => {
  const originalFetch = globalThis.fetch;
  const requested: string[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string };
    requested.push(request.path.split("?", 1)[0]);
    return envelope({ items: [] });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(GithubPanel, { cwd: "", sessionID: "", version: 0, visible: true })));
    await flush();
    assert.equal(requested.length, 0, "no request is sent without a workspace");
    assert.doesNotMatch(container.textContent || "", /Loading pull requests/);
    assert.match(container.textContent || "", /Choose a workspace to view its GitHub repository/);
  } finally { await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch; }
});

test("GitHub explains that the GitHub CLI must be installed when the request fails", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => new Response(JSON.stringify({ detail: "gh pr list: exec: \"gh\": executable file not found in %PATH%" }), { status: 502 });
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(GithubPanel, { cwd: "/work", sessionID: "s1", version: 0, visible: true })));
    await flush();
    assert.match(container.textContent || "", /Install the GitHub CLI/);
    assert.doesNotMatch(container.textContent || "", /Loading pull requests/);
  } finally { await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch; }
});
