import { useEffect, useId, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type RefObject } from "react";
import { Ellipsis } from "lucide-react";

type Translate = (english: string, japanese: string) => string;
export type HomeMenuItem = { id: string; label: string; onSelect: () => void; disabled?: boolean };

/** The open list of a menu: focus starts on the first item, the arrow keys move, Escape and a press outside close it. */
export function MenuList({ id, items, label, style, trigger, onClose }: {
  id?: string; items: readonly HomeMenuItem[]; label: string; style?: CSSProperties;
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
  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const list = [...(menu.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    if (event.key === "ArrowDown") { event.preventDefault(); list[(at + 1) % list.length]?.focus(); }
    else if (event.key === "ArrowUp") { event.preventDefault(); list[(at - 1 + list.length) % list.length]?.focus(); }
    else if (event.key === "Home") { event.preventDefault(); list[0]?.focus(); }
    else if (event.key === "End") { event.preventDefault(); list.at(-1)?.focus(); }
    else if (event.key === "Escape") { event.preventDefault(); onClose(true); }
    else if (event.key === "Tab") onClose(false);
  };
  return <div ref={menu} id={id} className="nh-menu-list" role="menu" tabIndex={-1} aria-label={label} style={style} onKeyDown={onKeyDown}>
    {items.map((item) => <button key={item.id} type="button" role="menuitem" disabled={item.disabled} onClick={() => { onClose(true); item.onSelect(); }}>{item.label}</button>)}
  </div>;
}

export function HomeMenu({ items, t }: { items: HomeMenuItem[]; t: Translate }) {
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement | null>(null);
  const menuId = useId();
  return <div className="nh-menu">
    <button ref={trigger} type="button" className="icon nh-menu-trigger" aria-label={t("Home options", "Home のメニュー")} title={t("Home options", "Home のメニュー")}
      aria-haspopup="menu" aria-expanded={open} aria-controls={open ? menuId : undefined} onClick={() => setOpen((value) => !value)}>
      <Ellipsis size={17} aria-hidden="true" />
    </button>
    {open && <MenuList id={menuId} items={items} label={t("Home options", "Home のメニュー")} trigger={trigger} onClose={(returnFocus) => { setOpen(false); if (returnFocus) trigger.current?.focus(); }} />}
  </div>;
}
