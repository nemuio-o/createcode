import { useId, useRef, useState } from "react";
import { Ellipsis } from "lucide-react";
import { MenuList, type MenuItem } from "../../app/MenuList";

type Translate = (english: string, japanese: string) => string;
export type HomeMenuItem = MenuItem;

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
