import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import type { Run, Session } from "../../api";
import AwaySummary from "./AwaySummary";
import { AWAY_SHOW_MS, AWAY_THRESHOLD_MS } from "./awayModel";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, localStorage: dom.window.localStorage, IS_REACT_ACT_ENVIRONMENT: true });

const START = 1_800_000_000_000;
const session = { id: "s", title: "Fix the redirect", cwd: "/w", model: "", mode: "", pinned: false, archived: false, updated_at: 0 } as Session;
const finished = { ID: "r", SessionID: "s", Status: "completed", Prompt: "p", CWD: "/w", Error: "", CreatedAt: START, UpdatedAt: START + 1000, EndedAt: START + 1000 } as Run;

async function awayThenBack(context: test.TestContext, runs: Run[]) {
  context.mock.timers.enable({ apis: ["Date", "setTimeout"], now: START });
  // The component uses window timers; point them at the mocked ones.
  Object.assign(dom.window, { setTimeout: globalThis.setTimeout, clearTimeout: globalThis.clearTimeout });
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const draw = (place: string) => act(async () => root.render(createElement(AwaySummary, { sessions: [session], runs, approvals: [], place, onOpenSession() {} })));
  await draw("home");
  context.mock.timers.setTime(START + AWAY_THRESHOLD_MS + 5000);
  await act(async () => { dom.window.dispatchEvent(new dom.window.Event("pointerdown")); });
  return { container, draw, summary: () => container.querySelector<HTMLElement>(".app-away"), close: async () => { await act(async () => root.unmount()); container.remove(); } };
}

test("the summary goes away by itself", async (context) => {
  const view = await awayThenBack(context, [finished]);
  assert.ok(view.summary());
  await act(async () => { context.mock.timers.tick(AWAY_SHOW_MS + 1); });
  assert.equal(view.summary(), null);
  await view.close();
});

test("a click anywhere on it, or moving to another tab, puts it away", async (context) => {
  const view = await awayThenBack(context, [finished]);
  await act(async () => { view.summary()!.querySelector<HTMLElement>("h2")!.click(); });
  assert.equal(view.summary(), null);
  await view.close();
  context.mock.timers.reset();
  const other = await awayThenBack(context, [finished]);
  assert.ok(other.summary());
  await other.draw("session:s");
  assert.equal(other.summary(), null);
  await other.close();
});

test("nothing is shown when nothing happened", async (context) => {
  const view = await awayThenBack(context, []);
  assert.equal(view.summary(), null);
  await view.close();
});
