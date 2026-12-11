import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";
import { MarkdownMessage } from "./MarkdownMessage.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperty(globalThis, "navigator", { configurable: true, value: Object.assign(dom.window.navigator, { clipboard: { writeText: async (value: string) => { (globalThis as { copied?: string }).copied = value; } } }) });

test("renders GFM markdown, code language and copy control while sanitizing active content", async () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(MarkdownMessage, { content: "# Title\n\n**bold** *italic* `inline`\n\n- one\n- two\n\n> quote\n\n| A | B |\n| - | - |\n| x | y |\n\n```go\nfmt.Println(\"hi\")\n```\n\n[external](https://example.com) [bad](javascript:alert(1))\n\n<img src=x onerror=alert(1)>" })));
  assert.equal(container.querySelector("h1")?.textContent, "Title");
  assert.equal(container.querySelectorAll("li").length, 2);
  assert.ok(container.querySelector("blockquote"));
  assert.ok(container.querySelector("table"));
  assert.equal(container.querySelector(".markdown-code-toolbar span")?.textContent, "go");
  assert.equal(container.querySelector("a[href='https://example.com']")?.getAttribute("rel"), "noopener noreferrer");
  assert.equal(container.querySelector("a[href^='javascript:']"), null);
  assert.equal(container.querySelector("img"), null);
  await act(async () => { container.querySelector<HTMLButtonElement>("button[aria-label='Copy code']")?.click(); });
  assert.equal((globalThis as { copied?: string }).copied, "fmt.Println(\"hi\")");
  act(() => root.unmount()); container.remove();
});

test("table cells get a break point after each slash, in text and inline code", () => {
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(MarkdownMessage, { content: "| File | Change |\n| - | - |\n| src/app/page.ts | `lib/a/b.ts` |\n| README | updated line 1 |" })));
  const cells = container.querySelectorAll("td");
  assert.equal(cells[0].textContent, "src/app/page.ts");
  assert.equal(cells[0].querySelectorAll("wbr").length, 2);
  assert.equal(cells[1].querySelector("code")?.querySelectorAll("wbr").length, 2);
  assert.equal(cells[1].textContent, "lib/a/b.ts");
  assert.equal(cells[3].querySelectorAll("wbr").length, 0);
  act(() => root.unmount()); container.remove();
});

test("renders a long message and code block without dropping content", () => {
  const source = "x".repeat(100_000);
  const container = document.createElement("div"); document.body.append(container);
  const root = createRoot(container);
  act(() => root.render(createElement(MarkdownMessage, { content: `Long text\n\n\`\`\`text\n${source}\n\`\`\`` })));
  assert.equal(container.querySelectorAll(".markdown-code-block").length, 1);
  assert.equal(container.querySelector(".markdown-code-block code")?.textContent?.length, 100_000);
  act(() => root.unmount()); container.remove();
});
