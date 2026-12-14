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
