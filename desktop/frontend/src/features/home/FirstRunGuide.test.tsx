import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import FirstRunGuide, { shouldShowFirstRunGuide } from "./FirstRunGuide.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });

test("first-run visibility requires a connected, ready Home with no sections or work", () => {
  const base = { connected: true, ready: true, projectView: false, editingHome: false, hasSections: false, hasWork: false };
  assert.equal(shouldShowFirstRunGuide(base), true);
  assert.equal(shouldShowFirstRunGuide({ ...base, connected: false }), false);
  assert.equal(shouldShowFirstRunGuide({ ...base, ready: false }), false);
  assert.equal(shouldShowFirstRunGuide({ ...base, projectView: true }), false);
  assert.equal(shouldShowFirstRunGuide({ ...base, editingHome: true }), false);
  assert.equal(shouldShowFirstRunGuide({ ...base, hasSections: true }), false);
  assert.equal(shouldShowFirstRunGuide({ ...base, hasWork: true }), false);
});

test("first-run choices open the existing-folder and private-section flows", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let addProject = 0;
  let createSection = 0;
  try {
    await act(async () => root.render(createElement(FirstRunGuide, {
      onAddProject: () => { addProject++; },
      onCreateSection: () => { createSection++; },
    })));
    assert.match(container.textContent || "", /Choose where to work/);
    const buttons = [...container.querySelectorAll("button")];
    await act(async () => buttons.find((button) => button.textContent === "Add existing project")!.click());
    await act(async () => buttons.find((button) => button.textContent === "Create a private section")!.click());
    assert.equal(addProject, 1);
    assert.equal(createSection, 1);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("provider setup is offered only when the model catalog confirms no models", async () => {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  let opened = 0;
  try {
    await act(async () => root.render(createElement(FirstRunGuide, {
      onAddProject: () => {},
      onCreateSection: () => {},
      onOpenProviderSetup: () => { opened++; },
      providerSetupNeeded: true,
    })));
    const providerButton = [...container.querySelectorAll("button")].find((button) => button.textContent === "Connect an AI provider");
    assert.ok(providerButton);
    await act(async () => providerButton.click());
    assert.equal(opened, 1);

    await act(async () => root.render(createElement(FirstRunGuide, {
      onAddProject: () => {},
      onCreateSection: () => {},
      onOpenProviderSetup: () => { opened++; },
      providerSetupNeeded: false,
    })));
    assert.equal([...container.querySelectorAll("button")].some((button) => button.textContent === "Connect an AI provider"), false);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
