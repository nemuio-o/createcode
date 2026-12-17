import { useEffect, useRef, useState } from "react";
import { useI18n } from "../../i18n";
import type { CustomSearchInput } from "./behaviourModel";

export const NEW_SEARCH_SERVICE: CustomSearchInput = {
  name: "", url: "", format: "json", method: "GET", queryParam: "q", keyIn: "header", keyName: "Authorization",
  resultsPath: "results", titleField: "title", urlField: "url", snippetField: "snippet",
};

const COMPATIBLE = [["searxng", "SearXNG"], ["brave", "Brave Search"], ["tavily", "Tavily"], ["exa", "Exa"], ["serper", "Serper"]] as const;

function origin(url: string) {
  try { return new URL(url.trim()).origin; } catch { return ""; }
}

/** Any search service with an API: one that answers like a known service, or any JSON API described by its field names. */
export function SearchServiceForm({ initial, editing = false, hasKey = false, busy, onSave, onCancel }: {
  initial: CustomSearchInput;
  editing?: boolean;
  hasKey?: boolean;
  busy: boolean;
  /** Resolves to an error to show, or "" when it was saved. */
  onSave: (input: CustomSearchInput) => Promise<string>;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [value, setValue] = useState(initial);
  const [key, setKey] = useState("");
  const [error, setError] = useState("");
  const nameRef = useRef<HTMLInputElement>(null);
  useEffect(() => { nameRef.current?.focus(); }, []);
  const set = (part: Partial<CustomSearchInput>) => setValue((all) => ({ ...all, ...part }));
  const ready = !!value.name.trim() && !!value.url.trim();
  const moved = editing && hasKey && origin(value.url) !== origin(initial.url);
  const json = value.format === "json";

  const text = (label: string, field: "queryParam" | "keyName" | "resultsPath" | "titleField" | "urlField" | "snippetField") =>
    <label className="pv-field">{label}
      <input autoComplete="off" spellCheck={false} maxLength={64} value={value[field]} disabled={busy} onChange={(event) => set({ [field]: event.currentTarget.value })} />
    </label>;

  return <form className="pv-form" onSubmit={(event) => {
    event.preventDefault();
    if (busy || !ready) return;
    setError("");
    const trimmed = Object.fromEntries(Object.entries(value).map(([field, item]) => [field, typeof item === "string" ? item.trim() : item])) as CustomSearchInput;
    void onSave({ ...trimmed, ...(!editing && key.trim() ? { apiKey: key.trim() } : {}) }).then((problem) => { if (problem) setError(problem); });
  }}>
    <label className="pv-field">{t("Name", "名前")}
      <input ref={nameRef} aria-label={t("Service name", "サービスの名前")} maxLength={60} autoComplete="off" value={value.name} disabled={busy} onChange={(event) => set({ name: event.currentTarget.value })} />
    </label>
    <label className="pv-field">{t("API URL", "APIのURL")}
      <input type="url" aria-label={t("Service API URL", "サービスのAPIのURL")} autoComplete="off" spellCheck={false} placeholder="https://api.example.com/search" value={value.url} disabled={busy} onChange={(event) => set({ url: event.currentTarget.value })} />
    </label>
    <label className="pv-field">{t("API format", "APIの形式")}
      <select aria-label={t("API format", "APIの形式")} value={value.format} disabled={busy} onChange={(event) => set({ format: event.currentTarget.value as CustomSearchInput["format"] })}>
        <option value="json">{t("Other (JSON)", "その他（JSON）")}</option>
        {COMPATIBLE.map(([id, name]) => <option key={id} value={id}>{t(`${name}-compatible`, `${name} 互換`)}</option>)}
      </select>
    </label>
    {json && <fieldset className="search-fields">
      <legend>{t("Request and answer", "送り方と結果の読み方")}</legend>
      <p className="pv-note">{t("Use the names in the service's API documentation. Dots reach inside, as in data.items.", "サービスのAPI資料にある名前を入れます。data.items のように、点で中の項目を指せます。")}</p>
      <label className="pv-field">{t("Method", "送信方法")}
        <select aria-label={t("Method", "送信方法")} value={value.method} disabled={busy} onChange={(event) => set({ method: event.currentTarget.value as CustomSearchInput["method"] })}>
          <option value="GET">GET</option>
          <option value="POST">{t("POST (JSON)", "POST（JSON）")}</option>
        </select>
      </label>
      {text(t("Search term parameter", "検索語のパラメーター名"), "queryParam")}
      <label className="pv-field">{t("API key goes in", "APIキーの入れ場所")}
        <select aria-label={t("API key goes in", "APIキーの入れ場所")} value={value.keyIn} disabled={busy} onChange={(event) => set({ keyIn: event.currentTarget.value as CustomSearchInput["keyIn"] })}>
          <option value="header">{t("Header", "ヘッダー")}</option>
          <option value="query">{t("URL parameter", "URLのパラメーター")}</option>
        </select>
      </label>
      {text(value.keyIn === "header" ? t("Key header name", "キーのヘッダー名") : t("Key parameter name", "キーのパラメーター名"), "keyName")}
      {text(t("List of results", "結果の一覧がある場所"), "resultsPath")}
      {text(t("Title field", "タイトルの項目名"), "titleField")}
      {text(t("URL field", "URLの項目名"), "urlField")}
      {text(t("Text field", "本文の項目名"), "snippetField")}
    </fieldset>}
    {!editing && <label className="pv-field">{t("API key (leave empty if none is needed)", "APIキー（不要なら空のまま）")}
      <input type="password" aria-label={t("Service API key", "サービスのAPIキー")} autoComplete="new-password" spellCheck={false} value={key} disabled={busy} onChange={(event) => setKey(event.currentTarget.value)} />
    </label>}
    {moved && <p className="pv-note">{t("The saved key belongs to the old URL and will be removed.", "保存済みのキーは前のURL用なので、保存すると外れます。")}</p>}
    {!editing && <p className="pv-note">{t("The key is stored on this server only. The key and search terms are sent only to this URL.", "キーはこのサーバーにだけ保存します。キーと検索する言葉は、このURLにだけ送ります。")}</p>}
    {error && <p className="pv-result" role="alert">{error}</p>}
    <div className="pv-actions">
      <button type="submit" className="primary" disabled={busy || !ready}>{busy ? t("Saving…", "保存中…") : editing ? t("Save", "保存") : t("Save and use", "保存して使う")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t("Cancel", "キャンセル")}</button>
    </div>
  </form>;
}
