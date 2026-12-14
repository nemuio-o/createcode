import { useEffect, useRef, useState } from "react";
import { APIError, json } from "../../../api";
import { projectKey } from "./gitSummary";

export type Feed =
  | { state: "loading" }
  | { state: "ready"; value: unknown; fetchedAt: number }
  | { state: "failed"; message: string; status?: number };

/** Keyed by feedKey(path). */
export type Feeds = Record<string, Feed>;

/** The key a path is stored under in Feeds: the cwd= value is folded with projectKey. */
export function feedKey(path: string) {
  return path.includes("cwd=") ? path.replace(/cwd=([^&]*)/, (_, cwd) => `cwd=${projectKey(decodeURIComponent(cwd))}`) : path;
}

export function readFeed(feeds: Feeds | undefined, path: string): Feed | undefined {
  return path ? feeds?.[feedKey(path)] : undefined;
}

const errorStatus = (reason: unknown) => reason instanceof APIError ? reason.status : undefined;

/**
 * Loads GET feeds incrementally: only paths not loaded yet are fetched, loaded
 * ones are kept, and paths no longer wanted are dropped. A new refreshKey
 * fetches every wanted path again (old values stay until replaced).
 * `paths` may be a function of the current feeds, so a widget can ask for a
 * second path once a first one has loaded.
 */
export function useFeeds(paths: readonly string[] | ((feeds: Feeds) => readonly string[]), refreshKey: number): Feeds {
  const [feeds, setFeeds] = useState<Feeds>({});
  const wantedPaths = typeof paths === "function" ? paths(feeds) : paths;
  const byKey = new Map<string, string>();
  for (const path of wantedPaths) if (path && !byKey.has(feedKey(path))) byKey.set(feedKey(path), path);
  const signature = [...byKey.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([key, path]) => `${key}\t${path}`).join("\n");
  const inflight = useRef(new Map<string, AbortController>());
  const known = useRef(new Set<string>());
  const lastRefresh = useRef(refreshKey);

  useEffect(() => {
    const wanted = new Map<string, string>(signature ? signature.split("\n").map((line) => line.split("\t") as [string, string]) : []);
    const refetch = lastRefresh.current !== refreshKey;
    lastRefresh.current = refreshKey;
    for (const [key, controller] of inflight.current) {
      if (!wanted.has(key)) { controller.abort(); inflight.current.delete(key); }
    }
    for (const key of [...known.current]) if (!wanted.has(key)) known.current.delete(key);
    setFeeds((all) => {
      const dropped = Object.keys(all).filter((key) => !wanted.has(key));
      if (!dropped.length) return all;
      const next = { ...all };
      for (const key of dropped) delete next[key];
      return next;
    });
    for (const [key, path] of wanted) {
      if (known.current.has(key) && !refetch) continue;
      inflight.current.get(key)?.abort();
      const controller = new AbortController();
      inflight.current.set(key, controller);
      const firstTime = !known.current.has(key);
      known.current.add(key);
      if (firstTime) setFeeds((all) => ({ ...all, [key]: { state: "loading" } }));
      void json<unknown>(path, "GET", undefined, undefined, controller.signal)
        .then((value): Feed => ({ state: "ready", value, fetchedAt: Date.now() }))
        .catch((reason): Feed => ({ state: "failed", message: reason instanceof Error ? reason.message : String(reason), status: errorStatus(reason) }))
        .then((feed) => {
          if (inflight.current.get(key) !== controller || controller.signal.aborted) return;
          inflight.current.delete(key);
          setFeeds((all) => ({ ...all, [key]: feed }));
        });
    }
  }, [signature, refreshKey]);

  useEffect(() => {
    const running = inflight.current;
    const seen = known.current;
    return () => { for (const controller of running.values()) controller.abort(); running.clear(); seen.clear(); };
  }, []);

  return feeds;
}

export function useLocalList<T extends { id: string }>(key: string) {
  const read = (): T[] => {
    try { const saved = JSON.parse(window.localStorage.getItem(key) || "null"); return saved?.version === 1 && Array.isArray(saved.items) ? saved.items : []; }
    catch { return []; }
  };
  const [state, setState] = useState(() => ({ key, items: read() }));
  if (state.key !== key) setState({ key, items: read() });
  const save = (items: T[]) => {
    setState({ key, items });
    try { window.localStorage.setItem(key, JSON.stringify({ version: 1, items })); } catch {  }
  };
  return [state.items, save] as const;
}
