import { useEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent } from "react";
import { MAX_WIDGETS, type Spot } from "./gridLayout";
import { cannotAdd, MAX_COPIES, type HomeEntry } from "./homeOrder";
import { reloadNote, reloadTodos, SAMPLE_SERVER } from "./localNotes";
import { SAMPLE_ACTIONS, sampleHome } from "./sampleHome";
import WidgetFrame from "./WidgetFrame";
import { clampToKind, WIDGET_KINDS, type WidgetKind, type WidgetKindId } from "./widgetKinds";
import type { Translate } from "./widgetTypes";
import { widgetView } from "./widgetView";

export type PointerHandlers = { onPointerDown: (event: ReactPointerEvent<HTMLElement>) => void; onPointerMove: (event: ReactPointerEvent<HTMLElement>) => void; onPointerUp: (event: ReactPointerEvent<HTMLElement>) => void; onPointerCancel: () => void };

/** Pointer travel (px) that makes a press a drag. */
const DRAG_SLOP = 4;

/**
 * The widgets themselves at the size they have on Home, wrapped on the same columns as the board.
 * Pressing one adds it; dragging one puts it where it is dropped. There is no name, description or button beside a card:
 * the card says what it is, and its name and description are read out. The button that opened the list closes it.
 */
export default function Gallery({ entries, name, onAdd, onClose, target, drag, dragging, columns, cell, t, language }: {
  entries: readonly HomeEntry[]; name: (entry: HomeEntry) => string; onAdd: (id: WidgetKindId, replace?: string) => void; onClose: () => void;
  target: Spot | null; drag: (id: WidgetKindId) => PointerHandlers; dragging: boolean;
  /** The board's columns and the size (px) of one of its cells, so a card here is as large as it will be there. */
  columns: number; cell: { width: number; height: number; gap: number };
  t: Translate; language: string;
}) {
  const full = entries.length >= MAX_WIDGETS;
  const [replace, setReplace] = useState<string>(full ? entries.at(-1)?.uid ?? "" : "");
  const panelRef = useRef<HTMLElement | null>(null);
  /** Where the press began: a drag ends with a click on the card it started from, and that click must not add it as well. */
  const pressed = useRef<{ x: number; y: number } | null>(null);
  // The example to-dos and note are read again, so they follow the language in use.
  const [openedAt] = useState(() => { reloadTodos(SAMPLE_SERVER); reloadNote(SAMPLE_SERVER); return Date.now(); });
  const sample = useMemo(() => sampleHome(openedAt, t), [openedAt, t]);
  useEffect(() => { panelRef.current?.focus({ preventScroll: true }); }, []);
  useEffect(() => {
    const close = (event: KeyboardEvent) => { if (event.key === "Escape" && panelRef.current?.contains(document.activeElement)) { event.stopPropagation(); onClose(); } };
    document.addEventListener("keydown", close);
    return () => document.removeEventListener("keydown", close);
  }, [onClose]);
  const others = full && replace ? entries.filter((entry) => entry.uid !== replace) : entries;
  const blocked = (kind: WidgetKind) => {
    const why = cannotAdd(others, kind.id);
    return why === "copies" ? t(`Up to ${MAX_COPIES} of one kind`, `同じ種類は ${MAX_COPIES} つまで`) : why === "full" ? t(`Home is full (${MAX_WIDGETS})`, `Home は ${MAX_WIDGETS} 個で満杯です`) : undefined;
  };
  const place = target ? t(` Goes to column ${target.x + 1}, row ${target.y + 1}.`, `${target.x + 1} 列目・${target.y + 1} 行目に置きます。`) : "";
  return <section ref={panelRef} tabIndex={-1} id="nh-gallery" className="nh-add-panel nh-gallery" data-dragging={dragging || undefined} aria-label={t("Add a widget", "ウィジェットを足す")}
    style={{ "--nh-gap": `${cell.gap}px`, "--nh-cell-w": `${cell.width}px`, "--nh-cell-h": `${cell.height}px`, "--nh-columns": columns } as CSSProperties}>
    <header>
      {full ? <label className="nh-chooser"><span>{t(`Home is full (${MAX_WIDGETS}). Replace`, `Home は ${MAX_WIDGETS} 個で満杯です。入れ替える相手`)}</span>
        <select value={replace} onChange={(event) => setReplace(event.target.value)}>
          {entries.map((entry) => <option key={entry.uid} value={entry.uid}>{name(entry)}</option>)}
        </select></label> : <small>{t("The contents are examples", "中身は見本です")}</small>}
    </header>
    <ul className="nh-gallery-list">{WIDGET_KINDS.map((kind) => {
      const why = blocked(kind);
      const label = language === "ja" ? kind.name.ja : kind.name.en;
      const about = language === "ja" ? kind.description.ja : kind.description.en;
      const cells = clampToKind(kind, kind.size, columns);
      const handlers = drag(kind.id);
      return <li key={kind.id} className="nh-gallery-item" style={{ "--nh-w": cells.w, "--nh-h": cells.h } as CSSProperties}>
        <div className="nh-gallery-preview" inert>
          <WidgetFrame id={`gallery-${kind.id}`} name={label} icon={kind.icon} cells={cells} {...widgetView(kind.id, { cells, data: sample, actions: SAMPLE_ACTIONS, t, language })} />
        </div>
        <button type="button" aria-disabled={!!why || undefined} aria-label={why ? t(`${label}. ${why}`, `${label}。${why}`) : t(`Add ${label}. ${about}${place}`, `${label}を足す。${about}${place}`)} title={why}
          {...(!why && !full ? { ...handlers, onPointerDown: (event: ReactPointerEvent<HTMLElement>) => { pressed.current = { x: event.clientX, y: event.clientY }; handlers.onPointerDown(event); } } : {})}
          onClick={(event) => { const from = pressed.current; pressed.current = null; if (why || (from && event.detail > 0 && Math.hypot(event.clientX - from.x, event.clientY - from.y) >= DRAG_SLOP)) return; onAdd(kind.id, full && replace ? replace : undefined); }} />
        {why && <small>{why}</small>}
      </li>;
    })}</ul>
  </section>;
}
