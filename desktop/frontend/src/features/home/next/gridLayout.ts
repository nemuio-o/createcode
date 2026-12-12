export type WidgetSize = "small" | "medium" | "large";
export const SIZE_ORDER: readonly WidgetSize[] = ["small", "medium", "large"];

export type SizeCells = Record<WidgetSize, readonly [number, number]>;

export type GridItem = { id: string; preferred: WidgetSize; cells: SizeCells };

export type Placement = { id: string; size: WidgetSize; column: number; row: number; columns: number; rows: number };

export type GridLayout = {
  columns: number;
  rows: number;
  placements: Placement[];

  overflow: string[];
};

export const CELL_MIN_WIDTH = 120;
export const CELL_MIN_HEIGHT = 96;
export const GRID_GAP = 12;
export const MAX_COLUMNS = 12;
export const MAX_WIDGETS = 9;

export const OVERFLOW_ROW_HEIGHT = 32;

export const NARROW_BOARD_COLUMNS = 3;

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

export function layoutGrid(allItems: readonly GridItem[], width: number, height: number): GridLayout {
  const columns = gridColumns(width);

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

export function lightRows(placements: readonly Placement[], rows: number, light: ReadonlySet<string>): boolean[] {
  return Array.from({ length: rows }, (_, row) => {
    const here = placements.filter((placement) => row >= placement.row && row < placement.row + placement.rows);
    return here.length > 0 && here.every((placement) => light.has(placement.id));
  });
}

export function rowTracks(light: readonly boolean[]): string {
  return light.map((isLight) => isLight ? "minmax(min-content, 0.5fr)" : "minmax(0, 1fr)").join(" ");
}

