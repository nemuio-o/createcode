import type { Cells } from "./gridLayout";
import { clampToKind, type WidgetKind } from "./widgetKinds";

export type Spot = { x: number; y: number };
export type Rect = Spot & Cells;
export type Corner = "nw" | "ne" | "sw" | "se";
export type Mode = Corner | "move";
export const CORNERS: readonly Corner[] = ["nw", "ne", "sw", "se"];
/**
 * The rectangle after moving the whole widget, or dragging one corner, by (dx, dy) cells.
 * A corner drag keeps the opposite corner fixed; sizes stay inside the kind's min/max and the board.
 */
export function transformRect(mode: Mode, from: Rect, dx: number, dy: number, kind: WidgetKind, columns: number, rows: number): Rect {
  if (mode === "move") {
    return { ...from, x: Math.max(0, Math.min(columns - from.w, from.x + dx)), y: Math.max(0, Math.min(Math.max(0, rows - from.h), from.y + dy)) };
  }
  const west = mode === "nw" || mode === "sw";
  const north = mode === "nw" || mode === "ne";
  let left = from.x, top = from.y, right = from.x + from.w, bottom = from.y + from.h;
  if (west) left = Math.max(0, left + dx); else right = Math.min(columns, right + dx);
  if (north) top = Math.max(0, top + dy); else bottom = Math.min(rows, bottom + dy);
  const size = clampToKind(kind, { w: right - left, h: bottom - top }, columns);
  if (west) left = right - size.w; else right = left + size.w;
  if (north) top = bottom - size.h; else bottom = top + size.h;
  if (left < 0) { right -= left; left = 0; }
  if (top < 0) { bottom -= top; top = 0; }
  if (right > columns) { left -= right - columns; right = columns; }
  return { x: Math.max(0, left), y: top, w: size.w, h: size.h };
}

const overlaps = (a: Rect, b: Rect) => a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
const readingOrder = (a: Rect, b: Rect) => a.y - b.y || a.x - b.x;

/** The free spot for a `size` widget nearest to `near` (reading order breaks ties), or undefined when none is free. */
export function nearestFree(taken: Iterable<Rect>, size: Cells, columns: number, rows: number, near: Spot = { x: 0, y: 0 }): Rect | undefined {
  const others = [...taken];
  let best: Rect | undefined;
  let bestDistance = Infinity;
  for (let y = 0; y + size.h <= rows; y++) {
    for (let x = 0; x + size.w <= columns; x++) {
      const spot = { x, y, w: size.w, h: size.h };
      if (others.some((other) => overlaps(other, spot))) continue;
      const distance = Math.abs(x - near.x) + Math.abs(y - near.y);
      if (distance < bestDistance) { best = spot; bestDistance = distance; }
    }
  }
  return best;
}

/** The cells no widget covers, in reading order. */
export function freeCells(taken: Iterable<Rect>, columns: number, rows: number): Spot[] {
  const others = [...taken];
  const free: Spot[] = [];
  for (let y = 0; y < rows; y++) for (let x = 0; x < columns; x++) if (!others.some((other) => overlaps(other, { x, y, w: 1, h: 1 }))) free.push({ x, y });
  return free;
}

export type PushResult = { rects: Map<string, Rect>; shelved: string[]; swapped?: string };

/**
 * Puts widget `id` at `to` and makes room without resizing anyone (option B in the widget catalog):
 * 1. a move that lands on exactly one widget of the same size swaps with it (that widget takes `from`);
 * 2. otherwise every widget it lands on is pushed straight down, pushing whatever that one lands on in turn;
 * 3. a widget that cannot go down takes the nearest free spot;
 * 4. one with no spot left goes to the holding shelf.
 * Widgets it does not touch keep their cells, and gaps stay (nothing slides up).
 */
export function pushAside(board: ReadonlyMap<string, Rect>, id: string, to: Rect, columns: number, rows: number, from?: Rect): PushResult {
  const rects = new Map(board);
  rects.delete(id);
  const hits = [...rects].filter(([, rect]) => overlaps(rect, to));
  if (from && hits.length === 1 && hits[0][1].w === to.w && hits[0][1].h === to.h) {
    const [other, rect] = hits[0];
    rects.set(other, { ...rect, x: from.x, y: from.y });
    rects.set(id, { ...to, x: rect.x, y: rect.y });
    return { rects, shelved: [], swapped: other };
  }
  rects.set(id, to);
  const settled = new Set([id]);
  const queue = hits.map(([key]) => key);
  const shelved: string[] = [];
  while (queue.length) {
    queue.sort((a, b) => readingOrder(rects.get(a)!, rects.get(b)!));
    const key = queue.shift()!;
    const rect = rects.get(key)!;
    const blocked = (spot: Rect) => [...settled].some((other) => overlaps(rects.get(other)!, spot));
    let y = rect.y;
    while (y + rect.h <= rows && blocked({ ...rect, y })) y++;
    let next: Rect | undefined = y + rect.h <= rows ? { ...rect, y } : undefined;
    if (!next) {
      const taken = [...rects].filter(([other]) => other !== key && !queue.includes(other)).map(([, other]) => other);
      next = nearestFree(taken, rect, columns, rows, rect);
    }
    if (!next) { rects.delete(key); shelved.push(key); continue; }
    rects.set(key, next);
    settled.add(key);
    for (const [other, spot] of rects) if (!settled.has(other) && !queue.includes(other) && overlaps(spot, next)) queue.push(other);
  }
  return { rects, shelved };
}
