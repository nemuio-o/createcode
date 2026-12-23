import { useEffect, type RefObject } from "react";

/** Marks the sides of a strip that hide something (data-more="start end") and lets the mouse wheel move it sideways. */
export function useOverflowStrip(strip: RefObject<HTMLElement | null>, count: number) {
  useEffect(() => {
    const node = strip.current;
    if (!node) return;
    const mark = () => {
      const start = node.scrollLeft > 1;
      const end = node.scrollLeft + node.clientWidth < node.scrollWidth - 1;
      const sides = [start && "start", end && "end"].filter(Boolean).join(" ");
      if (sides) node.dataset.more = sides; else delete node.dataset.more;
    };
    const wheel = (event: WheelEvent) => {
      if (event.ctrlKey || event.shiftKey || Math.abs(event.deltaX) > Math.abs(event.deltaY) || node.scrollWidth <= node.clientWidth) return;
      event.preventDefault();
      node.scrollLeft += event.deltaMode === 1 ? event.deltaY * 16 : event.deltaY;
    };
    mark();
    node.addEventListener("scroll", mark, { passive: true });
    node.addEventListener("wheel", wheel, { passive: false });
    const observer = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(mark);
    observer?.observe(node);
    for (const item of node.children) observer?.observe(item);
    return () => {
      node.removeEventListener("scroll", mark);
      node.removeEventListener("wheel", wheel);
      observer?.disconnect();
    };
  }, [strip, count]);
}
