import { useCallback, useEffect, useState } from "react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { memoryLines, memorySuggestions, memoryText, type MemorySuggestion } from "./behaviourModel";

type MemorySettingsProps = { cwd: string; sessionId: string };

/**
 * Project memory shows the preferences the active session asked to remember,
 * each savable with POST /api/v1/memory or dismissible for this view, and the
 * current .createcode/memory.md contents from GET /api/v1/memory. Suggestions
 * are only ever written when the person presses Add to memory.
 */
export function MemorySettings({ cwd, sessionId }: MemorySettingsProps) {
  const { t } = useI18n();
  const [suggestions, setSuggestions] = useState<MemorySuggestion[]>([]);
  const [suggestionsLoading, setSuggestionsLoading] = useState(false);
  const [suggestionsError, setSuggestionsError] = useState("");
  const [dismissed, setDismissed] = useState<Record<string, boolean>>({});
  const [savingText, setSavingText] = useState("");
  const [saveError, setSaveError] = useState("");
  const [saveNotice, setSaveNotice] = useState("");
  const [memory, setMemory] = useState("");
  const [memoryLoading, setMemoryLoading] = useState(false);
  const [memoryError, setMemoryError] = useState("");
  const [refresh, setRefresh] = useState(0);

  const loadSuggestions = useCallback(async () => {
    if (!sessionId) { setSuggestions([]); return; }
    setSuggestionsLoading(true);
    setSuggestionsError("");
    try {
      setSuggestions(memorySuggestions(await json<unknown>(`/sessions/${encodeURIComponent(sessionId)}/memory-suggestions`)));
    } catch (reason) {
      setSuggestionsError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setSuggestionsLoading(false);
    }
  }, [sessionId]);

  const loadMemory = useCallback(async () => {
    if (!cwd) { setMemory(""); return; }
    setMemoryLoading(true);
    setMemoryError("");
    try {
      setMemory(memoryText(await json<unknown>(`/memory?cwd=${encodeURIComponent(cwd)}`)));
    } catch (reason) {
      setMemoryError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setMemoryLoading(false);
    }
  }, [cwd]);

  useEffect(() => { void loadSuggestions(); }, [loadSuggestions, refresh]);
  useEffect(() => { void loadMemory(); }, [loadMemory, refresh]);

  async function add(text: string) {
    if (savingText) return;
    setSavingText(text);
    setSaveError("");
    setSaveNotice("");
    try {
      await json<unknown>(`/memory?cwd=${encodeURIComponent(cwd)}`, "POST", { text });
      setDismissed((current) => ({ ...current, [text]: true }));
      setSaveNotice(t("Added to project memory.", "プロジェクトのメモリに追加しました。"));
      setRefresh((value) => value + 1);
    } catch (reason) {
      setSaveError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setSavingText("");
    }
  }

  const visible = suggestions.filter((item) => !dismissed[item.text]);
  const lines = memoryLines(memory);

  return (
    <section className="settings-phase4" aria-label={t("Memory", "メモリ")}>
      <h3>{t("Memory", "メモリ")}</h3>
      <p className="phase4-note">
        {t(
          "CreateCode keeps lasting preferences in .createcode/memory.md for this workspace. Nothing is saved until you press Add to memory.",
          "CreateCodeはこの作業場所の長く続く好みを .createcode/memory.md に保存します。「メモリに追加」を押すまで何も保存されません。",
        )}
      </p>

      <h4>{t("Suggestions from the active conversation", "現在の会話からの提案")}</h4>
      {!sessionId && <p className="phase4-status">{t("Open a conversation to see memory suggestions.", "メモリの提案を見るには会話を開いてください。")}</p>}
      {sessionId && suggestionsLoading && <p className="phase4-status" role="status">{t("Looking for suggestions…", "提案を探しています…")}</p>}
      {sessionId && suggestionsError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load memory suggestions.", "メモリの提案を読み込めませんでした。")} {suggestionsError}</p>
          <button type="button" className="secondary" onClick={() => setRefresh((value) => value + 1)}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}
      {sessionId && !suggestionsLoading && !suggestionsError && visible.length === 0 && (
        <p className="phase4-status">{t("No new suggestions from this conversation.", "この会話からの新しい提案はありません。")}</p>
      )}
      {visible.length > 0 && (
        <ul className="phase4-list">
          {visible.map((item) => (
            <li key={`${item.seq}-${item.text}`}>
              <p>{item.text}</p>
              <span className="phase4-list-actions">
                <button type="button" className="is-primary" disabled={!!savingText || !cwd} onClick={() => void add(item.text)}>
                  {savingText === item.text ? t("Adding…", "追加中…") : t("Add to memory", "メモリに追加")}
                </button>
                <button type="button" disabled={!!savingText} onClick={() => setDismissed((current) => ({ ...current, [item.text]: true }))}>
                  {t("Dismiss", "除外")}
                </button>
              </span>
            </li>
          ))}
        </ul>
      )}
      {saveNotice && <p className="phase4-status is-ok" role="status">{saveNotice}</p>}
      {saveError && <p className="field-error" role="alert">{saveError}</p>}

      <h4>{t("Current project memory", "現在のプロジェクトメモリ")}</h4>
      {!cwd && <p className="phase4-status">{t("Open a conversation or project to read its memory.", "メモリを表示するには会話かプロジェクトを開いてください。")}</p>}
      {cwd && memoryLoading && <p className="phase4-status" role="status">{t("Loading project memory…", "プロジェクトメモリを読み込み中…")}</p>}
      {cwd && memoryError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load project memory.", "プロジェクトメモリを読み込めませんでした。")} {memoryError}</p>
          <button type="button" className="secondary" onClick={() => setRefresh((value) => value + 1)}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}
      {cwd && !memoryLoading && !memoryError && lines.length === 0 && (
        <p className="phase4-status">{t("Project memory is empty.", "プロジェクトメモリは空です。")}</p>
      )}
      {cwd && !memoryLoading && !memoryError && lines.length > 0 && (
        <>
          <ol className="phase4-list">
            {lines.map((line, index) => (
              <li key={index}><p>{line}</p></li>
            ))}
          </ol>
          <p className="phase4-status">
            {t("Stored in .createcode/memory.md. Edit the file in the workspace to change these lines.", ".createcode/memory.md に保存されています。変更するには作業場所のファイルを編集してください。")}
          </p>
        </>
      )}
    </section>
  );
}
