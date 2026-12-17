import { useSyncExternalStore } from "react";

// Personal widgets keep their data in this browser's localStorage, one key per server.
// Reads are strict: a value that is present but not in the expected shape is a read
// failure, and nothing is written over it.

const trim = (serverURL: string) => serverURL.replace(/\/+$/, "");
export const homeTodosKey = (serverURL: string) => `createcode.home-todos.v2:${trim(serverURL)}`;
export const homeNoteKey = (serverURL: string) => `createcode.home-note.v1:${trim(serverURL)}`;
/** v1 checklist (Home v2 "notes" widget); read for migration only, never written or deleted. */
export const homeChecklistKey = (serverURL: string) => `createcode.home-checklist.v1:${trim(serverURL)}`;
/** v1 plans (Home v2 "plans" widget); read for migration only, never written or deleted. */
export const homePlansKey = (serverURL: string) => `createcode.home-next.plans.v1:${trim(serverURL)}`;

export type Todo = {
  id: string;
  label: string;
  done: boolean;
  /** Local calendar day "YYYY-MM-DD", or "" when the to-do has no due date. */
  due: string;
};

export type TodoState = {
  todos: Todo[];
  readFailed: boolean;
  saveFailed: boolean;
  /** Earlier v1 lists exist but could not be read, so they were not moved (they stay untouched). */
  migrationSkipped: boolean;
};

export type NoteState = { text: string; readFailed: boolean; saveFailed: boolean };

/** Stands in for a server in the widget gallery: its to-dos and note are examples and are never saved. */
export const SAMPLE_SERVER = "sample:gallery";

