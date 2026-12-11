import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { bootstrap } from "./startup";

const document = new JSDOM("<!doctype html><html><body></body></html>").window.document;

test("Wails runtime load failure leaves an actionable startup error instead of a blank root", async () => {
  const root = document.createElement("div");
  let rendered = false;
  let reloadRequested = false;

  const started = await bootstrap({
    root,
    host: "wails.localhost",
    loadRuntime: async () => { throw new TypeError("runtime unavailable"); },
    render: () => { rendered = true; },
    reload: () => { reloadRequested = true; },
  });

  assert.equal(started, false);
  assert.equal(rendered, false);
  assert.match(root.textContent ?? "", /could not start/i);
  assert.match(root.textContent ?? "", /runtime unavailable/);
  assert.equal(root.querySelector('[role="alert"]') !== null, true);
  root.querySelector("button")?.click();
  assert.equal(reloadRequested, true);
});

test("successful Wails runtime load completes before the app mounts", async () => {
  const root = document.createElement("div");
  const calls: string[] = [];
  const target = root.ownerDocument.defaultView as (Window & { wails?: Record<string, unknown> }) | null;
  if (!target) throw new Error("JSDOM window was unavailable");
  const existingWindowApi = { Minimise: () => {}, ToggleMaximise: () => {}, Close: () => {} };
  target.wails = { injectedBridge: true, Window: existingWindowApi };
  const runtimeModules = {
    Events: { On: () => () => {}, Emit: () => {} },
    Window: { Minimise: () => {}, ToggleMaximise: () => {}, Close: () => {} },
  };

  const started = await bootstrap({
    root,
    host: "wails.localhost",
    loadRuntime: async () => { calls.push("runtime"); return runtimeModules; },
    render: () => {
      calls.push("render");
      const installed = (root.ownerDocument.defaultView as (Window & { wails?: typeof runtimeModules }) | null)?.wails;
      assert.equal(installed?.Events, runtimeModules.Events);
      assert.equal(installed?.Window, runtimeModules.Window);
      assert.equal((installed as typeof installed & { injectedBridge?: boolean } | undefined)?.injectedBridge, true);
    },
    reload: () => {},
  });

  assert.equal(started, true);
  assert.deepEqual(calls, ["runtime", "render"]);
  const installed = (root.ownerDocument.defaultView as (Window & { wails?: typeof runtimeModules }) | null)?.wails;
  assert.equal(installed?.Events, runtimeModules.Events);
  assert.equal(installed?.Window, runtimeModules.Window);
  assert.equal((installed as typeof installed & { injectedBridge?: boolean } | undefined)?.injectedBridge, true);
});

test("browser development mode mounts without attempting the Wails runtime", async () => {
  const root = document.createElement("div");
  let rendered = false;

  const started = await bootstrap({
    root,
    host: "localhost",
    loadRuntime: async () => { throw new Error("must not be requested"); },
    render: () => { rendered = true; },
    reload: () => {},
  });

  assert.equal(started, true);
  assert.equal(rendered, true);
});
