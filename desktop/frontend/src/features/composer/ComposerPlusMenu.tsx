import { useEffect, useId, useRef, useState } from "react";
import type { KeyboardEvent as ReactKeyboardEvent, ReactNode } from "react";
import { createPortal } from "react-dom";
import { Check, Plus } from "lucide-react";
import { useI18n } from "../../i18n";

export type ComposerMenuItem = {
  id: string;
  label: string;
  hint?: string;
  title?: string;
  icon: ReactNode;
  onSelect: () => void;
  disabled?: boolean;
  checked?: boolean;
  badge?: string;
};

export type ComposerMenuGroup = ComposerMenuItem[];

type Props = {
  groups: ComposerMenuGroup[];
  disabled?: boolean;
  marked?: boolean;
  markLabel?: string;
};

export function ComposerPlusMenu({ groups, disabled = false, marked = false, markLabel = "" }: Props) {
  const { t } = useI18n();
  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const itemRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const [open, setOpen] = useState(false);
  const [placement, setPlacement] = useState<{ left: number; bottom: number; maxHeight: number } | null>(null);
  const menuId = useId();

  useEffect(() => {
    if (!open) return;
    const updatePlacement = () => {
      const rect = triggerRef.current?.getBoundingClientRect();
      if (!rect) return;
      const width = Math.min(320, window.innerWidth - 16);
      const available = Math.max(120, rect.top - 12);
      setPlacement({
        left: Math.max(8, Math.min(rect.left, window.innerWidth - width - 8)),
        bottom: Math.max(8, window.innerHeight - rect.top + 6),
        maxHeight: Math.min(available, window.innerHeight - 16),
      });
    };
    updatePlacement();
    window.addEventListener("resize", updatePlacement);
    window.addEventListener("scroll", updatePlacement, true);
    const dismiss = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!triggerRef.current?.contains(target) && !menuRef.current?.contains(target)) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      setOpen(false);
      triggerRef.current?.focus();
    };
    document.addEventListener("pointerdown", dismiss);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("resize", updatePlacement);
      window.removeEventListener("scroll", updatePlacement, true);
      document.removeEventListener("pointerdown", dismiss);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  useEffect(() => {
    if (!open || !placement) return;
    itemRefs.current.find((item) => item && !item.disabled)?.focus();
  }, [open, placement]);

  const close = () => {
    setOpen(false);
    triggerRef.current?.focus();
  };

  const choose = (item: ComposerMenuItem) => {
    close();
    item.onSelect();
  };

  const enabledItems = () => itemRefs.current.filter((item): item is HTMLButtonElement => !!item && !item.disabled);

  const move = (direction: 1 | -1) => {
    const items = enabledItems();
    if (!items.length) return;
    const current = items.indexOf(document.activeElement as HTMLButtonElement);
    const next = current < 0 ? 0 : (current + direction + items.length) % items.length;
    items[next].focus();
  };

  const onMenuKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === "ArrowDown") { event.preventDefault(); move(1); }
    else if (event.key === "ArrowUp") { event.preventDefault(); move(-1); }
    else if (event.key === "Home") { event.preventDefault(); enabledItems()[0]?.focus(); }
    else if (event.key === "End") { event.preventDefault(); enabledItems().at(-1)?.focus(); }
    else if (event.key === "Escape") { event.preventDefault(); close(); }
    else if (event.key === "Tab") { setOpen(false); }
  };

  const label = `${t("Add files and tools", "追加とツール")}${marked ? `, ${markLabel}` : ""}`;
  let itemIndex = 0;

  return (
    <div className="composer-plus">
      <button
        ref={triggerRef}
        type="button"
        className="composer-plus-trigger"
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={menuId}
        disabled={disabled}
        onClick={() => setOpen((value) => !value)}
      >
        <Plus size={16} />
        {marked && <span className="composer-plus-mark" aria-hidden="true" />}
      </button>
      {open && placement && createPortal(
        <div
          id={menuId}
          ref={menuRef}
          className="composer-plus-menu"
          role="menu"
          aria-label={t("Add files and tools", "追加とツール")}
          style={{ left: placement.left, bottom: placement.bottom, maxHeight: placement.maxHeight }}
          onKeyDown={onMenuKeyDown}
        >
          {groups.map((group, groupIndex) => (
            <div className="composer-plus-group" role="presentation" key={groupIndex}>
              {groupIndex > 0 && <div className="composer-plus-separator" role="separator" />}
              {group.map((item) => {
                const index = itemIndex++;
                return (
                  <button
                    key={item.id}
                    ref={(node) => { itemRefs.current[index] = node; }}
                    type="button"
                    className="composer-plus-item"
                    role={item.checked === undefined ? "menuitem" : "menuitemcheckbox"}
                    aria-checked={item.checked === undefined ? undefined : item.checked}
                    disabled={item.disabled}
                    title={item.title}
                    onClick={() => choose(item)}
                  >
                    <span className="composer-plus-icon" aria-hidden="true">{item.icon}</span>
                    <span className="composer-plus-text">
                      <span className="composer-plus-label">{item.label}</span>
                      {item.hint && <span className="composer-plus-hint">{item.hint}</span>}
                    </span>
                    {item.badge && <span className="composer-plus-badge">{item.badge}</span>}
                    {item.checked && <Check className="composer-plus-check" size={14} aria-hidden="true" />}
                  </button>
                );
              })}
            </div>
          ))}
        </div>,
        document.body,
      )}
    </div>
  );
}
