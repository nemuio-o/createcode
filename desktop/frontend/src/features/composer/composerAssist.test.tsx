import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement, useRef, useState, type KeyboardEvent } from "react";
import { createRoot } from "react-dom/client";
import { useComposerAssist } from "./useComposerAssist.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost", pretendToBeVisual: true });
Object.assign(globalThis, {
  window: dom.window,
  document: dom.window.document,
  HTMLElement: dom.window.HTMLElement,
  HTMLTextAreaElement: dom.window.HTMLTextAreaElement,
  Node: dom.window.Node,
  Event: dom.window.Event,
  KeyboardEvent: dom.window.KeyboardEvent,
  IS_REACT_ACT_ENVIRONMENT: true,
});
Object.defineProperties(dom.window.HTMLElement.prototype, {
  attachEvent: { configurable: true, value() {} },
  detachEvent: { configurable: true, value() {} },
});
Object.assign(globalThis, { requestAnimationFrame: (callback: () => void) => setTimeout(callback, 0) });

// The desktop bridge answers /fs/tree through /desktop-api/request.
const originalFetch = globalThis.fetch;
function stubTree(tree: Record<string, Array<{ path: string; name: string; directory: boolean }>>) {
  globalThis.fetch = async (_input, init) => {
    const request = JSON.parse(String(init?.body));
    const path = new URL(request.path, "http://x").searchParams.get("path") || ".";
    return new Response(JSON.stringify({
      status: 200,
      headers: {},
      body: JSON.stringify({ items: tree[path] || [], nextCursor: "" }),
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
}

function Harness({ cwd = "/work", onValue }: { cwd?: string; onValue?: (text: string) => void }) {
  const [value, setValue] = useState("");
  const textarea = useRef<HTMLTextAreaElement | null>(null);
  const assist = useComposerAssist({
    draftKey: "test",
    value,
    setValue: (next) => { setValue(next); onValue?.(next); },
    textarea,
    cwd,
  });
  return createElement("div", null,
    assist.listbox,
    assist.chips,
    createElement("textarea", {
      ref: textarea,
      "aria-label": "Message",
      value,
      ...assist.textareaProps,
      onChange: (event: { target: HTMLTextAreaElement }) => {
        setValue(event.target.value);
        // Mirror the caret after React updates the value.
        (textarea.current as HTMLTextAreaElement | null)?.setSelectionRange(event.target.value.length, event.target.value.length);
        assist.syncCaret();
      },
      onKeyDown: (event: KeyboardEvent<HTMLTextAreaElement>) => { assist.onKeyDown(event); },
      onPaste: (event: { clipboardData: DataTransfer | null; preventDefault: () => void }) => {
        assist.onPasteText(event, event.clipboardData?.getData("text/plain") || "");
      },
    }),
  );
}

function mount() {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  return { container, root };
}

const tree = {
  ".": [
    { path: "src", name: "src", directory: true },
    { path: "README.md", name: "README.md", directory: false },
  ],
  src: [
    { path: "src/App.tsx", name: "App.tsx", directory: false },
    { path: "src/app.css", name: "app.css", directory: false },
  ],
};

async function typeInto(textarea: HTMLTextAreaElement, text: string) {
  const setter = Object.getOwnPropertyDescriptor(dom.window.HTMLTextAreaElement.prototype, "value")?.set;
  setter?.call(textarea, text);
  const key = Object.keys(textarea).find((name) => name.startsWith("__reactProps$"));
  const props = key
    ? (textarea as unknown as Record<string, { onChange?: (event: { target: { value: string } }) => void }>)[key]
    : undefined;
  assert.ok(props?.onChange, "missing React change handler");
  await act(async () => {
    props.onChange!({ target: { value: text } });
    await new Promise((resolve) => setTimeout(resolve, 30));
  });
}

test("typing '@' opens a listbox with matching files", async () => {
  stubTree(tree);
  const { container, root } = mount();
  try {
    await act(async () => {
      root.render(createElement(Harness));
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    const textarea = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Message"]');
    assert.ok(textarea);
    textarea.focus();
    textarea.setSelectionRange(0, 0);
    await typeInto(textarea, "@a");
    const list = container.querySelector('[role="listbox"]');
    assert.ok(list, "listbox is shown");
    const options = [...container.querySelectorAll('[role="option"]')].map((node) => node.textContent || "");
    assert.ok(options.some((text) => text.includes("App.tsx")));
    assert.ok(options.some((text) => text.includes("app.css")));
    assert.ok(textarea.getAttribute("aria-controls"), "the textbox points at the open list");
    assert.equal(textarea.getAttribute("aria-autocomplete"), "list");
    assert.ok(textarea.getAttribute("aria-activedescendant"), "active descendant is set");
  } finally {
    act(() => root.unmount()); container.remove(); globalThis.fetch = originalFetch;
  }
});

test("Enter inserts the highlighted file and replaces the whole @token", async () => {
  stubTree(tree);
  const seen: string[] = [];
  const { container, root } = mount();
  try {
    await act(async () => {
      root.render(createElement(Harness, { onValue: (text: string) => seen.push(text) }));
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    const textarea = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Message"]')!;
    textarea.focus();
    textarea.setSelectionRange(0, 0);
    await typeInto(textarea, "@App.tsx");
    const key = Object.keys(textarea).find((name) => name.startsWith("__reactProps$"));
    const props = key
      ? (textarea as unknown as Record<string, { onKeyDown?: (event: unknown) => void }>)[key]
      : undefined;
    assert.ok(props?.onKeyDown, "missing React key handler");
    await act(async () => {
      props.onKeyDown!({
        key: "Enter",
        shiftKey: false,
        nativeEvent: { isComposing: false },
        preventDefault() {},
      });
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    assert.equal(seen.at(-1), "@src/App.tsx ", "the whole @token is replaced");
    assert.equal(container.querySelector('[role="listbox"]'), null, "list closes after insert");
  } finally {
    act(() => root.unmount()); container.remove(); globalThis.fetch = originalFetch;
  }
});

test("Escape closes the list and keeps the typed text", async () => {
  stubTree(tree);
  const { container, root } = mount();
  try {
    await act(async () => {
      root.render(createElement(Harness));
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    const textarea = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Message"]')!;
    textarea.focus();
    textarea.setSelectionRange(0, 0);
    await typeInto(textarea, "@read");
    assert.ok(container.querySelector('[role="listbox"]'));
    await act(async () => {
      textarea.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    });
    assert.equal(container.querySelector('[role="listbox"]'), null);
    assert.equal(textarea.value, "@read");
  } finally {
    act(() => root.unmount()); container.remove(); globalThis.fetch = originalFetch;
  }
});

test("a long paste folds to a chip with Expand, Collapse and Remove", async () => {
  stubTree(tree);
  const seen: string[] = [];
  const { container, root } = mount();
  try {
    await act(async () => {
      root.render(createElement(Harness, { onValue: (text: string) => seen.push(text) }));
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    const textarea = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Message"]')!;
    const long = Array.from({ length: 30 }, (_, index) => `line ${index}`).join("\n");
    const key = Object.keys(textarea).find((name) => name.startsWith("__reactProps$"));
    const props = (textarea as unknown as Record<string, { onPaste?: (event: unknown) => void }>)[key!];
    let prevented = false;
    await act(async () => {
      props.onPaste!({
        clipboardData: { getData: () => long },
        preventDefault: () => { prevented = true; },
      });
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    assert.equal(prevented, true, "default paste is replaced by the fold");
    const chip = container.querySelector('[aria-label="Folded pasted text"]');
    assert.ok(chip?.textContent?.includes("30 lines"));
    assert.match(seen.at(-1) || "", /^\[Pasted text #1 · 30 lines\]$/, "the box holds a short numbered token");
    const expand = [...container.querySelectorAll("button")].find((button) => button.textContent === "Expand");
    assert.ok(expand);
    await act(async () => { expand.click(); await new Promise((resolve) => setTimeout(resolve, 20)); });
    assert.equal(seen.at(-1), long, "expanding puts the full text in the draft");
    const collapse = [...container.querySelectorAll("button")].find((button) => button.textContent === "Collapse");
    assert.ok(collapse);
    await act(async () => { collapse.click(); await new Promise((resolve) => setTimeout(resolve, 20)); });
    assert.match(seen.at(-1) || "", /^\[Pasted text #\d+ · 30 lines\]$/, "collapsing folds it again");
    const remove = container.querySelector<HTMLButtonElement>('[aria-label="Remove pasted text"]');
    assert.ok(remove);
    await act(async () => { remove.click(); await new Promise((resolve) => setTimeout(resolve, 20)); });
    assert.equal(seen.at(-1), "", "removing clears the pasted text");
    assert.equal(container.querySelector('[aria-label="Folded pasted text"]'), null);
  } finally {
    act(() => root.unmount()); container.remove(); globalThis.fetch = originalFetch;
  }
});

test("a short paste is left to the browser", async () => {
  stubTree(tree);
  const { container, root } = mount();
  try {
    await act(async () => {
      root.render(createElement(Harness));
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    const textarea = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Message"]')!;
    const key = Object.keys(textarea).find((name) => name.startsWith("__reactProps$"));
    const props = (textarea as unknown as Record<string, { onPaste?: (event: unknown) => void }>)[key!];
    let prevented = false;
    await act(async () => {
      props.onPaste!({ clipboardData: { getData: () => "short text" }, preventDefault: () => { prevented = true; } });
    });
    assert.equal(prevented, false);
    assert.equal(container.querySelector('[aria-label="Folded pasted text"]'), null);
  } finally {
    act(() => root.unmount()); container.remove(); globalThis.fetch = originalFetch;
  }
});

test("no list opens for a bare @ when the workspace has no files", async () => {
  stubTree({ "": [], ".": [] });
  const { container, root } = mount();
  try {
    await act(async () => {
      root.render(createElement(Harness, { cwd: "" }));
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    const textarea = container.querySelector<HTMLTextAreaElement>('textarea[aria-label="Message"]')!;
    await typeInto(textarea, "@a");
    assert.equal(container.querySelector('[role="listbox"]'), null);
  } finally {
    act(() => root.unmount()); container.remove(); globalThis.fetch = originalFetch;
  }
});
