import { useEffect, useId, useRef, useState } from "react";
import type { ReactNode } from "react";
import { ArrowLeft, BookText, ChevronRight, Ellipsis, Plug, Plus, Puzzle, Star } from "lucide-react";
import { useI18n } from "../../i18n";
import { MenuList } from "../home/next/HomeMenu";
import type { HomeMenuItem } from "../home/next/HomeMenu";

export type ExtensionKind = "connection" | "plugin" | "skill";
export type Tone = "warn" | "error";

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

/** The service's own logo, or the sign of its kind. Logos are files of the app; nothing is fetched from outside. */
export function ExtensionLogo({ kind, logo }: { kind: ExtensionKind; logo?: string }) {
  const Icon = kind === "connection" ? Plug : kind === "plugin" ? Puzzle : BookText;
  return <span className="ext-logo" data-logo={logo} aria-hidden="true">
    {logo ? <img src={`/service-logos/${logo}.svg`} alt="" /> : <Icon />}
  </span>;
}

function Stars({ count }: { count: number }) {
  const { t, language } = useI18n();
  const short = new Intl.NumberFormat(language, { notation: "compact", maximumFractionDigits: 1 }).format(count);
  const label = t(`${count.toLocaleString(language)} stars on GitHub`, `GitHub のスター${count.toLocaleString(language)}`);
  return <span className="ext-stars" role="img" aria-label={label} title={label}><Star size={13} aria-hidden="true" />{short}</span>;
}

/** One thing in a list: pressing it opens its page; the action on the right is the quick one. */
export function ExtensionItem({ id, kind, logo, name, detail, stars, tone, onOpen, action }: {
  id: string; /** GitHub stars, when known. */ stars?: number; kind: ExtensionKind; logo?: string; name: string; detail: string; tone?: Tone; onOpen: () => void; action?: ReactNode;
}) {
  return <li className="ext-item">
    <button type="button" className="ext-open" data-ext-id={id} onClick={onOpen}>
      <ExtensionLogo kind={kind} logo={logo} />
      <span className="pv-name">{name}<small className="ext-detail" data-tone={tone}>{detail}</small></span>
      {stars !== undefined && <Stars count={stars} />}
    </button>
    {action}
  </li>;
}

export function AddButton({ name, busy, disabled, onAdd }: { name: string; busy?: boolean; disabled?: boolean; onAdd: () => void }) {
  const { t } = useI18n();
  const label = busy ? t(`Adding ${name}`, `${name} を追加中`) : t(`Add ${name}`, `${name} を追加`);
  return <button type="button" className="icon ext-action" aria-label={label} title={label} aria-busy={busy || undefined} disabled={disabled} onClick={onAdd}><Plus size={17} aria-hidden="true" /></button>;
}

export function MoreMenu({ name, items }: { name: string; items: HomeMenuItem[] }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement | null>(null);
  const id = useId();
  const label = t(`Actions for ${name}`, `${name} の操作`);
  return <div className="ext-more">
    <button ref={trigger} type="button" className="icon ext-action" aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen((value) => !value)}><Ellipsis size={17} aria-hidden="true" /></button>
    {open && <MenuList id={id} items={items} label={label} trigger={trigger} onClose={(returnFocus) => { setOpen(false); if (returnFocus) trigger.current?.focus(); }} />}
  </div>;
}

/** The page of one thing, in place of the list. */
export function ExtensionPage({ title, kind, logo, meta, tone, action, onBack, children }: {
  title: string; kind?: ExtensionKind; logo?: string; meta?: string; tone?: Tone; action?: ReactNode; onBack: () => void; children: ReactNode;
}) {
  const { t } = useI18n();
  const back = useRef<HTMLButtonElement>(null);
  const page = useRef<HTMLElement>(null);
  // A form on the page may already have taken the focus for its first field.
  useEffect(() => { if (!page.current?.contains(document.activeElement)) back.current?.focus(); }, []);
  return <article ref={page} className="ext-page" aria-label={title}>
    <button ref={back} type="button" className="text-button ext-back" onClick={onBack}><ArrowLeft size={14} aria-hidden="true" />{t("Back to the list", "一覧に戻る")}</button>
    <header className="ext-page-head">
      {kind && <ExtensionLogo kind={kind} logo={logo} />}
      <div className="pv-name"><h4>{title}</h4>{meta && <small className="ext-detail" data-tone={tone}>{meta}</small>}</div>
      {action}
    </header>
    {children}
  </article>;
}

/** Requests to start from. Pressing one puts it into a new thread, not yet sent. */
export function Examples({ items, onTry }: { items: string[]; onTry?: (text: string) => void }) {
  const { t } = useI18n();
  const id = useId();
  if (!items.length) return null;
  return <section aria-labelledby={id}>
    <h5 id={id}>{t("Ask for example", "頼み方の例")}</h5>
    <ul className="ext-examples">{items.map((text) => <li key={text}>
      {onTry ? <button type="button" title={t("Write this in a new thread", "新しいスレッドに書き込む")} onClick={() => onTry(text)}>{text}<ChevronRight size={14} aria-hidden="true" /></button> : <p>{text}</p>}
    </li>)}</ul>
  </section>;
}

export function Fold({ title, children }: { title: string; children: ReactNode }) {
  return <details className="ext-fold settings-disclosure">
    <summary><ChevronRight className="settings-fold-chevron" size={14} aria-hidden="true" />{title}</summary>
    {children}
  </details>;
}

export function Warnings({ items, label }: { items: string[]; label: string }) {
  const { t } = useI18n();
  if (!items.length) return null;
  return <Fold title={t(`${label} (${items.length})`, `${label}（${items.length}件）`)}>
    <ul>{items.map((item, index) => <li key={`${index}-${item}`}>{item}</li>)}</ul>
  </Fold>;
}

/** Asks once more before something is deleted. Cancel has the focus. */
export function ConfirmRemove({ name, text, busy, onRemove, onCancel }: { name: string; text: string; busy: boolean; onRemove: () => void; onCancel: () => void }) {
  const { t } = useI18n();
  const cancel = useRef<HTMLButtonElement>(null);
  useEffect(() => { cancel.current?.focus(); }, []);
  return <div className="pv-confirm" role="group" aria-label={t(`Remove ${name}`, `${name} を削除`)}>
    <p>{text}</p>
    <div className="pv-actions">
      <button type="button" className="danger" disabled={busy} onClick={onRemove}>{t("Remove", "削除する")}</button>
      <button ref={cancel} type="button" className="secondary" disabled={busy} onClick={onCancel}>{t("Cancel", "キャンセル")}</button>
    </div>
  </div>;
}
