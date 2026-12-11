import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://127.0.0.1:8191/" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  localStorage: dom.window.localStorage,
  IS_REACT_ACT_ENVIRONMENT: true,
});
Object.defineProperty(globalThis, "navigator", { value: dom.window.navigator, configurable: true });
const requests: Array<{ url: string; method: string; headers: Record<string, string>; body: string }> = [];
let connectAccepted = true;
globalThis.fetch = (async (input: string, init: RequestInit = {}) => {
  const headers = Object.fromEntries(Object.entries((init.headers || {}) as Record<string, string>));
  requests.push({ url: String(input), method: init.method || "GET", headers, body: String(init.body || "") });
  if (String(input) === "/desktop-api/connection" && init.method === "PUT") {
    return new Response(JSON.stringify(connectAccepted
      ? { connected: true, web: true, baseURL: "http://127.0.0.1:8191", csrfToken: "csrf-1", via: "token" }
      : { connected: false, web: true, errorCode: "authentication_required" }), { status: 200 });
  }
  if (String(input) === "/desktop-api/logout") return new Response(null, { status: 204 });
  return new Response("{}", { status: 200 });
}) as typeof fetch;

// react-dom reads the DOM globals when it loads, so it is imported after they exist.
const { createRoot } = await import("react-dom/client");
const { WebConnectionSettings } = await import("./WebConnectionSettings.tsx");

function mount(props: Parameters<typeof WebConnectionSettings>[0]) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(WebConnectionSettings, props)));
  return { container, done: () => { act(() => root.unmount()); container.remove(); } };
}

test("signed out: no server URL field, pairing guidance and a token sign-in", async () => {
  requests.length = 0;
  const connected: unknown[] = [];
  const view = mount({ connection: { connected: false, web: true, baseURL: "http://127.0.0.1:8191" }, onConnected: (value) => connected.push(value), onConnectionChanging: () => true });
  try {
    assert.equal(view.container.querySelector('input[type="url"]'), null, "the web page is the server, so there is no URL field");
    assert.match(view.container.textContent || "", /createcode pair/);
    assert.match(view.container.textContent || "", /expires after 5 minutes/);
    const input = view.container.querySelector<HTMLInputElement>('input[type="password"]')!;
    const setter = Object.getOwnPropertyDescriptor(dom.window.HTMLInputElement.prototype, "value")!.set!;
    act(() => { setter.call(input, "secret-token"); input.dispatchEvent(new dom.window.Event("input", { bubbles: true })); });
    assert.equal(view.container.querySelector<HTMLButtonElement>("form button")!.disabled, false, `typed: ${input.value}`);
    const form = view.container.querySelector("form")!;
    await act(async () => { form.dispatchEvent(new dom.window.Event("submit", { bubbles: true, cancelable: true })); });
    const put = requests.find((item) => item.method === "PUT");
    assert.ok(put);
    assert.deepEqual(JSON.parse(put.body), { baseURL: "", token: "secret-token", useLocalPipe: false });
    assert.equal(connected.length, 1);
  } finally { view.done(); }
});

test("a rejected token shows an error and does not connect", async () => {
  connectAccepted = false;
  const connected: unknown[] = [];
  const view = mount({ connection: { connected: false, web: true, baseURL: "http://127.0.0.1:8191" }, onConnected: (value) => connected.push(value), onConnectionChanging: () => true });
  try {
    const input = view.container.querySelector<HTMLInputElement>('input[type="password"]')!;
    const setter = Object.getOwnPropertyDescriptor(dom.window.HTMLInputElement.prototype, "value")!.set!;
    act(() => { setter.call(input, "wrong"); input.dispatchEvent(new dom.window.Event("input", { bubbles: true })); });
    await act(async () => { view.container.querySelector("form")!.dispatchEvent(new dom.window.Event("submit", { bubbles: true, cancelable: true })); });
    assert.equal(connected.length, 0);
    assert.match(view.container.querySelector('[role="alert"]')?.textContent || "", /not accepted/);
  } finally { connectAccepted = true; view.done(); }
});

test("signed in: sign out posts to /desktop-api/logout with the CSRF header, then reloads", async () => {
  // A connection response hands the CSRF token to api.ts.
  const { connection } = await import("../../api.ts");
  globalThis.fetch = (async (input: string, init: RequestInit = {}) => {
    requests.push({ url: String(input), method: init.method || "GET", headers: (init.headers || {}) as Record<string, string>, body: String(init.body || "") });
    if (String(input) === "/desktop-api/connection") return new Response(JSON.stringify({ connected: true, web: true, csrfToken: "csrf-2", via: "pairing" }), { status: 200 });
    return new Response(null, { status: 204 });
  }) as typeof fetch;
  await connection();
  requests.length = 0;
  let reloads = 0;
  const view = mount({ connection: { connected: true, web: true, baseURL: "http://127.0.0.1:8191", via: "pairing" }, onConnected: () => {}, onConnectionChanging: () => true, reload: () => { reloads++; } });
  try {
    assert.match(view.container.textContent || "", /pairing link/);
    assert.match(view.container.textContent || "", /Home Screen app/);
    assert.match(view.container.textContent || "", /Approval notifications/);
    const signOut = [...view.container.querySelectorAll("button")].find((item) => item.textContent?.includes("Sign out"))!;
    await act(async () => { signOut.click(); });
    const logout = requests.find((item) => item.url === "/desktop-api/logout");
    assert.ok(logout);
    assert.equal(logout.method, "POST");
    assert.equal(logout.headers["X-CreateCode-CSRF"], "csrf-2");
    assert.equal(reloads, 1);
  } finally { view.done(); }
});
