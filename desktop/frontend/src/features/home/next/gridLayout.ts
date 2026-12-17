export type Cells = { w: number; h: number };

/** A cell position: column x, row y (0-based). */
export type Spot = { x: number; y: number };

/** `at` pins the item to a cell when it fits there; items without one fill the free space. */
export type GridItem = { id: string; size: Cells; min: Cells; max: Cells; at?: Spot };

export type Placement = { id: string; column: number; row: number; columns: number; rows: number };

export type GridLayout = {
  columns: number;
  /** Rows the board offers (cells keep one height; unused rows stay empty). */
  rows: number;
  placements: Placement[];
  /** Items that did not fit, in saved order; shown in the "More widgets" strip. */
  overflow: string[];
};

// 112 keeps 8 columns on a 1280x720 window with the sidebar open (board about 1012px).
export const CELL_MIN_WIDTH = 112;
export const CELL_MIN_HEIGHT = 96;
/** The narrowest gap; gridGap() gives the board more where it costs no column or row. */
export const GRID_GAP = 12;
const ROOMY_GAPS = [24, 20, 16];
/** With a wider gap a cell may be this much narrower than CELL_MIN_WIDTH: widgets span cells, so most of it is gap they cover. */
const ROOMY_CELL_MIN_WIDTH = 104;
export const MAX_COLUMNS = 12;
export const MAX_WIDGETS = 12;

export const OVERFLOW_ROW_HEIGHT = 32;

export const PHONE_BOARD_MAX_WIDTH = 400;
export const PHONE_CELL_MIN_WIDTH = 100;

export function gridColumns(width: number, gap = GRID_GAP): number {
  const cell = width < PHONE_BOARD_MAX_WIDTH ? PHONE_CELL_MIN_WIDTH : gap > GRID_GAP ? ROOMY_CELL_MIN_WIDTH : CELL_MIN_WIDTH;
  return Math.max(1, Math.min(MAX_COLUMNS, Math.floor((width + gap) / (cell + gap))));
}

export function gridRows(height: number, gap = GRID_GAP): number {
  return Math.max(0, Math.floor((height + gap) / (CELL_MIN_HEIGHT + gap)));
}

/** The space between widgets: as open as the window allows without changing how many columns and rows there are. `footHeight` is the row under the board, 0 without one. */
export function gridGap(width: number, height: number, footHeight = 0): number {
  const rows = (gap: number) => gridRows(footHeight ? height - footHeight - gap : height, gap);
  return ROOMY_GAPS.find((gap) => gridColumns(width, gap) === gridColumns(width) && rows(gap) === rows(GRID_GAP)) ?? GRID_GAP;
}

const whole = (value: number, fallback: number) => Number.isFinite(value) ? Math.round(value) : fallback;

/** Clamps a size to [min, max] and to the board's columns; never below 1x1. */
export function clampCells(size: Cells, min: Cells, max: Cells, columns = MAX_COLUMNS): Cells {
  const minW = Math.max(1, Math.min(min.w, columns));
  const maxW = Math.max(minW, Math.min(max.w, columns));
  const minH = Math.max(1, min.h);
  const maxH = Math.max(minH, max.h);
  return {
    w: Math.max(minW, Math.min(maxW, whole(size.w, minW))),
    h: Math.max(minH, Math.min(maxH, whole(size.h, minH))),
  };
}

/**
 * Pinned items (with `at`) go to their own cell first, in order, when it is inside the board and free.
 * Every other item (and a pinned one that cannot stay) takes the first free top-left cell, scanning row by row.
 * Placements come back in the items' order.
 */
export function packCells(items: readonly { id: string; size: Cells; at?: Spot }[], columns: number, rows: number): Placement[] | null {
  const taken: boolean[][] = Array.from({ length: rows }, () => Array<boolean>(columns).fill(false));
  const free = (row: number, column: number, w: number, h: number) => {
    if (row < 0 || column < 0 || row + h > rows || column + w > columns) return false;
    for (let r = row; r < row + h; r++) for (let c = column; c < column + w; c++) if (taken[r][c]) return false;
    return true;
  };
  const take = (id: string, row: number, column: number, w: number, h: number) => {
    for (let r = row; r < row + h; r++) for (let c = column; c < column + w; c++) taken[r][c] = true;
    placed.set(id, { id, column, row, columns: w, rows: h });
  };
  const placed = new Map<string, Placement>();
  const loose: typeof items[number][] = [];
  for (const item of items) {
    const { w, h } = item.size;
    if (item.at && Number.isInteger(item.at.x) && Number.isInteger(item.at.y) && free(item.at.y, item.at.x, w, h)) take(item.id, item.at.y, item.at.x, w, h);
    else loose.push(item);
  }
  for (const item of loose) {
    const { w, h } = item.size;
    let spot: [number, number] | null = null;
    for (let row = 0; row + h <= rows && !spot; row++) {
      for (let column = 0; column + w <= columns; column++) {
        if (free(row, column, w, h)) { spot = [row, column]; break; }
      }
    }
    if (!spot) return null;
    take(item.id, spot[0], spot[1], w, h);
  }
  return items.map((item) => placed.get(item.id)!);
}

/** Shrinks the last item that still can: height first, then width. */
function shrinkOne(sizes: Cells[], items: readonly GridItem[], columns: number): boolean {
  for (let index = sizes.length - 1; index >= 0; index--) {
    const min = clampCells(items[index].min, items[index].min, items[index].min, columns);
    if (sizes[index].h > min.h) { sizes[index] = { ...sizes[index], h: sizes[index].h - 1 }; return true; }
    if (sizes[index].w > min.w) { sizes[index] = { ...sizes[index], w: sizes[index].w - 1 }; return true; }
  }
  return false;
}

/** `first` is placed before the other pinned items, so the widget being moved or resized wins its cells. */
/**
 * `height` is the space for the board and the row under it (the holding shelf). `foot` says whether that row is shown:
 * "auto" only when something does not fit, "always" (the shelf has widgets, or a notice is up) or "never" (edit mode that began without the row: the row floats over the board instead).
 */
export function layoutGrid(allItems: readonly GridItem[], width: number, height: number, first?: string, foot: "auto" | "always" | "never" = "auto", footHeight = OVERFLOW_ROW_HEIGHT, gap = GRID_GAP): GridLayout {
  const columns = gridColumns(width, gap);
  const items = allItems.slice(0, MAX_WIDGETS);
  const rowsFor = (hasOverflow: boolean) => foot === "always" || (foot === "auto" && hasOverflow) ? gridRows(height - footHeight - gap, gap) : gridRows(height, gap);
  let shown = items.slice();
  const overflow: string[] = [];
  for (;;) {
    const rows = rowsFor(overflow.length > 0);
    const sizes = shown.map((item) => clampCells(item.size, item.min, item.max, columns));
    const pack = () => {
      const list = shown.map((item, index) => ({ id: item.id, size: sizes[index], at: item.at }));
      const lead = first ? list.findIndex((item) => item.id === first) : -1;
      const ordered = lead > 0 ? [list[lead], ...list.slice(0, lead), ...list.slice(lead + 1)] : list;
      const packed = packCells(ordered, columns, rows);
      return packed && shown.map((item) => packed.find((placement) => placement.id === item.id)!);
    };
    let placements = pack();
    while (!placements && shrinkOne(sizes, shown, columns)) placements = pack();
    if (placements) return { columns, rows: Math.max(1, rows), placements, overflow };
    if (!shown.length) return { columns, rows: Math.max(1, rows), placements: [], overflow };
    overflow.unshift(shown[shown.length - 1].id);
    shown = shown.slice(0, -1);
  }
}
