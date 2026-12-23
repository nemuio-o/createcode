import { useEffect, useId, useMemo, useRef, useState } from "react";
import { FileText, Folder, FolderPlus, Search } from "lucide-react";
import { useI18n } from "../../i18n";
import SessionStatusIcon from "../home/SessionStatusIcon";
import type { SessionStatusResult } from "../home/sessionStatus";
import { rankItems, switchItems, waitingFirst } from "./quickSwitcher";
import type { SwitchProject, SwitchSession } from "./quickSwitcher";

if (typeof document !== "undefined") void import("./app.css").catch(() => {});

export default function QuickSwitcher({
  sessions,
  projects,
  associations,
  currentId,
  onOpenSession,
  onOpenProject,
  onAddProject,
  statusOf,
  onClose,
}: {
  sessions: SwitchSession[];
  projects: SwitchProject[];

  currentId?: string;
  /** Project a thread was linked to by hand. */
  associations?: Record<string, string>;
  onOpenSession: (id: string, cwd: string) => void;
  onOpenProject: (path: string) => void;

  onAddProject?: () => void;

  statusOf?: (sessionId: string) => SessionStatusResult | null | undefined;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const id = useId();
  const listId = `${id}-list`;
  const optionId = (index: number) => `${id}-option-${index}`;
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const dialog = useRef<HTMLDialogElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const opener = useRef<HTMLElement | null>(null);
  const all = useMemo(() => switchItems(sessions, projects, associations, t), [sessions, projects, associations, t]);
  const addLabel = t("Add project…", "プロジェクトを追加…");
  const options = useMemo(() => {

    const found = rankItems(all, query);
    const ranked: Array<ReturnType<typeof rankItems>[number] | { kind: "add"; id: string; title: string; detail: string; label: string }> = !query.trim() && statusOf
      ? waitingFirst(found, (item) => statusOf(item.id)?.status === "waiting")
      : found;
    const q = query.trim().toLowerCase();
    const addMatches = !q || ["add project", "new project", "プロジェクトを追加", "追加", addLabel.toLowerCase()].some((phrase) => phrase.startsWith(q) || phrase.split(/s+/).some((word) => word.startsWith(q)));
    return onAddProject && addMatches ? [...ranked, { kind: "add" as const, id: "add-project", title: addLabel, detail: "", label: "" }] : ranked;
  }, [all, query, onAddProject, addLabel, statusOf]);

  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    node.showModal();
    input.current?.focus();
    return () => {
      if (node.open) node.close();
      if (opener.current?.isConnected) opener.current.focus();
    };
  }, []);

  useEffect(() => {
    setActive((value) => Math.min(Math.max(0, value), Math.max(0, options.length - 1)));
  }, [options.length]);

  useEffect(() => {
    list.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest" });
  }, [active, options]);

  const choose = (index: number) => {
    const item = options[index];
    if (!item) return;
    onClose();
    if (item.kind === "session") onOpenSession(item.id, item.detail);
    else if (item.kind === "add") onAddProject?.();
    else onOpenProject(item.id);
  };

  return (
    <dialog
      ref={dialog}
      className="app-switcher"
      aria-label={t("Quick switcher", "クイック切り替え")}
      onCancel={(event) => {
        event.preventDefault();
        onClose();
      }}
      onClick={(event) => {
        if (event.target !== event.currentTarget) return;
        const rect = event.currentTarget.getBoundingClientRect();
        if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) onClose();
      }}
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          event.stopPropagation();
          onClose();
        } else if (event.key === "ArrowDown" || event.key === "ArrowUp") {
          if (!options.length) return;
          event.preventDefault();
          const step = event.key === "ArrowDown" ? 1 : -1;
          setActive((index) => (index + step + options.length) % options.length);
        } else if (event.key === "Enter" && !event.nativeEvent.isComposing) {
          event.preventDefault();
          choose(active);
        }
      }}
    >
      <div className="app-switcher-search">
        <Search size={15} aria-hidden="true" />
        <input
          ref={input}
          type="text"
          role="combobox"
          aria-expanded={options.length > 0}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={options.length ? optionId(active) : undefined}
          aria-label={t("Search threads and projects", "スレッドとプロジェクトを検索")}
          placeholder={t("Search threads and projects", "スレッドとプロジェクトを検索")}
          spellCheck={false}
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
            setActive(0);
          }}
        />
        <kbd className="app-switcher-esc">Esc</kbd>
      </div>
      <div
        className="app-switcher-list"
        role="listbox"
        id={listId}
        aria-label={t("Threads and projects", "スレッドとプロジェクト")}
        ref={list}
      >
        {options.length ? (
          options.map((item, index) => {
            const state = item.kind === "session" ? statusOf?.(item.id) : null;
            return <div
              key={`${item.kind}:${item.id}`}
              id={optionId(index)}
              role="option"
              aria-selected={index === active}
              className={`app-switcher-option${index === active ? " active" : ""}`}
              onMouseMove={() => index !== active && setActive(index)}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => choose(index)}
            >
              <span className="app-switcher-mark">
                {state && state.status !== "idle" ? (
                  <SessionStatusIcon status={state.status} waiting={state.waiting} />
                ) : item.kind === "session" ? (
                  <FileText size={14} aria-hidden="true" />
                ) : item.kind === "add" ? (
                  <FolderPlus size={14} aria-hidden="true" />
                ) : (
                  <Folder size={14} aria-hidden="true" />
                )}
              </span>
              <span className="app-switcher-title" title={item.title || undefined}>{item.title || t("Untitled thread", "無題のスレッド")}</span>
              {item.kind === "session" && item.id === currentId && <span className="app-switcher-current">{t("Open", "表示中")}</span>}
              <span className={`app-switcher-detail${item.kind === "project" ? " is-path" : ""}`} title={item.detail || undefined}>
                <bdi dir="ltr">{item.label}</bdi>
              </span>
              <span className="app-switcher-kind">
                {item.kind === "session" ? t("Thread", "スレッド") : item.kind === "add" ? t("Action", "操作") : t("Project", "プロジェクト")}
              </span>
            </div>;
          })
        ) : (
          <div className="app-switcher-empty" role="status">
            {query.trim()
              ? t(`No matches for “${query}”.`, `「${query}」に一致する項目はありません。`)
              : t("Nothing to switch to yet.", "切り替えられる項目はまだありません。")}
          </div>
        )}
      </div>
    </dialog>
  );
}

