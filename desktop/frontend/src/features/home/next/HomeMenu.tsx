import { useEffect, useId, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { Ellipsis } from "lucide-react";

type Translate = (english: string, japanese: string) => string;
export type HomeMenuItem = { id: string; label: string; onSelect: () => void; disabled?: boolean };

/**
 * The Home's "…" menu (edit, add a widget, refresh). It sits in the top right corner of
 * the Home, inside the page margin, so the Home spends no row on it.
 */
export function HomeMenu({ items, t }: { items: HomeMenuItem[]; t: Translate }) {
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement | null>(null);
  const menu = useRef<HTMLDivElement | null>(null);
  const menuId = useId();
  useEffect(() => {
    if (!open) return;
    menu.current?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
    const dismiss = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!trigger.current?.contains(target) && !menu.current?.contains(target)) setOpen(false);
    };
    document.addEventListener("pointerdown", dismiss);
    return () => document.removeEventListener("pointerdown", dismiss);
  }, [open]);
  const close = () => { setOpen(false); trigger.current?.focus(); };
  const buttons = () => [...(menu.current?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [])];
  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    const list = buttons();
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    if (event.key === "ArrowDown") { event.preventDefault(); list[(at + 1) % list.length]?.focus(); }
    else if (event.key === "ArrowUp") { event.preventDefault(); list[(at - 1 + list.length) % list.length]?.focus(); }
    else if (event.key === "Home") { event.preventDefault(); list[0]?.focus(); }
    else if (event.key === "End") { event.preventDefault(); list.at(-1)?.focus(); }
    else if (event.key === "Escape") { event.preventDefault(); close(); }
    else if (event.key === "Tab") setOpen(false);
  };
  return <div className="nh-menu">
    <button ref={trigger} type="button" className="icon nh-menu-trigger" aria-label={t("Home options", "Home のメニュー")} title={t("Home options", "Home のメニュー")}
      aria-haspopup="menu" aria-expanded={open} aria-controls={open ? menuId : undefined} onClick={() => setOpen((value) => !value)}>
      <Ellipsis size={17} aria-hidden="true" />
    </button>
    {open && <div ref={menu} id={menuId} className="nh-menu-list" role="menu" tabIndex={-1} aria-label={t("Home options", "Home のメニュー")} onKeyDown={onKeyDown}>
      {items.map((item) => <button key={item.id} type="button" role="menuitem" disabled={item.disabled} onClick={() => { close(); item.onSelect(); }}>{item.label}</button>)}
    </div>}
  </div>;
}
