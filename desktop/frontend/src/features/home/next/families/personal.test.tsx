import assert from "node:assert/strict";
import test from "node:test";
import { JSDOM } from "jsdom";
import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import * as notes from "../localNotes.ts";
import type { NextHomeData, WidgetView } from "../widgetTypes";
import { IMPLS, newsItems, weekCounts, weekOf } from "./personal.tsx";

const dom = new JSDOM("<!doctype html><html><body></body></html>", { url: "http://localhost" });
Object.assign(globalThis, { window: dom.window, document: dom.window.document, HTMLElement: dom.window.HTMLElement, HTMLDialogElement: dom.window.HTMLDialogElement, Node: dom.window.Node, MouseEvent: dom.window.MouseEvent, KeyboardEvent: dom.window.KeyboardEvent, Event: dom.window.Event, IS_REACT_ACT_ENVIRONMENT: true });
Object.defineProperty(globalThis, "localStorage", { value: dom.window.localStorage, configurable: true, writable: true });

type Cells = { w: number; h: number };
type Data = NextHomeData;
type View = WidgetView;

const t = (english: string) => english;
const SERVER = "http://127.0.0.1:8090";
// Tuesday 15 December 2026, noon local time. en-GB weeks run Monday 14 to Sunday 20.
const NOW = new Date(2026, 11, 15, 12).getTime();
const LANG = "en-GB";
let refreshed = 0;
const actions = { openSession: () => {}, newSection: () => {}, refresh: () => { refreshed++; }, openSettings: () => {} };

function data(extra: Partial<Data> = {}): Data {
  return {
    approvals: [], runs: [], sessions: [], projects: [], notices: [], approvalsState: "ready", questionsState: "ready", noticesState: "ready",
    loading: false, runState: "ready", connected: true, now: NOW,
    git: {}, gitFor: () => ({ state: "not-git" }), github: { state: "none" }, githubFor: () => ({ state: "none" }), feeds: {}, project: "", changesProject: "", server: SERVER,
    ...extra,
  } as Data;
}

const view = (kind: "todos" | "week-progress" | "note" | "news", cells: Cells, extra: Partial<Data> = {}): View =>
  IMPLS[kind]!.view({ cells, data: data(extra), actions, t, language: LANG });

async function render(node: ReactNode) {
  const container = document.createElement("div");
  document.body.append(container);
  const root = createRoot(container);
  await act(async () => { root.render(node); });
  return { container, done: () => { act(() => root.unmount()); container.remove(); } };
}

/** Types into a controlled field the way React's jsdom event fallback expects (see CompactControl.test). */
function typeInto(field: HTMLInputElement | HTMLTextAreaElement, value: string) {
  const node = field as (HTMLInputElement | HTMLTextAreaElement) & { attachEvent?: () => void; detachEvent?: () => void };
  node.attachEvent = () => {};
  node.detachEvent = () => {};
  field.focus();
  const proto = field.tagName === "TEXTAREA" ? dom.window.HTMLTextAreaElement.prototype : dom.window.HTMLInputElement.prototype;
  Object.getOwnPropertyDescriptor(proto, "value")?.set?.call(field, value);
  field.dispatchEvent(new dom.window.Event("input", { bubbles: true }));
  field.dispatchEvent(new dom.window.KeyboardEvent("keyup", { bubbles: true, key: value.at(-1) || "a" }));
}

const texts = (container: Element, selector: string) => [...container.querySelectorAll(selector)].map((element) => element.textContent?.trim() ?? "");

function fresh() {
  localStorage.clear();
  notes.resetLocalStores();
}

function seedTodos() {
  // Realistic to-dos of someone running agents on a few projects.
  localStorage.setItem(notes.homeTodosKey(SERVER), JSON.stringify({ version: 2, items: [
    { id: "a", label: "Reply to the payments-api review", done: false, due: "2026-12-16" },
    { id: "b", label: "Update the release notes for v0.10.1", done: false, due: "" },
    { id: "c", label: "Rotate the staging deploy key", done: false, due: "2026-12-12" },
    { id: "d", label: "Check the nightly test run", done: true, due: "2026-12-14" },
    { id: "e", label: "Plan the Linux smoke job", done: false, due: "2026-12-18" },
    { id: "f", label: "Read the Wails 3 migration notes", done: false, due: "2026-12-30" },
  ] }));
}

// ---------- localNotes: strict storage and migration ----------

