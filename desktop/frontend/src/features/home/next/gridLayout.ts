export type Cells = { w: number; h: number };

export type GridItem = { id: string; size: Cells; min: Cells; max: Cells };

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
export const GRID_GAP = 12;
export const MAX_COLUMNS = 12;
export const MAX_WIDGETS = 12;

export const OVERFLOW_ROW_HEIGHT = 32;

export const PHONE_BOARD_MAX_WIDTH = 400;
export const PHONE_CELL_MIN_WIDTH = 100;

export function gridColumns(width: number): number {
  const cell = width < PHONE_BOARD_MAX_WIDTH ? PHONE_CELL_MIN_WIDTH : CELL_MIN_WIDTH;
  return Math.max(1, Math.min(MAX_COLUMNS, Math.floor((width + GRID_GAP) / (cell + GRID_GAP))));
}

export function gridRows(height: number): number {
  return Math.max(0, Math.floor((height + GRID_GAP) / (CELL_MIN_HEIGHT + GRID_GAP)));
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

/** Dense first-fit: each item takes the first free top-left cell, scanning row by row. */
export function packCells(items: readonly { id: string; size: Cells }[], columns: number, rows: number): Placement[] | null {
  const taken: boolean[][] = Array.from({ length: rows }, () => Array<boolean>(columns).fill(false));
  const free = (row: number, column: number, w: number, h: number) => {
    for (let r = row; r < row + h; r++) for (let c = column; c < column + w; c++) if (taken[r][c]) return false;
    return true;
  };
  const placements: Placement[] = [];
  for (const item of items) {
    const { w, h } = item.size;
    let spot: [number, number] | null = null;
    for (let row = 0; row + h <= rows && !spot; row++) {
      for (let column = 0; column + w <= columns; column++) {
        if (free(row, column, w, h)) { spot = [row, column]; break; }
      }
    }
    if (!spot) return null;
    const [row, column] = spot;
    for (let r = row; r < row + h; r++) for (let c = column; c < column + w; c++) taken[r][c] = true;
    placements.push({ id: item.id, column, row, columns: w, rows: h });
  }
  return placements;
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

export function layoutGrid(allItems: readonly GridItem[], width: number, height: number): GridLayout {
  const columns = gridColumns(width);
  const items = allItems.slice(0, MAX_WIDGETS);
  const rowsFor = (hasOverflow: boolean) => hasOverflow ? gridRows(height - OVERFLOW_ROW_HEIGHT - GRID_GAP) : gridRows(height);
  let shown = items.slice();
  const overflow: string[] = [];
  for (;;) {
    const rows = rowsFor(overflow.length > 0);
    const sizes = shown.map((item) => clampCells(item.size, item.min, item.max, columns));
    let placements = packCells(shown.map((item, index) => ({ id: item.id, size: sizes[index] })), columns, rows);
    while (!placements && shrinkOne(sizes, shown, columns)) {
      placements = packCells(shown.map((item, index) => ({ id: item.id, size: sizes[index] })), columns, rows);
    }
    if (placements) return { columns, rows: Math.max(1, rows), placements, overflow };
    if (!shown.length) return { columns, rows: Math.max(1, rows), placements: [], overflow };
    overflow.unshift(shown[shown.length - 1].id);
    shown = shown.slice(0, -1);
  }
}
