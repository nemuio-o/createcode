import { useEffect, useLayoutEffect, useRef, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type ReactNode, type RefObject } from "react";

export type MenuItem = {
  id: string;
  label: string;
  onSelect: () => void;
  disabled?: boolean;
  /** Why the item cannot be used now. */
  title?: string;
  icon?: ReactNode;
  /** Deletes or cannot be undone: placed last and coloured. */
  danger?: boolean;
  /** Starts a new group: a line is drawn above it. */
  separated?: boolean;
};

const EDGE = 8;
const GAP = 4;

/** The open list of a menu: focus starts on the first item, the arrow keys move, Escape and a press outside close it. */
export function MenuList({ id, items, label, heading, style, at, trigger, onClose }: {
  id?: string; items: readonly MenuItem[]; label: string; style?: CSSProperties;
  /** The name of the thing the menu acts on, shown as its first line. */
  heading?: string;
  /** Opens under this part of the window (above it when there is no room), never on top of it. */
  at?: { x: number; top: number; bottom: number };
  /** Presses on the button that opened it are left to that button. */
  trigger?: RefObject<HTMLElement | null>;
  /** `returnFocus`: the caller puts focus back where the menu was opened from. */
  onClose: (returnFocus: boolean) => void;
}) {
  const menu = useRef<HTMLDivElement | null>(null);
  const close = useRef(onClose);
  useEffect(() => { close.current = onClose; });
  useEffect(() => {
    menu.current?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
    const dismiss = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!trigger?.current?.contains(target) && !menu.current?.contains(target)) close.current(false);
    };
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [trigger]);
  const x = at?.x, top = at?.top, bottom = at?.bottom;
  useLayoutEffect(() => {
    const node = menu.current;
    if (!node || x === undefined || top === undefined || bottom === undefined) return;
    const { width, height } = node.getBoundingClientRect();
    const below = bottom + GAP;
    const y = below + height <= window.innerHeight - EDGE ? below : top - GAP - height;
    node.style.left = `${Math.max(EDGE, Math.min(x, window.innerWidth - width - EDGE))}px`;
    node.style.top = `${Math.max(EDGE, Math.min(y, window.innerHeight - height - EDGE))}px`;
  }, [x, top, bottom, items.length]);
  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const list = [...(menu.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
    const index = list.indexOf(document.activeElement as HTMLButtonElement);
    if (event.key === "ArrowDown") { event.preventDefault(); list[(index + 1) % list.length]?.focus(); }
    else if (event.key === "ArrowUp") { event.preventDefault(); list[(index - 1 + list.length) % list.length]?.focus(); }
    else if (event.key === "Home") { event.preventDefault(); list[0]?.focus(); }
    else if (event.key === "End") { event.preventDefault(); list.at(-1)?.focus(); }
    else if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); onClose(true); }
    else if (event.key === "Tab") onClose(false);
  };
  return <div ref={menu} id={id} className={`menu-list${at ? " is-placed" : ""}`} role="menu" tabIndex={-1} aria-label={label} style={style} onKeyDown={onKeyDown}
    onContextMenu={(event) => event.preventDefault()}>
    {heading && <div className="menu-list-heading" role="presentation" title={heading}>{heading}</div>}
    {items.map((item) => <button key={item.id} type="button" role="menuitem" className={itemClass(item)} disabled={item.disabled} title={item.title}
      onClick={() => { onClose(true); item.onSelect(); }}>{item.icon}{item.label}</button>)}
  </div>;
}

export function itemClass(item: MenuItem) {
  return `menu-item${item.danger ? " is-danger" : ""}${item.separated ? " is-separated" : ""}`;
}
