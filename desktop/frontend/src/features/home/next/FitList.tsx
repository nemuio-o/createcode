import { useLayoutEffect, useRef, useState, type ReactNode } from "react";

type Translate = (english: string, japanese: string) => string;

export type FitItem = { key: string; node: ReactNode; className?: string };

const MORE_GAP = 4;

const MORE_FALLBACK = 16;

export function rowsThatFit(bottoms: readonly number[], height: number, total: number, moreHeight: number): number {
  const count = (limit: number) => { let fit = 0; while (fit < bottoms.length && bottoms[fit] <= limit) fit++; return fit; };
  const all = count(height);
  return all >= total ? all : count(height - moreHeight);
}

export function moreText(hidden: number, t: Translate): string {
  return hidden > 0 ? t(`${hidden} more`, `ほか ${hidden} 件`) : "";
}

export default function FitList({ items, total = items.length, className, end, t }: { items: readonly FitItem[]; total?: number; className?: string; /** Rests on the foot of the card while every row fits. */ end?: boolean; t: Translate }) {
  const box = useRef<HTMLDivElement>(null);
  const [fit, setFit] = useState({ shown: items.length, top: 0 });
  useLayoutEffect(() => {
    const element = box.current;
    if (!element) return;
    const measure = () => {
      const top = (element.querySelector(":scope > ul") ?? element).getBoundingClientRect().top;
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

    const list = element.querySelector<HTMLElement>(":scope > ul");
    if (list) observer.observe(list);
    return () => observer.disconnect();
  }, [items.length, total]);
  const shown = Math.min(fit.shown, items.length);
  const hidden = total - shown;
  return <div className="nh-fit" data-end={(end && hidden <= 0) || undefined} ref={box}>
    <ul className={className ? `nh-rows ${className}` : "nh-rows"}>
      {items.map((item, index) => <li key={item.key} className={item.className} data-cut={index >= shown || undefined}>{item.node}</li>)}
    </ul>

    <p className="nh-note nh-fit-more" style={{ top: fit.top }} aria-hidden={hidden > 0 ? undefined : true}>{moreText(hidden, t)}</p>
  </div>;
}

