import { useState } from "react";
import type { ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { useI18n } from "../../i18n";

/** On/off that takes effect at once. While the change runs it shows where it was put, then the real state. */
export function Switch({ label, checked, disabled, onChange }: { label: string; checked: boolean; disabled?: boolean; onChange: (checked: boolean) => void | Promise<void> }) {
  const [moved, setMoved] = useState<boolean>();
  return <input type="checkbox" role="switch" aria-label={label} checked={moved ?? checked} disabled={disabled} onChange={(event) => {
    const next = event.target.checked;
    const work = onChange(next);
    if (!work) return;
    setMoved(next);
    void work.finally(() => setMoved(undefined));
  }} />;
}

export function Initial({ name }: { name: string }) {
  return <span className="ext-initial" aria-hidden="true">{[...name][0]?.toUpperCase()}</span>;
}

/** One connected thing: a name that opens its details, and its switch. */
export function ExtensionRow({ id, name, detail, tone, open, onOpen, action, children }: {
  id: string; name: string; detail: string; tone?: "warn" | "error"; open: boolean; onOpen: () => void; action?: ReactNode; children: ReactNode;
}) {
  return <li className="pv-row" data-extension={name}>
    <div className="pv-head">
      <button type="button" className="pv-toggle" aria-expanded={open} aria-controls={open ? id : undefined} onClick={onOpen}>
        <ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />
        <Initial name={name} />
        <span className="pv-text"><span className="pv-name">{name}<small className="ext-detail" data-tone={tone}>{detail}</small></span></span>
      </button>
      {action}
    </div>
    {open && <div className="pv-body ext-body" id={id}>{children}</div>}
  </li>;
}

export function Warnings({ items, label }: { items: string[]; label: string }) {
  const { t } = useI18n();
  if (!items.length) return null;
  return <details className="ext-fold settings-disclosure">
    <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{t(`${label} (${items.length})`, `${label}（${items.length}件）`)}</summary>
    <ul>{items.map((item, index) => <li key={`${index}-${item}`}>{item}</li>)}</ul>
  </details>;
}
