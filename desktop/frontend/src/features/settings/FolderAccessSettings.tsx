import { useEffect, useState } from "react";
import { FolderOpen, X } from "lucide-react";
import { request, query } from "../../api";
import { useI18n } from "../../i18n";

export type FolderLists = { user: string[]; project: string[] };
export type FolderAccessApi = {
  load(cwd: string): Promise<FolderLists>;
  save(directories: string[]): Promise<FolderLists>;
};

function listsFrom(payload: unknown): FolderLists {
  const value = (payload || {}) as Partial<FolderLists>;
  const textOnly = (list: unknown) =>
    Array.isArray(list) ? list.filter((entry): entry is string => typeof entry === "string") : [];
  return { user: textOnly(value.user), project: textOnly(value.project) };
}

const defaultApi: FolderAccessApi = {
  async load(cwd) {
    const suffix = cwd.trim() ? query({ cwd: cwd.trim() }) : "";
    const result = await request(`/settings/external-directories${suffix}`);
    return listsFrom(result.body ? JSON.parse(result.body) : {});
  },
  async save(directories) {
    const result = await request("/settings/external-directories", "PUT", { directories });
    return listsFrom(result.body ? JSON.parse(result.body) : {});
  },
};

function sameList(left: string[], right: string[]) {
  return left.length === right.length && left.every((value, index) => value === right[index]);
}

function isHomeFolder(folderPath: string) {
  const value = folderPath.trim().replace(/[\\/]+$/, "");
  return /^[a-z]:\\users\\[^\\/]+$/i.test(value) || /^\/(?:home|users)\/[^\\/]+$/i.test(value);
}

function errorStatus(reason: unknown) {
  return reason && typeof reason === "object" && typeof (reason as { status?: unknown }).status === "number"
    ? (reason as { status: number }).status
    : 0;
}

function errorMessage(reason: unknown) {
  if (reason && typeof reason === "object" && typeof (reason as { message?: unknown }).message === "string") {
    return (reason as { message: string }).message;
  }
  return reason instanceof Error ? reason.message : String(reason);
}

/**
 * Folders outside the session's working folder that the agent's tools may use.
 * The user list is saved through PUT /api/v1/settings/external-directories; the
 * project list comes from .createcode/config and is read-only here.
 */
