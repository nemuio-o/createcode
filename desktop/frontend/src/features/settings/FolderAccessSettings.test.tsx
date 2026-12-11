import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { FolderAccessSettings } from "./FolderAccessSettings.tsx";
import type { FolderAccessApi, FolderLists } from "./FolderAccessSettings.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

function setInputValue(input: HTMLInputElement, value: string) {
  const key = Object.keys(input).find((name) => name.startsWith("__reactProps$"));
  const props = key ? (input as unknown as Record<string, { onChange?: (event: never) => void }>)[key] : undefined;
  props?.onChange?.({ target: { value } } as never);
}

function setup() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root, cleanup: () => { act(() => root.unmount()); container.remove(); } };
}

function fakeApi(initial: FolderLists, save?: (directories: string[]) => Promise<FolderLists>) {
  const calls: string[][] = [];
  const api: FolderAccessApi = {
    async load() { return { user: [...initial.user], project: [...initial.project] }; },
    async save(directories) {
      calls.push([...directories]);
      if (save) return save(directories);
      return { user: [...directories], project: [...initial.project] };
    },
  };
  return { api, calls };
}

function buttonByText(container: HTMLElement, text: string) {
  return [...container.querySelectorAll("button")].find((button) => button.textContent?.trim() === text);
}

function apiError(status: number, message: string) {
  return Object.assign(new Error(message), { status });
}

async function render(container: HTMLElement, root: ReturnType<typeof createRoot>, api: FolderAccessApi) {
  await act(async () => {
    root.render(createElement(FolderAccessSettings, { cwd: "C:\\work\\project", api }));
    await new Promise((resolve) => setTimeout(resolve, 0));
  });
}

test("folder access lists user folders, adds one, and saves the whole list", async () => {
  const { api, calls } = fakeApi({ user: ["C:\\shared"], project: ["D:\\project-config"] });
  const view = setup();
  try {
    await render(view.container, view.root, api);
    assert.match(view.container.textContent || "", /C:\\shared/);
    assert.match(view.container.textContent || "", /From this project's config/);
    assert.match(view.container.textContent || "", /D:\\project-config/);
    assert.match(view.container.textContent || "", /1 extra folder will be allowed/);

    const input = view.container.querySelector<HTMLInputElement>(".folder-access-add input")!;
    await act(async () => { setInputValue(input, "  E:\\shared-lib  "); });
    await act(async () => { buttonByText(view.container, "Add")!.click(); });
    assert.match(view.container.textContent || "", /2 extra folders will be allowed/);
    assert.match(view.container.textContent || "", /Unsaved changes/);

    await act(async () => {
      buttonByText(view.container, "Save")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.deepEqual(calls, [["C:\\shared", "E:\\shared-lib"]]);
    assert.match(view.container.textContent || "", /Saved\. New Runs can use these folders\./);
    assert.doesNotMatch(view.container.textContent || "", /Unsaved changes/);
  } finally { view.cleanup(); }
});

test("folder access refuses an exact duplicate and warns about a home folder", async () => {
  const { api } = fakeApi({ user: ["C:\\Users\\dana"], project: [] });
  const view = setup();
  try {
    await render(view.container, view.root, api);
    assert.match(view.container.textContent || "", /This gives the agent access to your whole home folder\./);
    assert.doesNotMatch(view.container.textContent || "", /From this project's config/);

    const input = view.container.querySelector<HTMLInputElement>(".folder-access-add input")!;
    await act(async () => { setInputValue(input, "C:\\Users\\dana"); });
    await act(async () => { buttonByText(view.container, "Add")!.click(); });
    assert.match(view.container.textContent || "", /Already in the list\./);
    assert.equal(view.container.querySelectorAll(".folder-access-list > li").length, 1);
  } finally { view.cleanup(); }
});

test("folder access shows the server 422 message next to the list and keeps edits", async () => {
  const { api } = fakeApi({ user: [], project: [] }, async () => { throw apiError(422, "C:\\x does not exist"); });
  const view = setup();
  try {
    await render(view.container, view.root, api);
    assert.match(view.container.textContent || "", /No extra folders\./);

    const input = view.container.querySelector<HTMLInputElement>(".folder-access-add input")!;
    await act(async () => { setInputValue(input, "C:\\x"); });
    await act(async () => { buttonByText(view.container, "Add")!.click(); });
    await act(async () => {
      buttonByText(view.container, "Save")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const alert = view.container.querySelector('[role="alert"]');
    assert.match(alert?.textContent || "", /C:\\x does not exist/);
    assert.match(view.container.textContent || "", /C:\\x/);
    assert.match(view.container.textContent || "", /Unsaved changes/);
  } finally { view.cleanup(); }
});

test("folder access explains that only the server owner can change it", async () => {
  const { api } = fakeApi({ user: [], project: [] }, async () => { throw apiError(403, "operator_only"); });
  const view = setup();
  try {
    await render(view.container, view.root, api);
    const input = view.container.querySelector<HTMLInputElement>(".folder-access-add input")!;
    await act(async () => { setInputValue(input, "D:\\lib"); });
    await act(async () => { buttonByText(view.container, "Add")!.click(); });
    await act(async () => {
      buttonByText(view.container, "Save")!.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    assert.match(view.container.querySelector('[role="alert"]')?.textContent || "", /Only the server owner can change folder access\./);
  } finally { view.cleanup(); }
});

test("folder access removes a folder and can discard changes", async () => {
  const { api, calls } = fakeApi({ user: ["C:\\shared", "E:\\lib"], project: [] });
  const view = setup();
  try {
    await render(view.container, view.root, api);
    const remove = [...view.container.querySelectorAll<HTMLButtonElement>("button")]
      .find((button) => button.getAttribute("aria-label") === "Remove C:\\shared")!;
    await act(async () => { remove.click(); });
    assert.doesNotMatch(view.container.textContent || "", /C:\\shared/);
    assert.match(view.container.textContent || "", /1 extra folder will be allowed/);
    await act(async () => { buttonByText(view.container, "Discard")!.click(); });
    assert.match(view.container.textContent || "", /C:\\shared/);
    assert.doesNotMatch(view.container.textContent || "", /Unsaved changes/);
    assert.deepEqual(calls, []);
  } finally { view.cleanup(); }
});
