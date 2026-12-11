import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import AddProjectDialog from "./AddProjectDialog.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
const dialogPrototype = dom.window.HTMLDialogElement.prototype;
dialogPrototype.showModal = function () { this.setAttribute("open", ""); };
dialogPrototype.close = function () { this.removeAttribute("open"); };
function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return key ? (element as unknown as Record<string, Record<string, (event: never) => void>>)[key] : {};
}

test("registers the entered folder and keeps the dialog open when validation fails", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let submitted: [string, string] | undefined;
  let closes = 0;
  let fail = true;
  try {
    await act(async () => root.render(createElement(AddProjectDialog, {
      onClose: () => { closes++; },
      onAdd: async (path, name) => { if (fail) throw new Error("folder is unavailable"); submitted = [path, name]; },
    })));
    const inputs = [...container.querySelectorAll("input")];
    await act(async () => props(inputs[0]).onChange({ target: { value: "  C:\\work\\demo  " } } as never));
    await act(async () => props(inputs[1]).onChange({ target: { value: "  Demo  " } } as never));
    await act(async () => props(container.querySelector("form")!).onSubmit({ preventDefault() {} } as never));
    assert.match(container.textContent || "", /folder is unavailable/);
    assert.equal(closes, 0);
    fail = false;
    await act(async () => props(container.querySelector("form")!).onSubmit({ preventDefault() {} } as never));
    assert.deepEqual(submitted, ["C:\\work\\demo", "Demo"]);
    assert.equal(closes, 1);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("uses the native desktop folder dialog and fills the selected path and project name", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const host = dom.window as unknown as { wails?: { Dialogs?: { OpenFile: (options: Record<string, unknown>) => Promise<string | string[]> } } };
  const previousWails = host.wails;
  let pickerOptions: Record<string, unknown> | undefined;
  host.wails = { Dialogs: { OpenFile: async (options) => { pickerOptions = options; return "C:\\work\\picked-project"; } } };
  try {
    await act(async () => root.render(createElement(AddProjectDialog, { onClose() {}, onAdd: async () => {} })));
    const browse = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Browse"))!;
    await act(async () => props(browse).onClick({} as never));
    assert.equal(pickerOptions?.CanChooseDirectories, true);
    assert.equal(pickerOptions?.CanChooseFiles, false);
    assert.equal((container.querySelectorAll("input")[0] as HTMLInputElement).value, "C:\\work\\picked-project");
    assert.equal((container.querySelectorAll("input")[1] as HTMLInputElement).value, "picked-project");
  } finally {
    host.wails = previousWails;
    await act(async () => root.unmount());
    container.remove();
  }
});

test("derives the optional project name from a typed path until the user customizes it", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  try {
    await act(async () => root.render(createElement(AddProjectDialog, { onClose() {}, onAdd: async () => {} })));
    const inputs = [...container.querySelectorAll("input")];
    await act(async () => props(inputs[0]).onChange({ target: { value: "C:\\work\\demo" } } as never));
    assert.equal((inputs[1] as HTMLInputElement).value, "demo");
    const nameDetails = container.querySelector<HTMLDetailsElement>(".project-name-details")!;
    assert.equal(nameDetails.open, false, "the optional field starts collapsed");
    assert.match(nameDetails.querySelector("summary")?.textContent || "", /demo/);
    assert.match(nameDetails.querySelector("summary")?.textContent || "", /optional|change/i);
    await act(async () => props(inputs[1]).onChange({ target: { value: "Example project" } } as never));
    await act(async () => props(inputs[0]).onChange({ target: { value: "C:\\work\\another" } } as never));
    assert.equal((inputs[1] as HTMLInputElement).value, "Example project");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("browses folders on the connected server and derives the project name from the selected folder", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const host = dom.window as unknown as { wails?: unknown };
  const previousWails = host.wails;
  const previousFetch = globalThis.fetch;
  const calls: { path: string; method: string }[] = [];
  delete host.wails;
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as { path: string; method: string };
    calls.push(request);
    assert.equal(request.method, "GET");
    const url = new URL(request.path, "http://server.invalid");
    if (url.pathname === "/api/v1/fs/tree" && url.searchParams.get("home") === "1") {
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify({
        rootPath: "C:\\Users\\runner",
        items: [{ path: "Archive", name: "Archive", directory: true }, { path: "readme.txt", name: "readme.txt", directory: false }],
        nextCursor: "next-page",
      }), headers: {} }), { status: 200 });
    }
    if (url.pathname === "/api/v1/fs/tree" && url.searchParams.get("cursor") === "next-page") {
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify({
        rootPath: "C:\\Users\\runner",
        items: [{ path: "Work", name: "Work", directory: true }],
        nextCursor: "",
      }), headers: {} }), { status: 200 });
    }
    if (url.pathname === "/api/v1/fs/tree" && url.searchParams.get("cwd") === "C:\\Users\\runner\\Work") {
      return new Response(JSON.stringify({ status: 200, body: JSON.stringify({
        rootPath: "C:\\Users\\runner\\Work",
        items: [{ path: "Repo", name: "Repo", directory: true }],
        nextCursor: "",
      }), headers: {} }), { status: 200 });
    }
    throw new Error(`Unexpected request: ${request.path}`);
  };
  try {
    await act(async () => root.render(createElement(AddProjectDialog, { onClose() {}, onAdd: async () => {} })));
    assert.match(container.querySelector('[role="status"]')?.textContent || "", /connected CreateCode server/);
    const browse = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Browse server"))!;
    await act(async () => { props(browse).onClick({} as never); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /C:\\Users\\runner/);
    assert.equal(new URL(calls[0].path, "http://server.invalid").searchParams.get("home"), "1", "the first location should be the connected server user's home");
    assert.match(container.textContent || "", /Archive/);
    assert.equal([...container.querySelectorAll("button")].some((button) => button.textContent?.includes("Load more folders")), true);
    const more = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Load more folders"))!;
    await act(async () => { props(more).onClick({} as never); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /Work/);
    const work = [...container.querySelectorAll('[role="option"]')].find((button) => button.textContent?.includes("Work"))!;
    await act(async () => { props(work).onClick({} as never); await new Promise((resolve) => setTimeout(resolve, 0)); });
    assert.match(container.textContent || "", /C:\\Users\\runner\\Work/);
    const choose = [...container.querySelectorAll("button")].find((button) => button.textContent?.includes("Use this folder"))!;
    await act(async () => props(choose).onClick({} as never));
    assert.equal((container.querySelectorAll("input")[0] as HTMLInputElement).value, "C:\\Users\\runner\\Work");
    assert.equal((container.querySelectorAll("input")[1] as HTMLInputElement).value, "Work");
    assert.equal(calls.length, 3);
    assert.match(container.textContent || "", /Folder path on connected server/);
  } finally {
    host.wails = previousWails;
    globalThis.fetch = previousFetch;
    await act(async () => root.unmount());
    container.remove();
  }
});
