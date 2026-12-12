import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { SecondOpinionDialog } from "./opinionDialog.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  IS_REACT_ACT_ENVIRONMENT: true,
});
dom.window.HTMLDialogElement.prototype.showModal = function () { this.setAttribute("open", ""); };
dom.window.HTMLDialogElement.prototype.close = function () { this.removeAttribute("open"); };
Object.defineProperties(dom.window.HTMLElement.prototype, {
  attachEvent: { configurable: true, value() {} },
  detachEvent: { configurable: true, value() {} },
});

type BridgeRequest = { method: string; path: string; body?: string };
const bridgeResponse = (status: number, payload: unknown) =>
  new Response(JSON.stringify({ status, body: JSON.stringify(payload), headers: {} }), { status: 200 });

function props(element: Element) {
  const key = Object.keys(element).find((name) => name.startsWith("__reactProps$"));
  return key ? (element as unknown as Record<string, Record<string, (event: never) => void>>)[key] : {};
}

const models = [
  { id: "m1", name: "Current model", group: "g" },
  { id: "m2", name: "Model Two", group: "g" },
  { id: "m3", name: "Model Three", group: "g" },
];

function render(propsOverride: Partial<Parameters<typeof SecondOpinionDialog>[0]> = {}) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  const full = {
    seq: 4,
    request: "How do I sort?",
    reply: "Use Array.sort with a comparator.",
    models,
    currentModel: "m1",
    onQuote() {},
    onClose() {},
    ...propsOverride,
  };
  return { container, root, full };
}

