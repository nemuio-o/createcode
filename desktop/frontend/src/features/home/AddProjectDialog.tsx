import { useEffect, useRef, useState } from "react";
import { useI18n } from "../../i18n";
import { useBackdropPress } from "../app/useBackdropPress";
import { request, query } from "../../api";
import { ArrowUp, Folder, FolderOpen, House, Search, X } from "lucide-react";

type ServerDirectoryEntry = { path: string; name: string; directory: boolean };

export default function AddProjectDialog({ onClose, onAdd }: {
  onClose: () => void;
  onAdd: (path: string, name: string) => Promise<void>;
}) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const [path, setPath] = useState("");
  const [name, setName] = useState("");
  const [nameCustomized, setNameCustomized] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [browseOpen, setBrowseOpen] = useState(false);
  const [browsePath, setBrowsePath] = useState("");
  const [browseJump, setBrowseJump] = useState("");
  const [browseEntries, setBrowseEntries] = useState<ServerDirectoryEntry[]>([]);
  const [browseNextCursor, setBrowseNextCursor] = useState("");
  const [browseFilter, setBrowseFilter] = useState("");
  const [browseLoading, setBrowseLoading] = useState(false);
  const [browseError, setBrowseError] = useState("");
  const canBrowseFolders = typeof window.wails?.Dialogs?.OpenFile === "function";

  function folderName(folderPath: string) {
    return folderPath.split(/[\\/]/).filter(Boolean).at(-1) || "";
  }

  function parentServerPath(folderPath: string) {
    const value = folderPath.trim();
    if (!value || /^([a-z]:[\\/]?|\\\\[^\\]+\\[^\\]+\\?)$/i.test(value) || value === "/") return value;
    const separator = value.includes("\\") ? "\\" : "/";
    const trimmed = value.replace(/[\\/]+$/, "");
    const slash = Math.max(trimmed.lastIndexOf("/"), trimmed.lastIndexOf("\\"));
    if (slash < 0) return value;
    if (/^[a-z]:/i.test(trimmed) && slash <= 2) return trimmed.slice(0, 3);
    if (slash === 0) return separator;
    return trimmed.slice(0, slash);
  }

  function childServerPath(parent: string, child: string) {
    const separator = parent.includes("\\") || /^[a-z]:/i.test(parent) ? "\\" : "/";
    const trimmed = parent.replace(/[\\/]+$/, "");
    if (!trimmed && parent.startsWith("/")) return `/${child}`;
    if (/^[a-z]:$/i.test(trimmed)) return `${trimmed}\\${child}`;
    return `${trimmed}${separator}${child}`;
  }

  async function loadServerFolder(folderPath?: string, cursor?: string, append = false, goHome = false) {
    setBrowseLoading(true);
    setBrowseError("");
    try {
      const params = query({
        ...(goHome ? { home: "1" } : folderPath?.trim() ? { cwd: folderPath.trim() } : { home: "1" }),
        ...(cursor ? { cursor } : {}),
        limit: "500",
      });
      const response = await request(`/fs/tree${params}`);
      const payload = JSON.parse(response.body || "{}") as { rootPath?: string; items?: ServerDirectoryEntry[]; nextCursor?: string };
      if (!payload.rootPath || !Array.isArray(payload.items)) throw new Error("The server did not return a folder listing.");
      const directories = payload.items.filter((entry) => entry.directory);
      setBrowsePath(payload.rootPath);
      setBrowseJump(payload.rootPath);
      setBrowseEntries((current) => append ? [...current, ...directories] : directories);
      setBrowseNextCursor(payload.nextCursor || "");
      if (!append) setBrowseFilter("");
    } catch (reason) {
      setBrowseError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBrowseLoading(false);
    }
  }

  async function openServerFolderBrowser() {
    setBrowseOpen(true);
    await loadServerFolder(path.trim() || undefined, undefined, false, !path.trim());
  }

  async function chooseFolder() {
    const openFile = window.wails?.Dialogs?.OpenFile;
    if (!openFile) {
      setError("");
      setNotice(t("Folder browsing is available in the CreateCode desktop app. In a browser, enter the full path on the connected server.", "フォルダ選択はCreateCodeデスクトップアプリで利用できます。ブラウザーでは接続先サーバー上のフルパスを入力してください。"));
      return;
    }
    setError("");
    setNotice("");
    try {
      const result = await openFile({
        Title: t("Choose a project folder", "プロジェクトフォルダを選択"),
        ButtonText: t("Choose folder", "フォルダを選択"),
        Directory: path.trim() || undefined,
        AllowsMultipleSelection: false,
        CanChooseDirectories: true,
        CanChooseFiles: false,
      });
      const selectedPath = (Array.isArray(result) ? result[0] : result)?.trim() || "";
      if (!selectedPath) return;
      setPath(selectedPath);
      if (!nameCustomized) setName(folderName(selectedPath));
    } catch (reason) {
      setError(t(`The folder picker could not open: ${reason instanceof Error ? reason.message : String(reason)}`, `フォルダ選択を開けませんでした：${reason instanceof Error ? reason.message : String(reason)}`));
    }
  }

  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    node.showModal();
    return () => { if (node.open) node.close(); };
  }, []);

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy || !path.trim()) return;
    setBusy(true);
    setError("");
    try {
      await onAdd(path.trim(), name.trim());
      onClose();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  const filteredBrowseEntries = browseEntries.filter((entry) => entry.name.toLocaleLowerCase().includes(browseFilter.trim().toLocaleLowerCase()));

  useBackdropPress(dialog, () => { if (!busy) onClose(); });

  return <dialog ref={dialog} className="dialog add-project-dialog" aria-label={t("Add project", "プロジェクトを追加")} onCancel={(event) => { event.preventDefault(); if (!busy) onClose(); }}>
    <div className="dialog-header">
      <h2>{t("Add project", "プロジェクトを追加")}</h2>
      <button type="button" className="icon" aria-label={t("Close dialog", "ダイアログを閉じる")} disabled={busy} onClick={onClose}><X size={18} /></button>
    </div>
    <form className="dialog-body" onSubmit={(event) => void submit(event)}>
      <p className="dialog-description">{t("Enter an existing folder path on the connected CreateCode server. Registering it does not move or edit files.", "接続先のCreateCodeサーバーにある既存フォルダのパスを入力してください。登録だけではファイルを移動・変更しません。")}</p>
      {!canBrowseFolders && <p className="dialog-description" role="status">{t("Browse folders on the connected CreateCode server. This is not a folder picker for this device.", "接続先CreateCodeサーバー上のフォルダを参照します。この端末のフォルダ選択ではありません。")}</p>}
      <label>{t("Folder path on connected server", "接続先サーバーのフォルダパス")}<div className="project-path-row"><input autoFocus required value={path} onChange={(event) => { const nextPath = event.target.value; setPath(nextPath); if (!nameCustomized) setName(folderName(nextPath)); setError(""); setNotice(""); }} placeholder={"C:\\path\\to\\project"} /><button type="button" className="secondary" onClick={() => canBrowseFolders ? void chooseFolder() : void openServerFolderBrowser()} disabled={busy}><FolderOpen size={15} />{canBrowseFolders ? t("Browse…", "参照…") : t("Browse server…", "サーバーを参照…")}</button></div></label>
      {browseOpen && <section className="server-folder-browser" aria-label={t("Server folder browser", "サーバーのフォルダ一覧")}>
        <div className="server-folder-browser-heading"><strong>{t("Connected server", "接続先サーバー")}</strong><span>{t("Choose a folder to use as this project.", "このプロジェクトに使うフォルダを選択してください。")}</span></div>
        <div className="server-folder-browser-location">
          <button type="button" className="secondary" aria-label={t("Go up one folder", "親フォルダへ移動")} disabled={browseLoading || !browsePath || parentServerPath(browsePath) === browsePath} onClick={() => void loadServerFolder(parentServerPath(browsePath))}><ArrowUp size={15} /></button>
          <button type="button" className="secondary" aria-label={t("Go to connected server home", "接続先サーバーのホームへ移動")} title={t("Go to connected server home", "接続先サーバーのホームへ移動")} disabled={browseLoading} onClick={() => void loadServerFolder(undefined, undefined, false, true)}><House size={15} /></button>
          <input aria-label={t("Server folder path", "サーバーのフォルダパス")} value={browseJump} onChange={(event) => setBrowseJump(event.target.value)} onKeyDown={(event) => { if (event.key === "Enter") { event.preventDefault(); void loadServerFolder(browseJump); } }} />
          <button type="button" className="secondary" disabled={browseLoading || !browseJump.trim()} onClick={() => void loadServerFolder(browseJump)}>{t("Go", "移動")}</button>
        </div>
        <div className="server-folder-browser-current" title={browsePath}>{browsePath || t("Loading server location…", "サーバーの場所を読み込み中…")}</div>
        <label className="server-folder-browser-filter"><Search size={15} /><input aria-label={t("Filter folders", "フォルダを絞り込む")} value={browseFilter} onChange={(event) => setBrowseFilter(event.target.value)} placeholder={t("Filter this folder", "この場所のフォルダを絞り込む")} /></label>
        <div className="server-folder-browser-list" role="listbox" aria-label={t("Folders on server", "サーバー上のフォルダ")} aria-busy={browseLoading}>
          {browseLoading && <p role="status">{t("Loading folders…", "フォルダを読み込み中…")}</p>}
          {filteredBrowseEntries.map((entry) => <button type="button" role="option" aria-selected="false" disabled={browseLoading} key={entry.path} onClick={() => void loadServerFolder(childServerPath(browsePath, entry.name))}><Folder size={15} /><span>{entry.name}</span></button>)}
          {!browseLoading && !browseError && filteredBrowseEntries.length === 0 && <p>{t("No folders found here.", "この場所にフォルダはありません。")}</p>}
        </div>
        {browseNextCursor && <button type="button" className="secondary server-folder-browser-more" disabled={browseLoading} onClick={() => void loadServerFolder(browsePath, browseNextCursor, true)}>{t("Load more folders", "フォルダをさらに表示")}</button>}
        {browseError && <p className="field-error" role="alert">{browseError}</p>}
        <div className="server-folder-browser-actions"><button type="button" className="secondary" disabled={browseLoading || !browsePath} onClick={() => setBrowseOpen(false)}>{t("Close", "閉じる")}</button><button type="button" className="primary" disabled={browseLoading || !browsePath} onClick={() => { setPath(browsePath); if (!nameCustomized) setName(folderName(browsePath)); setError(""); setNotice(""); setBrowseOpen(false); }}>{t("Use this folder", "このフォルダを選択")}</button></div>
      </section>}
      <details className="project-name-details">
        <summary><span>{t("Project name", "プロジェクト名")}</span><strong>{name || t("Suggested from folder name", "フォルダ名から設定")}</strong><small>{t("optional · change", "任意・変更")}</small></summary>
        <label>{t("Custom project name", "プロジェクト名を変更")}<input value={name} onChange={(event) => { setNameCustomized(true); setName(event.target.value); }} /></label>
      </details>
      {error && <p className="field-error" role="alert">{error}</p>}
      {notice && <p className="dialog-description" role="status">{notice}</p>}
      <div className="dialog-actions">
        <button type="button" className="secondary" disabled={busy} onClick={onClose}>{t("Cancel", "キャンセル")}</button>
        <button type="submit" className="primary" disabled={busy || !path.trim()}>{busy ? t("Checking folder…", "フォルダを確認中…") : t("Add project", "プロジェクトを追加")}</button>
      </div>
    </form>
  </dialog>;
}
