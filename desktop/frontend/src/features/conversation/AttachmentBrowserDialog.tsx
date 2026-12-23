import { useEffect, useRef, useState } from "react";
import { ArrowUp, File, Folder, Image as ImageIcon, X } from "lucide-react";
import { json, query } from "../../api";
import { useI18n } from "../../i18n";
import { useBackdropPress } from "../app/useBackdropPress";

type FileTreeEntry = { name: string; path: string; type: "file" | "dir"; size: number; mtime: string };
type FileTreeResponse = { items: FileTreeEntry[]; truncated: boolean };

function normalizeSeparators(value: string) {
  return value.replace(/\\/g, "/").replace(/\/{2,}/g, "/").replace(/\/$/, "");
}

function displayLocation(root: string, relative: string) {
  if (!relative || relative === ".") return root;
  const separator = root.includes("\\") ? "\\" : "/";
  return `${root.replace(/[\\/]+$/, "")}${separator}${relative.split("/").join(separator)}`;
}

function relativeLocation(input: string, root: string) {
  const value = normalizeSeparators(input.trim());
  const normalizedRoot = normalizeSeparators(root);
  const rootKey = normalizedRoot.toLocaleLowerCase();
  const valueKey = value.toLocaleLowerCase();
  let relative = value;
  if (/^(?:[a-z]:\/|\/)/i.test(value)) {
    if (valueKey !== rootKey && !valueKey.startsWith(`${rootKey}/`)) return null;
    relative = value === normalizedRoot ? "." : value.slice(normalizedRoot.length).replace(/^\//, "");
  }

  const parts: string[] = [];
  for (const part of relative.split("/")) {
    if (!part || part === ".") continue;
    if (part === "..") {
      if (!parts.length) return null;
      parts.pop();
    } else {
      parts.push(part);
    }
  }
  return parts.join("/") || ".";
}

function parentPath(path: string) {
  if (!path || path === ".") return ".";
  const parts = path.split("/");
  parts.pop();
  return parts.join("/") || ".";
}

function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function isImagePath(path: string) {
  return /\.(?:png|jpe?g|webp|gif)$/i.test(path);
}

export default function AttachmentBrowserDialog({ workspacePath, sessionID, selectedPaths, onAdd, onClose }: {
  workspacePath: string;
  sessionID: string;
  selectedPaths: string[];
  onAdd: (paths: string[]) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const requestVersion = useRef(0);
  const [location, setLocation] = useState(workspacePath);
  const [currentPath, setCurrentPath] = useState(".");
  const [entries, setEntries] = useState<FileTreeEntry[]>([]);
  const [selected, setSelected] = useState<Set<string>>(() => new Set(selectedPaths));
  const [loading, setLoading] = useState(false);
  const [truncated, setTruncated] = useState(false);
  const [error, setError] = useState("");

  async function navigate(path: string) {
    const version = ++requestVersion.current;
    setLoading(true);
    setError("");
    try {
      const result = await json<FileTreeResponse>(`/files/tree${query({ cwd: workspacePath, sessionID, path, depth: "1" })}`);
      if (version !== requestVersion.current) return;
      setCurrentPath(path);
      setLocation(displayLocation(workspacePath, path));
      setEntries(result.items || []);
      setTruncated(!!result.truncated);
    } catch (reason) {
      if (version !== requestVersion.current) return;
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      if (version === requestVersion.current) setLoading(false);
    }
  }

  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    node.showModal();
    void navigate(".");
    return () => {
      requestVersion.current++;
      if (node.open) node.close();
    };
  }, []);

  function goToLocation(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const relative = relativeLocation(location, workspacePath);
    if (relative === null) {
      setError(t("Choose a folder inside this thread's workspace.", "このスレッドの作業フォルダ内を指定してください。"));
      return;
    }
    void navigate(relative);
  }

  function toggleFile(path: string) {
    setSelected((current) => {
      const next = new Set(current);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  }

  useBackdropPress(dialog, onClose);

  return <dialog ref={dialog} className="dialog attachment-browser-dialog" aria-label={t("Attach workspace files", "作業フォルダから添付")} onCancel={(event) => { event.preventDefault(); onClose(); }}>
    <header className="attachment-browser-header">
      <div><h2>{t("Attach files or images", "ファイル・画像を添付")}</h2><p>{t("Images: PNG, JPEG, WebP, GIF. PDF: up to 10 MiB and 100 pages; text is added to the draft and page 1 is previewed. If no text layer is present, only page 1 is attached as an image; OCR is unavailable. Text and code: UTF-8, up to 1 MiB. Office: DOCX main-body text, XLSX raw cell values, and PPTX slide text only; up to 20 MiB. Layout, formula execution, macros, legacy formats, and embedded objects are not processed. For MP4/WebM, use Video preview to create a 2×2 contact sheet from four local frames and duration metadata; raw video is never uploaded.", "画像：PNG・JPEG・WebP・GIF。PDF：10 MiB・100ページまで。本文を下書きに追加し、1ページ目をプレビューします。文字データが無い場合は1ページ目のみ画像で添付し、OCRは未対応です。テキスト／コード：UTF-8、1 MiBまで。Office：DOCX本文、XLSXのセル値、PPTXのスライド文字のみ抽出し、20 MiBまで。レイアウト再現・数式実行・マクロ・旧形式・埋め込みオブジェクトには対応しません。MP4／WebMは「動画プレビュー」から4場面と動画時間の2×2画像を端末内で作成します。動画本体はアップロードしません。")}</p></div>
      <button type="button" className="icon" aria-label={t("Close dialog", "ダイアログを閉じる")} onClick={onClose}><X size={17} /></button>
    </header>
    <section className="attachment-browser-location">
      <label htmlFor="attachment-browser-path">{t("Workspace directory", "作業フォルダ")}</label>
      <form onSubmit={goToLocation}>
        <input id="attachment-browser-path" aria-label={t("Workspace directory", "作業フォルダ")} value={location} onChange={(event) => setLocation(event.target.value)} spellCheck={false} />
        <button type="submit" disabled={loading}>{t("Go", "移動")}</button>
        <button type="button" className="attachment-browser-up" aria-label={t("Go to parent folder", "親フォルダへ") } title={t("Go to parent folder", "親フォルダへ")} disabled={loading || currentPath === "."} onClick={() => void navigate(parentPath(currentPath))}><ArrowUp size={15} /></button>
      </form>
    </section>
    <div className="attachment-browser-list" aria-busy={loading}>
      {loading ? <p className="attachment-browser-empty" role="status">{t("Loading folder…", "フォルダを読み込み中…")}</p> : error ? <p className="field-error" role="alert">{error}</p> : entries.length === 0 ? <p className="attachment-browser-empty">{t("This folder is empty.", "このフォルダは空です。")}</p> : entries.map((entry) => entry.type === "dir" ? <button type="button" className="attachment-browser-entry is-directory" key={entry.path} title={entry.path} onClick={() => void navigate(entry.path)}><Folder size={15} /><span>{entry.name}</span><small>{t("Open folder", "フォルダを開く")}</small></button> : <label className="attachment-browser-entry is-file" key={entry.path} title={entry.path}>
        <input type="checkbox" checked={selected.has(entry.path)} onChange={() => toggleFile(entry.path)} />
        {isImagePath(entry.path) ? <ImageIcon size={15} /> : <File size={15} />}<span>{entry.name}</span><small>{isImagePath(entry.path) ? t("Image", "画像") : formatSize(entry.size)}</small>
      </label>)}
      {truncated && <p className="attachment-browser-note">{t("This folder contains more entries than can be shown. Open a subfolder to narrow the list.", "表示上限を超える項目があります。サブフォルダを開いて絞り込んでください。")}</p>}
    </div>
    <footer className="attachment-browser-footer">
      <span>{t(`${selected.size} selected`, `${selected.size} 件選択中`)}</span>
      <div><button type="button" className="secondary" onClick={onClose}>{t("Cancel", "キャンセル")}</button><button type="button" className="primary" disabled={!selected.size} onClick={() => { onAdd([...selected]); onClose(); }}>{t("Add selected", "選択を追加")}</button></div>
    </footer>
  </dialog>;
}
