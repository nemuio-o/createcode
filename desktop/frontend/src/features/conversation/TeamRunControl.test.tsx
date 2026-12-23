import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import TeamRunControl from "./TeamRunControl.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function bridgeResponse(status: number, body: unknown) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

test("team run retries an unknown result with the same key and opens a returned conversation", async () => {
  const originalFetch = globalThis.fetch;
  const requests: Array<{ method: string; path: string; body?: Record<string, unknown>; headers: Record<string, string> }> = [];
  let teamCalls = 0;
  const opened: Array<[string, string]> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string; body?: string; headers: Record<string, string> };
    const body = request.body ? JSON.parse(request.body) as Record<string, unknown> : undefined;
    requests.push({ method: request.method, path: request.path, body, headers: request.headers });
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: true });
    if (request.path === "/api/v1/agents") return bridgeResponse(200, { items: [{ id: "planner", name: "Planner", model: "local-fixture" }, { id: "reviewer", name: "Reviewer", model: "local-fixture" }] });
    if (request.path === "/api/v1/teams/run" && request.method === "POST") {
      teamCalls += 1;
      if (teamCalls === 1) return bridgeResponse(504, { title: "gateway timeout", detail: "synthetic lost response" });
      return bridgeResponse(200, { results: [{ name: "Planner", model: "local-fixture", sessionID: "ses_team_child", output: "Review complete." }] });
    }
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(TeamRunControl, { sessionID: "ses_source", cwd: "C:/synthetic/project", prompt: "Review the API boundary.", onOpenSession: (id, cwd) => opened.push([id, cwd]) })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Run with agent team"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const checkboxes = [...container.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];
    assert.equal(checkboxes.length, 2);
    await act(async () => { checkboxes[0].click(); checkboxes[1].click(); });
    const run = [...container.querySelectorAll("button")].find((button) => button.textContent === "Run team in Plan mode")!;
    assert.equal(run.disabled, false);
    await act(async () => { run.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.match(container.textContent || "", /Outcome unknown/);
    const retry = [...container.querySelectorAll("button")].find((button) => button.textContent === "Retry safely")!;
    await act(async () => { retry.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /Review complete\./);

    const posts = requests.filter((request) => request.path === "/api/v1/teams/run");
    assert.equal(posts.length, 2);
    assert.equal(posts[0].headers["Idempotency-Key"], posts[1].headers["Idempotency-Key"]);
    assert.deepEqual(posts[0].body, posts[1].body);
    assert.deepEqual(posts[0].body?.agents, ["Planner", "Reviewer"]);
    assert.equal(posts[0].body?.sessionID, "ses_source");
    assert.equal(posts[0].body?.cwd, "C:/synthetic/project");

    const open = [...container.querySelectorAll("button")].find((button) => button.textContent === "Open conversation")!;
    await act(async () => { open.click(); });
    assert.deepEqual(opened, [["ses_team_child", "C:/synthetic/project"]]);
    assert.equal(container.querySelector("dialog"), null, "the dialog does not stay over the opened conversation");
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("explains the admin requirement and prevents a team POST when access is unavailable", async () => {
  const originalFetch = globalThis.fetch;
  const requests: Array<{ method: string; path: string }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    requests.push(request);
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: false });
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(TeamRunControl, { sessionID: "ses_source", cwd: "C:/synthetic/project", prompt: "Review the API boundary." })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Run with agent team"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.match(container.textContent || "", /requires admin access to run an agent team/i);
    const run = [...container.querySelectorAll("button")].find((button) => button.textContent === "Run team in Plan mode");
    assert.ok(run?.disabled);
    await act(async () => { run?.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.equal(requests.some((request) => request.path === "/api/v1/agents"), false, "agent profiles should not be fetched when access is denied");
    assert.equal(requests.some((request) => request.method === "POST" && request.path === "/api/v1/teams/run"), false, "the forbidden team run must not be submitted");
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("limits selected profiles to the server-supported maximum of eight", async () => {
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    if (request.path === "/api/v1/settings") return bridgeResponse(200, { canEditUserConfig: true });
    if (request.path === "/api/v1/agents") return bridgeResponse(200, { items: Array.from({ length: 9 }, (_, index) => ({ id: `agent-${index + 1}`, name: `Agent ${index + 1}` })) });
    throw new Error(`Unexpected request: ${request.method} ${request.path}`);
  };

  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(TeamRunControl, { sessionID: "ses_source", cwd: "C:/synthetic/project", prompt: "Review the API boundary." })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Run with agent team"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    const checkboxes = [...container.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];
    assert.equal(checkboxes.length, 9);
    await act(async () => { checkboxes.slice(0, 8).forEach((checkbox) => checkbox.click()); });
    assert.equal(checkboxes.slice(0, 8).filter((checkbox) => checkbox.checked).length, 8);
    assert.equal(checkboxes[8].disabled, true);
    assert.match(container.textContent || "", /8 of 8 selected/);
    const run = [...container.querySelectorAll("button")].find((button) => button.textContent === "Run team in Plan mode");
    assert.ok(run && !run.disabled, "eight selected profiles satisfy the server limit");
  } finally {
    globalThis.fetch = originalFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});