test("v1 checklist and plans move to v2 once and stay untouched", () => {
  fresh();
  const checklist = JSON.stringify({ version: 1, items: [{ id: "x", label: "Tidy the docs folder", done: false }] });
  const plans = JSON.stringify({ version: 1, items: [{ id: "p", title: "Ship v0.10.1", date: "2026-12-19", done: false }] });
  localStorage.setItem(notes.homeChecklistKey(SERVER), checklist);
  localStorage.setItem(notes.homePlansKey(SERVER), plans);
  const state = notes.loadTodos(SERVER);
  assert.deepEqual(state.todos.map((todo) => [todo.label, todo.due]), [["Tidy the docs folder", ""], ["Ship v0.10.1", "2026-12-19"]]);
  assert.equal(JSON.parse(localStorage.getItem(notes.homeTodosKey(SERVER))!).version, 2);
  assert.equal(localStorage.getItem(notes.homeChecklistKey(SERVER)), checklist);
  assert.equal(localStorage.getItem(notes.homePlansKey(SERVER)), plans);
  // Once v2 exists, v1 is not read again.
  localStorage.setItem(notes.homeChecklistKey(SERVER), JSON.stringify({ version: 1, items: [{ id: "y", label: "Later item", done: false }] }));
  assert.equal(notes.loadTodos(SERVER).todos.length, 2);
});

test("a corrupt v1 store blocks the migration and nothing is written", () => {
  fresh();
  localStorage.setItem(notes.homeChecklistKey(SERVER), JSON.stringify({ version: 1, items: [{ id: "x", label: "Kept", done: false }] }));
  localStorage.setItem(notes.homePlansKey(SERVER), "{not json");
  const state = notes.loadTodos(SERVER);
  assert.equal(state.migrationSkipped, true);
  assert.equal(state.todos.length, 0);
  assert.equal(localStorage.getItem(notes.homeTodosKey(SERVER)), null);
  assert.equal(localStorage.getItem(notes.homePlansKey(SERVER)), "{not json");
});

test("a corrupt v2 store is a read failure and is never overwritten", () => {
  fresh();
  localStorage.setItem(notes.homeTodosKey(SERVER), JSON.stringify({ version: 9, items: [] }));
  assert.equal(notes.todosOf(SERVER).readFailed, true);
  notes.addTodo(SERVER, "Should not save");
  assert.equal(localStorage.getItem(notes.homeTodosKey(SERVER)), JSON.stringify({ version: 9, items: [] }));
  const failed = view("todos", { w: 2, h: 2 });
  assert.equal(failed.state, "failed");
  assert.equal(failed.answer, "—");
  refreshed = 0;
  failed.retry?.();
  assert.equal(refreshed, 1);
  const week = view("week-progress", { w: 1, h: 1 });
  assert.equal(week.state, "failed");
});

test("the note uses its own key and flags", () => {
  fresh();
  notes.setNoteText(SERVER, "Ask about the DPAPI store\nKeep CI green");
  assert.equal(localStorage.getItem(notes.homeNoteKey(SERVER)), "Ask about the DPAPI store\nKeep CI green");
  assert.equal(notes.noteOf(SERVER).saveFailed, false);
  assert.equal(notes.todosOf(SERVER).todos.length, 0);
});

// ---------- todos ----------

test("todos 1x1 shows the nearest due to-do and how many are left", async () => {
  fresh(); seedTodos();
  const result = view("todos", { w: 1, h: 1 });
  assert.equal(result.state, "ready");
  assert.equal(result.tone, "warn");
  const { container, done } = await render(result.children);
  assert.match(container.textContent ?? "", /Rotate the staging deploy key/);
  assert.match(container.textContent ?? "", /Overdue/);
  const button = container.querySelector("button")!;
  assert.match(button.getAttribute("aria-label")!, /Next to-do: Rotate the staging deploy key, overdue\. 4 more/);
  await act(async () => { button.click(); });
  const sheet = document.querySelector("dialog");
  assert.ok(sheet, "the list opens in a sheet");
  assert.equal(sheet!.querySelectorAll("[role='checkbox']").length, 5);
  assert.ok(sheet!.querySelector("input[type='date']"), "the sheet can add a to-do with a due date");
  await act(async () => { sheet!.querySelector<HTMLButtonElement>("button[aria-label='Close']")!.click(); await Promise.resolve(); });
  assert.equal(document.querySelector("dialog"), null);
  done();
});

