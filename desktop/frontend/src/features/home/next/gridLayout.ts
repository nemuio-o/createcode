// The new Home grid (Home rebuild plan 5, H1 spec). Pure: no React, no DOM.
// The person decides only the order and a preferred size per widget. Positions
// are never saved: they are packed again for every window.

export type WidgetSize = "small" | "medium" | "large";
export const SIZE_ORDER: readonly WidgetSize[] = ["small", "medium", "large"];

/** Cells a widget takes at each size: [columns, rows]. */
export type SizeCells = Record<WidgetSize, readonly [number, number]>;

export type GridItem = { id: string; preferred: WidgetSize; cells: SizeCells };

export type Placement = { id: string; size: WidgetSize; column: number; row: number; columns: number; rows: number };

export type GridLayout = {
  columns: number;
  rows: number;
  placements: Placement[];
  /** In order; shown in the one-line "more" row with their small answer. Never dropped silently. */
  overflow: string[];
};

export const CELL_MIN_WIDTH = 120;
export const CELL_MIN_HEIGHT = 96;
export const GRID_GAP = 12;
export const MAX_COLUMNS = 12;
export const MAX_WIDGETS = 9;
/** Height of the "more" row (--cc-row-h). */
export const OVERFLOW_ROW_HEIGHT = 32;

/** Boards this narrow (phones) give a small widget one column, so two small answers sit side by side. */
export const NARROW_BOARD_COLUMNS = 3;

/** Phone-sized boards: a narrower cell still reads at arm's length on a small screen. */
export const PHONE_BOARD_MAX_WIDTH = 400;
export const PHONE_CELL_MIN_WIDTH = 100;

export function gridColumns(width: number): number {
  const cell = width < PHONE_BOARD_MAX_WIDTH ? PHONE_CELL_MIN_WIDTH : CELL_MIN_WIDTH;
  return Math.max(1, Math.min(MAX_COLUMNS, Math.floor((width + GRID_GAP) / (cell + GRID_GAP))));
}

export function gridRows(height: number): number {
  return Math.max(0, Math.floor((height + GRID_GAP) / (CELL_MIN_HEIGHT + GRID_GAP)));
}

const smaller = (size: WidgetSize): WidgetSize | null => size === "large" ? "medium" : size === "medium" ? "small" : null;
const larger = (size: WidgetSize): WidgetSize | null => size === "small" ? "medium" : size === "medium" ? "large" : null;

/**
 * Widths for one shelf that fill all the columns. Each split between two items goes on a
 * column line a shelf above already uses, when one is in reach, so the edges run straight
 * down the board; otherwise spare columns go to the items from the front.
 */
export function shelfWidths(natural: readonly number[], columns: number, lines: ReadonlySet<number>): number[] {
  const widths = natural.slice();
  let at = 0;
  let snapped = true;
  for (let index = 0; index < natural.length - 1; index++) {
    const rest = natural.slice(index + 1).reduce((sum, width) => sum + width, 0);
    const least = at + natural[index];
    const line = [...lines].filter((edge) => edge >= least && columns - edge >= rest).sort((a, b) => a - b)[0];
    if (line === undefined) { snapped = false; break; }
    widths[index] = line - at;
    at = line;
  }
  if (snapped && natural.length) {
    widths[natural.length - 1] = columns - at;
    return widths;
  }
  const spread = natural.slice();
  const used = spread.reduce((sum, width) => sum + width, 0);
  for (let spare = columns - used, index = 0; spare > 0; spare--, index = (index + 1) % spread.length) spread[index]++;
  return spread;
}

/**
 * Places items in order on shelves: a shelf takes items while their columns fit, is as
 * tall as its tallest item, and every item on it stretches to the shelf's height. Spare
 * columns on a shelf go to its items from the front (or onto the column lines of the
 * shelves above, see shelfWidths), so a shelf is always full width and the board never has holes.
 */
