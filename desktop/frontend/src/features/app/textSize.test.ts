import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, localStorage: dom.window.localStorage, Event: dom.window.Event });

const {
  applyTextSize,
  loadTextSize,
  saveTextSize,
  snapTextSize,
  TEXT_SIZE_DEFAULT,
  TEXT_SIZE_MAX,
  TEXT_SIZE_MIN,
} = await import("./textSize.ts");

test("text size defaults to 100 without storage and clamps to the offered steps", () => {
  assert.equal(TEXT_SIZE_DEFAULT, 100);
  assert.equal(TEXT_SIZE_MIN, 90);
  assert.equal(TEXT_SIZE_MAX, 130);
  assert.equal(loadTextSize(), 100);
  assert.equal(snapTextSize(110), 110);
});

test("saveTextSize writes the value and loadTextSize reads it back", () => {
  saveTextSize(120);
  assert.equal(localStorage.getItem("createcode.textSize.v1"), "120");
  assert.equal(loadTextSize(), 120);
  saveTextSize(90);
  assert.equal(loadTextSize(), 90);
});

test("broken or unreadable stored values fall back to 100", () => {
  localStorage.setItem("createcode.textSize.v1", "not-a-number");
  assert.equal(loadTextSize(), 100);
  localStorage.setItem("createcode.textSize.v1", "");
  assert.equal(loadTextSize(), 100);
  const getItem = localStorage.getItem.bind(localStorage);
  localStorage.getItem = () => {
    throw new Error("storage unavailable");
  };
  try {
    assert.equal(loadTextSize(), 100);
  } finally {
    localStorage.getItem = getItem;
  }
});

test("values outside the range or between steps fall back to 100", () => {
  for (const value of [0, 80, 105, 140, 200, Number.NaN, Number.POSITIVE_INFINITY]) {
    assert.equal(snapTextSize(value), 100, String(value));
  }
  localStorage.setItem("createcode.textSize.v1", "200");
  assert.equal(loadTextSize(), 100);
});

test("applyTextSize sets --app-text-scale when the setting changes", () => {
  applyTextSize(130);
  assert.equal(document.documentElement.style.getPropertyValue("--app-text-scale"), "1.3");
  assert.equal(document.documentElement.dataset.textSize, "130");
  applyTextSize(90);
  assert.equal(document.documentElement.style.getPropertyValue("--app-text-scale"), "0.9");
  applyTextSize(100);
  assert.equal(document.documentElement.style.getPropertyValue("--app-text-scale"), "1");
  assert.equal(document.documentElement.dataset.textSize, "100");
  applyTextSize(200);
  assert.equal(document.documentElement.style.getPropertyValue("--app-text-scale"), "1");
});