test("todos 2x1 and 2x2 show checkbox rows, nearest due first, overdue marked", async () => {
  fresh(); seedTodos();
  const small = await render(view("todos", { w: 2, h: 1 }).children);
  assert.deepEqual(texts(small.container, "[role='checkbox'] strong"), ["Rotate the staging deploy key", "Reply to the payments-api review"]);
  small.done();
  const mid = view("todos", { w: 2, h: 2 });
  assert.equal(mid.action?.label, "List");
  const { container, done } = await render(mid.children);
  assert.deepEqual(texts(container, "[role='checkbox'] strong"), ["Rotate the staging deploy key", "Reply to the payments-api review", "Plan the Linux smoke job", "Read the Wails 3 migration notes"]);
  assert.deepEqual(texts(container, ".nh-flag"), ["Overdue"]);
  assert.equal(container.querySelector("input[aria-label='New to-do']"), null, "no add field below 3x2");
  // Ticking keeps the row (so it can be unticked) and saves at once.
  const row = () => [...container.querySelectorAll<HTMLButtonElement>("[role='checkbox']")].find((button) => button.textContent?.includes("Rotate the staging deploy key"))!;
  await act(async () => { row().click(); });
  assert.equal(row().getAttribute("aria-checked"), "true");
  assert.equal(JSON.parse(localStorage.getItem(notes.homeTodosKey(SERVER))!).items.find((item: { id: string }) => item.id === "c").done, true);
  done();
});

test("todos 4x4 adds to-dos, counts done ones without showing them, and clears them", async () => {
  fresh(); seedTodos();
  const result = view("todos", { w: 4, h: 4 });
  assert.equal(result.action, undefined);
  const { container, done } = await render(result.children);
  assert.equal(container.querySelectorAll("[role='checkbox']").length, 5);
  assert.ok(!(container.textContent ?? "").includes("Check the nightly test run"), "done to-dos are not listed");
  assert.match(container.textContent ?? "", /1 done/);
  const input = container.querySelector<HTMLInputElement>("input[aria-label='New to-do']")!;
  await act(async () => { typeInto(input, "Write the handoff memo"); });
  await act(async () => { container.querySelector("form")!.dispatchEvent(new dom.window.Event("submit", { bubbles: true, cancelable: true })); });
  assert.ok(texts(container, "[role='checkbox'] strong").includes("Write the handoff memo"));
  await act(async () => { [...container.querySelectorAll("button")].find((button) => button.textContent === "Clear done")!.click(); });
  assert.equal(JSON.parse(localStorage.getItem(notes.homeTodosKey(SERVER))!).items.some((item: { done: boolean }) => item.done), false);
  done();
});

test("todos with nothing saved offer to add one", async () => {
  fresh();
  const one = await render(view("todos", { w: 1, h: 1 }).children);
  assert.match(one.container.textContent ?? "", /—/);
  one.done();
  const { container, done } = await render(view("todos", { w: 2, h: 1 }).children);
  assert.match(container.textContent ?? "", /Add a to-do/);
  done();
});

// ---------- week-progress ----------

test("the week follows the locale's first day", () => {
  assert.deepEqual(weekOf(NOW, "en-GB"), ["2026-12-14", "2026-12-20"]);
});

test("week-progress counts this week's to-dos as a ratio", async () => {
  fresh(); seedTodos();
  // Due this week: d (done, 14th), a (16th), e (18th). c (12th) is last week.
  assert.deepEqual(weekCounts(notes.todosOf(SERVER).todos, NOW, LANG).total, 3);
  const one = await render(view("week-progress", { w: 1, h: 1 }).children);
  assert.equal(one.container.querySelector("strong")!.textContent, "1 / 3");
  assert.match(one.container.textContent ?? "", /Done this week/);
  one.done();
  const wide = view("week-progress", { w: 2, h: 1 });
  assert.equal(wide.action?.label, "List");
  const { container, done } = await render(wide.children);
  assert.equal(container.querySelector(".nh-week")!.textContent, "1 / 3 done");
  assert.deepEqual([...container.querySelectorAll(".nh-blocks > i")].map((block) => block.getAttribute("data-tone")), ["done", null, null]);
  done();
});

test("week-progress shows — when nothing is due this week", async () => {
  fresh();
  const one = await render(view("week-progress", { w: 1, h: 1 }).children);
  assert.equal(one.container.querySelector("strong")!.textContent, "—");
  one.done();
  const wide = await render(view("week-progress", { w: 2, h: 1 }).children);
  assert.match(wide.container.textContent ?? "", /— Nothing is due this week/);
  wide.done();
});

// ---------- note ----------

test("note shows its first line at 1x1, read-only lines at 2x2, and edits in place at 3x2+", async () => {
  fresh();
  notes.setNoteText(SERVER, "Ask Mika about the DPAPI fallback\nmacOS smoke job flakes on cold start\nKeep the session log out of commits");
  const one = await render(view("note", { w: 1, h: 1 }).children);
  assert.deepEqual(texts(one.container, "strong, small"), ["Ask Mika about the DPAPI fallback"]);
  one.done();
  const mid = await render(view("note", { w: 2, h: 2 }).children);
  assert.equal(mid.container.querySelector("textarea"), null);
  assert.equal(mid.container.querySelectorAll(".nh-row-main > *").length, 3);
  mid.done();
  const big = await render(view("note", { w: 4, h: 4 }).children);
  const area = big.container.querySelector<HTMLTextAreaElement>("textarea")!;
  assert.match(area.value, /macOS smoke job/);
  await act(async () => { typeInto(area, "New plan"); });
  assert.equal(localStorage.getItem(notes.homeNoteKey(SERVER)), "New plan");
  big.done();
});

