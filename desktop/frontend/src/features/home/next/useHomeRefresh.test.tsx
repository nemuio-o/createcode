import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { REFRESH_EVERY_MS, REFRESH_STALE_MS, useHomeRefresh } from "./useHomeRefresh.ts";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

test("Home reads again when a run ends, on return to the window, and while it stays in view", async (context) => {
  context.mock.timers.enable({ apis: ["Date", "setInterval"] });
  dom.window.setInterval = globalThis.setInterval as never;
  dom.window.clearInterval = globalThis.clearInterval as never;
  let key = -1;
  function Probe({ runs }: { runs: string[] }) { [key] = useHomeRefresh(runs); return null; }
  const root = createRoot(document.createElement("div"));
  const show = (runs: string[]) => act(async () => { root.render(createElement(Probe, { runs })); });
  const comeBack = () => act(async () => { window.dispatchEvent(new dom.window.Event("focus")); });
  let hidden = false;
  Object.defineProperty(document, "hidden", { configurable: true, get: () => hidden });

  await show(["a"]);
  await show(["a", "b"]);
  assert.equal(key, 0, "a run that starts changes nothing yet");
  await show(["b"]);
  assert.equal(key, 1, "a run ended");

  await comeBack();
  assert.equal(key, 1, "just read");
  await act(async () => { context.mock.timers.tick(REFRESH_STALE_MS); });
  await comeBack();
  assert.equal(key, 2);

  await act(async () => { context.mock.timers.tick(REFRESH_EVERY_MS); });
  assert.equal(key, 3, "stayed in view");
  hidden = true;
  await act(async () => { context.mock.timers.tick(REFRESH_EVERY_MS * 2); });
  assert.equal(key, 3, "nothing is read out of view");
  await act(async () => { root.unmount(); });
});