function pack(items: readonly GridItem[], sizes: readonly WidgetSize[], columns: number, rows: number): Placement[] | null {
  const placements: Placement[] = [];
  const lines = new Set<number>();
  let row = 0;
  let index = 0;
  while (index < items.length) {
    const shelf: Array<{ item: GridItem; size: WidgetSize; width: number }> = [];
    let used = 0;
    while (index < items.length) {
      const size = sizes[index];
      const width = Math.min(columns, items[index].cells[size][0]);
      if (shelf.length && used + width > columns) break;
      shelf.push({ item: items[index], size, width });
      used += width;
      index++;
    }
    const height = Math.max(...shelf.map((entry) => entry.item.cells[entry.size][1]));
    if (row + height > rows) return null;
    const widths = shelfWidths(shelf.map((entry) => entry.width), columns, lines);
    let column = 0;
    shelf.forEach((entry, at) => {
      placements.push({ id: entry.item.id, size: entry.size, column, row, columns: widths[at], rows: height });
      column += widths[at];
      if (column < columns) lines.add(column);
    });
    row += height;
  }
  return placements;
}

/**
 * Fits up to MAX_WIDGETS items into a board of the given size.
 * 1. Start at each preferred size.
 * 2. If they do not fit, lower sizes one step at a time from the back (large → medium → small).
 * 3. If all are small and still do not fit, move items from the back to the "more" row.
 *    Showing every answer comes before showing things large.
 * 4. If there is room left, raise sizes one step at a time from the front: first up to the
 *    preferred size, then up to large. The number of widgets never grows.
 */
export function layoutGrid(allItems: readonly GridItem[], width: number, height: number): GridLayout {
  const columns = gridColumns(width);
  // On a phone-sized board a small widget shows only its name and answer, which fits one column.
  const items = allItems.slice(0, MAX_WIDGETS).map((item) => columns <= NARROW_BOARD_COLUMNS
    ? { ...item, cells: { ...item.cells, small: [1, item.cells.small[1]] as const } }
    : item);
  const fullRows = gridRows(height);
  let shown = items.slice();
  let overflow: string[] = [];
  let sizes: WidgetSize[] = shown.map((item) => item.preferred);
  const rowsFor = (hasOverflow: boolean) => hasOverflow ? gridRows(height - OVERFLOW_ROW_HEIGHT - GRID_GAP) : fullRows;

  let placements = pack(shown, sizes, columns, rowsFor(false));
  while (!placements) {
    let lowered = false;
    for (let index = sizes.length - 1; index >= 0; index--) {
      const next = smaller(sizes[index]);
      if (next) { sizes[index] = next; lowered = true; break; }
    }
    if (!lowered) {
      if (!shown.length) break;
      overflow = [shown[shown.length - 1].id, ...overflow];
      shown = shown.slice(0, -1);
      sizes = sizes.slice(0, -1);
    }
    placements = pack(shown, sizes, columns, rowsFor(overflow.length > 0));
  }
  const rows = rowsFor(overflow.length > 0);
  if (!placements) return { columns, rows, placements: [], overflow: items.map((item) => item.id) };

  // Grow from the front: first back to the preferred size, then towards large.
  for (const cap of ["preferred", "large"] as const) {
    let grew = true;
    while (grew) {
      grew = false;
      for (let index = 0; index < shown.length; index++) {
        const next = larger(sizes[index]);
        if (!next) continue;
        if (cap === "preferred" && SIZE_ORDER.indexOf(next) > SIZE_ORDER.indexOf(shown[index].preferred)) continue;
        const trial = sizes.slice();
        trial[index] = next;
        const packed = pack(shown, trial, columns, rows);
        if (packed) { sizes = trial; placements = packed; grew = true; break; }
      }
    }
  }
  const used = placements.reduce((most, p) => Math.max(most, p.row + p.rows), 0);
  return { columns, rows: Math.max(1, used), placements, overflow };
}

/**
 * Which board rows hold only light widgets (one line of content or less). Those rows can be
 * given less height, so the height goes to the widgets with lists. A row no widget covers is not light.
 */
export function lightRows(placements: readonly Placement[], rows: number, light: ReadonlySet<string>): boolean[] {
  return Array.from({ length: rows }, (_, row) => {
    const here = placements.filter((placement) => row >= placement.row && row < placement.row + placement.rows);
    return here.length > 0 && here.every((placement) => light.has(placement.id));
  });
}

/** grid-template-rows for the board: light rows take half a share, but never less than their content. */
export function rowTracks(light: readonly boolean[]): string {
  return light.map((isLight) => isLight ? "minmax(min-content, 0.5fr)" : "minmax(0, 1fr)").join(" ");
}