test("note says only when saving fails, and fails closed when it cannot read", async () => {
  fresh();
  const storage = dom.window.localStorage;
  const original = Object.getPrototypeOf(storage).setItem;
  Object.getPrototypeOf(storage).setItem = () => { throw new Error("quota"); };
  try { notes.setNoteText(SERVER, "Too much"); } finally { Object.getPrototypeOf(storage).setItem = original; }
  const { container, done } = await render(view("note", { w: 4, h: 3 }).children);
  assert.match(container.textContent ?? "", /Could not save/);
  done();
  notes.resetLocalStores();
  const getItem = Object.getPrototypeOf(storage).getItem;
  Object.getPrototypeOf(storage).getItem = () => { throw new Error("blocked"); };
  try { assert.equal(view("note", { w: 2, h: 2 }).state, "failed"); } finally { Object.getPrototypeOf(storage).getItem = getItem; }
});

// ---------- news ----------

const HOUR = 3600_000;
function newsFeed(count: number) {
  const items = Array.from({ length: count }, (_, index) => ({
    title: `Article ${index + 1}`, url: `https://news.example.com/a/${index + 1}`, published: new Date(NOW - (index * 10 + 1) * HOUR).toISOString(), source: "Example",
  }));
  return { "/ui/news": { state: "ready" as const, value: { sourceURL: "https://news.example.com/feed.xml", items, fetchedAt: Math.floor((NOW - 5 * 60_000) / 1000) }, fetchedAt: NOW } };
}

test("news 1x1 shows the newest article with host and date", async () => {
  const result = view("news", { w: 1, h: 1 }, { feeds: newsFeed(3) });
  assert.equal(result.state, "ready");
  assert.equal(result.answerNote, undefined);
  const { container, done } = await render(result.children);
  assert.equal(container.querySelector("strong")!.textContent, "Article 1");
  assert.match(container.querySelector("small")!.textContent ?? "", /news\.example\.com · /);
  done();
});

test("news lists 2, 5 and 10 newest articles by size, marks new ones, and notes the update", async () => {
  for (const [cells, rows] of [[{ w: 2, h: 1 }, 2], [{ w: 2, h: 2 }, 5], [{ w: 3, h: 4 }, 10]] as const) {
    const result = view("news", cells, { feeds: newsFeed(12) });
    assert.equal(result.answerNote, "Updated 5 min ago");
    const { container, done } = await render(result.children);
    assert.equal(container.querySelectorAll("li").length, rows, `${cells.w}x${cells.h}`);
    assert.equal(texts(container, "strong")[0], "Article 1");
    // Articles 1-3 are under 24 hours old.
    assert.equal(container.querySelectorAll(".nh-flag").length, Math.min(rows, 3));
    done();
  }
});

test("news never links unsafe URLs", () => {
  const items = newsItems({ items: [{ title: "Bad", url: "javascript:alert(1)", published: "2026-12-15T10:00:00Z" }, { title: "" }] });
  assert.equal(items.length, 1);
  assert.equal(items[0].host, "");
});

test("news loading, failed, not set up, empty and not connected", () => {
  assert.equal(view("news", { w: 2, h: 2 }, { feeds: { "/ui/news": { state: "loading" } } }).state, "loading");
  const failed = view("news", { w: 2, h: 2 }, { feeds: { "/ui/news": { state: "failed", message: "dial tcp 10.0.0.4: refused" } } });
  assert.equal(failed.state, "failed");
  assert.equal(failed.answer, "—");
  assert.ok(!failed.message?.includes("dial tcp"), "no raw error text");
  assert.ok(failed.retry);
  const unset = view("news", { w: 2, h: 2 }, { feeds: { "/ui/news": { state: "ready", value: { sourceURL: "", items: [] }, fetchedAt: NOW } } });
  assert.equal(unset.state, "unavailable");
  assert.equal(unset.action?.label, "Settings");
  const empty = view("news", { w: 2, h: 2 }, { feeds: { "/ui/news": { state: "ready", value: { sourceURL: "https://x.example/feed", items: [] }, fetchedAt: NOW } } });
  assert.equal(empty.state, "empty");
  assert.equal(view("news", { w: 2, h: 2 }, { connected: false }).state, "unavailable");
  assert.ok(view("news", { w: 2, h: 2 }, { connected: false, feeds: newsFeed(2) }).partial);
  assert.deepEqual(IMPLS.news!.feeds!({ project: "", latestSession: "", recentSessions: [], feeds: {} }), ["/ui/news"]);
});