function sampleTodos(now: number): Todo[] {
  const ja = document.documentElement.lang === "ja";
  const today = new Date(now);
  const due = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}-${String(today.getDate()).padStart(2, "0")}`;
  return (ja ? ["レビューに返事をする", "リリースノートを書く", "夜間テストを確かめる", "手順書を直す"] : ["Reply to the review", "Write the release notes", "Check the nightly tests", "Fix the setup guide"])
    .map((label, index) => ({ id: `sample-${index}`, label, done: index >= 2, due }));
}

const DAY_PATTERN = /^\d{4}-\d{2}-\d{2}$/;
const isRecord = (value: unknown): value is Record<string, unknown> => !!value && typeof value === "object" && !Array.isArray(value);

/** Strict parse of a `{ version, items: [] }` envelope; throws when the shape is wrong. */
function envelope(raw: string, version: number): unknown[] {
  const saved: unknown = JSON.parse(raw);
  if (!isRecord(saved) || saved.version !== version || !Array.isArray(saved.items)) throw new Error("Invalid saved list");
  return saved.items;
}

function cleanTodo(item: unknown): Todo | undefined {
  if (!isRecord(item) || typeof item.id !== "string" || typeof item.label !== "string" || typeof item.done !== "boolean") return undefined;
  const due = typeof item.due === "string" && DAY_PATTERN.test(item.due) ? item.due : "";
  return { id: item.id, label: item.label, done: item.done, due };
}

/** v1 checklist items: { id, label, done }. Throws when present but corrupt. */
export function readChecklistV1(raw: string | null): Todo[] {
  if (raw === null) return [];
  return envelope(raw, 1).flatMap((item) => {
    if (!isRecord(item) || typeof item.id !== "string" || typeof item.label !== "string" || typeof item.done !== "boolean") return [];
    return [{ id: item.id, label: item.label, done: item.done, due: "" }];
  });
}

/** v1 plans: { id, title, date, done }. Throws when present but corrupt. */
export function readPlansV1(raw: string | null): Todo[] {
  if (raw === null) return [];
  return envelope(raw, 1).flatMap((item) => {
    if (!isRecord(item) || typeof item.id !== "string" || typeof item.title !== "string" || typeof item.done !== "boolean") return [];
    const due = typeof item.date === "string" && DAY_PATTERN.test(item.date) ? item.date : "";
    return [{ id: `plan-${item.id}`, label: item.title, done: item.done, due }];
  });
}

/** v2 to-dos. Throws when present but corrupt. */
export function readTodosV2(raw: string): Todo[] {
  return envelope(raw, 2).flatMap((item) => { const todo = cleanTodo(item); return todo ? [todo] : []; });
}

const writeTodos = (key: string, todos: readonly Todo[]) => localStorage.setItem(key, JSON.stringify({ version: 2, items: todos }));

/**
 * Reads the v2 to-dos. When there is no v2 value yet, moves the v1 checklist and
 * plans over once (writing v2); if either v1 value is corrupt nothing is moved.
 * v1 values are never changed or deleted.
 */
export function loadTodos(serverURL: string): TodoState {
  if (serverURL === SAMPLE_SERVER) return { todos: sampleTodos(Date.now()), readFailed: false, saveFailed: false, migrationSkipped: false };
  const key = homeTodosKey(serverURL);
  let raw: string | null;
  try { raw = localStorage.getItem(key); } catch { return { todos: [], readFailed: true, saveFailed: false, migrationSkipped: false }; }
  if (raw !== null) {
    try { return { todos: readTodosV2(raw), readFailed: false, saveFailed: false, migrationSkipped: false }; }
    catch { return { todos: [], readFailed: true, saveFailed: false, migrationSkipped: false }; }
  }
  let old: Todo[];
  try { old = [...readChecklistV1(localStorage.getItem(homeChecklistKey(serverURL))), ...readPlansV1(localStorage.getItem(homePlansKey(serverURL)))]; }
  catch { return { todos: [], readFailed: false, saveFailed: false, migrationSkipped: true }; }
  if (!old.length) return { todos: [], readFailed: false, saveFailed: false, migrationSkipped: false };
  try { writeTodos(key, old); return { todos: old, readFailed: false, saveFailed: false, migrationSkipped: false }; }
  catch { return { todos: old, readFailed: false, saveFailed: true, migrationSkipped: false }; }
}

export function loadNote(serverURL: string): NoteState {
  if (serverURL === SAMPLE_SERVER) return { text: document.documentElement.lang === "ja" ? "公開前に確かめること\n・スマホの表示\n・エラーの文言" : "Before release\nCheck the phone layout\nCheck the error text", readFailed: false, saveFailed: false };
  try { return { text: localStorage.getItem(homeNoteKey(serverURL)) ?? "", readFailed: false, saveFailed: false }; }
  catch { return { text: "", readFailed: true, saveFailed: false }; }
}

type Store<S> = { state: S; listeners: Set<() => void> };

function makeStores<S>(load: (server: string) => S) {
  const stores = new Map<string, Store<S>>();
  const storeFor = (server: string): Store<S> => {
    const key = trim(server);
    let store = stores.get(key);
    if (!store) { store = { state: load(key), listeners: new Set() }; stores.set(key, store); }
    return store;
  };
  const set = (server: string, state: S) => { const store = storeFor(server); store.state = state; for (const listener of [...store.listeners]) listener(); };
  return {
    get: (server: string) => storeFor(server).state,
    set,
    reload: (server: string) => set(server, load(trim(server))),
    subscribe: (server: string, listener: () => void) => { const store = storeFor(server); store.listeners.add(listener); return () => { store.listeners.delete(listener); }; },
    clear: () => stores.clear(),
  };
}

const todoStores = makeStores(loadTodos);
const noteStores = makeStores(loadNote);

/** Current to-dos for a server (shared by every widget on the board). */
export const todosOf = (serverURL: string) => todoStores.get(serverURL);
export const noteOf = (serverURL: string) => noteStores.get(serverURL);
/** Reads localStorage again (used by "Try again"). */
export const reloadTodos = (serverURL: string) => todoStores.reload(serverURL);
export const reloadNote = (serverURL: string) => noteStores.reload(serverURL);
/** Tests only: forget cached state so the next read comes from localStorage. */
export function resetLocalStores() { todoStores.clear(); noteStores.clear(); }

function saveTodos(serverURL: string, todos: Todo[]) {
  const current = todoStores.get(serverURL);
  if (current.readFailed) return;
  let saveFailed = false;
  try { writeTodos(homeTodosKey(serverURL), todos); } catch { saveFailed = true; }
  todoStores.set(serverURL, { ...current, todos, saveFailed, migrationSkipped: current.migrationSkipped && saveFailed });
}

const newId = () => typeof crypto !== "undefined" && typeof crypto.randomUUID === "function" ? crypto.randomUUID() : `todo-${Date.now()}-${Math.random().toString(36).slice(2)}`;

export function addTodo(serverURL: string, label: string, due = "") {
  const clean = label.trim().slice(0, 300);
  if (!clean) return;
  saveTodos(serverURL, [...todosOf(serverURL).todos, { id: newId(), label: clean, done: false, due: DAY_PATTERN.test(due) ? due : "" }]);
}

export function toggleTodo(serverURL: string, id: string) {
  saveTodos(serverURL, todosOf(serverURL).todos.map((item) => item.id === id ? { ...item, done: !item.done } : item));
}

export function clearDoneTodos(serverURL: string) {
  saveTodos(serverURL, todosOf(serverURL).todos.filter((item) => !item.done));
}

export function setNoteText(serverURL: string, text: string) {
  const current = noteStores.get(serverURL);
  if (current.readFailed) return;
  let saveFailed = false;
  try { localStorage.setItem(homeNoteKey(serverURL), text); } catch { saveFailed = true; }
  noteStores.set(serverURL, { text, readFailed: false, saveFailed });
}

export function useTodos(serverURL: string): TodoState {
  return useSyncExternalStore((listener) => todoStores.subscribe(serverURL, listener), () => todoStores.get(serverURL));
}

export function useNote(serverURL: string): NoteState {
  return useSyncExternalStore((listener) => noteStores.subscribe(serverURL, listener), () => noteStores.get(serverURL));
}
