import { useEffect, useRef, useState } from "react";
import { useI18n } from "../../i18n";
import { contextLabel } from "./modelSettings";
import type { ModelEntry, ProviderCheck } from "./modelSettings";

export type ModelGroup = { id: string; name: string; models: ModelEntry[]; blocked: boolean };

/** One searchable list of what the connected providers offer; a click makes it the default. */
export function DefaultModelPicker({ groups, currentGroup, currentModel, checks, busy, onLoad, onPick, onClose }: {
  groups: ModelGroup[];
  currentGroup: string;
  currentModel: string;
  checks: Record<string, ProviderCheck>;
  busy: boolean;
  onLoad: (id: string) => void;
  onPick: (group: string, model: ModelEntry) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  useEffect(() => { searchRef.current?.focus(); }, []);
  const wanted = query.trim().toLocaleLowerCase();
  const shown = groups.map((group) => ({ ...group, models: group.models.filter((model) => !wanted || `${model.name} ${model.id} ${model.group} ${group.name}`.toLocaleLowerCase().includes(wanted)) }));
  const count = shown.reduce((sum, group) => sum + group.models.length, 0);
  return <div className="pv-picker" id="default-model-picker">
    <input ref={searchRef} type="search" aria-label={t("Find a model", "モデルを検索")} placeholder={t("Find a model", "モデルを検索")} value={query} onChange={(event) => setQuery(event.currentTarget.value)} />
    <div className="pv-models">
      {shown.map((group) => {
        const check = checks[group.id];
        return <section key={group.id} aria-label={group.name}>
          <div className="pv-models-head">
            <h5>{group.name}</h5>
            {check?.state === "ok"
              ? <small>{t(`Listed at ${check.at}`, `${check.at} 時点の一覧`)}</small>
              : <button type="button" className="text-button" disabled={busy || check?.state === "checking"} onClick={() => onLoad(group.id)}>{check?.state === "checking" ? t("Loading…", "読み込み中…") : t("Load the current list", "最新の一覧を取得")}</button>}
          </div>
          {(check?.state === "failed" || check?.state === "rejected") && <p className="pv-result" role="alert">{check.message}</p>}
          <ul>{group.models.map((model) => {
            const current = group.id === currentGroup && model.id === currentModel;
            return <li key={model.id}><button type="button" aria-current={current || undefined} disabled={busy || group.blocked} onClick={() => (current ? onClose() : onPick(group.id, model))}>
              <span className="pv-model-name">{model.name}{model.name !== model.id && <small>{model.id}</small>}</span>
              <span className="pv-model-facts">{[contextLabel(model.contextWindow), model.free && t("Free tier", "無料枠"), model.vision && t("Reads images", "画像対応"), current && t("Default", "既定")].filter(Boolean).join(" · ")}</span>
            </button></li>;
          })}</ul>
        </section>;
      })}
      {!groups.length && <p className="pv-note">{t("Connect a provider below to choose from its models.", "下でプロバイダーをつなぐと、そのモデルを選べます。")}</p>}
      {!!groups.length && !count && <p className="pv-note" role="status">{t("No model matches. Load the current list, or enter the model ID under Endpoint and limits.", "一致するモデルがありません。最新の一覧を取得するか、「接続先と上限」でモデルIDを入力してください。")}</p>}
    </div>
  </div>;
}
