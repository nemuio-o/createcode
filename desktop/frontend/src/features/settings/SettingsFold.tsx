import { useState } from "react";
import type { ReactNode } from "react";
import { ChevronRight } from "lucide-react";

const storageKey = (id: string) => `createcode.settingsFold.${id}`;

function readOpen(id: string): boolean {
  try {
    return localStorage.getItem(storageKey(id)) !== "closed";
  } catch {
    return true;
  }
}

function writeOpen(id: string, open: boolean): void {
  try {
    localStorage.setItem(storageKey(id), open ? "open" : "closed");
  } catch {
    /* A blocked store only costs the remembered state. */
  }
}

/**
 * A collapsible settings section. The heading keeps h3 semantics and wraps the
 * toggle so screen readers announce the section name as the control label.
 */
export default function SettingsFold({
  id,
  title,
  headingId = `${id}-heading`,
  bodyClassName,
  labelledBy,
  children,
}: {
  id: string;
  title: ReactNode;
  /** Keeps an existing heading id so aria-labelledby references stay valid. */
  headingId?: string;
  bodyClassName?: string;
  labelledBy?: string;
  children: ReactNode;
}) {
  const [open, setOpen] = useState(() => readOpen(id));
  const panelId = `settings-fold-${id}`;
  return (
    <section className="settings-section settings-fold" aria-labelledby={labelledBy ?? headingId}>
      <h3 className="settings-fold-heading" id={headingId}>
        <button
          type="button"
          aria-expanded={open}
          aria-controls={panelId}
          onClick={() => {
            const next = !open;
            setOpen(next);
            writeOpen(id, next);
          }}
        >
          <ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />
          {title}
        </button>
      </h3>
      <div className={`settings-fold-body${bodyClassName ? ` ${bodyClassName}` : ""}`} id={panelId} hidden={!open}>
        {children}
      </div>
    </section>
  );
}
