import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import ProposalBar, { type Proposal } from "./ProposalBar.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
const envelope = (status: number, payload: unknown) => new Response(JSON.stringify({ status, body: JSON.stringify(payload), headers: {} }), { status: 200 });
async function flush() { await act(async () => new Promise((resolve) => setTimeout(resolve, 0))); }

type Request = { method: string; path: string; body?: string };

async function render(respond: (request: Request) => Response, onRestored = () => {}) {
  const requests: Request[] = [];
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as Request;
    requests.push(request);
    return respond(request);
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  await act(async () => root.render(createElement(ProposalBar, { path: "notes/proposal.txt", cwd: "C:/work/demo", sessionID: "s1", version: 1, onRestored })));
  await flush();
  return {
    container, requests,
    async cleanup() { await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch; },
  };
}

const differs: Proposal = { available: true, index: 0, run_id: "run-1", created_at: 1, matches_current: false, reason: "", etag: "\"etag-1\"" };
const button = (container: HTMLElement, selector: string) => container.querySelector<HTMLButtonElement>(selector);

test("asks for the history of the selected file and shows the bar when the user edited it", async () => {
  const view = await render(() => envelope(200, { items: [], proposal: differs }));
  try {
    assert.equal(view.requests[0].method, "GET");
    assert.match(view.requests[0].path, /^\/api\/v1\/files\/history\?/);
    const params = new URLSearchParams(view.requests[0].path.split("?")[1]);
    assert.equal(params.get("path"), "notes/proposal.txt");
    assert.equal(params.get("limit"), "1");
    assert.match(view.container.textContent || "", /Differs from the AI's version \(you edited it\)/);
    assert.ok(button(view.container, ".proposal-bar-open"));
  } finally { await view.cleanup(); }
});

test("stays hidden when the file matches the AI's version or the AI never wrote it", async () => {
  for (const proposal of [{ ...differs, matches_current: true }, { available: false, matches_current: false, reason: "none" }, { available: false, matches_current: false, reason: "legacy" }]) {
    const view = await render(() => envelope(200, { items: [], proposal }));
    try { assert.equal(view.container.querySelector(".proposal-bar"), null); } finally { await view.cleanup(); }
  }
});

test("explains in one line when the file is too large to go back", async () => {
  const view = await render(() => envelope(200, { items: [], proposal: { available: false, matches_current: false, reason: "too_large" } }));
  try {
    assert.match(view.container.textContent || "", /too large to go back to the AI's version/);
    assert.equal(button(view.container, ".proposal-bar-open"), null);
  } finally { await view.cleanup(); }
});

test("confirms inline before restoring, and cancel leaves the file alone", async () => {
  const view = await render(() => envelope(200, { items: [], proposal: differs }));
  try {
    await act(async () => button(view.container, ".proposal-bar-open")!.click());
    assert.match(view.container.textContent || "", /stays in the file history/);
    assert.equal(button(view.container, ".proposal-bar-open"), null);
    await act(async () => button(view.container, ".proposal-bar-cancel")!.click());
    assert.equal(view.container.querySelector(".proposal-bar-confirm"), null);
    assert.ok(button(view.container, ".proposal-bar-open"));
    assert.equal(view.requests.filter((request) => request.method === "POST").length, 0);
  } finally { await view.cleanup(); }
});

test("restores with the current etag, refreshes the diff and says so", async () => {
  let restored = false;
  let refreshed = 0;
  const view = await render((request) => {
    if (request.method === "POST") { restored = true; return envelope(200, { path: "notes/proposal.txt", restored: true, etag: "\"etag-2\"" }); }
    return envelope(200, { items: [], proposal: restored ? { ...differs, matches_current: true, etag: "\"etag-2\"" } : differs });
  }, () => { refreshed++; });
  try {
    await act(async () => button(view.container, ".proposal-bar-open")!.click());
    await act(async () => button(view.container, ".proposal-bar-apply")!.click());
    await flush();
    const post = view.requests.find((request) => request.method === "POST")!;
    assert.match(post.path, /^\/api\/v1\/files\/history\/restore\?/);
    assert.deepEqual(JSON.parse(post.body || "{}"), { path: "notes/proposal.txt", target: "proposal", expected_etag: "\"etag-1\"" });
    assert.equal(refreshed, 1);
    assert.match(view.container.textContent || "", /Back to the AI's version\./);
    assert.equal(button(view.container, ".proposal-bar-open"), null);
  } finally { await view.cleanup(); }
});

test("a 409 says the file changed and reloads the proposal", async () => {
  let gets = 0;
  const view = await render((request) => {
    if (request.method === "POST") return envelope(409, { title: "file changed", detail: "etag mismatch", etag: "\"etag-3\"" });
    gets++;
    return envelope(200, { items: [], proposal: { ...differs, etag: gets > 1 ? "\"etag-3\"" : "\"etag-1\"" } });
  });
  try {
    await act(async () => button(view.container, ".proposal-bar-open")!.click());
    await act(async () => button(view.container, ".proposal-bar-apply")!.click());
    await flush();
    assert.equal(gets, 2);
    assert.match(view.container.querySelector("[role=alert]")?.textContent || "", /The file changed/);
    assert.ok(button(view.container, ".proposal-bar-open"));
  } finally { await view.cleanup(); }
});

test("reads the proposal again when the file's diff changes after an outside edit", async () => {
  let gets = 0;
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as Request;
    if (request.method === "GET") gets++;
    return envelope(200, { items: [], proposal: gets > 1 ? differs : { ...differs, matches_current: true } });
  };
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const props = { path: "notes/proposal.txt", cwd: "C:/work/demo", sessionID: "s1", version: 1, onRestored() {} };
  try {
    await act(async () => root.render(createElement(ProposalBar, { ...props, diff: "diff --git a b\n+alpha\n" })));
    await flush();
    assert.equal(container.querySelector(".proposal-bar"), null);
    await act(async () => root.render(createElement(ProposalBar, { ...props, diff: "diff --git a b\n+alpha\n+edited\n" })));
    await flush();
    assert.equal(gets, 2);
    assert.ok(container.querySelector(".proposal-bar-open"));
  } finally {
    await act(async () => root.unmount()); container.remove(); globalThis.fetch = originalFetch;
  }
});
