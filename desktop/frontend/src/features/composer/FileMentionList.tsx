import { useEffect, useRef } from "react";
import { FileText, RefreshCw } from "lucide-react";
import { useI18n } from "../../i18n";
import { fileDisplayName } from "./fileMentions";

/** The "@" file list drawn just above the composer. */
export function FileMentionList({
  id,
  label,
  files,
  activeIndex,
  optionID,
  loading,
  failure,
  query,
  onHover,
  onChoose,
}: {
  id: string;
  label: string;
  files: string[];
  activeIndex: number;
  optionID: (index: number) => string;
  loading: boolean;
  failure: string;
  query: string;
  onHover: (index: number) => void;
  onChoose: (path: string) => void;
}) {
  const { t } = useI18n();
  const list = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const active = list.current?.querySelector<HTMLElement>('[aria-selected="true"]');
    active?.scrollIntoView?.({ block: "nearest" });
  }, [activeIndex, files]);

  const empty = loading
    ? null
    : failure
      ? failure
      : query
        ? t(`No file matches “${query}”.`, `「${query}」に一致するファイルがありません。`)
        : t("No files in this workspace.", "この作業フォルダにファイルがありません。");

  return (
    <div className="composer-mention">
      <div className="composer-mention-head">
        <span>{label}</span>
        <span className="composer-mention-keys">
          {t("↑↓ to move · Enter or Tab to insert · Esc to close", "↑↓で移動 · EnterまたはTabで挿入 · Escで閉じる")}
        </span>
      </div>
      {loading && (
        <div className="composer-mention-note" role="status">
          <RefreshCw size={12} className="spinning" aria-hidden="true" /> {t("Loading files…", "ファイルを読み込み中…")}
        </div>
      )}
      {!loading && !files.length && <div className="composer-mention-note" role="status">{empty}</div>}
      <div className="composer-mention-list" role="listbox" id={id} aria-label={label} ref={list}>
        {files.map((path, index) => (
          <div
            key={path}
            id={optionID(index)}
            role="option"
            aria-selected={index === activeIndex}
            className="composer-mention-option"
            onMouseDown={(event) => event.preventDefault()}
            onMouseMove={() => index !== activeIndex && onHover(index)}
            onClick={() => onChoose(path)}
          >
            <FileText size={13} aria-hidden="true" />
            <span className="composer-mention-name">{fileDisplayName(path)}</span>
            <span className="composer-mention-path" title={path}>{path}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
