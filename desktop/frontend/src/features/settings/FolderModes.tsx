import { useEffect, useState } from "react";
import { X } from "lucide-react";
import { items } from "../../api";
import type { Project } from "../../api";
import { useI18n } from "../../i18n";
import {
  FOLDER_MODE_VALUES,
  behaviourChanges,
  folderModeRows,
  folderModeRowsIssue,
  folderModesFrom,
  type FolderModeRow,
} from "./behaviourModel";
import { useBehaviourSettings } from "./useBehaviourSettings";

const modeLabels: Record<string, [string, string]> = {
  ask: ["Ask", "質問"],
  plan: ["Plan", "計画"],
  build: ["Build", "実装"],
  architect: ["Architect", "設計"],
};

/**
 * Default execution mode per folder, saved to /api/v1/settings folderModes.
 * A literal path is still accepted because a folder can be opened before it is
 * registered as a project. The composer's explicit mode always wins.
 */
export function FolderModes() {
  const { t } = useI18n();
  const settings = useBehaviourSettings("");
  const [rows, setRows] = useState<FolderModeRow[]>([]);
  const [initialised, setInitialised] = useState(false);
  const [projects, setProjects] = useState<Project[]>([]);
  const [projectsError, setProjectsError] = useState("");

  useEffect(() => {
    if (!settings.snapshot || initialised) return;
    setRows(folderModeRows(settings.snapshot.value.folderModes));
    setInitialised(true);
  }, [settings.snapshot, initialised]);

  useEffect(() => {
    let current = true;
    items<Project>("/projects")
      .then((value) => { if (current) { setProjects(value); setProjectsError(""); } })
      .catch((reason: unknown) => { if (current) setProjectsError(reason instanceof Error ? reason.message : String(reason)); });
    return () => { current = false; };
  }, []);

  const issue = folderModeRowsIssue(rows);
  const payload = settings.snapshot ? behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, folderModes: folderModesFrom(rows) }) : {};
  const dirty = settings.snapshot ? payload.folderModes !== undefined : false;
  const knownFolders = new Set(projects.map((project) => project.path.replace(/\\/g, "/").toLowerCase()));

  function updateRow(index: number, patch: Partial<FolderModeRow>) {
    setRows((current) => current.map((row, position) => (position === index ? { ...row, ...patch } : row)));
  }

  async function save() {
    if (settings.saving || issue || !settings.snapshot) return;
    await settings.save(behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, folderModes: folderModesFrom(rows) }));
  }

  const statusText = (() => {
    if (settings.saveError === "conflict") return t("Settings changed elsewhere. The latest values were loaded; review them before saving again.", "設定が別の場所で変更されています。最新の値を読み込みました。確認してから保存してください。");
    if (settings.saveError) return settings.saveError;
    if (settings.notice === "saved") return t("Folder modes saved.", "フォルダごとのモードを保存しました。");
    return "";
  })();

  return (
    <section className="settings-phase4" aria-label={t("Folder modes", "フォルダごとのモード")}>
      <h3>{t("Folder modes", "フォルダごとのモード")}</h3>
      <p className="phase4-note">
        {t(
          "The execution mode a new conversation starts with, chosen by the folder or project it belongs to. A mode you pick in the composer always wins for that conversation.",
          "新しい会話の開始時に使う実行モードを、その会話が属するフォルダやプロジェクトごとに決めます。入力欄で選んだモードは、その会話では常に優先されます。",
        )}
      </p>

      {settings.loading && <p className="phase4-status" role="status">{t("Loading folder modes…", "フォルダごとのモードを読み込み中…")}</p>}
      {settings.loadError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load folder modes.", "フォルダごとのモードを読み込めませんでした。")} {settings.loadError}</p>
          <button type="button" className="secondary" onClick={settings.reload}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}

      {!settings.loading && !settings.loadError && (
        <>
          {rows.length === 0 ? (
            <p className="phase4-status">{t("No folder has a default mode yet. New conversations start with the server's default mode.", "既定のモードが設定されたフォルダはありません。新しい会話はサーバーの既定モードで始まります。")}</p>
          ) : (
            <table className="phase4-table">
              <caption>{t("Folder and its default mode", "フォルダと既定モード")}</caption>
              <thead>
                <tr>
                  <th scope="col">{t("Folder", "フォルダ")}</th>
                  <th scope="col">{t("Default mode", "既定モード")}</th>
                  <th scope="col"><span className="visually-hidden">{t("Remove", "削除")}</span></th>
                </tr>
              </thead>
              <tbody>
                {rows.map((row, index) => {
                  const folderInvalid = !!issue && issue.row === index;
                  const unregistered = row.folder.trim() && !knownFolders.has(row.folder.trim().replace(/\\/g, "/").toLowerCase());
                  return (
                    <tr key={index}>
                      <td>
                        <input
                          type="text"
                          spellCheck={false}
                          autoComplete="off"
                          list="folder-modes-projects"
                          aria-label={t(`Folder ${index + 1}`, `フォルダ ${index + 1}`)}
                          placeholder={t("Folder path", "フォルダのパス")}
                          value={row.folder}
                          disabled={!settings.canEdit || settings.saving}
                          aria-invalid={folderInvalid ? true : undefined}
                          onChange={(event) => updateRow(index, { folder: event.target.value })}
                        />
                        {unregistered && <small className="phase4-status">{t("Not a registered project; the path is used as typed.", "登録済みのプロジェクトではありません。入力したパスをそのまま使います。")}</small>}
                      </td>
                      <td>
                        <select
                          aria-label={t(`Mode for folder ${index + 1}`, `フォルダ ${index + 1} のモード`)}
                          value={row.mode}
                          disabled={!settings.canEdit || settings.saving}
                          onChange={(event) => updateRow(index, { mode: event.target.value })}
                        >
                          {FOLDER_MODE_VALUES.map((mode) => (
                            <option key={mode} value={mode}>{t(modeLabels[mode][0], modeLabels[mode][1])}</option>
                          ))}
                        </select>
                      </td>
                      <td>
                        <button
                          type="button"
                          className="phase4-remove"
                          aria-label={t(`Remove folder ${index + 1}`, `フォルダ ${index + 1} を削除`)}
                          disabled={!settings.canEdit || settings.saving}
                          onClick={() => setRows((current) => current.filter((_, position) => position !== index))}
                        >
                          <X size={14} aria-hidden="true" />
                        </button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
          <datalist id="folder-modes-projects">
            {projects.map((project) => <option key={project.path} value={project.path}>{project.name}</option>)}
          </datalist>

          {issue && issue.kind === "empty-folder" && <p className="field-error" role="alert">{t("Each row needs a folder path.", "各行にフォルダのパスを入力してください。")}</p>}
          {issue && issue.kind === "duplicate-folder" && <p className="field-error" role="alert">{t("Each folder can appear only once.", "同じフォルダは1回だけ指定できます。")}</p>}

          <div className="phase4-actions">
            <button type="button" className="phase4-add" disabled={!settings.canEdit || settings.saving} onClick={() => setRows((current) => [...current, { folder: "", mode: "build" }])}>
              {t("Add folder", "フォルダを追加")}
            </button>
            <button type="button" className="primary" disabled={settings.saving || !settings.canEdit || !!issue || !dirty} onClick={() => void save()}>
              {settings.saving ? t("Saving…", "保存中…") : t("Save folder modes", "フォルダごとのモードを保存")}
            </button>
            <button type="button" disabled={!dirty || settings.saving} onClick={() => setRows(folderModeRows(settings.snapshot?.value.folderModes || {}))}>
              {t("Discard changes", "変更を取り消す")}
            </button>
          </div>
          {projectsError && <p className="phase4-status">{t("Project list unavailable; type folder paths directly.", "プロジェクト一覧を取得できません。フォルダのパスを直接入力してください。")}</p>}
          {statusText && <p className="phase4-status" role={settings.saveError ? "alert" : "status"}>{statusText}</p>}
        </>
      )}
    </section>
  );
}
