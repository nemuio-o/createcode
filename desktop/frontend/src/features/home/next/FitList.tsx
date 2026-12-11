import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

type Translate = (english: string, japanese: string) => string;

export type FitItem = { key: string; node: ReactNode; className?: string };

/** Room kept between the last whole row and the "more" line (--cc-space-4). */
const MORE_GAP = 4;
/** Height of the "more" line before it has been measured (one line of --cc-type-md). */
const MORE_FALLBACK = 16;

/**
 * How many rows end inside the box. When some are left out, the "more" line needs room
 * under the last row shown, so the rows are counted again against the height minus that line.
 */
export function rowsThatFit(bottoms: readonly number[], height: number, total: number, moreHeight: number): number {
  const count = (limit: number) => { let fit = 0; while (fit < bottoms.length && bottoms[fit] <= limit) fit++; return fit; };
  const all = count(height);
  return all >= total ? all : count(height - moreHeight);
}

/** The words of the "more" line; empty when nothing is left out. */
export function moreText(hidden: number, t: Translate): string {
  return hidden > 0 ? t(`${hidden} more`, `ほか ${hidden} 件`) : "";
}

/**
 * A list that shows only whole rows: rows that would be cut at the tile's edge are hidden,
 * and a "N more" line right under the last whole row says how many, so nothing is dropped
 * without notice (DESIGN 1-3). Every row stays in the layout (hidden rows only lose their
 * visibility), so the rows can be measured again whenever the tile changes size.
 * `total` counts every item, including ones the caller did not pass.
 */
export default function FitList({ items, total = items.length, className, t }: { items: readonly FitItem[]; total?: number; className?: string; t: Translate }) {
  const box = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState({ shown: items.length, top: 0 });
  useLayoutEffect(() => {
    const element = box.current;
    if (!element) return;
    const measure = () => {
      const top = element.getBoundingClientRect().top;
      const rows = [...element.querySelectorAll<HTMLElement>(":scope > ul > li")];
      const bottoms = rows.map((row) => row.getBoundingClientRect().bottom - top);
      const more = element.querySelector<HTMLElement>(":scope > .nh-fit-more");
      const moreHeight = (more?.offsetHeight || MORE_FALLBACK) + MORE_GAP;
      const shown = rowsThatFit(bottoms, element.clientHeight, total, moreHeight);
      const next = { shown, top: shown > 0 ? Math.round(bottoms[shown - 1] + MORE_GAP) : 0 };
      setFit((current) => current.shown === next.shown && current.top === next.top ? current : next);
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    // Rows can change height with the same count (a longer title, another language).
    const list = element.querySelector<HTMLElement>(":scope > ul");
    if (list) observer.observe(list);
    return () => observer.disconnect();
  }, [items.length, total]);
  const shown = Math.min(fit.shown, items.length);
  const hidden = total - shown;
  return <div className="nh-fit" ref={box}>
    <ul className={className ? `nh-rows ${className}` : "nh-rows"}>
      {items.map((item, index) => <li key={item.key} className={item.className} data-cut={index >= shown || undefined}>{item.node}</li>)}
    </ul>
    {/* Always there so its height can be measured; it has words only when rows are left out. */}
    <p className="nh-note nh-fit-more" style={{ top: fit.top }} aria-hidden={hidden > 0 ? undefined : true}>{moreText(hidden, t)}</p>
  </div>;
}
