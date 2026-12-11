import { useState } from "react";
/** The same device-only keys as the old Home checklist and note (HomePersonal), so nothing is lost when switching. */
export const homeNoteKey = (serverURL: string) => `createcode.home-note.v1:${serverURL.replace(/\/+$/, "")}`;
export const homeChecklistKey = (serverURL: string) => `createcode.home-checklist.v1:${serverURL.replace(/\/+$/, "")}`;

export type TodoItem = { id: string; label: string; done: boolean };
export type LocalNotes = {
  todos: TodoItem[];
  note: string;
  readFailed: boolean;
  saveFailed: boolean;
  add: (label: string) => void;
  toggle: (id: string) => void;
  setNote: (text: string) => void;
};

function readTodos(key: string): TodoItem[] {
  const raw = localStorage.getItem(key);
  if (raw === null) return [];
  const saved = JSON.parse(raw);
  if (saved?.version !== 1 || !Array.isArray(saved.items)) throw new Error("Invalid checklist");
  return saved.items.filter((item: TodoItem) => item && typeof item.id === "string" && typeof item.label === "string" && typeof item.done === "boolean")
    .map(({ id, label, done }: TodoItem) => ({ id, label, done }));
}

export function useLocalNotes(serverURL: string): LocalNotes {
  const todoKey = homeChecklistKey(serverURL);
  const noteKey = homeNoteKey(serverURL);
  const [state, setState] = useState(() => {
    try { return { key: todoKey, todos: readTodos(todoKey), note: localStorage.getItem(noteKey) || "", readFailed: false }; }
    catch { return { key: todoKey, todos: [] as TodoItem[], note: "", readFailed: true }; }
  });
  const [saveFailed, setSaveFailed] = useState(false);
  if (state.key !== todoKey) {
    // The server changed: read that server's notes.
    try { setState({ key: todoKey, todos: readTodos(todoKey), note: localStorage.getItem(noteKey) || "", readFailed: false }); }
    catch { setState({ key: todoKey, todos: [], note: "", readFailed: true }); }
  }
  const saveTodos = (todos: TodoItem[]) => {
    setState((current) => ({ ...current, todos }));
    try { localStorage.setItem(todoKey, JSON.stringify({ version: 1, items: todos })); setSaveFailed(false); }
    catch { setSaveFailed(true); }
  };
  return {
    todos: state.todos, note: state.note, readFailed: state.readFailed, saveFailed,
    add: (label) => {
      const clean = label.trim().slice(0, 300);
      if (!clean || state.readFailed) return;
      saveTodos([...state.todos, { id: crypto.randomUUID(), label: clean, done: false }]);
    },
    toggle: (id) => { if (!state.readFailed) saveTodos(state.todos.map((item) => item.id === id ? { ...item, done: !item.done } : item)); },
    setNote: (text) => {
      if (state.readFailed) return;
      setState((current) => ({ ...current, note: text }));
      try { localStorage.setItem(noteKey, text); setSaveFailed(false); }
      catch { setSaveFailed(true); }
    },
  };
}
