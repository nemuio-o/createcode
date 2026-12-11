import { useEffect, useId, useMemo, useRef, useState } from "react";
import { FileText, Folder, FolderPlus, Search } from "lucide-react";
import { useI18n } from "../../i18n";
import SessionStatusIcon from "../home/SessionStatusIcon";
import type { SessionStatusResult } from "../home/sessionStatus";
import { rankItems, switchItems, waitingFirst } from "./quickSwitcher";
import type { SwitchProject, SwitchSession } from "./quickSwitcher";
// Loaded at runtime so the Node test runner (which imports App as a module)
// never parses CSS; Vite still bundles and injects the stylesheet.
if (typeof document !== "undefined") void import("./app.css").catch(() => {});

/**
 * Ctrl+K quick switcher: one fuzzy list of sessions and projects. Arrow keys
 * move, Enter opens, Escape closes and returns focus to whatever opened it.
 * Follows the ARIA combobox + listbox pattern (aria-activedescendant on the
 * input, options in a listbox).
 *
 * Rendered as a native modal <dialog>: showModal() traps focus inside it and
 * makes the rest of the page inert, so Tab can never reach controls behind it.
 */
export default function QuickSwitcher({
  sessions,
  projects,
  currentId,
  onOpenSession,
  onOpenProject,
  onAddProject,
  statusOf,
  onClose,
}: {
  sessions: SwitchSession[];
  projects: SwitchProject[];
  /** The session on screen, marked so the reader sees where they are. */
  currentId?: string;
  onOpenSession: (id: string, cwd: string) => void;
  onOpenProject: (path: string) => void;
  /** Adds "Add project…" at the end of the list, so a new folder is one Ctrl+K away. */
  onAddProject?: () => void;
  /**
   * The session's state (waiting for a decision, running, failed...), so the
   * list shows the same mark as the tabs and the sidebar (DESIGN 1-3).
   */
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
  const all = useMemo(() => switchItems(sessions, projects), [sessions, projects]);
  const addLabel = t("Add project…", "プロジェクトを追加…");
  const options = useMemo(() => {
    // With no query, sessions waiting for a decision come first: that is where the reader most likely wants to go.
    const found = rankItems(all, query);
    const ranked: Array<ReturnType<typeof rankItems>[number] | { kind: "add"; id: string; title: string; detail: string; label: string }> = !query.trim() && statusOf
      ? waitingFirst(found, (item) => statusOf(item.id)?.status === "approval")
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
          aria-label={t("Search sessions and projects", "セッションとプロジェクトを検索")}
          placeholder={t("Search sessions and projects", "セッションとプロジェクトを検索")}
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
        aria-label={t("Sessions and projects", "セッションとプロジェクト")}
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
                  <SessionStatusIcon status={state.status} approvalCount={state.approvalCount} />
                ) : item.kind === "session" ? (
                  <FileText size={14} aria-hidden="true" />
                ) : item.kind === "add" ? (
                  <FolderPlus size={14} aria-hidden="true" />
                ) : (
                  <Folder size={14} aria-hidden="true" />
                )}
              </span>
              <span className="app-switcher-title">
                {item.title || t("Untitled session", "無題のセッション")}
                {item.kind === "session" && item.id === currentId && (
                  <span className="app-switcher-current">{t("Open", "表示中")}</span>
                )}
              </span>
              <span className={`app-switcher-detail${item.kind === "project" ? " is-path" : ""}`} title={item.detail || undefined}>
                <bdi dir="ltr">{item.label}</bdi>
              </span>
              <span className="app-switcher-kind">
                {item.kind === "session" ? t("Session", "セッション") : item.kind === "add" ? t("Action", "操作") : t("Project", "プロジェクト")}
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
