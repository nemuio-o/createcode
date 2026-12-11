import { useCallback, useEffect, useState } from "react";
import { X } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import {
  behaviourChanges,
  cleanList,
  handoverDraftView,
  handoverEntries,
  handoverFilesIssue,
  listAdd,
  listRemove,
  listUpdate,
  type HandoverEntry,
} from "./behaviourModel";
import { useBehaviourSettings } from "./useBehaviourSettings";

type HandoverSettingsProps = { cwd: string; sessionId: string };

/**
 * Handover documents: the file list saved to /api/v1/settings, the current
 * contents through GET/PUT /api/v1/handover, and a draft generated from the
 * active session through GET /api/v1/sessions/{id}/handover. A draft is only
 * loaded into the editor for review; it is never written without pressing Save.
 */
export function HandoverSettings({ cwd, sessionId }: HandoverSettingsProps) {
  const { t } = useI18n();
  const settings = useBehaviourSettings(cwd);
  const [rows, setRows] = useState<string[]>([]);
  const [initialised, setInitialised] = useState(false);
  const [entries, setEntries] = useState<HandoverEntry[]>([]);
  const [entriesLoading, setEntriesLoading] = useState(false);
  const [entriesError, setEntriesError] = useState("");
  const [selected, setSelected] = useState("");
  const [draft, setDraft] = useState("");
  const [draftTouched, setDraftTouched] = useState(false);
  const [drafting, setDrafting] = useState(false);
  const [draftError, setDraftError] = useState("");
  const [savingContent, setSavingContent] = useState(false);
  const [contentStatus, setContentStatus] = useState("");
  const [contentError, setContentError] = useState("");
  const [reload, setReload] = useState(0);

  useEffect(() => {
    if (!settings.snapshot || initialised) return;
    setRows(cleanList(settings.snapshot.value.handoverFiles));
    setInitialised(true);
  }, [settings.snapshot, initialised]);

  const loadEntries = useCallback(async () => {
    if (!cwd) { setEntries([]); return; }
    setEntriesLoading(true);
    setEntriesError("");
    try {
      const result = handoverEntries(await json<unknown>(`/handover?cwd=${encodeURIComponent(cwd)}`));
      setEntries(result);
      setSelected((current) => (result.some((entry) => entry.path === current) ? current : result[0]?.path || ""));
    } catch (reason) {
      setEntriesError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setEntriesLoading(false);
    }
  }, [cwd]);

  useEffect(() => { void loadEntries(); }, [loadEntries, reload]);

  const activeEntry = entries.find((entry) => entry.path === selected);

  useEffect(() => {
    setDraft(activeEntry?.text || "");
    setDraftTouched(false);
    setContentError("");
    setDraftError("");
  }, [activeEntry?.path, activeEntry?.text]);

  const listIssue = handoverFilesIssue(rows);
  const listPayload = settings.snapshot ? behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, handoverFiles: rows }) : {};
  const listDirty = settings.snapshot ? listPayload.handoverFiles !== undefined : false;

  async function saveList() {
    if (settings.saving || listIssue || !settings.snapshot) return;
    const saved = await settings.save(behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, handoverFiles: rows }));
    if (saved) setReload((value) => value + 1);
  }

  async function saveContent() {
    if (savingContent || !selected || !cwd) return;
    setSavingContent(true);
    setContentStatus("");
    setContentError("");
    try {
      await json<unknown>(`/handover?cwd=${encodeURIComponent(cwd)}`, "PUT", { path: selected, content: draft });
      setContentStatus(t("Saved the handover file.", "引き継ぎ文書を保存しました。"));
      setDraftTouched(false);
      setReload((value) => value + 1);
    } catch (reason) {
      setContentError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setSavingContent(false);
    }
  }

  async function loadDraft() {
    if (drafting || !sessionId) return;
    setDrafting(true);
    setDraftError("");
    setContentStatus("");
    try {
      const value = handoverDraftView(await json<unknown>(`/sessions/${encodeURIComponent(sessionId)}/handover`));
      if (!value.markdown) {
        setDraftError(t("This session has no messages to draft from yet.", "このセッションにはまだ下書きの元になるメッセージがありません。"));
        return;
      }
      setDraft(value.markdown);
      setDraftTouched(true);
      setContentStatus(t("Draft loaded below. Review it before saving; nothing was written.", "下書きを読み込みました。保存前に確認してください。まだ何も書き込んでいません。"));
    } catch (reason) {
      setDraftError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setDrafting(false);
    }
  }

  const listStatus = (() => {
    if (settings.saveError === "conflict") return t("Settings changed elsewhere. The latest values were loaded; review them before saving again.", "設定が別の場所で変更されています。最新の値を読み込みました。確認してから保存してください。");
    if (settings.saveError) return settings.saveError;
    if (settings.notice === "saved") return t("Handover file list saved.", "引き継ぎ文書の一覧を保存しました。");
    return "";
  })();

  return (
    <section className="settings-phase4" aria-label={t("Handover documents", "引き継ぎ文書")}>
      <h3>{t("Handover documents", "引き継ぎ文書")}</h3>
      <p className="phase4-note">
        {t(
          "Files that carry the state of this workspace between sessions and other AI tools. They are read at the start of a session, like AGENTS.md. Paths are relative to the workspace.",
          "セッションや他のAIツールとの間で、この作業場所の状態を引き継ぐファイルです。AGENTS.md と同様にセッション開始時に読み込まれます。パスは作業場所からの相対パスです。",
        )}
      </p>

      {settings.loading && <p className="phase4-status" role="status">{t("Loading handover settings…", "引き継ぎ文書の設定を読み込み中…")}</p>}
      {settings.loadError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load handover settings.", "引き継ぎ文書の設定を読み込めませんでした。")} {settings.loadError}</p>
          <button type="button" className="secondary" onClick={settings.reload}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}

      {!settings.loading && !settings.loadError && (
        <>
          <h4>{t("Files read at session start", "セッション開始時に読むファイル")}</h4>
          <div className="phase4-rows">
            {rows.map((value, index) => (
              <div className="phase4-row" key={index}>
                <input
                  type="text"
                  spellCheck={false}
                  autoComplete="off"
                  aria-label={t(`Handover file ${index + 1}`, `引き継ぎ文書 ${index + 1}`)}
                  placeholder="HANDOFF.md"
                  value={value}
                  disabled={!settings.canEdit || settings.saving}
                  aria-invalid={handoverFilesIssue([value]) ? true : undefined}
                  onChange={(event) => setRows((current) => listUpdate(current, index, event.target.value))}
                />
                <button
                  type="button"
                  className="phase4-remove"
                  aria-label={t(`Remove handover file ${index + 1}`, `引き継ぎ文書 ${index + 1} を削除`)}
                  disabled={!settings.canEdit || settings.saving}
                  onClick={() => setRows((current) => listRemove(current, index))}
                >
                  <X size={14} aria-hidden="true" />
                </button>
              </div>
            ))}
          </div>
          {listIssue && listIssue.issue === "not-relative" && (
            <p className="field-error" role="alert">{t("Handover paths must be relative to the workspace.", "引き継ぎ文書のパスは作業場所からの相対パスにしてください。")}</p>
          )}
          {listIssue && listIssue.issue === "escape" && (
            <p className="field-error" role="alert">{t("Handover paths must not contain '..'.", "引き継ぎ文書のパスに「..」は使えません。")}</p>
          )}
          {listIssue && listIssue.issue === "empty" && (
            <p className="field-error" role="alert">{t("Remove or fill the empty handover row.", "空の行を削除するか、パスを入力してください。")}</p>
          )}
          <div className="phase4-actions">
            <button type="button" className="phase4-add" disabled={!settings.canEdit || settings.saving} onClick={() => setRows((current) => listAdd(current))}>
              {t("Add file", "ファイルを追加")}
            </button>
            <button type="button" className="primary" disabled={settings.saving || !settings.canEdit || !!listIssue || !listDirty} onClick={() => void saveList()}>
              {settings.saving ? t("Saving…", "保存中…") : t("Save file list", "一覧を保存")}
            </button>
            <button type="button" disabled={!listDirty || settings.saving} onClick={() => setRows(cleanList(settings.snapshot?.value.handoverFiles || []))}>
              {t("Discard changes", "変更を取り消す")}
            </button>
          </div>
          {listStatus && <p className="phase4-status" role={settings.saveError ? "alert" : "status"}>{listStatus}</p>}

          <h4>{t("Current contents", "現在の内容")}</h4>
          {!cwd && <p className="phase4-status">{t("Open a conversation or project to view its handover files.", "引き継ぎ文書を表示するには会話かプロジェクトを開いてください。")}</p>}
          {cwd && entriesLoading && <p className="phase4-status" role="status">{t("Loading handover files…", "引き継ぎ文書を読み込み中…")}</p>}
          {cwd && entriesError && (
            <div role="alert" className="field-error">
              <p>{t("Could not load handover files.", "引き継ぎ文書を読み込めませんでした。")} {entriesError}</p>
              <button type="button" className="secondary" onClick={() => setReload((value) => value + 1)}>{t("Retry loading", "再読み込み")}</button>
            </div>
          )}
          {cwd && !entriesLoading && !entriesError && entries.length === 0 && (
            <p className="phase4-status">{t("No handover files are configured for this workspace.", "この作業場所に設定された引き継ぎ文書はありません。")}</p>
          )}
          {cwd && entries.length > 0 && (
            <>
              <div className="phase4-entry-tabs" role="tablist" aria-label={t("Handover files", "引き継ぎ文書")}>
                {entries.map((entry) => (
                  <button
                    key={entry.path}
                    type="button"
                    role="tab"
                    aria-selected={entry.path === selected}
                    className={entry.path === selected ? "is-active" : ""}
                    onClick={() => setSelected(entry.path)}
                  >
                    {entry.path}{entry.exists ? "" : ` (${t("new", "新規")})`}
                  </button>
                ))}
              </div>
              {activeEntry && (
                <>
                  {activeEntry.limited && (
                    <p className="phase4-status">{t("Only the beginning of this file is shown. Editing and saving replaces the whole file.", "このファイルの先頭のみ表示しています。編集して保存するとファイル全体が置き換わります。")}</p>
                  )}
                  <label>
                    {t("File content", "ファイルの内容")}
                    <textarea
                      className="phase4-textarea"
                      spellCheck={false}
                      value={draft}
                      disabled={savingContent}
                      onChange={(event) => { setDraft(event.target.value); setDraftTouched(true); setContentStatus(""); setContentError(""); }}
                    />
                  </label>
                  <div className="phase4-actions">
                    <button type="button" className="primary" disabled={savingContent || !draftTouched} onClick={() => void saveContent()}>
                      {savingContent ? t("Saving…", "保存中…") : t("Save file content", "内容を保存")}
                    </button>
                    <button type="button" disabled={!draftTouched || savingContent} onClick={() => { setDraft(activeEntry.text); setDraftTouched(false); setContentStatus(""); }}>
                      {t("Discard changes", "変更を取り消す")}
                    </button>
                    <button type="button" disabled={drafting || !sessionId} onClick={() => void loadDraft()}>
                      {drafting ? t("Drafting…", "下書きを作成中…") : t("Draft from current session", "現在のセッションから下書き")}
                    </button>
                  </div>
                  {contentStatus && <p className="phase4-status" role="status">{contentStatus}</p>}
                  {contentError && <p className="field-error" role="alert">{contentError}</p>}
                  {draftError && <p className="field-error" role="alert">{draftError}</p>}
                </>
              )}
            </>
          )}
        </>
      )}
    </section>
  );
}
