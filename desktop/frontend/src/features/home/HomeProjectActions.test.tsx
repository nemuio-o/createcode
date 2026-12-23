import assert from "node:assert/strict";
import test from "node:test";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { JSDOM } from "jsdom";
import type { Project } from "../../api";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
const { default: HomeProjectActions } = await import("./HomeProjectActions.tsx");
const project: Project = { path: "C:\\work\\demo", name: "Demo", sessions: 2, favorite: false };

test("project actions update favorites and require confirmation before removing the list entry", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const favoriteChanges: Array<[string, boolean]> = [];
  const removals: string[] = [];
  try {
    await act(async () => root.render(createElement(HomeProjectActions, {
      project,
      onSetFavorite: async (path, favorite) => { favoriteChanges.push([path, favorite]); },
      onRemove: async (path) => { removals.push(path); },
    })));
    await act(async () => container.querySelector<HTMLButtonElement>("button[aria-pressed]")!.click());
    assert.deepEqual(favoriteChanges, [[project.path, true]]);

    await act(async () => container.querySelector<HTMLButtonElement>(".home-project-remove-trigger")!.click());
    assert.match(container.textContent || "", /folder and threads will not be deleted/i);
    assert.deepEqual(removals, []);
    await act(async () => container.querySelector<HTMLButtonElement>(".home-project-remove-cancel")!.click());
    assert.equal(container.querySelector(".home-project-remove-confirm"), null);

    await act(async () => container.querySelector<HTMLButtonElement>(".home-project-remove-trigger")!.click());
    await act(async () => container.querySelector<HTMLButtonElement>(".home-project-remove-confirm-action")!.click());
    assert.deepEqual(removals, [project.path]);
    assert.equal(container.querySelector(".home-project-remove-confirm"), null);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("remove from project list is hidden when canRemove is false and disabled while offline", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(HomeProjectActions, {
      project,
      canRemove: false,
      onSetFavorite: async () => {},
      onRemove: async () => {},
    })));
    assert.equal(container.querySelector(".home-project-remove-trigger"), null);
    assert.ok(container.querySelector("button[aria-pressed]"));

    await act(async () => root.render(createElement(HomeProjectActions, {
      project,
      canRemove: true,
      disabled: true,
      onSetFavorite: async () => {},
      onRemove: async () => {},
    })));
    const trigger = container.querySelector<HTMLButtonElement>(".home-project-remove-trigger");
    assert.ok(trigger);
    assert.equal(trigger.disabled, true);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("project action errors remain visible and keep removal confirmation available", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(HomeProjectActions, {
      project,
      onSetFavorite: async () => {},
      onRemove: async () => { throw new Error("delete failed"); },
    })));
    await act(async () => container.querySelector<HTMLButtonElement>(".home-project-remove-trigger")!.click());
    await act(async () => container.querySelector<HTMLButtonElement>(".home-project-remove-confirm-action")!.click());
    assert.equal(container.querySelector('[role="alert"]')?.textContent, "delete failed");
    assert.ok(container.querySelector(".home-project-remove-confirm"));
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
