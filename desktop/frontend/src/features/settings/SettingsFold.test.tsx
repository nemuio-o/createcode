import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import SettingsFold from "./SettingsFold.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return (key ? (element as unknown as Record<string, Record<string, (event: never) => void>>)[key] : {}) as Record<string, (event: never) => void>;
}

function mount(id: string) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const cleanup = async () => {
    await act(async () => root.unmount());
    container.remove();
  };
  const render = () => act(async () => root.render(createElement(SettingsFold, { id, title: "Screens", children: createElement("p", null, "Body text") })));
  return { container, cleanup, render };
}

test("the heading toggles the body and reports aria-expanded", async () => {
  localStorage.clear();
  const view = mount("screens");
  try {
    await view.render();
    const button = view.container.querySelector<HTMLButtonElement>(".settings-fold-heading button")!;
    const body = view.container.querySelector<HTMLElement>(".settings-fold-body")!;
    assert.equal(button.getAttribute("aria-expanded"), "true", "the section starts open");
    assert.equal(button.getAttribute("aria-controls"), body.id);
    assert.equal(body.hidden, false);
    assert.match(view.container.querySelector("h3")?.textContent ?? "", /Screens/);

    await act(async () => props(button).onClick({} as never));
    assert.equal(button.getAttribute("aria-expanded"), "false");
    assert.equal(body.hidden, true);
    assert.equal(localStorage.getItem("createcode.settingsFold.screens"), "closed");

    await act(async () => props(button).onClick({} as never));
    assert.equal(button.getAttribute("aria-expanded"), "true");
    assert.equal(body.hidden, false);
    assert.equal(localStorage.getItem("createcode.settingsFold.screens"), "open");
  } finally {
    await view.cleanup();
    localStorage.clear();
  }
});

test("the closed state is remembered across a remount", async () => {
  localStorage.clear();
  localStorage.setItem("createcode.settingsFold.screens", "closed");
  const view = mount("screens");
  try {
    await view.render();
    assert.equal(view.container.querySelector<HTMLButtonElement>(".settings-fold-heading button")?.getAttribute("aria-expanded"), "false");
    assert.equal(view.container.querySelector<HTMLElement>(".settings-fold-body")?.hidden, true);
  } finally {
    await view.cleanup();
    localStorage.clear();
  }
});

test("a fresh section defaults to open", async () => {
  localStorage.clear();
  const view = mount("notifications");
  try {
    await view.render();
    assert.equal(view.container.querySelector<HTMLButtonElement>(".settings-fold-heading button")?.getAttribute("aria-expanded"), "true");
    assert.equal(view.container.querySelector<HTMLElement>(".settings-fold-body")?.hidden, false);
  } finally {
    await view.cleanup();
    localStorage.clear();
  }
});
