import { useEffect, useImperativeHandle, useState } from "react";
import type { Ref } from "react";
import { Zap, X } from "lucide-react";
import { APIError, json, query } from "../../api";
import { useI18n } from "../../i18n";
import { PromptDialog } from "./PromptDialog";

type Trigger = { Name: string; Glob: string; Prompt: string };

export default function TriggerControl({ sessionID, cwd, disabled = false, hideTrigger = false, ref, onActiveCountChange }: { sessionID: string; cwd: string; disabled?: boolean; hideTrigger?: boolean; ref?: Ref<{ open: () => void }>; onActiveCountChange?: (count: number) => void }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [items, setItems] = useState<Trigger[]>([]);
  const [name, setName] = useState("");
  const [glob, setGlob] = useState("");
  const [prompt, setPrompt] = useState("");
  const [loading, setLoading] = useState(false);
  // Saving replaces every rule, so nothing may be saved before the current rules are known.
  const [loaded, setLoaded] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const scope = query({ sessionID, cwd });

  async function reload() {
    setLoading(true);
    setError("");
    try {
      const result = await json<{ items?: Trigger[] }>(`/triggers${scope}`);
      setItems(result.items || []);
      setLoaded(true);
    } catch (reason) {
      setLoaded(false);
      setError(`${t("The rules could not be loaded, so they cannot be changed. Reload them to try again.", "ルールを読み込めないため、変更できません。再読込してください。")} ${reason instanceof Error ? reason.message : String(reason)}`);
    } finally {
      setLoading(false);
    }
  }

  async function openManager() {
    setOpen(true);
    setNotice("");
    await reload();
  }

  useEffect(() => {
    onActiveCountChange?.(items.length);
  }, [items.length, onActiveCountChange]);

  useEffect(() => {
    if (!onActiveCountChange || !sessionID || !cwd) return;
    let active = true;
    void json<{ items?: Trigger[] }>(`/triggers${query({ sessionID, cwd })}`)
      .then((result) => {
        if (!active) return;
        onActiveCountChange((result.items || []).length);
      })
      .catch(() => {});
    return () => { active = false; };
  }, [sessionID, cwd, onActiveCountChange]);

  useImperativeHandle(ref, () => ({
    open() {
      if (disabled || !sessionID || !cwd) return;
      void openManager();
    },
  }), [disabled, sessionID, cwd]);

  async function save(next: Trigger[]) {
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const result = await json<{ items?: Trigger[] }>(`/triggers${scope}`, "PUT", { triggers: next });
      setItems(result.items || []);
      setName(""); setGlob(""); setPrompt("");
      setNotice(t("File triggers saved. Matching changes will queue a Plan task.", "ファイルトリガーを保存しました。一致する変更があると、計画モードのタスクが待ちに入ります。"));
    } catch (reason) {
      const detail = reason instanceof Error ? reason.message : String(reason);
      if (reason instanceof APIError && reason.status >= 400 && reason.status < 500) {
        setError(`${t("The rule was not saved.", "ルールは保存されませんでした。")} ${detail}`);
      } else {
        await reload();
        setError(`${t("The save result may be unknown. Reload the rules before trying again.", "保存結果が不明です。再試行前にルールを再読込してください。")} ${detail}`);
      }
    } finally {
      setSaving(false);
    }
  }

  function addRule() {
    if (!name.trim() || !glob.trim() || !prompt.trim()) {
      setError(t("Enter a name, file pattern, and prompt.", "名前、ファイルパターン、指示を入力してください。"));
      return;
    }
    if (items.some((item) => item.Name === name.trim())) {
      setError(t("A rule with this name already exists.", "同じ名前のルールが既にあります。"));
      return;
    }
    void save([...items, { Name: name.trim(), Glob: glob.trim(), Prompt: prompt.trim() }]);
  }

  return <>
    {!hideTrigger && <button type="button" className="trigger-control-trigger" aria-label={t("Manage file triggers", "ファイルトリガーを管理")} title={t("Manage file triggers", "ファイルトリガーを管理")} disabled={disabled || !sessionID || !cwd} onClick={() => void openManager()}><Zap size={15} /></button>}
    {open && <PromptDialog className="trigger-control-dialog" labelledBy="trigger-control-title" onClose={() => setOpen(false)}>
        <header><div><Zap size={17} /><h2 id="trigger-control-title">{t("File triggers", "ファイルトリガー")}</h2></div><button type="button" className="icon" aria-label={t("Close", "閉じる")} onClick={() => setOpen(false)}><X size={16} /></button></header>
        <p>{t("Rules apply to this workspace. A matching file change queues a Plan task; the watcher starts from the current file state and does not replay older changes. Keep patterns narrow: changes made by a triggered task can match again.", "この作業フォルダに適用されます。一致するファイルが変わると、計画モードのタスクが待ちに入ります。監視を始める前の変更は対象外です。始まったタスク自身の変更も一致することがあるので、対象は狭くしてください。")}</p>
        <small className="trigger-control-path" title={cwd}>{cwd}</small>
        <section className="trigger-control-list" aria-label={t("Current file triggers", "現在のファイルトリガー")}>
          {loading && <p role="status">{t("Loading…", "読み込み中…")}</p>}
          {!loading && loaded && items.length === 0 && <p>{t("No file triggers are configured.", "ファイルトリガーはありません。")}</p>}
          {items.map((item) => <article key={item.Name}><div><strong>{item.Name}</strong><code>{item.Glob}</code><span>{item.Prompt}</span></div><button type="button" className="secondary" disabled={saving || loading || !loaded} onClick={() => void save(items.filter((entry) => entry.Name !== item.Name))}>{t("Remove", "削除")}</button></article>)}
        </section>
        <fieldset disabled={saving || loading || !loaded} className="trigger-control-form">
          <legend>{t("Add a rule", "ルールを追加")}</legend>
          <label>{t("Name", "名前")}<input value={name} onChange={(event) => setName(event.target.value)} /></label>
          <label>{t("File pattern", "ファイルパターン")}<input value={glob} onChange={(event) => setGlob(event.target.value)} placeholder="src/**/*.ts" aria-describedby="trigger-pattern-help" /><small id="trigger-pattern-help">{t("Use workspace-relative paths. * matches within one folder; ** matches zero or more folders. Example: src/**/*.ts.", "作業フォルダからの相対パスを入力します。* は同じフォルダ内、** は0個以上のフォルダに一致します。例: src/**/*.ts")}</small></label>
          <label>{t("Plan prompt", "計画モードへの指示")}<textarea rows={3} value={prompt} onChange={(event) => setPrompt(event.target.value)} /></label>
          <button type="button" className="primary" disabled={saving} onClick={addRule}>{saving ? t("Saving…", "保存中…") : t("Add and save", "追加して保存")}</button>
        </fieldset>
        <div className="schedule-prompt-actions"><button type="button" className="secondary" disabled={loading || saving} onClick={() => void reload()}>{t("Reload", "再読込")}</button><button type="button" className="secondary" onClick={() => setOpen(false)}>{t("Done", "完了")}</button></div>
        {(error || notice) && <p role={error ? "alert" : "status"} className={error ? "schedule-prompt-error" : "schedule-prompt-notice"}>{error || notice}</p>}
    </PromptDialog>}
  </>;
}
