import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { HomeMenu } from "./HomeMenu.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, Node: dom.window.Node, KeyboardEvent: dom.window.KeyboardEvent, MouseEvent: dom.window.MouseEvent, IS_REACT_ACT_ENVIRONMENT: true });
const t = (english: string) => english;

test("the Home menu opens, moves with arrows, runs an item and returns focus", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  const chosen: string[] = [];
  const items = ["edit", "add", "refresh"].map((id) => ({ id, label: id, onSelect: () => chosen.push(id) }));
  await act(async () => { root.render(createElement(HomeMenu, { items, t })); });
  const trigger = container.querySelector<HTMLButtonElement>("button[aria-haspopup='menu']")!;
  assert.equal(trigger.getAttribute("aria-expanded"), "false");
  await act(async () => { trigger.click(); });
  assert.equal(trigger.getAttribute("aria-expanded"), "true");
  const menu = container.querySelector("[role='menu']")!;
  assert.equal(document.activeElement?.textContent, "edit");
  await act(async () => { menu.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true })); });
  assert.equal(document.activeElement?.textContent, "add");
  await act(async () => { (document.activeElement as HTMLButtonElement).click(); });
  assert.deepEqual(chosen, ["add"]);
  assert.equal(container.querySelector("[role='menu']"), null);
  assert.equal(document.activeElement, trigger);
  await act(async () => { trigger.click(); });
  await act(async () => { container.querySelector("[role='menu']")!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })); });
  assert.equal(container.querySelector("[role='menu']"), null);
  act(() => root.unmount()); container.remove();
});
