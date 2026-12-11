import { useEffect, useState } from "react";
import { json, query } from "../../../api";
import { projectKey } from "./gitSummary";
import type { WidgetKindId } from "./widgetKinds";

export type Feed = { state: "loading" } | { state: "ready"; value: unknown } | { state: "failed"; message: string };
export type Feeds = Record<string, Feed>;

type FeedContext = { project: string; latestSession: string };

/** Read-only paths each addable widget needs. Only widgets on the Home are read (never poll what is not shown). */
export function feedPathsFor(id: WidgetKindId, context: FeedContext, view?: string): string[] {
  switch (id) {
    case "commits": return context.project ? ["/git/history" + query({ cwd: context.project, limit: "10" })] : [];
    case "releases": return ["/updates"];
    case "usage": return [view === "daily" ? "/usage?bucket=day&days=14" : "/usage"];
    case "connections": return ["/diagnostics", "/mcp", "/terminals"];
    case "restore": return ["/storage", ...(context.latestSession ? [`/sessions/${encodeURIComponent(context.latestSession)}/checkpoints`] : [])];
    case "news": return ["/ui/news"];
    default: return [];
  }
}

export function feedKey(path: string) {
  return path.includes("cwd=") ? path.replace(/cwd=([^&]*)/, (_, cwd) => `cwd=${projectKey(decodeURIComponent(cwd))}`) : path;
}

/** Fetches every path once, again when refreshKey changes; keeps finished results while the list stays the same. */
export function useFeeds(paths: readonly string[], refreshKey: number): Feeds {
  const [feeds, setFeeds] = useState<Feeds>({});
  const signature = [...new Set(paths)].sort().join("\n");
  useEffect(() => {
    const wanted = signature ? signature.split("\n") : [];
    const controller = new AbortController();
    let current = true;
    setFeeds(Object.fromEntries(wanted.map((path) => [feedKey(path), { state: "loading" } as Feed])));
    for (const path of wanted) {
      void json<unknown>(path, "GET", undefined, undefined, controller.signal)
        .then((value): Feed => ({ state: "ready", value }))
        .catch((reason): Feed => ({ state: "failed", message: reason instanceof Error ? reason.message : String(reason) }))
        .then((feed) => { if (current) setFeeds((all) => ({ ...all, [feedKey(path)]: feed })); });
    }
    return () => { current = false; controller.abort(); };
  }, [signature, refreshKey]);
  return feeds;
}

/** A small list kept on this device (plans, backup records). */
export function useLocalList<T extends { id: string }>(key: string) {
  const read = (): T[] => {
    try { const saved = JSON.parse(window.localStorage.getItem(key) || "null"); return saved?.version === 1 && Array.isArray(saved.items) ? saved.items : []; }
    catch { return []; }
  };
  const [state, setState] = useState(() => ({ key, items: read() }));
  if (state.key !== key) setState({ key, items: read() });
  const save = (items: T[]) => {
    setState({ key, items });
    try { window.localStorage.setItem(key, JSON.stringify({ version: 1, items })); } catch { /* kept until reload */ }
  };
  return [state.items, save] as const;
}
