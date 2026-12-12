import { items, query } from "../../api";

type TreeEntry = { path: string; name: string; directory: boolean };

const skippedFolders = new Set([
  "dist",
  "build",
  "out",
  "target",
  "vendor",
  "coverage",
  "__pycache__",
  ".venv",
  "venv",
  ".next",
  ".svelte-kit",
  ".wrangler",
  ".turbo",
  ".cache",
  ".idea",
  ".vs",
  ".git",
  "node_modules",
]);

const maxFiles = 4000;
const maxDirectories = 300;
const pageLimit = 500;
const freshForMs = 60_000;

type CacheEntry = { at: number; value: Promise<string[]> };
const cache = new Map<string, CacheEntry>();

export function loadProjectFiles(cwd: string, sessionID = ""): Promise<string[]> {
  const trimmed = cwd.trim();
  const key = `${trimmed}\u0000${sessionID}`;
  const hit = cache.get(key);
  if (hit && Date.now() - hit.at < freshForMs) return hit.value;
  const value = walk(trimmed, sessionID).catch((error) => {
    cache.delete(key);
    throw error;
  });
  cache.set(key, { at: Date.now(), value });
  return value;
}

async function readFolder(cwd: string, path: string, sessionID: string): Promise<TreeEntry[]> {
  const params: Record<string, string> = { cwd, path, limit: String(pageLimit) };
  if (sessionID) params.sessionID = sessionID;
  return items<TreeEntry>(`/fs/tree${query(params)}`);
}

async function walk(cwd: string, sessionID: string): Promise<string[]> {
  if (!cwd) return [];
  const files: string[] = [];
  const queue = ["."];
  let visited = 0;
  while (queue.length && files.length < maxFiles && visited < maxDirectories) {
    const batch = queue.splice(0, 6);
    visited += batch.length;
    const results = await Promise.all(
      batch.map((path) =>
        readFolder(cwd, path, sessionID).catch((error) => {

          if (path === ".") throw error;
          return [] as TreeEntry[];
        }),
      ),
    );
    for (const list of results) {
      for (const entry of list) {
        if (entry.directory) {
          if (!skippedFolders.has(entry.name)) queue.push(entry.path);
        } else {
          files.push(entry.path.replace(/^\.\//, ""));
        }
      }
    }
  }
  return files.slice(0, maxFiles);
}

