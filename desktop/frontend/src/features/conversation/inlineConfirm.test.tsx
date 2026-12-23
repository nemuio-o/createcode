import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { ForkButton } from "./forkButton.tsx";
import { RegenerateButton } from "./messageActionControls.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, {
  window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, localStorage: dom.window.localStorage,
  IS_REACT_ACT_ENVIRONMENT: true,
});

async function mount(node: ReactNode) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  await act(async () => root.render(node));
  return { container, async done() { await act(async () => root.unmount()); container.remove(); } };
}

const cases: [string, string, string, ReactNode][] = [
  ["branch", "Branch from here", ".fork-confirm", <ForkButton sessionID="s1" seq={2} onCreated={() => assert.fail("nothing may be created")} />],
  ["regenerate", "Regenerate the last reply", ".regenerate-confirm", <RegenerateButton onRegenerate={async () => assert.fail("nothing may be regenerated")} />],
];

for (const [name, label, question, node] of cases) {
  test(`${name}: Escape cancels the question wherever the focus is, and the focus returns to the button`, async () => {
    const view = await mount(node);
    try {
      const opener = () => view.container.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!;
      await act(async () => opener().click());
      assert.equal(document.activeElement?.textContent, "Cancel", "the safe answer has the focus");
      (document.activeElement as HTMLElement).blur();
      await act(async () => { document.body.dispatchEvent(new dom.window.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })); });
      assert.equal(view.container.querySelector(question), null);
      assert.equal(document.activeElement, opener());
    } finally { await view.done(); }
  });
}
