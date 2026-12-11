import { useEffect } from "react";
import type { RefObject } from "react";

/* Keyboard and pointer handling shared by the work pane's menus (the "+" panel
   menu and the caption's "more" menu): the first item takes focus, arrows,
   Home and End move between items, Escape and Tab close the menu and give focus
   back to its button, and a press outside closes it. */
export function useMenuKeys(
  open: boolean,
  close: () => void,
  button: RefObject<HTMLButtonElement | null>,
  list: RefObject<HTMLElement | null>,
) {
  useEffect(() => {
    if (!open) return;
    const items = () => [
      ...(list.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]') || []),
    ];
    items()[0]?.focus();
    const dismiss = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!button.current?.contains(target) && !list.current?.contains(target)) close();
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" || event.key === "Tab") {
        close();
        button.current?.focus();
        return;
      }
      const all = items();
      if (!all.length) return;
      const current = all.indexOf(document.activeElement as HTMLButtonElement);
      const moveTo = (index: number) => {
        event.preventDefault();
        all[(index + all.length) % all.length]?.focus();
      };
      if (event.key === "ArrowDown") moveTo(current + 1);
      else if (event.key === "ArrowUp") moveTo(current < 0 ? all.length - 1 : current - 1);
      else if (event.key === "Home") moveTo(0);
      else if (event.key === "End") moveTo(all.length - 1);
    };
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("keydown", onKeyDown);
    };
    // close is a fresh closure each render; the menu only re-binds when it opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
}