test("opinion dialog is a native modal and hides the current model", async () => {
  const { container, root, full } = render();
  try {
    await act(async () => {
      root.render(createElement(SecondOpinionDialog, full));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const dialog = document.querySelector("dialog.opinion-dialog")!;
    assert.equal(dialog.parentElement, document.body, "portalled to <body> so byline styles cannot leak in");
    assert.equal(container.querySelector("dialog.opinion-dialog"), null, "not nested under the message");
    assert.equal(dialog.hasAttribute("open"), true, "showModal opened it");
    const labels = [...document.querySelectorAll(".opinion-model")].map((node) => node.textContent);
    assert.equal(labels.length, 2, "the session's current model is excluded");
    assert.ok(!labels.some((text) => (text || "").includes("Current model")));
    assert.match(document.querySelector("textarea")!.value, /The user asked:/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("asking posts the chosen models and renders per-model results", async () => {
  const posts: BridgeRequest[] = [];
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body)) as BridgeRequest;
    posts.push(request);
    return bridgeResponse(200, { items: [
      { model: "m2", content: "A better approach." },
      { model: "m3", error: "model timed out" },
    ] });
  };
  const { container, root, full } = render();
  try {
    await act(async () => {
      root.render(createElement(SecondOpinionDialog, full));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const checks = [...document.querySelectorAll<HTMLInputElement>(".opinion-model-check")];
    await act(async () => {
      for (const check of checks) props(check).onChange({} as never);
    });
    const ask = [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "Ask")!;
    assert.equal(ask.disabled, false);
    await act(async () => { ask.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });

    assert.equal(posts.length, 1);
    assert.match(posts[0].path, /\/api\/v1\/opinion$/);
    const body = JSON.parse(posts[0].body || "{}");
    assert.deepEqual(body.models, ["m2", "m3"]);
    assert.match(body.prompt, /How do I sort\?/);
    assert.match(body.prompt, /Array\.sort with a comparator/);
    assert.equal(typeof body.system, "string");

    const results = document.querySelectorAll(".opinion-result");
    assert.equal(results.length, 2);
    assert.match(results[1].textContent || "", /model timed out/);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

function visibleModels(root: ParentNode) {
  return [...root.querySelectorAll<HTMLElement>(".opinion-model")].map((node) => node.textContent || "");
}

test("the model filter narrows by name and provider, keeping selected models visible", async () => {
  const many = [
    { id: "m1", name: "Current model", group: "OpenAI" },
    { id: "m2", name: "Model Two", group: "OpenAI" },
    { id: "m3", name: "Model Three", group: "Anthropic" },
  ];
  const { container, root, full } = render({ models: many });
  try {
    await act(async () => {
      root.render(createElement(SecondOpinionDialog, full));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const filter = document.querySelector<HTMLInputElement>(".opinion-filter input")!;
    assert.ok(filter, "the filter box is present");
    assert.match(document.body.textContent || "", /Filter models/, "the filter has a visible label");
    assert.equal(visibleModels(document).length, 2);

    await act(async () => { props(filter).onChange({ target: { value: "anthropic" } } as never); });
    assert.deepEqual(visibleModels(document).map((text) => text.includes("Model Three")), [true], "filtered by provider");

    await act(async () => { props(filter).onChange({ target: { value: "TWO" } } as never); });
    assert.equal(visibleModels(document).length, 1, "case-insensitive match by name");
    assert.match(visibleModels(document)[0], /Model Two/);

    await act(async () => { props(filter).onChange({ target: { value: "zzz" } } as never); });
    assert.equal(visibleModels(document).length, 0, "nothing matches");
    assert.match(document.body.textContent || "", /No models match/);

    await act(async () => { props(filter).onChange({ target: { value: "" } } as never); });
    assert.equal(visibleModels(document).length, 2, "clearing the filter restores the list");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("a selected model stays at the top even when the filter hides it", async () => {
  const { container, root, full } = render();
  try {
    await act(async () => {
      root.render(createElement(SecondOpinionDialog, full));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const filter = document.querySelector<HTMLInputElement>(".opinion-filter input")!;
    await act(async () => { props(document.querySelector(".opinion-model-check")!).onChange({} as never); });
    assert.match(visibleModels(document)[0], /Model Two/, "the first option is chosen");
    assert.match(visibleModels(document)[1], /Model Three/, "unfiltered order is unchanged");

    await act(async () => { props(filter).onChange({ target: { value: "three" } } as never); });
    const shown = visibleModels(document);
    assert.equal(shown.length, 2, "the chosen model is pinned alongside the match");
    assert.match(shown[0], /Model Two/, "selected model is pinned first");
    assert.match(shown[1], /Model Three/);
    assert.match(document.body.textContent || "", /Selected/, "pinned group is labelled");

    const checks = [...document.querySelectorAll<HTMLInputElement>(".opinion-model-check")];
    assert.deepEqual(checks.map((check) => check.checked), [true, false]);

    await act(async () => { props(filter).onChange({ target: { value: "zzz" } } as never); });
    assert.equal(visibleModels(document).length, 1, "only the pinned selection remains");
    assert.match(visibleModels(document)[0], /Model Two/);
    assert.match(document.body.textContent || "", /No models match/, "empty state still tells the user nothing matched");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("the 1 to 3 selection limit still applies while filtering", async () => {
  const many = [
    { id: "m1", name: "Current model", group: "g" },
    { id: "m2", name: "Two", group: "g" },
    { id: "m3", name: "Three", group: "g" },
    { id: "m4", name: "Four", group: "g" },
    { id: "m5", name: "Five", group: "g" },
  ];
  const { container, root, full } = render({ models: many });
  try {
    await act(async () => {
      root.render(createElement(SecondOpinionDialog, full));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    const filter = document.querySelector<HTMLInputElement>(".opinion-filter input")!;
    await act(async () => { props(filter).onChange({ target: { value: "g" } } as never); });
    const checks = () => [...document.querySelectorAll<HTMLInputElement>(".opinion-model-check")];
    await act(async () => {
      for (const check of checks().slice(0, 3)) props(check).onChange({} as never);
    });
    const remaining = checks().filter((check) => !check.checked);
    assert.equal(remaining.length, 1);
    assert.equal(remaining[0].disabled, true, "the fourth model is disabled at the limit");
    const ask = [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "Ask")!;
    assert.equal(ask.disabled, false, "three chosen is valid");
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});

test("Quote into reply passes the model's answer to the quote handler and closes", async () => {
  globalThis.fetch = async () => bridgeResponse(200, { items: [{ model: "m2", content: "Consider a stable sort." }] });
  let quoted = "";
  let closes = 0;
  const { container, root, full } = render({ onQuote: (text: string) => { quoted = text; }, onClose: () => { closes++; } });
  try {
    await act(async () => {
      root.render(createElement(SecondOpinionDialog, full));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await act(async () => { props(document.querySelector(".opinion-model-check")!).onChange({} as never); });
    const ask = [...document.querySelectorAll<HTMLButtonElement>("button")].find((button) => button.textContent === "Ask")!;
    await act(async () => { ask.click(); await new Promise((resolve) => setTimeout(resolve, 0)); });
    const quote = [...document.querySelectorAll<HTMLButtonElement>(".opinion-result button")].find((button) => button.textContent === "Quote into reply")!;
    await act(async () => { quote.click(); });
    assert.equal(quoted, "Consider a stable sort.");
    assert.equal(closes, 1);
  } finally {
    await act(async () => root.unmount());
    container.remove();
  }
});
