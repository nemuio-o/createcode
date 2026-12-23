import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import TriggerControl from "./TriggerControl.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function bridgeResponse(status: number, body: unknown) {
  return new Response(JSON.stringify({ status, body: JSON.stringify(body), headers: {} }), { status: 200 });
}

test("trigger editor supplies workspace and explains glob semantics", async () => {
  const originalFetch = globalThis.fetch;
  const requests: Array<{ method: string; path: string }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    requests.push(request);
    return bridgeResponse(200, { items: [] });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(TriggerControl, { sessionID: "ses_fixture", cwd: "C:/workspace/project" })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Manage file triggers"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /C:\/workspace\/project/);
    assert.match(container.textContent || "", /\*\* matches zero or more folders/);
    assert.match(container.textContent || "", /changes made by a triggered task can match again/);
    assert.deepEqual(requests.map((request) => request.method), ["GET"]);
    assert.match(requests[0].path, /sessionID=ses_fixture/);
    assert.match(requests[0].path, /cwd=C%3A%2Fworkspace%2Fproject/);
  } finally {
    await act(async () => { root.unmount(); });
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("known trigger validation errors do not look like unknown saves or reload stale rules", async () => {
  const originalFetch = globalThis.fetch;
  const requests: Array<{ method: string; path: string }> = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string; path: string };
    requests.push(request);
    if (request.method === "PUT") return bridgeResponse(400, { title: "invalid triggers", detail: "file pattern cannot leave the workspace" });
    return bridgeResponse(200, { items: [{ Name: "existing", Glob: "src/**/*.ts", Prompt: "Review changes." }] });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => { root.render(createElement(TriggerControl, { sessionID: "ses_fixture", cwd: "C:/workspace/project" })); });
    await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="Manage file triggers"]')!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /existing/);
    await act(async () => { container.querySelector<HTMLButtonElement>(".trigger-control-list article button")!.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /The rule was not saved/);
    assert.match(container.textContent || "", /file pattern cannot leave the workspace/);
    assert.doesNotMatch(container.textContent || "", /result may be unknown/i);
    assert.deepEqual(requests.map((request) => request.method), ["GET", "PUT"], "a definitive 400 must not trigger an unnecessary reload");
    assert.match(container.textContent || "", /existing/, "the previous rule remains displayed after the server rejects the change");
  } finally {
    await act(async () => { root.unmount(); });
    container.remove();
    globalThis.fetch = originalFetch;
  }
});

test("rules that could not be loaded cannot be overwritten", async () => {
  const originalFetch = globalThis.fetch;
  const methods: string[] = [];
  let failing = true;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { method: string };
    methods.push(request.method);
    return failing ? bridgeResponse(503, { detail: "not reachable" }) : bridgeResponse(200, { items: [{ Name: "existing", Glob: "src/**/*.ts", Prompt: "Review changes." }] });
  };
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const press = (button: HTMLButtonElement) => act(async () => { button.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
  try {
    await act(async () => { root.render(createElement(TriggerControl, { sessionID: "ses_fixture", cwd: "C:/workspace/project" })); });
    await press(container.querySelector<HTMLButtonElement>('[aria-label="Manage file triggers"]')!);
    const form = container.querySelector<HTMLFieldSetElement>(".trigger-control-form")!;
    assert.equal(form.disabled, true);
    assert.match(container.querySelector('[role="alert"]')?.textContent || "", /could not be loaded.*not reachable/);
    assert.doesNotMatch(container.textContent || "", /No file triggers are configured/);
    failing = false;
    await press([...container.querySelectorAll("button")].find((button) => button.textContent === "Reload")!);
    assert.equal(form.disabled, false);
    assert.match(container.textContent || "", /existing/);
    assert.equal(methods.includes("PUT"), false);
  } finally {
    await act(async () => { root.unmount(); });
    container.remove();
    globalThis.fetch = originalFetch;
  }
});
