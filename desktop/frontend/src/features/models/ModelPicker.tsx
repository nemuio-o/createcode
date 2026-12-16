import { useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { Search, X } from "lucide-react";
import { useI18n } from "../../i18n";
import { contextLabel, plainModelID } from "../settings/modelSettings";

export type ModelChoice = {
  id: string;
  name: string;
  group: string;
  free: boolean;
  vision: boolean;
  /** False when the provider does not say; images are then tried, not refused. */
  visionKnown?: boolean;
  provider?: string;
  providerName?: string;
  contextWindow?: number;
};

/** Makers within one provider, or the providers themselves once there are several. */
export function modelGroupOf(models: ModelChoice[]): (model: ModelChoice) => string {
  const several = new Set(models.map((model) => model.provider).filter(Boolean)).size > 1;
  return (model) => (several && model.providerName) || model.group;
}

type Props = {
  open: boolean;
  title?: string;
  models: ModelChoice[];
  current: string;
  onSelect: (model: ModelChoice) => void;
  onClose: () => void;
};

export function ModelPicker({ open, title, models, current, onSelect, onClose }: Props) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  const groupOf = useMemo(() => modelGroupOf(models), [models]);
  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const filtered = needle
      ? models.filter((model) =>
          [model.name, model.id, model.group, model.providerName || ""].some((value) => value.toLowerCase().includes(needle)))
      : models;
    return [...filtered].sort((a, b) =>
      groupOf(a).localeCompare(groupOf(b)) || a.name.localeCompare(b.name));
  }, [models, query, groupOf]);

  const groups = useMemo(() => {
    const result: Array<{ name: string; models: ModelChoice[] }> = [];
    for (const model of visible) {
      const last = result[result.length - 1];
      if (last && last.name === groupOf(model)) last.models.push(model);
      else result.push({ name: groupOf(model), models: [model] });
    }
    return result;
  }, [visible, groupOf]);

  useEffect(() => {
    if (!open) return;
    setQuery("");
    const index = visible.findIndex((model) => model.id === current);
    setActive(index >= 0 ? index : 0);
    const timer = window.setTimeout(() => inputRef.current?.focus(), 0);
    return () => window.clearTimeout(timer);

    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, current]);

  const activeModel = visible[active];
  useEffect(() => {
    if (!open || !activeModel) return;
    const nodes = listRef.current?.querySelectorAll<HTMLElement>("[data-model-id]") || [];
    for (const node of nodes) {
      if (node.dataset.modelId === activeModel.id) {
        node.scrollIntoView?.({ block: "nearest" });
        break;
      }
    }
  }, [activeModel, open]);

  if (!open) return null;

  const choose = (model: ModelChoice) => {
    onSelect(model);
  };

  const onKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape") {
      event.preventDefault();
      onClose();
      return;
    }
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setActive((value) => Math.min(value + 1, visible.length - 1));
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      setActive((value) => Math.max(value - 1, 0));
      return;
    }
    if (event.key === "Enter" && activeModel) {
      event.preventDefault();
      choose(activeModel);
    }
  };

  return (
    <div className="model-picker-backdrop" onMouseDown={onClose}>
      <div
        className="model-picker"
        role="dialog"
        aria-modal="true"
        aria-label={title || t("Switch model", "モデルを切り替え")}
        onMouseDown={(event) => event.stopPropagation()}
        onKeyDown={onKeyDown}
      >
        <div className="model-picker-head">
          <strong>{title || t("Switch model", "モデルを切り替え")}</strong>
          <button type="button" aria-label={t("Close", "閉じる")} onClick={onClose}><X size={15} /></button>
        </div>
        <label className="model-picker-search">
          <Search size={14} aria-hidden="true" />
          <input
            ref={inputRef}
            aria-label={t("Search models", "モデルを検索")}
            placeholder={t("Search by name, id or provider…", "名前・ID・プロバイダーで検索…")}
            value={query}
            onChange={(event) => { setQuery(event.currentTarget.value); setActive(0); }}
          />
        </label>
        <div className="model-picker-list" role="listbox" ref={listRef}>
          {groups.map((group) => (
            <div className="model-picker-group" key={group.name}>
              <div className="model-picker-group-title">{group.name || t("other", "その他")}</div>
              {group.models.map((model) => {
                const index = visible.indexOf(model);
                const isActive = index === active;
                return (
                  <button
                    type="button"
                    key={model.id}
                    role="option"
                    aria-selected={isActive}
                    data-model-id={model.id}
                    className={`model-picker-item${isActive ? " is-active" : ""}${model.id === current ? " is-current" : ""}`}
                    onMouseEnter={() => setActive(index)}
                    onClick={() => choose(model)}
                  >
                    <span className="model-picker-mark">{model.id === current ? "●" : ""}</span>
                    <span className="model-picker-name">{model.name}</span>
                    <span className="model-picker-detail">{plainModelID(model.id)}</span>
                    <span className="model-picker-tags">
                      {contextLabel(model.contextWindow) ? <span className="model-picker-tag">{contextLabel(model.contextWindow)}</span> : null}
                      {model.vision ? <span className="model-picker-tag">{t("vision", "画像")}</span> : null}
                      {model.free ? <span className="model-picker-tag">{t("free", "無料")}</span> : null}
                    </span>
                  </button>
                );
              })}
            </div>
          ))}
          {visible.length === 0 ? <p className="model-picker-empty">{t("No models match this search.", "一致するモデルがありません。")}</p> : null}
        </div>
        <div className="model-picker-foot">
          <span>{t("↑/↓ move · Enter switch · Esc close", "↑/↓ 移動 · Enter 決定 · Esc 閉じる")}</span>
          <span>{visible.length} {t("models", "モデル")}</span>
        </div>
      </div>
    </div>
  );
}

