import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { MCPSignIn } from "./MCPSignIn.tsx";
import type { MCPSignInApi, MCPAuthStatus } from "./MCPSignIn.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

type ApiCall = { action: string; name: string };

function fakeApi(handlers: {
  start?: (name: string) => Promise<{ status: "pending"; url: string }>;
  cancel?: (name: string) => Promise<{ status: "signed_out" | "signed_in" }>;
  signOut?: (name: string) => Promise<{ status: "signed_out" }>;
  status?: (name: string) => Promise<MCPAuthStatus>;
}) {
  const calls: ApiCall[] = [];
  const api: MCPSignInApi = {
    async start(name) {
      calls.push({ action: "start", name });
      return handlers.start ? handlers.start(name) : { status: "pending", url: "https://auth.example/authorize" };
    },
    async cancel(name) {
      calls.push({ action: "cancel", name });
      return handlers.cancel ? handlers.cancel(name) : { status: "signed_out" };
    },
    async signOut(name) {
      calls.push({ action: "signOut", name });
      return handlers.signOut ? handlers.signOut(name) : { status: "signed_out" };
    },
    async status(name) {
      calls.push({ action: "status", name });
      return handlers.status ? handlers.status(name) : { status: "pending" };
    },
  };
  return { api, calls };
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

function buttonByText(container: HTMLElement, text: string) {
  return [...container.querySelectorAll("button")].find((button) => button.textContent?.trim() === text);
}

function apiError(status: number, message: string) {
  return Object.assign(new Error(message), { status });
}

function installIntervalCapture() {
  const originalSetInterval = globalThis.setInterval;
  const originalClearInterval = globalThis.clearInterval;
  const intervals = new Map<number, { callback: TimerHandler; delay: number }>();
  let next = 0;
  globalThis.setInterval = ((callback: TimerHandler, delay?: number) => {
    const id = ++next;
    intervals.set(id, { callback, delay: delay || 0 });
    return id as unknown as ReturnType<typeof setInterval>;
  }) as unknown as typeof globalThis.setInterval;
  globalThis.clearInterval = ((id: ReturnType<typeof setInterval>) => {
    intervals.delete(id as unknown as number);
  }) as typeof globalThis.clearInterval;
  return {
    delays: () => [...intervals.values()].map((entry) => entry.delay),
    active: () => intervals.size,
    async run() {
      for (const entry of [...intervals.values()]) {
        if (typeof entry.callback === "function") await entry.callback();
      }
    },
    restore() {
      globalThis.setInterval = originalSetInterval;
      globalThis.clearInterval = originalClearInterval;
    },
  };
}

type RenderOptions = {
  canManage?: boolean;
  auth?: { signedIn: boolean; expired: boolean; expiresAt?: string; scopes: string[]; flow?: { status: "pending" | "failed"; url?: string; error?: string } };
  api?: MCPSignInApi;
  openURL?: (url: string) => void;
  onChanged?: () => void;
  url?: string;
};

async function render(container: HTMLElement, root: ReturnType<typeof createRoot>, options: RenderOptions = {}) {
  const opened: string[] = [];
  await act(async () => {
    root.render(createElement(MCPSignIn, {
      server: { name: "remote-tools", url: options.url ?? "https://mcp.example/rpc", auth: options.auth },
      canManage: options.canManage ?? true,
      api: options.api,
      openURL: (u: string) => { opened.push(u); options.openURL?.(u); },
      onChanged: options.onChanged,
    }));
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
  return opened;
}

test("signed out shows Sign in and no Sign out", async () => {
  const { api } = fakeApi({});
  const view = setup();
  try {
    await render(view.container, view.root, { api });
    assert.match(view.container.textContent || "", /Not signed in\. Only needed if this server asks for sign-in\./);
    const signIn = buttonByText(view.container, "Sign in");
    assert.ok(signIn, "expected a Sign in button");
    assert.equal(signIn?.disabled, false);
    assert.equal(buttonByText(view.container, "Sign out"), undefined);
    assert.equal(view.container.querySelector('[role="status"]')?.textContent?.includes("Not signed in"), true);
  } finally { view.cleanup(); }
});

test("renders nothing for a server without a url", async () => {
  const { api } = fakeApi({});
  const view = setup();
  try {
    await render(view.container, view.root, { api, url: "" });
    assert.equal(view.container.querySelector(".mcp-signin"), null);
  } finally { view.cleanup(); }
});

test("starting a sign-in opens the authorization page and shows the waiting state", async () => {
  const { api, calls } = fakeApi({ start: async () => ({ status: "pending", url: "https://auth.example/authorize?state=1" }) });
  const view = setup();
  const capture = installIntervalCapture();
  try {
    const opened = await render(view.container, view.root, { api });
    await act(async () => {
      buttonByText(view.container, "Sign in")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.deepEqual(opened, ["https://auth.example/authorize?state=1"]);
    assert.deepEqual(calls.filter((call) => call.action === "start").map((call) => call.name), ["remote-tools"]);
    assert.match(view.container.textContent || "", /Finish signing in in your browser\. This page updates when you are done\./);
    assert.ok(buttonByText(view.container, "Open the sign-in page again"));
    assert.ok(buttonByText(view.container, "Cancel"));
    assert.deepEqual(capture.delays(), [1500]);
  } finally { capture.restore(); view.cleanup(); }
});

test("polling reaching signed_in shows Signed in and calls onChanged", async () => {
  const { api } = fakeApi({
    start: async () => ({ status: "pending", url: "https://auth.example/authorize" }),
    status: async () => ({ status: "signed_in", expiresAt: "2026-12-31T10:00:00Z" }),
  });
  let changed = 0;
  const view = setup();
  const capture = installIntervalCapture();
  try {
    await render(view.container, view.root, { api, onChanged: () => { changed++; } });
    await act(async () => {
      buttonByText(view.container, "Sign in")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await act(async () => {
      await capture.run();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.match(view.container.textContent || "", /Signed in\. New Runs can use remote-tools\./);
    assert.match(view.container.textContent || "", /2026/);
    assert.equal(changed, 1);
    assert.equal(capture.active(), 0, "polling stops once signed in");
  } finally { capture.restore(); view.cleanup(); }
});

test("a failed flow shows the server error and offers Try again", async () => {
  const { api } = fakeApi({
    start: async () => ({ status: "pending", url: "https://auth.example/authorize" }),
    status: async () => ({ status: "failed", error: "registration rejected by provider" }),
  });
  const view = setup();
  const capture = installIntervalCapture();
  try {
    await render(view.container, view.root, { api });
    await act(async () => {
      buttonByText(view.container, "Sign in")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await act(async () => {
      await capture.run();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const alert = view.container.querySelector('[role="alert"]');
    assert.match(alert?.textContent || "", /Sign-in failed: registration rejected by provider/);
    assert.ok(buttonByText(view.container, "Try again"));
  } finally { capture.restore(); view.cleanup(); }
});

test("sign out requires the inline confirm before calling the API", async () => {
  const { api, calls } = fakeApi({});
  let changed = 0;
  const view = setup();
  try {
    await render(view.container, view.root, {
      api,
      auth: { signedIn: true, expired: false, scopes: ["read"] },
      onChanged: () => { changed++; },
    });
    assert.match(view.container.textContent || "", /Signed in/);
    await act(async () => { buttonByText(view.container, "Sign out")!.click(); });
    assert.match(view.container.textContent || "", /Sign out of remote-tools\? Runs will not be able to use it until you sign in again\./);
    assert.equal(calls.some((call) => call.action === "signOut"), false, "merely opening the confirm must not sign out");

    await act(async () => { buttonByText(view.container, "Keep signed in")!.click(); });
    assert.equal(buttonByText(view.container, "Keep signed in"), undefined);
    assert.equal(calls.some((call) => call.action === "signOut"), false);

    await act(async () => { buttonByText(view.container, "Sign out")!.click(); });
    await act(async () => {
      buttonByText(view.container, "Sign out")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.equal(calls.filter((call) => call.action === "signOut").length, 1);
    assert.match(view.container.textContent || "", /Not signed in\./);
    assert.equal(changed, 1);
  } finally { view.cleanup(); }
});

test("a 403 from start explains that only the server owner can sign in", async () => {
  const { api } = fakeApi({ start: async () => { throw apiError(403, "operator_only"); } });
  const view = setup();
  try {
    await render(view.container, view.root, { api });
    await act(async () => {
      buttonByText(view.container, "Sign in")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.match(view.container.querySelector('[role="alert"]')?.textContent || "", /Only the server owner can sign in to MCP servers\./);
    assert.ok(buttonByText(view.container, "Sign in"), "the button remains available");
  } finally { view.cleanup(); }
});

test("non-managers get a disabled sign-in button with the owner-only title", async () => {
  const { api } = fakeApi({});
  const view = setup();
  try {
    await render(view.container, view.root, { api, canManage: false });
    const signIn = buttonByText(view.container, "Sign in")!;
    assert.equal(signIn.disabled, true);
    assert.equal(signIn.getAttribute("title"), "Only the server owner can sign in to MCP servers.");
  } finally { view.cleanup(); }
});

test("a pending flow returned by /mcp resumes the waiting state and polls", async () => {
  const { api, calls } = fakeApi({ status: async () => ({ status: "signed_in" }) });
  let changed = 0;
  const view = setup();
  const capture = installIntervalCapture();
  try {
    await render(view.container, view.root, {
      api,
      auth: { signedIn: false, expired: false, scopes: [], flow: { status: "pending", url: "https://auth.example/pending" } },
      onChanged: () => { changed++; },
    });
    assert.match(view.container.textContent || "", /Finish signing in in your browser/);
    assert.deepEqual(capture.delays(), [1500]);
    await act(async () => {
      await capture.run();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.equal(calls[0]?.action, "status");
    assert.match(view.container.textContent || "", /Signed in\. New Runs can use remote-tools\./);
    assert.equal(changed, 1);
  } finally { capture.restore(); view.cleanup(); }
});