export function FolderAccessSettings({ cwd, api = defaultApi }: { cwd: string; api?: FolderAccessApi }) {
  const { t } = useI18n();
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [saved, setSaved] = useState<string[]>([]);
  const [folders, setFolders] = useState<string[]>([]);
  const [projectFolders, setProjectFolders] = useState<string[]>([]);
  const [draft, setDraft] = useState("");
  const [addNotice, setAddNotice] = useState("");
  const [listError, setListError] = useState("");
  const [saving, setSaving] = useState(false);
  const [saveNotice, setSaveNotice] = useState("");
  const [reloadKey, setReloadKey] = useState(0);

  const canBrowse = typeof window.wails?.Dialogs?.OpenFile === "function";
  const dirty = !sameList(folders, saved);

  useEffect(() => {
    let alive = true;
    setLoading(true);
    setLoadError("");
    setListError("");
    setSaveNotice("");
    api
      .load(cwd)
      .then((lists) => {
        if (!alive) return;
        const user = listsFrom(lists).user;
        setSaved(user);
        setFolders(user);
        setProjectFolders(listsFrom(lists).project);
      })
      .catch((reason: unknown) => {
        if (alive) setLoadError(errorMessage(reason));
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => { alive = false; };
  }, [api, cwd, reloadKey]);

  function addFolder() {
    const value = draft.trim();
    if (!value) return;
    if (folders.includes(value)) {
      setAddNotice(t("Already in the list.", "すでに一覧にあります。"));
      return;
    }
    setAddNotice("");
    setFolders((current) => [...current, value]);
    setDraft("");
  }

  async function chooseFolder() {
    const openFile = window.wails?.Dialogs?.OpenFile;
    if (!openFile) return;
    try {
      const result = await openFile({
        Title: t("Choose a folder", "フォルダを選択"),
        ButtonText: t("Choose folder", "フォルダを選択"),
        Directory: draft.trim() || undefined,
        AllowsMultipleSelection: false,
        CanChooseDirectories: true,
        CanChooseFiles: false,
      });
      const selected = (Array.isArray(result) ? result[0] : result)?.trim() || "";
      if (selected) setDraft(selected);
    } catch (reason) {
      setListError(t(
        `The folder picker could not open: ${errorMessage(reason)}`,
        `フォルダ選択を開けませんでした：${errorMessage(reason)}`,
      ));
    }
  }

  async function save() {
    if (saving || !dirty) return;
    setSaving(true);
    setListError("");
    setSaveNotice("");
    try {
      const lists = listsFrom(await api.save(folders));
      setSaved(lists.user);
      setFolders(lists.user);
      setProjectFolders(lists.project);
      setSaveNotice(t("Saved. New Runs can use these folders.", "保存しました。新しいRunはこれらのフォルダを使用できます。"));
    } catch (reason) {
      const status = errorStatus(reason);
      if (status === 403) setListError(t("Only the server owner can change folder access.", "サーバーの所有者だけがフォルダのアクセスを変更できます。"));
      else if (status === 422) setListError(errorMessage(reason));
      else setListError(t(`Could not save: ${errorMessage(reason)}`, `保存できませんでした：${errorMessage(reason)}`));
    } finally {
      setSaving(false);
    }
  }

  function discard() {
    setFolders(saved);
    setDraft("");
    setAddNotice("");
    setListError("");
    setSaveNotice("");
  }

  const count = folders.length;
  const countText = t(
    `${count} extra folder${count === 1 ? "" : "s"} will be allowed for new Runs.`,
    `新しいRunでは追加で${count}件のフォルダが許可されます。`,
  );

  return (
    <section className="settings-folder-access" aria-label={t("Folder access", "フォルダのアクセス")}>
      <p className="folder-access-intro">
        {t(
          "The agent can always use the session's working folder. Add other folders here when a task needs them, such as a shared library. Applies to Runs started after you save.",
          "エージェントはセッションの作業フォルダを常に使用できます。共有ライブラリなど、タスクで必要な他のフォルダをここに追加します。保存後に開始するRunから適用されます。",
        )}
      </p>

      {loading && (
        <p className="folder-access-loading" role="status">
          <span className="folder-access-skeleton" aria-hidden="true" />
          {t("Loading folder access…", "フォルダのアクセスを読み込み中…")}
        </p>
      )}

      {!loading && !!loadError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load folder access.", "フォルダのアクセスを読み込めませんでした。")} {loadError}</p>
          <button type="button" className="secondary" onClick={() => setReloadKey((value) => value + 1)}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}

      {!loading && !loadError && (
        <>
          <h4>{t("Allowed folders", "許可するフォルダ")}</h4>
          {folders.length === 0 ? (
            <p className="folder-access-status">{t("No extra folders. The agent stays inside the working folder.", "追加のフォルダはありません。エージェントは作業フォルダ内にとどまります。")}</p>
          ) : (
            <ul className="folder-access-list">
              {folders.map((folder) => (
                <li key={folder}>
                  <code className="folder-access-path">{folder}</code>
                  <button
                    type="button"
                    className="folder-access-remove"
                    aria-label={t(`Remove ${folder}`, `${folder} を削除`)}
                    disabled={saving}
                    onClick={() => setFolders((current) => current.filter((value) => value !== folder))}
                  >
                    <X size={14} aria-hidden="true" />
                  </button>
                  {isHomeFolder(folder) && (
                    <p className="folder-access-warning" role="note">
                      {t("This gives the agent access to your whole home folder.", "エージェントにホームフォルダ全体へのアクセスを許可します。")}
                    </p>
                  )}
                </li>
              ))}
            </ul>
          )}

          <div className="folder-access-add">
            <label className="folder-access-field">{t("Folder path", "フォルダのパス")}
              <input
                type="text"
                spellCheck={false}
                autoComplete="off"
                value={draft}
                placeholder={"C:\\path\\to\\folder"}
                onChange={(event) => { setDraft(event.target.value); setAddNotice(""); }}
                onKeyDown={(event) => { if (event.key === "Enter") { event.preventDefault(); addFolder(); } }}
              />
            </label>
            {canBrowse && (
              <button type="button" className="secondary" onClick={() => void chooseFolder()} disabled={saving}>
                <FolderOpen size={15} aria-hidden="true" />{t("Browse…", "参照…")}
              </button>
            )}
            <button type="button" onClick={addFolder} disabled={saving || !draft.trim()}>{t("Add", "追加")}</button>
          </div>
          {addNotice && <p className="folder-access-status" role="status">{addNotice}</p>}

          {listError && <p className="field-error" role="alert">{listError}</p>}

          {(dirty || count > 0) && <p className="folder-access-count">{countText}</p>}

          {dirty && (
            <div className="folder-access-unsaved">
              <p role="status">{t("Unsaved changes", "未保存の変更")}</p>
              <div className="folder-access-actions">
                <button type="button" className="primary" onClick={() => void save()} disabled={saving}>
                  {saving ? t("Saving…", "保存中…") : t("Save", "保存")}
                </button>
                <button type="button" onClick={discard} disabled={saving}>{t("Discard", "変更を取り消す")}</button>
              </div>
            </div>
          )}
          {saveNotice && <p className="folder-access-status is-ok" role="status">{saveNotice}</p>}

          {projectFolders.length > 0 && (
            <>
              <h4>{t("From this project's config", "このプロジェクトの設定から")}</h4>
              <ul className="folder-access-list folder-access-readonly">
                {projectFolders.map((folder) => (
                  <li key={folder}><code className="folder-access-path">{folder}</code></li>
                ))}
              </ul>
              <p className="folder-access-status">{t("Edit .createcode/config in the project to change these.", "変更するにはプロジェクトの .createcode/config を編集してください。")}</p>
            </>
          )}
        </>
      )}
    </section>
  );
}
