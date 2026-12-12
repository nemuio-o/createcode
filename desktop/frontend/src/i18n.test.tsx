import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, createElement } from "react";
import { createRoot } from "react-dom/client";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage, IS_REACT_ACT_ENVIRONMENT: true });
localStorage.setItem("createcode.language.v1", "ja");
const { useI18n, setLanguage } = await import("./i18n.ts");

test("language preference initializes from storage and updates all subscribers", () => {
  function Label() { const { t } = useI18n(); return createElement("span", null, t("Settings", "設定")); }
  const first = document.createElement("div"); const second = document.createElement("div");
  document.body.append(first, second);
  const a = createRoot(first); const b = createRoot(second);
  act(() => { a.render(createElement(Label)); b.render(createElement(Label)); });
  assert.equal(first.textContent, "設定");
  assert.equal(document.documentElement.lang, "ja");
  act(() => { assert.equal(setLanguage("en"), true); });
  assert.equal(first.textContent, "Settings"); assert.equal(second.textContent, "Settings");
  assert.equal(localStorage.getItem("createcode.language.v1"), "en");
  act(() => { window.dispatchEvent(new dom.window.StorageEvent("storage", { key: "createcode.language.v1", newValue: "ja" })); });
  assert.equal(first.textContent, "設定");
  assert.equal(document.documentElement.lang, "ja");
  act(() => { a.unmount(); b.unmount(); }); first.remove(); second.remove();
});

test("failed storage is reported while current language remains usable", () => {
  const prototype = dom.window.Storage.prototype;
  const original = prototype.setItem;
  try {
    prototype.setItem = () => { throw new Error("storage unavailable"); };
    assert.equal(setLanguage("en"), false);
    assert.equal(document.documentElement.lang, "en");
    assert.equal(localStorage.getItem("createcode.language.v1"), "en");
  } finally {
    prototype.setItem = original;
    setLanguage("en");
  }
});
