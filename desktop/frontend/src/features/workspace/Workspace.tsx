import { isModKey, platformInfo, shortcutLabel } from "../app/platform";
import { useI18n } from "../../i18n";
import { middlePath } from "../home/next/gitSummary";
import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import {
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  ChevronRight,
  FileCode2,
  FileDiff,
  FilePlus2,
  Folder,
  FolderPlus,
  FolderTree,
  GitBranch,
  GitPullRequest,
  Globe,
  LayoutList,
  MoreHorizontal,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  Terminal,
  Undo2,
  Workflow,
  X,
} from "lucide-react";
import { APIError, items, json, query, request } from "../../api";
import type { Change, EventRow } from "../../api";
import { clampTopHeight, TOP_HEIGHT, type DetailsPlace } from "../details/detailsModel";
import { displayDate } from "../../state";
import {
  canAutoSave,
  canManualSave,
  classifySaveFailure,
  nextSaveFailure,
} from "./safety";
import type { SaveState } from "./safety";
import { SyntaxHighlight } from "./SyntaxHighlight";
import { mergeText } from "./merge";
import type { Conflict } from "./merge";
import { diffForPath } from "./diffUtils";
import {
  deleteRecoveryDraft,
  deleteRecoveryDraftFor,
  listRecoveryDrafts,
  saveRecoveryDraft,
} from "./draftRecovery";
import type { RecoveryDraft } from "./draftRecovery";
import DiffReview from "./DiffReview";
import CheckpointRestoreDialog from "./CheckpointRestoreDialog";
import GitPanel from "./GitPanel";
import GithubPanel from "./GithubPanel";
import WorktreesPanel from "./WorktreesPanel";
import WorkflowsPanel from "./WorkflowsPanel";
import WorkspaceLauncher from "./WorkspaceLauncher";
import SitePanel from "./SitePanel";
import { siteHost } from "./siteTabs";
import { useMenuKeys } from "./useMenuKeys";
import { canRetryWorkspaceFailure, workspaceFailureText } from "./workspaceFailure";
import type { WorkspaceFailure } from "./workspaceFailure";
import ProposalBar from "./ProposalBar";
import {
  closePanel,
  closedPanelsForMenu,
  DEFAULT_PANELS,
  NEW_PANEL,
  SITE_PREFIX,
  isValidPanel,
  movePanel,
  movePanelTo,
  normalizePanels,
  DETAILS_PANEL,
} from "./workspaceTabs";
import {
  getWorkingTreeLock,
  releaseWorkingTreeLock,
  subscribeWorkingTreeLocks,
  updateWorkingTreeLock,
  workingTreeKey,
} from "./workingTreeLock";
import type { WorkingTreeLock } from "./workingTreeLock";
const ShellPanel = lazy(() => import("./ShellPanel"));

type Entry = { path: string; name: string; directory: boolean };
type FileOperationAction = "create-file" | "create-folder" | "rename-file";
type File = {
  path: string;
  base: string;
  draft: string;
  etag: string;
  conflicts: Conflict[];
  scroll: number;
  status: string;
  saveState: SaveState;
  saving: boolean;
  missing: boolean;
};
type Layout = {
  paths: string[];
  selected: string;
  tab: string;
  panels: string[];
  scroll: number;
  fileScrolls: Record<string, number>;
  diffPath: string;
};
type Props = {
  sessionID: string;
  onWorkspaceFileEvent?: (sessionID: string, cwd: string, path: string, kind: "open" | "save") => void;
  onReply: () => void;
  connected: boolean;
  server: string;
  cwd: string;
  /** The project the folder belongs to, named as in every list. */
  projectName?: string;
  version: number;
  restore: boolean;
  visible: boolean;
  changes: Change[];
  diff: string;
  events: EventRow[];

  error: WorkspaceFailure | null;
  loading: boolean;
  onRefresh: () => void;
  onHide: () => void;

  onConnect?: () => void;
  width: number;
  onWidth: (width: number) => void;
  onOpenSession?: (sessionID: string) => void;

  /** The thread details, as the first tab or kept above the tabs. Off: only listed among the panels to open. */
  details?: {
    place: DetailsPlace;
    height: number;
    onHeight: (height: number) => void;
    onOpen: () => void;
    onClose: () => void;
    /** Whether the details are on screen, so the chat need not repeat them. */
    onFront: (front: boolean) => void;
    render: (openPanel: (panel: string) => void) => ReactNode;
  };
};
const message = (error: unknown) =>
  error instanceof Error ? error.message : String(error);
const etagOf = (headers: Record<string, string>) =>
  Object.entries(headers).find(
    ([name]) => name.toLowerCase() === "etag",
  )?.[1] || "";
const keyFor = (server: string, cwd: string, sessionID: string) =>
  `createcode.files:${JSON.stringify([server, cwd, sessionID])}`;
function savedLayout(key: string): Layout {
  try {
    const value = JSON.parse(localStorage.getItem(key) || "{}");
    const panels = normalizePanels(value.panels);
    const stored = typeof value.tab === "string" && isValidPanel(value.tab)
      ? value.tab
      : value.tab === "Changes" ? "Diff:*" : "Files";
    const tab = value.tab === DETAILS_PANEL ? DETAILS_PANEL : panels.includes(stored) ? stored : panels[0] || "";
    return {
      paths: Array.isArray(value.paths)
        ? value.paths.filter(
            (path: unknown): path is string => typeof path === "string",
          )
        : [],
      selected: typeof value.selected === "string" ? value.selected : "",
      tab,
      panels,
      scroll: Number(value.scroll) || 0,
      fileScrolls:
        value.fileScrolls && typeof value.fileScrolls === "object"
          ? value.fileScrolls
          : {},
      diffPath: typeof value.diffPath === "string" ? value.diffPath : "",
    };
  } catch {
    return {
      paths: [],
      selected: "",
      tab: "",
      panels: [...DEFAULT_PANELS],
      scroll: 0,
      fileScrolls: {},
      diffPath: "",
    };
  }
}
/** New files whose content is read at once under "All changes"; the others are read when asked. */
const UNTRACKED_PREVIEWS = 10;

function UntrackedPreview({ path, cwd, sessionID, version, auto, onOpenFolder }: { path: string; cwd: string; sessionID: string; version: number; auto: boolean; onOpenFolder: (path: string) => void }) {
  const { t } = useI18n();
  const [asked, setAsked] = useState(false);
  const shown = auto || asked;
  const [content, setContent] = useState<string>();
  const [error, setError] = useState("");
  const directory = /[\\/]$/.test(path);
  useEffect(() => {
    if (directory || !shown) return;
    let current = true;
    setContent(undefined);
    setError("");
    request("/fs" + query({ cwd, path, sessionID })).then((response) => {
      if (current) setContent(response.body);
    }).catch((error: unknown) => {
      if (current) setError(message(error));
    });
    return () => { current = false; };
  }, [path, cwd, sessionID, version, directory, shown]);
  if (directory) return <section className="untracked-preview" aria-label={t(`Untracked folder ${path}`, `未追跡フォルダ ${path}`)}><h3>{path}</h3><p className="capability-note">{t("Untracked folder. Open the file tree to see its contents.", "未追跡のフォルダです。ファイル一覧で中身を確認できます。")}</p><button className="text-button" onClick={() => onOpenFolder(path.replace(/[\\/]+$/, ""))}>{t("Open in Files", "ファイル一覧で開く")}</button></section>;
  return <section className="untracked-preview" aria-label={t(`Untracked file ${path}`, `未追跡ファイル ${path}`)}>
    <h3>{path}</h3>
    <p className="capability-note">{shown ? t("New file · not tracked by Git. Current file content is shown below.", "新規ファイル・Gitで追跡されていません。現在の内容を表示します。") : t("New file · not tracked by Git.", "新規ファイル・Gitで追跡されていません。")}</p>
    {!shown ? <button className="text-button" onClick={() => setAsked(true)}>{t("Show content", "内容を表示")}</button> : error ? <p className="workspace-error" role="alert">{error}</p> : content === undefined ? <p role="status">{t("Loading file…", "ファイルを読み込み中…")}</p> : content.includes("\0") ? <p className="subtle">{t("Binary file. A text preview is unavailable.", "バイナリファイルのため、テキストをプレビューできません。")}</p> : <pre className="git-output">{content || t("Empty file", "空のファイル")}</pre>}
  </section>;
}
export default function Workspace(props: Props) {
  const { t, language } = useI18n();
  const identity = keyFor(props.server, props.cwd, props.sessionID);
  const workingTreeIdentity = workingTreeKey(props.server, props.cwd);
  const workingTreeLock = useSyncExternalStore(
    subscribeWorkingTreeLocks,
    () => getWorkingTreeLock(workingTreeIdentity),
    () => null,
  );
  const cache = useRef(new Map<string, File[]>());
  const identityRef = useRef(identity);
  identityRef.current = identity;
  const epochRef = useRef(0);
  const previousIdentity = useRef(identity);
  if (previousIdentity.current !== identity) {
    previousIdentity.current = identity;
    epochRef.current++;
  }
  const [files, setFiles] = useState<File[]>([]);
  const saveRetries = useRef(new Map<string, number>());
  const saveRevisions = useRef(new Map<string, number>());
  const filesRef = useRef(files);
  filesRef.current = files;
  const recoveryOperations = useRef(new Map<string, Promise<unknown>>());
  const [selected, setSelected] = useState("");
  const [closing, setClosing] = useState("");
  const [tab, setTab] = useState("");
  const [panelTabs, setPanelTabs] = useState(() => [...DEFAULT_PANELS]);
  const [draggedTab, setDraggedTab] = useState("");
  const [dropTarget, setDropTarget] = useState("");
  const panelTabList = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (props.visible) panelTabList.current?.querySelector<HTMLElement>('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest", inline: "nearest" });
  }, [tab, props.visible]);
  const [captionMenu, setCaptionMenu] = useState(false);
  const captionMenuButton = useRef<HTMLButtonElement>(null);
  const captionMenuList = useRef<HTMLDivElement>(null);
  useMenuKeys(captionMenu, () => setCaptionMenu(false), captionMenuButton, captionMenuList);
  const [path, setPath] = useState("");
  const [entries, setEntries] = useState<Record<string, Entry[]>>({});
  const [selectedTreeEntry, setSelectedTreeEntry] = useState<Entry | null>(null);
  const [fileOperation, setFileOperation] = useState<{ action: FileOperationAction; name: string; error: string } | null>(null);
  const [rootTreeState, setRootTreeState] = useState<"loading" | "ready" | "failed">("loading");
  const rootTreeSequence = useRef(0);
  const [rootTreeError, setRootTreeError] = useState("");
  const [expanded, setExpanded] = useState<string[]>([""]);
  const [error, setError] = useState("");
  const [recoveryError, setRecoveryError] = useState("");
  const [recoveryCandidates, setRecoveryCandidates] = useState<RecoveryDraft[]>([]);
  const [recovering, setRecovering] = useState<RecoveryDraft | null>(null);
  const [reviewedRecovery, setReviewedRecovery] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [checkpointRestoreOpen, setCheckpointRestoreOpen] = useState(false);
  const [recheckingGitLock, setRecheckingGitLock] = useState(false);
  const [gitLockMessage, setGitLockMessage] = useState("");
  const gitWorkingTreeLocked = !!workingTreeLock;
  const [autosave, setAutosave] = useState(false);
  const [diffScroll, setDiffScroll] = useState(0);
  const [diffPath, setDiffPath] = useState("");
  const editor = useRef<HTMLTextAreaElement>(null);
  const highlight = useRef<HTMLPreElement>(null);
  const numbers = useRef<HTMLPreElement>(null);
  const diffElement = useRef<HTMLPreElement>(null);
  const current = files.find((file) => file.path === selected);
  const replaceFile = useCallback(
    (path: string, update: (file: File) => File, key = identityRef.current) => {
      const source =
        key === identityRef.current
          ? filesRef.current
          : cache.current.get(key) || [];
      const result = source.map((file) =>
        file.path === path ? update(file) : file,
      );
      cache.current.set(key, result);
      if (key === identityRef.current) {
        filesRef.current = result;
        setFiles(result);
      }
    },
    [],
  );
  const clearRecovery = useCallback(async (path: string, key: string) => {
    const operationKey = JSON.stringify([key, path]);
    const previous = recoveryOperations.current.get(operationKey) || Promise.resolve();
    const operation = previous.catch(() => {}).then(() => deleteRecoveryDraftFor(props.server, props.cwd, path));
    recoveryOperations.current.set(operationKey, operation);
    try {
      await operation;
      if (recoveryOperations.current.get(operationKey) === operation)
        recoveryOperations.current.delete(operationKey);
      if (identityRef.current === key)
        setRecoveryCandidates((records) => records.filter((record) => record.path !== path));
    } catch {
      if (recoveryOperations.current.get(operationKey) === operation)
        recoveryOperations.current.delete(operationKey);
      if (identityRef.current === key)
        setRecoveryError((previous) => previous.startsWith("Secure crash recovery") || previous === "The file was saved, but secure recovery is unavailable. Existing recovery copies could not be checked or removed."
          ? "The file was saved, but secure recovery is unavailable. Existing recovery copies could not be checked or removed."
          : "The file was saved, but its encrypted recovery copy could not be removed.");
    }
  }, [props.cwd, props.server]);
  const read = useCallback(
    async (path: string, cwd = props.cwd) => {
      const response = await request("/fs" + query({ cwd, path, sessionID: props.sessionID }));
      return { text: response.body, etag: etagOf(response.headers) };
    },
    [props.cwd, props.sessionID],
  );
  const open = useCallback(
    async (path: string, activate = true) => {
      if (!props.cwd || !props.connected || !path.trim()) return;
      const key = identity;
      const epoch = epochRef.current;
      if (filesRef.current.some((file) => file.path === path)) {
        if (activate) {
          props.onWorkspaceFileEvent?.(props.sessionID, props.cwd, path, "open");
          setSelected(path);
          setPanelTabs((value) => value.includes(`Editor:${path}`) ? value : [...value, `Editor:${path}`]);
          setTab(`Editor:${path}`);
        }
        return;
      }
      setBusy(true);
      setError("");
      try {
        const value = await read(path);
        if (value.text.includes("\0") || value.text.includes("\ufffd"))
          throw new Error(
            "This file is binary or is not valid UTF-8. Editing is disabled to avoid corrupting its contents.",
          );
        if (value.text.length > 2_000_000)
          throw new Error(
            "This file exceeds the editor's 2 MB text limit. Open a smaller file.",
          );
        if (key !== identityRef.current || epoch !== epochRef.current) return;
        const file: File = {
          path,
          base: value.text,
          draft: value.text,
          etag: value.etag,
          conflicts: [],
          scroll: props.restore
            ? Number(savedLayout(key).fileScrolls[path]) || 0
            : 0,
          status: "Saved",
          saveState: "saved",
          saving: false,
          missing: false,
        };
        const next = [
          ...filesRef.current.filter((file) => file.path !== path),
          file,
        ];
        filesRef.current = next;
        cache.current.set(key, next);
        setFiles(next);
        const candidate = recoveryCandidates.find((record) => record.path === path);
        if (candidate && candidate.draft === value.text) void clearRecovery(path, key);
        if (activate) {
          props.onWorkspaceFileEvent?.(props.sessionID, props.cwd, path, "open");
          setSelected(path);
          setPanelTabs((current) => current.includes(`Editor:${path}`) ? current : [...current, `Editor:${path}`]);
          setTab(`Editor:${path}`);
        }
      } catch (error) {
        if (key === identityRef.current && epoch === epochRef.current)
          setError(message(error));
      } finally {
        if (key === identityRef.current && epoch === epochRef.current)
          setBusy(false);
      }
    },
    [identity, props.connected, props.cwd, props.server, props.sessionID, props.onWorkspaceFileEvent, recoveryCandidates, read, clearRecovery],
  );
  const loadDirectory = useCallback(
    async (path: string) => {
      const key = identity;
      const epoch = epochRef.current;
      const request = path === "" ? ++rootTreeSequence.current : 0;
      if (path === "") { setRootTreeState("loading"); setRootTreeError(""); }
      try {
        const result = await items<Entry>(
          "/fs/tree" + query({ cwd: props.cwd, path, sessionID: props.sessionID, limit: "200" }),
        );
        if (key === identityRef.current && epoch === epochRef.current && (path !== "" || request === rootTreeSequence.current)) {
          setEntries((value) => ({ ...value, [path]: result }));
          if (path === "") setRootTreeState("ready");
        }
      } catch (error) {
        if (key === identityRef.current && epoch === epochRef.current && (path !== "" || request === rootTreeSequence.current)) {
          if (path === "") { setRootTreeState("failed"); setRootTreeError(message(error)); }
          else setError(message(error));
        }
      }
    },
    [identity, props.cwd, props.sessionID],
  );
  useEffect(() => {
    const stored = props.restore ? savedLayout(identity) : savedLayout("");
    const existing = cache.current.get(identity) || [];
    filesRef.current = existing;
    setFiles(existing);
    setSelected(stored.selected || existing[0]?.path || "");
    setTab(stored.tab);
    setPanelTabs(stored.panels);
    setDiffScroll(stored.scroll);
    setDiffPath(stored.diffPath);
    setBusy(false);
    setEntries({});
    setSelectedTreeEntry(null);
    setFileOperation(null);
    rootTreeSequence.current++;
    setRootTreeState("loading");
    setRootTreeError("");
    setClosing("");
    setExpanded([""]);
    setDraggedTab("");
    setDropTarget("");
    setError("");
    setRecoveryError("");
    setRecoveryCandidates([]);
    setRecovering(null);
    setReviewedRecovery([]);
    if (props.connected && props.cwd) {
      void loadDirectory("");
      for (const path of stored.paths)
        if (!existing.some((file) => file.path === path))
          void open(path, false);
    }
  }, [identity, props.connected]);
  useEffect(() => {
    if (!props.connected || !props.cwd) return;
    let active = true;
    const key = identity;
    void listRecoveryDrafts(props.server, props.cwd)
      .then((records) => {
        if (active && key === identityRef.current) setRecoveryCandidates(records);
      })
      .catch(() => {
        if (active && key === identityRef.current)
          setRecoveryError(t("Secure crash recovery is unavailable. Unsaved edits may be lost if the app closes.", "未保存の編集を退避できません。アプリを閉じると失われることがあります。"));
      });
    return () => { active = false; };
  }, [identity, props.connected, props.cwd, props.server]);
  useEffect(() => {
    if (!props.connected || !props.cwd) return;
    const key = identity;
    const pending = files.filter((file) => file.draft !== file.base && file.etag && !file.missing && !file.saving);
    if (!pending.length) return;
    const timer = setTimeout(() => {
      const writes = pending.map((file) => {
        const operationKey = JSON.stringify([key, file.path]);
        const previous = recoveryOperations.current.get(operationKey) || Promise.resolve();
        const operation = previous.catch(() => {}).then(() => saveRecoveryDraft({
          server: props.server,
          workspace: props.cwd,
          path: file.path,
          base: file.base,
          etag: file.etag,
          draft: file.draft,
        }));
        recoveryOperations.current.set(operationKey, operation);
        return operation;
      });
      void Promise.all(writes).then(() => {
        if (key === identityRef.current) setRecoveryError("");
      }).catch(() => {
        if (key === identityRef.current)
          setRecoveryError(t("Secure crash recovery could not save this draft. Unsaved edits may be lost if the app closes.", "この編集を退避できませんでした。アプリを閉じると失われることがあります。"));
      });
    }, 500);
    return () => clearTimeout(timer);
  }, [files, identity, props.connected, props.cwd, props.server]);
  useEffect(() => {
    if (!props.restore || !props.cwd || filesRef.current !== files) return;
    try {
      localStorage.setItem(
        identity,
        JSON.stringify({
          paths: files.map((file) => file.path),
          selected,
          tab,
          panels: panelTabs,
          scroll: diffScroll,
          fileScrolls: Object.fromEntries(
            files.map((file) => [file.path, file.scroll]),
          ),
          diffPath,
        }),
      );
    } catch {

    }
  }, [
    identity,
    files,
    selected,
    tab,
    panelTabs,
    diffScroll,
    diffPath,
    props.restore,
    props.cwd,
  ]);
  const reconcile = useCallback(
    async (path: string) => {
      const key = identity;
      try {
        const remote = await read(path);
        replaceFile(
          path,
          (file) => {
            if (file.saving) return file;
            if (file.etag === remote.etag)
              return file.missing
                ? {
                    ...file,
                    missing: false,
                    status: file.draft === file.base ? "Saved" : "Unsaved edits",
                    saveState: file.draft === file.base ? "saved" : "dirty",
                  }
                : file;
            if (file.conflicts.length)
              return {
                ...file,
                status:
                  "Server changed again. Save will recheck after resolution.",
              };
            const merge = mergeText(file.base, file.draft, remote.text);
            const blocked =
              file.saveState === "auth-error" || file.saveState === "rejected";
            return {
              ...file,
              base: remote.text,
              draft: merge.text,
              etag: remote.etag,
              missing: false,
              conflicts: merge.conflicts,
              saveState: merge.conflicts.length
                ? "conflict"
                : blocked
                  ? file.saveState
                : merge.text === remote.text
                  ? "saved"
                  : "dirty",
              status: merge.conflicts.length
                ? "Resolve conflicting edits"
                : blocked
                  ? file.status
                : merge.text === remote.text
                  ? "Updated from server"
                  : "Merged server changes · unsaved",
            };
          },
          key,
        );
      } catch (error) {
        if (key === identityRef.current) {
          if (error instanceof APIError && error.status === 404)
            replaceFile(
              path,
              (file) => ({
                ...file,
                missing: true,
                saveState: "missing",
                status:
                  "This file is missing on the current branch. Your edits are retained and saving is disabled.",
              }),
              key,
            );
          else setError(message(error));
        }
      }
    },
    [identity, read, replaceFile],
  );
  useEffect(() => {
    if (!props.connected) return;
    for (const file of filesRef.current) {
      if (file.saveState === "auth-error")
        replaceFile(file.path, (value) => ({
          ...value,
          saveState: "dirty",
          status: "Connection restored; checking the latest server version before saving.",
        }));
      void reconcile(file.path);
    }
    if (props.cwd) for (const path of expanded) void loadDirectory(path);
  }, [props.version, props.connected, identity, reconcile, replaceFile]);
  const save = useCallback(
    async (path: string) => {
      const key = identity;
      const retryKey = JSON.stringify([key, path]);
      const attemptRevision = saveRevisions.current.get(retryKey) || 0;
      const file = filesRef.current.find((file) => file.path === path);
      if (
        !file ||
        getWorkingTreeLock(workingTreeIdentity) ||
        file.saving ||
        file.missing ||
        file.conflicts.length ||
        file.draft === file.base ||
        !props.connected
      )
        return;
      replaceFile(path, (value) => ({
        ...value,
        saving: true,
        saveState: "saving",
        status: "Checking latest version…",
      }));
      try {
        const remote = await read(path);
        const latest = (
          key === identityRef.current
            ? filesRef.current
            : cache.current.get(key) || []
        ).find((file) => file.path === path)!;
        const merged = mergeText(latest.base, latest.draft, remote.text);
        if (merged.conflicts.length) {
          replaceFile(
            path,
            (value) => ({
              ...value,
              base: remote.text,
              draft: merged.text,
              etag: remote.etag,
              conflicts: merged.conflicts,
              saving: false,
              saveState: "conflict",
              status: "Resolve conflicting edits",
            }),
            key,
          );
          return;
        }
        if (!remote.etag)
          throw new Error(
            "The server did not provide an ETag. Saving is disabled to protect concurrent edits.",
          );
        const submitted = merged.text;
        if (submitted === remote.text) {
          saveRetries.current.delete(JSON.stringify([key, path]));
          replaceFile(
            path,
            (value) => ({
              ...value,
              base: remote.text,
              etag: remote.etag,
              saving: false,
              saveState: value.draft === remote.text ? "saved" : "dirty",
              status: value.draft === remote.text ? "Saved" : "Unsaved edits",
            }),
            key,
          );
          const alreadySaved = (key === identityRef.current ? filesRef.current : cache.current.get(key) || []).find((value) => value.path === path);
          if (alreadySaved?.draft === remote.text) await clearRecovery(path, key);
          return;
        }
        if (getWorkingTreeLock(workingTreeIdentity)) {
          replaceFile(path, (value) => ({ ...value, saving: false, saveState: "dirty", status: "Unsaved edits" }), key);
          return;
        }
        replaceFile(
          path,
          (value) => ({
            ...value,
            base: remote.text,
            draft: submitted,
            etag: remote.etag,
            saveState: "saving",
            status: "Saving…",
          }),
          key,
        );
        const response = await request(
        "/fs" + query({ cwd: props.cwd, path, sessionID: props.sessionID }),
          "PUT",
          submitted,
          {
            "Content-Type": "text/plain; charset=utf-8",
            "If-Match": remote.etag,
          },
        );
        const savedETag = etagOf(response.headers);
        if (!savedETag)
          throw new Error(
            "The server did not confirm the saved version with an ETag. Rechecking before retrying.",
          );
        props.onWorkspaceFileEvent?.(props.sessionID, props.cwd, path, "save");
        saveRetries.current.delete(JSON.stringify([key, path]));
        replaceFile(
          path,
          (value) => ({
            ...value,
            base: submitted,
            etag: savedETag,
            saving: false,
            saveState: value.draft === submitted ? "saved" : "dirty",
            status: value.draft === submitted ? "Saved" : "Unsaved edits",
          }),
          key,
        );
        props.onRefresh();
        const savedVersion = (key === identityRef.current ? filesRef.current : cache.current.get(key) || []).find((value) => value.path === path);
        if (savedVersion?.draft === submitted) await clearRecovery(path, key);
      } catch (error) {
        const changedDuringSave =
          (saveRevisions.current.get(retryKey) || 0) !== attemptRevision;
        const saveState = classifySaveFailure(
          error instanceof APIError ? error.status : undefined,
        );
        if (saveState === "conflict") {
          try {
            const remote = await read(path, props.cwd);
            const source =
              key === identityRef.current
                ? filesRef.current
                : cache.current.get(key) || [];
            const latest = source.find((file) => file.path === path);
            if (latest) {
              const merge = mergeText(latest.base, latest.draft, remote.text);
              replaceFile(
                path,
                (value) => ({
                  ...value,
                  base: remote.text,
                  draft: merge.text,
                  etag: remote.etag,
                  conflicts: merge.conflicts,
                  saving: false,
                  saveState: merge.conflicts.length ? "conflict" : "dirty",
                  status: merge.conflicts.length
                    ? "Resolve conflicting edits"
                    : "Server changes merged · unsaved",
                }),
                key,
              );
              return;
            }
          } catch {

          }
        }
        const retryable = saveState === "retryable-error";
        const newerEditAfterTransientFailure = changedDuringSave && retryable;
        const failure = nextSaveFailure(
          saveState,
          saveRetries.current.get(retryKey) || 0,
          changedDuringSave,
        );
        if (failure.retries) saveRetries.current.set(retryKey, failure.retries);
        else saveRetries.current.delete(retryKey);
        const failureState = failure.state;
        const failureMessage =
          newerEditAfterTransientFailure
            ? "Unsaved edits; a newer edit was kept after the earlier save failed."
            : failureState === "missing"
              ? "This file is missing on the current branch. Your edits are retained and saving is disabled."
              : failureState === "auth-error"
                ? `Authentication or permission failed. Reconnect before saving. ${message(error)}`
                : failureState === "conflict"
                  ? "Server changed during save. Your edits are retained; save again to reconcile."
                  : failureState === "retryable-error"
                    ? failure.retries >= 3
                      ? `Save failed. Automatic retries paused after 3 attempts. Your edits are retained; retry manually. ${message(error)}`
                      : `Save failed. Your edits are retained. Retrying automatically (${failure.retries}/3). ${message(error)}`
                    : `Save rejected. Your edits are retained. ${message(error)}`;
        replaceFile(
          path,
          (value) => ({
            ...value,
            saving: false,
            missing: failureState === "missing",
            saveState: failureState,
            status: failureMessage,
          }),
          key,
        );
      }
    },
    [identity, props.connected, props.cwd, props.sessionID, props.onWorkspaceFileEvent, props.onRefresh, read, replaceFile, clearRecovery],
  );
  useEffect(() => {
    if (!autosave || !props.connected || closing) return;
    if (gitWorkingTreeLocked) return;
    const timer = setTimeout(() => {
      for (const file of filesRef.current)
        if (
          !file.conflicts.length &&
          file.draft !== file.base &&
          !file.saving &&
          canAutoSave(
            file.saveState,
            saveRetries.current.get(JSON.stringify([identity, file.path])) || 0,
          )
        )
          void save(file.path);
    }, 1200);
    return () => clearTimeout(timer);
  }, [files, autosave, props.connected, props.version, identity, save, closing, gitWorkingTreeLocked]);
  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      if (
        isModKey(event, platformInfo().input) &&
        event.key.toLowerCase() === "s" &&
        props.visible &&
        tab === "Files"
      ) {
        event.preventDefault();
        void save(selected);
      }
    };
    window.addEventListener("keydown", listener);
    return () => window.removeEventListener("keydown", listener);
  }, [save, selected, props.visible, tab]);
  useEffect(() => {
    const listener = (event: BeforeUnloadEvent) => {
      if (
        [...cache.current.values()].some((files) =>
          files.some(
            (file) => file.draft !== file.base || file.conflicts.length,
          ),
        )
      ) {
        event.preventDefault();
        event.returnValue = "";
      }
    };
    window.addEventListener("beforeunload", listener);
    return () => window.removeEventListener("beforeunload", listener);
  }, []);
  useEffect(() => {
    if (editor.current && current) {
      editor.current.scrollTop = current.scroll;
      if (highlight.current) highlight.current.scrollTop = current.scroll;
      if (numbers.current) numbers.current.scrollTop = current.scroll;
    }
  }, [selected, identity, tab, current?.path]);
  useEffect(() => {
    if (diffElement.current) diffElement.current.scrollTop = diffScroll;
  }, [tab, identity]);
  const detailsPlace = props.details?.place ?? "off";
  const lastDetailsPlace = useRef(detailsPlace);
  useEffect(() => {
    // Back from the top part: the details stay in view as the open tab.
    if (lastDetailsPlace.current === "top" && detailsPlace === "tab") setTab(DETAILS_PANEL);
    lastDetailsPlace.current = detailsPlace;
  }, [detailsPlace]);
  const detailsFront = props.visible && (detailsPlace === "top" || (detailsPlace === "tab" && tab === DETAILS_PANEL));
  const reportFront = props.details?.onFront;
  useEffect(() => { reportFront?.(detailsFront); }, [detailsFront, reportFront]);
  useEffect(() => {
    const listed = panelTabs.includes(DETAILS_PANEL);
    if (detailsPlace === "tab" && !listed) {
      setPanelTabs((panels) => panels.includes(DETAILS_PANEL) ? panels : [DETAILS_PANEL, ...panels]);
      return;
    }
    if (detailsPlace !== "tab" && listed) setPanelTabs((panels) => panels.filter((panel) => panel !== DETAILS_PANEL));
  }, [detailsPlace, panelTabs]);
  useEffect(() => {
    // Wait for the details tab to be listed before deciding that the open tab is gone.
    if (detailsPlace === "tab" && !panelTabs.includes(DETAILS_PANEL)) return;
    if (panelTabs.length === 0 ? tab === "" : panelTabs.includes(tab)) return;
    setTab(panelTabs[0] || "");
  }, [detailsPlace, panelTabs, tab]);
  // A new tab that was left for another one has nothing in it to come back to.
  useEffect(() => {
    if (tab !== NEW_PANEL && panelTabs.includes(NEW_PANEL)) setPanelTabs((panels) => panels.filter((panel) => panel !== NEW_PANEL));
  }, [panelTabs, tab]);
  function close(path: string, discard = false) {
    const file = filesRef.current.find((file) => file.path === path);
    if (file?.saving) return;
    if (
      file &&
      (file.draft !== file.base || file.conflicts.length) &&
      !discard
    ) {
      setClosing(path);
      return;
    }
    setClosing("");
    const next = filesRef.current.filter((file) => file.path !== path);
    filesRef.current = next;
    setFiles(next);
    cache.current.set(identity, next);
    if (discard) void clearRecovery(path, identity);
    if (selected === path) setSelected(next[0]?.path || "");
    const panelID = `Editor:${path}`;
    const result = closePanel(panelTabs, panelID);
    setPanelTabs(result.panels);
    if (tab === panelID) {
      setTab(result.next);
      focusPanelTab(result.next);
    }
  }
  function recoverDraft(record: RecoveryDraft) {
    if (record.server !== props.server || record.workspace !== props.cwd) return;
    const file = filesRef.current.find((value) => value.path === record.path);
    if (!file || file.missing) return;
    const merged = mergeText(record.base, record.draft, file.base);
    replaceFile(record.path, (value) => ({
      ...value,
      base: file.base,
      etag: file.etag,
      draft: merged.text,
      conflicts: merged.conflicts,
      saveState: merged.conflicts.length ? "conflict" : merged.text === file.base ? "saved" : "dirty",
      status: merged.conflicts.length ? "Resolve recovered draft conflicts" : merged.text === file.base ? "Recovered draft matches server" : "Recovered local draft · unsaved",
    }));
    setReviewedRecovery((values) => values.includes(record.id) ? values : [...values, record.id]);
    setRecovering(null);
    if (merged.text === file.base) void clearRecovery(record.path, identity);
  }
  async function discardRecovery(record: RecoveryDraft) {
    try {
      await deleteRecoveryDraft(record.id);
      setRecoveryCandidates((records) => records.filter((value) => value.id !== record.id));
      setReviewedRecovery((values) => values.filter((value) => value !== record.id));
      if (recovering?.id === record.id) setRecovering(null);
    } catch {
      setRecoveryError(t("The encrypted recovery draft could not be deleted.", "退避した編集を削除できませんでした。"));
    }
  }
  function resolve(
    conflict: Conflict,
    resolution: "local" | "server" | "both",
  ) {
    replaceFile(selected, (file) => ({
      ...file,
      draft: file.draft.replace(
        conflict.marker,
        resolution === "both"
          ? conflict.local + "\n" + conflict.server
          : conflict[resolution],
      ),
      conflicts: file.conflicts.filter((value) => value.id !== conflict.id),
      saveState: "dirty",
      status: "Conflict resolved · unsaved",
    }));
  }
  function startFileOperation(action: FileOperationAction) {
    if (!props.connected || !props.cwd || busy) return;
    setFileOperation({ action, name: "", error: "" });
  }
  async function submitFileOperation(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!fileOperation || !props.connected || !props.cwd || busy) return;
    const name = fileOperation.name.trim();
    if (!name || name === "." || name === ".." || /[\\/]/.test(name)) {
      setFileOperation((value) => value ? { ...value, error: t("Enter a single file or folder name.", "ファイル名またはフォルダ名を1つ入力してください。") } : null);
      return;
    }
    const selectedPath = selectedTreeEntry?.path || "";
    const parentPath = fileOperation.action === "rename-file" || (selectedTreeEntry && !selectedTreeEntry.directory)
      ? selectedPath.split(/[\\/]/).slice(0, -1).join("/")
      : selectedPath;
    const join = (base: string, leaf: string) => base ? `${base.replace(/[\\/]+$/, "")}/${leaf}` : leaf;
    let sourcePath = "";
    let targetPath = join(parentPath, name);
    if (fileOperation.action === "rename-file") {
      if (!selectedTreeEntry || selectedTreeEntry.directory) {
        setFileOperation((value) => value ? { ...value, error: t("Select a file to rename.", "名前を変更するファイルを選択してください。") } : null);
        return;
      }
      sourcePath = selectedTreeEntry.path;
      const openFile = filesRef.current.find((file) => file.path === sourcePath);
      if (openFile && (openFile.saving || openFile.missing || openFile.draft !== openFile.base || openFile.conflicts.length)) {
        setFileOperation((value) => value ? { ...value, error: t("Save or close the file after resolving its edits before renaming it.", "編集を保存するか、競合を解決してファイルを閉じてから名前を変更してください。") } : null);
        return;
      }
      if (recoveryCandidates.some((record) => record.path === sourcePath)) {
        setFileOperation((value) => value ? { ...value, error: t("Review or discard this file's recovery draft before renaming it.", "名前を変更する前に、このファイルの復旧用下書きを確認または破棄してください。") } : null);
        return;
      }
    }
    const payload = fileOperation.action === "rename-file"
      ? { action: fileOperation.action, path: sourcePath, new_path: targetPath }
      : { action: fileOperation.action, path: targetPath };
    setBusy(true);
    setError("");
    setFileOperation((value) => value ? { ...value, error: "" } : null);
    try {
      await json<{ action: string; path: string; new_path?: string }>(
        "/fs/operations" + query({ cwd: props.cwd, sessionID: props.sessionID }),
        "POST",
        payload,
      );
      void loadDirectory(parentPath);
      if (fileOperation.action === "create-folder") {
        setExpanded((value) => value.includes(targetPath) ? value : [...value, targetPath]);
        void loadDirectory(targetPath);
      } else if (fileOperation.action === "create-file") {
        setSelectedTreeEntry({ path: targetPath, name, directory: false });
        await open(targetPath);
      } else {
        const openFile = filesRef.current.find((file) => file.path === sourcePath);
        if (openFile) {
          const nextFiles = filesRef.current.map((file) => file.path === sourcePath ? { ...file, path: targetPath } : file);
          filesRef.current = nextFiles;
          setFiles(nextFiles);
          cache.current.set(identity, nextFiles);
          setSelected(targetPath);
          setPanelTabs((value) => value.map((panel) => panel === `Editor:${sourcePath}` ? `Editor:${targetPath}` : panel));
          if (tab === `Editor:${sourcePath}`) setTab(`Editor:${targetPath}`);
          if (diffPath === sourcePath) setDiffPath(targetPath);
        }
        setSelectedTreeEntry({ path: targetPath, name, directory: false });
      }
      setFileOperation(null);
    } catch (operationError) {
      const detail = message(operationError);
      setFileOperation((value) => value ? {
        ...value,
        error: `${detail} ${t("Refresh the directory and inspect it before retrying.", "再試行する前にフォルダを更新して状態を確認してください。")}`,
      } : null);
    } finally {
      setBusy(false);
    }
  }
  const tree = (directory: string, depth = 0): React.ReactNode =>
    (entries[directory] || []).map((entry) => (
      <div key={entry.path}>
        <button
          className={selectedTreeEntry?.path === entry.path ? "tree-entry selected" : "tree-entry"}
          title={entry.path}
          style={{ "--depth": depth } as React.CSSProperties}
          onClick={() => {
            setSelectedTreeEntry(entry);
            if (entry.directory) {
              setExpanded((value) =>
                value.includes(entry.path)
                  ? value.filter((path) => path !== entry.path)
                  : [...value, entry.path],
              );
              void loadDirectory(entry.path);
            } else void open(entry.path);
          }}
          aria-expanded={
            entry.directory ? expanded.includes(entry.path) : undefined
          }
        >
          {entry.directory ? <ChevronRight className="tree-chevron" size={12} aria-hidden="true" /> : <span className="tree-chevron" aria-hidden="true" />}
          {entry.directory ? <Folder size={13} /> : <FileCode2 size={13} />}
          <span>{entry.name}</span>
        </button>
        {entry.directory &&
          expanded.includes(entry.path) &&
          tree(entry.path, depth + 1)}
      </div>
    ));
  const visibleDiff = diffForPath(props.diff, diffPath);
  const untrackedFiles = props.changes.filter((change) => change.status.trim() === "??" && (!diffPath || change.path === diffPath));
  const pendingRecovery = recoveryCandidates.filter((record) => !reviewedRecovery.includes(record.id));
  const hasUnresolvedEditorState = files.some((file) => file.saving || file.draft !== file.base || file.conflicts.length > 0);
  async function recheckWorkingTree() {
    if (!workingTreeLock || recheckingGitLock) return;
    if (workingTreeLock.server !== props.server || workingTreeLock.cwd !== props.cwd) {
      setGitLockMessage("Reconnect to the original server and workspace before checking this Git operation.");
      return;
    }
    setRecheckingGitLock(true);
    setGitLockMessage("");
    try {
      const observed = await json<{ Branch: string }>(
        "/git/status" + query({ cwd: workingTreeLock.cwd, sessionID: props.sessionID }),
      );
      releaseWorkingTreeLock(workingTreeLock);
      setGitLockMessage(`Git status was rechecked. Current branch: ${observed.Branch || "unknown"}. Review the workspace before continuing.`);
      props.onRefresh();
      for (const file of filesRef.current) void reconcile(file.path);
      for (const directory of expanded) void loadDirectory(directory);
    } catch (error) {
      updateWorkingTreeLock(workingTreeLock, {
        phase: "unknown",
        detail: `The ${workingTreeLock.action} result is unknown and Git status could not be fetched: ${message(error)}`,
      });
      setGitLockMessage(message(error));
    } finally {
      setRecheckingGitLock(false);
    }
  }
  const panelLabel = (value: string): string =>
    value === "Files"
      ? t("Files", "ファイル")
      : value === "Shell"
        ? t("Shell", "シェル")
        : value === "Git"
          ? "Git"
          : value === "GitHub"
            ? "GitHub"
            : value === "Worktrees"
              ? t("Worktrees", "ワークツリー")
              : value === DETAILS_PANEL
                ? t("Overview", "概要")
              : value === "Workflows"
                ? t("Workflows", "ワークフロー")
                : value === "Diff:*"
                  ? t("Diff", "差分")
                  : value === NEW_PANEL
                    ? t("New tab", "新しいタブ")
                  : value.startsWith(SITE_PREFIX)
                    ? siteHost(value.slice(SITE_PREFIX.length))
                  : value.startsWith("Editor:")
                    ? `${t("Edit ·", "編集 ·")} ${value.slice(7).split(/[\\/]/).at(-1)}`
                    : `${t("Diff", "差分")} · ${value.slice(5).split(/[\\/]/).at(-1)}`;
  const panelIcon = (value: string) =>
    value === DETAILS_PANEL ? (
      <LayoutList size={13} />
    ) : value === "Files" ? (
      <Folder size={13} />
    ) : value.startsWith("Editor:") ? (
      <FileCode2 size={13} />
    ) : value.startsWith("Diff:") ? (
      <FileDiff size={13} />
    ) : value === "Shell" ? (
      <Terminal size={13} />
    ) : value === "GitHub" ? (
      <GitPullRequest size={13} />
    ) : value === "Worktrees" ? (
      <FolderTree size={13} />
    ) : value === "Workflows" ? (
      <Workflow size={13} />
    ) : value === NEW_PANEL ? (
      <Plus size={13} />
    ) : value.startsWith(SITE_PREFIX) ? (
      <Globe size={13} />
    ) : (
      <GitBranch size={13} />
    );
  function focusPanelTab(id: string) {
    if (!id) return;
    setTimeout(() => {
      [...document.querySelectorAll<HTMLButtonElement>(".workspace-tabs [data-panel-tab-id]")]
        .find((button) => button.dataset.panelTabId === id)?.focus();
    }, 0);
  }
  function activatePanel(value: string) {
    if (value.startsWith("Editor:")) setSelected(value.slice(7));
    if (value.startsWith("Diff:")) setDiffPath(value === "Diff:*" ? "" : value.slice(5));
    setTab(value);
  }
  function openPanel(value: string) {
    setPanelTabs((panels) => (panels.includes(value) ? panels : [...panels, value]));
    activatePanel(value);
    if (value !== NEW_PANEL) focusPanelTab(value);
  }
  function closeTab(value: string) {
    if (value.startsWith("Editor:")) {
      close(value.slice(7));
      return;
    }
    if (value === DETAILS_PANEL) props.details?.onClose();
    const result = closePanel(panelTabs, value);
    setPanelTabs(result.panels);
    if (tab === value) {
      setTab(result.next);
      focusPanelTab(result.next);
    }
  }
  function reorderPanel(value: string, delta: number) {
    const next = movePanel(panelTabs, value, delta);
    if (next === panelTabs) return;
    setPanelTabs(next);
    focusPanelTab(value);
  }
  function dropPanel(source: string, target: string) {
    setDraggedTab("");
    setDropTarget("");
    if (!source || source === target) return;
    setPanelTabs((panels) => movePanelTo(panels, source, target));
    focusPanelTab(source);
  }
  const panelDetail: Record<string, string> = {
    [DETAILS_PANEL]: t("Goal, progress, usage and changes of this thread", "このスレッドの目標・進み具合・使用量・変更"),
    Files: t("Browse and edit the project", "プロジェクトを見て編集する"),
    Shell: t("Run commands", "コマンドを実行する"),
    Git: t("Stage, commit and switch branches", "ステージ・コミット・ブランチの切り替え"),
    "Diff:*": t("Review changed lines", "変わった行を確かめる"),
    GitHub: t("Pull requests, issues and checks", "プルリクエスト・Issue・チェック"),
    Worktrees: t("Work on branches side by side", "ブランチごとに作業フォルダを分ける"),
    Workflows: t("Run saved steps", "決めた手順を実行する"),
  };
  const launcher = <WorkspaceLauncher
    server={props.server} cwd={props.cwd} sessionID={props.sessionID} focus={tab === NEW_PANEL}
    panels={[
      ...(props.details?.place === "off" ? [DETAILS_PANEL] : []),
      ...(props.cwd ? closedPanelsForMenu(panelTabs) : []),
    ].map((value) => ({ key: value, icon: panelIcon(value), label: panelLabel(value), detail: panelDetail[value], run: () => {
      if (value === DETAILS_PANEL) { props.details?.onOpen(); setTab(DETAILS_PANEL); } else openPanel(value);
    } }))}
    onFile={(file) => void open(file)}
    onSite={(address) => openPanel(SITE_PREFIX + address)}
  />;
  function moveSite(value: string, address: string) {
    const next = SITE_PREFIX + address;
    setPanelTabs((panels) => panels.includes(next) ? panels.filter((panel) => panel !== value) : panels.map((panel) => panel === value ? next : panel));
    setTab(next);
  }
  return (
    <aside
      className="workspace"
      aria-label={t("Workspace", "作業パネル")}
      style={!props.visible ? { display: "none" } : undefined}
    >
      <div
        className="workspace-resizer"
        role="separator"
        tabIndex={0}
        aria-label={t("Workspace width", "作業パネルの幅")}
        aria-orientation="vertical"
        aria-valuemin={280}
        aria-valuemax={800}
        aria-valuenow={props.width}
        onKeyDown={(event) => {
          if (["ArrowLeft", "ArrowRight"].includes(event.key)) {
            event.preventDefault();
            props.onWidth(
              Math.max(
                280,
                Math.min(
                  800,
                  props.width + (event.key === "ArrowLeft" ? 20 : -20),
                ),
              ),
            );
          }
        }}
        onPointerDown={(event) =>
          event.currentTarget.setPointerCapture(event.pointerId)
        }
        onPointerMove={(event) => {
          if (
            event.currentTarget.hasPointerCapture(event.pointerId) &&
            event.buttons === 1
          )
            props.onWidth(
              Math.max(280, Math.min(800, window.innerWidth - event.clientX)),
            );
        }}
      />
      {detailsPlace === "top" && props.visible && props.details && <>
        <div className="workspace-top" style={{ flexBasis: `${props.details.height}%` }}>{props.details.render(openPanel)}</div>
        <div className="workspace-split"><input
          type="range"
          aria-label={t("Height of the overview", "概要の高さ")}
          min={TOP_HEIGHT.min}
          max={TOP_HEIGHT.max}
          value={props.details.height}
          onChange={(event) => props.details?.onHeight(clampTopHeight(Number(event.target.value)))}
          onKeyDown={(event) => {
            // The line moves the way the key points: down makes the part above it taller.
            if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
            event.preventDefault();
            props.details?.onHeight(clampTopHeight(props.details.height + (event.key === "ArrowDown" ? 5 : -5)));
          }}
          onPointerDown={(event) => {
            event.preventDefault();
            event.currentTarget.focus();
            event.currentTarget.setPointerCapture(event.pointerId);
          }}
          onPointerMove={(event) => {
            if (!event.currentTarget.hasPointerCapture(event.pointerId) || event.buttons !== 1) return;
            const box = event.currentTarget.closest(".workspace")?.getBoundingClientRect();
            if (box?.height) props.details?.onHeight(clampTopHeight((event.clientY - box.top) / box.height * 100));
          }}
        /></div>
      </>}
      <div
        className="workspace-tabs"
        ref={panelTabList}
      >

        <div
          role="tablist"
          aria-label={t("Workspace panels", "作業パネルのパネル")}
          aria-owns={panelTabs.length ? panelTabs.map((_, index) => `workspace-tab-${index}`).join(" ") : undefined}
          style={{ display: "contents" }}
        />
        {panelTabs.map((value, index) => {
          const label = panelLabel(value);
          return (
            <div
              role="presentation"
              className={`workspace-panel-tab ${tab === value ? "selected" : ""} ${draggedTab === value ? "dragging" : ""} ${dropTarget === value ? "drop-target" : ""}`}
              key={value}
              draggable
              onDragStart={(event) => {
                event.dataTransfer.setData("text/workspace-tab", value);
                event.dataTransfer.effectAllowed = "move";
                setDraggedTab(value);
              }}
              onDragEnd={() => {
                setDraggedTab("");
                setDropTarget("");
              }}
              onDragOver={(event) => {
                if (!event.dataTransfer.types.includes("text/workspace-tab")) return;
                event.preventDefault();
                event.dataTransfer.dropEffect = "move";
                setDropTarget(value);
              }}
              onDragLeave={() => setDropTarget((current) => (current === value ? "" : current))}
              onDrop={(event) => {
                event.preventDefault();
                dropPanel(event.dataTransfer.getData("text/workspace-tab"), value);
              }}
            >
              <button
                role="tab"
                id={`workspace-tab-${index}`}
                data-panel-tab-id={value}
                aria-selected={tab === value}
                tabIndex={tab === value ? 0 : -1}
                title={label}
                draggable
                onKeyDown={(event) => {
                  if (event.altKey && event.shiftKey && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
                    event.preventDefault();
                    reorderPanel(value, event.key === "ArrowRight" ? 1 : -1);
                    return;
                  }
                  const direction = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
                  if (!direction) return;
                  event.preventDefault();
                  const nextIndex = (panelTabs.indexOf(value) + direction + panelTabs.length) % panelTabs.length;
                  const next = panelTabs[nextIndex];
                  activatePanel(next);
                  const tabs = event.currentTarget.closest(".workspace-tabs")?.querySelectorAll<HTMLButtonElement>("[role=tab]");
                  tabs?.[nextIndex]?.focus();
                }}
                onClick={() => activatePanel(value)}
              >
                {panelIcon(value)}
                <span>{label}</span>
              </button>
              <button
                className="icon"
                aria-label={t(`Close ${label} tab`, `${label}タブを閉じる`)}
                title={t(`Close ${label} tab`, `${label}タブを閉じる`)}
                onClick={() => closeTab(value)}
              >
                <X size={11} />
              </button>
            </div>
          );
        })}
        {panelTabs.length > 0 && (
          <div className="workspace-tab-add">
            <button className="icon" type="button" aria-label={t("New tab", "新しいタブ")} title={t("New tab", "新しいタブ")} onClick={() => openPanel(NEW_PANEL)}>
              <Plus size={14} />
            </button>
          </div>
        )}
      </div>
      <div className={`workspace-caption ${tab === DETAILS_PANEL ? "of-details" : ""}`}>
        <button
          className="icon mobile-back"
          aria-label={t("Back to conversation", "会話に戻る")}
          title={t("Back to conversation", "会話に戻る")}
          onClick={props.onHide}
        >
          <ArrowLeft size={14} />
        </button>
        <span title={props.cwd || undefined}>
          {props.projectName || props.cwd.split(/[\\/]/).filter(Boolean).at(-1) ||
            t("No project selected", "プロジェクトが選択されていません")}
        </span>
        <button
          className="icon"
          aria-label={t("Refresh workspace", "作業パネルを更新")}
          title={t("Refresh workspace", "作業パネルを更新")}
          disabled={!props.connected || !props.cwd || busy}
          onClick={() => {
            props.onRefresh();
            for (const file of filesRef.current) void reconcile(file.path);
            for (const path of expanded) void loadDirectory(path);
          }}
        >
          <RefreshCw size={14} />
        </button>

        <div className="workspace-caption-more">
          <button
            ref={captionMenuButton}
            className="icon"
            type="button"
            aria-label={t("More workspace actions", "作業パネルのその他の操作")}
            title={t("More workspace actions", "作業パネルのその他の操作")}
            aria-haspopup="menu"
            aria-expanded={captionMenu}

            disabled={!props.connected || !props.cwd || !props.sessionID || busy}
            onClick={() => setCaptionMenu((value) => !value)}
          >
            <MoreHorizontal size={14} />
          </button>
          {captionMenu && (
            <div
              ref={captionMenuList}
              className="workspace-tab-menu workspace-caption-menu"
              role="menu"
              aria-label={t("More workspace actions", "作業パネルのその他の操作")}
            >
              <button
                role="menuitem"
                type="button"
                tabIndex={-1}
                className="danger"
                aria-label={t("Restore files to before this thread", "ファイルをスレッド開始前に戻す")}
                disabled={!props.connected || !props.cwd || !props.sessionID || busy}
                onClick={() => {
                  setCaptionMenu(false);
                  setCheckpointRestoreOpen(true);
                }}
              >
                <Undo2 size={13} />
                <span>{t("Restore files to before this thread…", "ファイルをスレッド開始前に戻す…")}</span>
              </button>
            </div>
          )}
        </div>
      </div>
      {checkpointRestoreOpen && <CheckpointRestoreDialog
        sessionID={props.sessionID}
        cwd={props.cwd}
        blockedReason={hasUnresolvedEditorState
          ? t("Save or discard open editor changes and resolve conflicts before restoring files.", "ファイルを復元する前に、開いている編集内容を保存または破棄し、競合を解決してください。")
          : undefined}
        onClose={() => setCheckpointRestoreOpen(false)}
        onApplied={() => {
          props.onRefresh();
          for (const file of filesRef.current) void reconcile(file.path);
          for (const directory of expanded) void loadDirectory(directory);
        }}
      />}
      {error && (
        <div className="workspace-error" role="alert">
          {error}
        </div>
      )}

      {props.error && props.connected && !(tab === DETAILS_PANEL && props.error.kind === "not-git") && (
        <div className="workspace-error workspace-failure" role="alert">
          <AlertCircle size={14} aria-hidden="true" />
          <p>{workspaceFailureText(props.error, t)}</p>
          {canRetryWorkspaceFailure(props.error) && (
            <button type="button" className="text-button" disabled={props.loading} onClick={props.onRefresh}>
              {t("Retry", "再試行")}
            </button>
          )}
        </div>
      )}
      {recoveryError && (
        <div className="workspace-error" role="status">{language === "ja" ? ({ "Secure crash recovery is unavailable. Unsaved edits may be lost if the app closes.": "安全なクラッシュ復旧を利用できません。アプリを閉じると未保存の編集が失われる場合があります。", "Secure crash recovery could not save this draft. Unsaved edits may be lost if the app closes.": "安全なクラッシュ復旧に下書きを保存できません。アプリを閉じると未保存の編集が失われる場合があります。", "The file was saved, but secure recovery is unavailable. Existing recovery copies could not be checked or removed.": "ファイルは保存されましたが、安全な復旧を利用できないため、復旧用コピーの有無の確認や削除はできませんでした。", "The file was saved, but its encrypted recovery copy could not be removed.": "ファイルは保存されましたが、暗号化された復旧用コピーを削除できませんでした。", "The encrypted recovery draft could not be deleted.": "暗号化された復旧用下書きを削除できませんでした。" } as Record<string, string>)[recoveryError] || recoveryError : recoveryError}</div>
      )}
      {gitLockMessage && <p className="capability-note" role="status">{gitLockMessage}</p>}
      {workingTreeLock && (
        <div className="capability-note" role="status">
          <p>
            {workingTreeLock.phase === "unknown" ? t("Git operation result unknown.", "Git操作の結果を確認できません。") : t("Git operation in progress.", "Git操作を実行中です。")}{" "}
            {workingTreeLock.detail} Workspace: {workingTreeLock.cwd}
          </p>
          {workingTreeLock.phase === "unknown" && props.connected && (
            <button className="secondary" disabled={recheckingGitLock} onClick={() => void recheckWorkingTree()}>
              {recheckingGitLock ? t("Checking Git status…", "Gitの状態を確認中…") : t("Recheck Git status", "Gitの状態を再確認")}
            </button>
          )}
        </div>
      )}
      {tab === DETAILS_PANEL && detailsPlace === "tab" ? props.visible && props.details?.render(openPanel) : !props.connected ? (
        <div className="workspace-empty">
          <Folder size={26} />
          <h2>{t("Your workspace", "作業パネル")}</h2>
          <p>{t("Connect a server to open your workspace.", "作業パネルを開くにはサーバーに接続してください。")}</p>
          {props.onConnect && (
            <button type="button" className="secondary" onClick={props.onConnect}>
              {t("Connect a server", "サーバーに接続")}
            </button>
          )}
        </div>
      ) : tab.startsWith(SITE_PREFIX) ? null : tab === NEW_PANEL || !panelTabs.length || !props.cwd ? launcher : (
        <div
          className={`workspace-content ${tab === "Files" || tab.startsWith("Editor:") ? "editing-workspace" : ""} ${tab === "Files" ? "files-list" : ""}`}
        >
          {pendingRecovery.length > 0 && (
            <section className="git-confirm" aria-label={t("Crash recovery drafts", "復旧用下書き")}>
              <strong>{t("Encrypted recovery drafts", "暗号化された復旧用下書き")}</strong>
              {pendingRecovery.map((record) => (
                <div key={record.id}>
                  <span>{record.path}</span>
                  <button className="secondary" onClick={() => {
                    setRecovering(record);
                    openPanel("Files");
                    void open(record.path);
                  }}>{t("Review", "確認")}</button>
                  <button className="secondary" onClick={() => void discardRecovery(record)}>{t("Discard", "破棄")}</button>
                </div>
              ))}
              <small>{t("Drafts expire after 7 days. Recovery compares the draft with the current server file.", "下書きは7日後に期限切れになります。復旧時に現在のサーバーファイルと比較します。")}</small>
            </section>
          )}
          {tab === "Files" || tab.startsWith("Editor:") ? (
            <>
              {tab === "Files" && <>
              {closing && (
                <div
                  className="git-confirm"
                  role="region"
                  aria-label={t("Confirm discard file edits", "ファイルの未保存変更の破棄を確認")}
                >
                  <p>{t(`Discard unsaved edits to ${closing}?`, `${closing}の未保存の編集を破棄しますか？`)}</p>
                  <div>
                    <button
                      className="secondary"
                      onClick={() => setClosing("")}
                    >
                      {t("Keep editing", "編集を続ける")}
                    </button>
                    <button
                      className="primary"
                      onClick={() => close(closing, true)}
                    >
                      {t("Discard and close", "破棄して閉じる")}
                    </button>
                  </div>
                </div>
              )}
              <form
                className="file-open"
                onSubmit={(event) => {
                  event.preventDefault();
                  void open(path);
                }}
              >
                <input
                  aria-label={t("Relative file path", "相対ファイルパス")}
                  placeholder={t("Open file by path", "パスを指定してファイルを開く")}
                  value={path}
                  onChange={(event) => setPath(event.target.value)}
                />
                <button
                  className="icon"
                  aria-label={t("Open file", "ファイルを開く")}
                  title={t("Open file", "ファイルを開く")}
                  disabled={busy || !path.trim()}
                >
                  <ArrowRight size={14} />
                </button>
              </form>
              <div className="file-tree-actions" aria-label={t("File actions", "ファイル操作")}>
                <button className="secondary" type="button" aria-label={t("New file", "新しいファイル")} disabled={!props.connected || !props.cwd || busy} onClick={() => startFileOperation("create-file")}>
                  <FilePlus2 size={14} />{t("New file", "新しいファイル")}
                </button>
                <button className="secondary" type="button" aria-label={t("New folder", "新しいフォルダ")} disabled={!props.connected || !props.cwd || busy} onClick={() => startFileOperation("create-folder")}>
                  <FolderPlus size={14} />{t("New folder", "新しいフォルダ")}
                </button>

                {selectedTreeEntry && !selectedTreeEntry.directory && (
                  <button className="secondary" type="button" aria-label={t("Rename file", "名前を変更")} title={t(`Rename ${selectedTreeEntry.name}`, `${selectedTreeEntry.name}の名前を変更`)} disabled={!props.connected || !props.cwd || busy} onClick={() => startFileOperation("rename-file")}>
                    <Pencil size={14} />{t("Rename file", "名前を変更")}
                  </button>
                )}
              </div>
              {fileOperation && (
                <form className="file-operation-form" onSubmit={(event) => void submitFileOperation(event)}>
                  <label htmlFor="workspace-file-operation-name">{fileOperation.action === "create-file" ? t("New file name", "新しいファイル名") : fileOperation.action === "create-folder" ? t("New folder name", "新しいフォルダ名") : t("New file name", "新しいファイル名")}</label>
                  <div>
                    <input id="workspace-file-operation-name" aria-label={fileOperation.action === "create-folder" ? t("New folder name", "新しいフォルダ名") : t("New file name", "新しいファイル名")} autoComplete="off" value={fileOperation.name} onChange={(event) => setFileOperation((value) => value ? { ...value, name: event.target.value, error: "" } : null)} />
                    <button className="primary" disabled={busy || !fileOperation.name.trim()}>{busy ? t("Working…", "処理中…") : fileOperation.action === "rename-file" ? t("Rename", "名前を変更") : t("Create", "作成")}</button>
                    <button className="secondary" type="button" disabled={busy} onClick={() => setFileOperation(null)}>{t("Cancel", "キャンセル")}</button>
                  </div>
                  {fileOperation.error && <p className="workspace-error" role="alert">{fileOperation.error}</p>}
                </form>
              )}
              <div className="file-tree" aria-label={t("File tree", "ファイルツリー")}>
                {!props.connected ? <p className="subtle">{t("Connect to view files.", "ファイルを表示するには接続してください。")}</p> : !props.cwd ? <p className="subtle">{t("Choose a workspace to view files.", "ファイルを表示する作業フォルダを選択してください。")}</p> : <>{rootTreeState === "loading" && <p className="subtle" role="status">{t("Loading files…", "ファイルを読み込み中…")}</p>}
                {rootTreeState === "failed" && <div className="subtle" role="status"><p>{t("Could not load the file list.", "ファイル一覧を読み込めませんでした。")} {rootTreeError}</p><button className="text-button" onClick={() => void loadDirectory("")}>{t("Retry", "再試行")}</button></div>}
                {rootTreeState === "ready" && <>{tree("")}{!entries[""]?.length ? <p className="subtle">{t("No files in this directory.", "このフォルダにはファイルがありません。")}</p> : !current && <p className="subtle editor-placeholder">{t("Choose a file to open it in its own tab.", "ファイルを選ぶと別のタブで開きます。")}</p>}</>}</>}
              </div>
              {files.length > 0 && <div className="file-tabs">
                {files.map((file) => (
                  <div
                    className={
                      file.path === selected ? "file-tab active" : "file-tab"
                    }
                    key={file.path}
                  >
                    <button
                      title={file.path}
                      onClick={() => setSelected(file.path)}
                    >
                      {file.path.split(/[\\/]/).at(-1)}
                      {file.draft !== file.base ? " •" : ""}
                    </button>
                    <button
                      className="icon"
                      aria-label={t(`Close ${file.path}`, `${file.path}を閉じる`)}
                      disabled={file.saving}
                      onClick={() => close(file.path)}
                    >
                      <X size={12} />
                    </button>
                  </div>
                ))}
              </div>}
              </>}
              {current && (tab === "Files" || tab === `Editor:${current.path}`) ? (
                <>
                  {recovering?.path === current.path && (
                    <section className="git-confirm" aria-label={t("Review recovered draft", "復旧した下書きを確認")}>
                      <p>{t(`Review the encrypted draft from ${new Date(recovering.updatedAt).toLocaleString()} before applying it.`, `${new Date(recovering.updatedAt).toLocaleString()}の暗号化された下書きを確認してから適用してください。`)}</p>
                      {recovering.etag !== current.etag && <p>{t("The server file changed. Recovery will use a three-way merge and keep unresolved conflicts visible.", "サーバー側のファイルが変更されています。復旧時に三者マージを行い、未解決の競合を表示します。")}</p>}
                      <div>
                        <button className="primary" disabled={current.missing} onClick={() => recoverDraft(recovering)}>{t("Recover and merge", "復旧してマージ")}</button>
                        <button className="secondary" onClick={() => void discardRecovery(recovering)}>{t("Discard recovery draft", "復旧用下書きを破棄")}</button>
                      </div>
                    </section>
                  )}
                  <div className="editor-toolbar">
                    <span title={current.path}>{current.path}</span>
                    <label>
                      <input
                        type="checkbox"
                        checked={autosave}
                        onChange={(event) => setAutosave(event.target.checked)}
                      />
                      {t("Autosave", "自動保存")}
                    </label>
                    <button
                      className="icon"
                      aria-label={
                        current.saveState === "retryable-error" ||
                        current.saveState === "conflict" ||
                        current.saveState === "auth-error" ||
                        current.saveState === "rejected"
                          ? t("Retry save file", "ファイルの保存を再試行")
                          : t("Save file", "ファイルを保存")
                      }
                      title={
                        current.saveState === "retryable-error" ||
                        current.saveState === "conflict" ||
                        current.saveState === "auth-error" ||
                        current.saveState === "rejected"
                          ? t("Retry save", "保存を再試行") + ` (${shortcutLabel("Mod+S", platformInfo().input)})`
                          : t("Save", "保存") + ` (${shortcutLabel("Mod+S", platformInfo().input)})`
                      }
                      disabled={
                        !props.connected ||
                        current.missing ||
                        gitWorkingTreeLocked ||
                        !canManualSave(
                          current.saveState,
                          current.draft !== current.base,
                          !!current.conflicts.length,
                        )
                      }
                      onClick={() => void save(current.path)}
                    >
                      <Save size={15} />
                    </button>
                  </div>
                  {gitWorkingTreeLocked && (
                    <p className="capability-note" role="status">
                      {t("Git is checking the working tree. Editing and autosave are paused until the operation completes.", "Gitが作業ツリーを確認しています。操作が完了するまで編集と自動保存は停止します。")}
                    </p>
                  )}
                  {current.conflicts.map((conflict) => (
                    <div className="merge-conflict" key={conflict.id}>
                      <strong>{t(`Conflicting edit ${conflict.id}`, `競合する編集 ${conflict.id}`)}</strong>
                      <details>
                        <summary>{t("Compare both versions", "両方の内容を比較")}</summary>
                        <h4>{t("Your edit", "自分の編集")}</h4>
                        <pre>{conflict.local}</pre>
                        <h4>{t("Server update", "サーバー側の更新")}</h4>
                        <pre>{conflict.server}</pre>
                        <h4>{t("Common base", "共通の元ファイル")}</h4>
                        <pre>{conflict.base}</pre>
                      </details>
                      <div>
                        <button
                          className="secondary"
                          onClick={() => resolve(conflict, "local")}
                        >
                          {t("Keep mine", "自分の編集を使う")}
                        </button>
                        <button
                          className="secondary"
                          onClick={() => resolve(conflict, "server")}
                        >
                          {t("Use server", "サーバー側を使う")}
                        </button>
                        <button
                          className="secondary"
                          onClick={() => resolve(conflict, "both")}
                        >
                          {t("Keep both", "両方を残す")}
                        </button>
                      </div>
                    </div>
                  ))}
                  <div className="code-editor">
                    <pre
                      className="editor-lines"
                      ref={numbers}
                      aria-hidden="true"
                    >
                      {current.draft
                        .split("\n")
                        .map((_, index) => index + 1)
                        .join("\n") + "\n"}
                    </pre>
                    <div className="editor-source">
                      <pre
                        className="editor-highlight"
                        ref={highlight}
                        aria-hidden="true"
                      >
                        <SyntaxHighlight content={current.draft + "\n"} path={current.path} />
                      </pre>
                      <textarea
                        ref={editor}
                        aria-label={t(`Edit ${current.path}`, `${current.path}を編集`)}
                        spellCheck={false}
                        value={current.draft}
                        readOnly={!!current.conflicts.length || current.missing || gitWorkingTreeLocked}
                        onChange={(event) => {
                          const revisionKey = JSON.stringify([
                            identity,
                            current.path,
                          ]);
                          saveRetries.current.delete(revisionKey);
                          saveRevisions.current.set(
                            revisionKey,
                            (saveRevisions.current.get(revisionKey) || 0) + 1,
                          );
                          replaceFile(current.path, (file) => ({
                            ...file,
                            draft: event.target.value,
                            saveState:
                              file.saveState === "auth-error" ||
                              file.saveState === "rejected"
                                ? file.saveState
                                : "dirty",
                            status:
                              file.saveState === "auth-error" ||
                              file.saveState === "rejected"
                                ? file.status
                                : "Unsaved edits",
                          }));
                        }}
                        onScroll={(event) => {
                          const target = event.currentTarget;
                          if (highlight.current) {
                            highlight.current.scrollTop = target.scrollTop;
                            highlight.current.scrollLeft = target.scrollLeft;
                          }
                          if (numbers.current)
                            numbers.current.scrollTop = target.scrollTop;
                          replaceFile(current.path, (file) => ({
                            ...file,
                            scroll: target.scrollTop,
                          }));
                        }}
                      />
                    </div>
                  </div>
                  <div className="editor-status" role="status">
                    {language === "ja" ? ({ "Updated from server": "サーバーの内容に更新済み", "Merged server changes · unsaved": "サーバーの変更を統合済み・未保存", "Resolve recovered draft conflicts": "復旧した下書きの競合を解決してください", "Recovered draft matches server": "復旧した下書きはサーバーと一致", "Recovered local draft · unsaved": "下書きを復旧済み・未保存", "Saved": "保存済み", "Unsaved edits": "未保存の編集", "Saving…": "保存中…", "Checking latest version…": "最新のバージョンを確認中…", "Resolve conflicting edits": "競合する編集を解決してください", "Conflict resolved · unsaved": "競合を解決済み・未保存", "Connection restored; checking the latest server version before saving.": "接続が復旧しました。保存前に最新バージョンを確認しています。", "This file is missing on the current branch. Your edits are retained and saving is disabled.": "現在のブランチにこのファイルはありません。編集内容は保持され、保存は無効になっています。", "Server changed again. Save will recheck after resolution.": "サーバー側が再び変更されました。競合を解決した後、保存時に再確認します。" } as Record<string, string>)[current.status] || current.status : current.status}
                    {current.draft !== current.base && !current.conflicts.length
                      ? ` · ${shortcutLabel("Mod+S", platformInfo().input)} ` + t("to save", "で保存")
                      : ""}
                  </div>
                </>
              ) : tab !== "Files" ? (
                <p className="subtle editor-placeholder">
                  {t("Choose a file from the Files tab to edit it.", "ファイルタブでファイルを選ぶと編集できます。")}
                </p>
              ) : null}
            </>
          ) : tab.startsWith("Diff:") ? (
            <>
              <div className="pane-heading">
                <h2>{t("Working changes", "作業中の変更")}</h2>
                <span>{t(`${props.changes.length} files`, `${props.changes.length}ファイル`)}</span>
              </div>
              <div className="diff-file-tabs">
                <button
                  className={!diffPath ? "active" : ""}
                  onClick={() => openPanel("Diff:*")}
                >
                  {t("All changes", "すべての変更")}
                </button>
                {props.changes.map((change) => (
                  <button
                    key={change.path}
                    title={change.path}
                    className={diffPath === change.path ? "active" : ""}
                    onClick={() => {
                      setDiffScroll(0);
                      openPanel(`Diff:${change.path}`);
                    }}
                  >
                    {middlePath(change.path, 40)}
                  </button>
                ))}
              </div>
              {diffPath && props.changes.some((change) => change.path === diffPath) && (
                <ProposalBar
                  key={JSON.stringify([props.server, props.cwd, props.sessionID, diffPath])}
                  path={diffPath}
                  cwd={props.cwd}
                  sessionID={props.sessionID}
                  version={props.version}
                  diff={visibleDiff}
                  onRestored={props.onRefresh}
                />
              )}
              {visibleDiff ? (
                <DiffReview
                  key={JSON.stringify([props.server, props.sessionID])}
                  initialScroll={diffScroll}
                  onScroll={setDiffScroll}
                  sessionID={props.sessionID}
                  diff={props.diff}
                  visibleDiff={visibleDiff}
                  version={props.version}
                  onReply={props.onReply}
                />
              ) : !untrackedFiles.length ? (
                <p className="subtle">{t("No unstaged changes to display.", "表示する未ステージの変更はありません。")}</p>
              ) : null}
              {untrackedFiles.map((change, index) => <UntrackedPreview auto={index < UNTRACKED_PREVIEWS} key={JSON.stringify([props.server, props.cwd, props.sessionID, change.path])} path={change.path} cwd={props.cwd} sessionID={props.sessionID} version={props.version} onOpenFolder={(folder) => { const parts = folder.replace(/\\/g, "/").split("/").filter(Boolean); const ancestors = parts.map((_, index) => parts.slice(0, index + 1).join("/")); setExpanded((value) => [...new Set([...value, ...ancestors])]); openPanel("Files"); for (const ancestor of ancestors) void loadDirectory(ancestor); }} />)}
            </>
          ) : tab === "Shell" && panelTabs.includes("Shell") ? (
            <Suspense
              fallback={
                <p className="subtle" role="status">
                  {t("Loading terminal…", "ターミナルを読み込み中…")}
                </p>
              }
            >
              <ShellPanel
                cwd={props.cwd}
                sessionID={props.sessionID}
                server={props.server}
                visible={props.visible && tab === "Shell"}
              />
            </Suspense>
          ) : tab === "Git" && panelTabs.includes("Git") ? (
            <GitPanel
              server={props.server}
              cwd={props.cwd}
              sessionID={props.sessionID}
              version={props.version}
              visible={props.visible && tab === "Git"}
              hasDirty={files.some(
                (file) => file.draft !== file.base || !!file.conflicts.length,
              )}
              hasSaving={files.some((file) => file.saving)}
              onChanged={() => {
                props.onRefresh();
                for (const file of filesRef.current) void reconcile(file.path);
              }}
            />
          ) : tab === "GitHub" && panelTabs.includes("GitHub") ? (
            <GithubPanel
              cwd={props.cwd}
              sessionID={props.sessionID}
              version={props.version}
              visible={props.visible && tab === "GitHub"}
            />
          ) : tab === "Worktrees" && panelTabs.includes("Worktrees") ? (
            <WorktreesPanel
              cwd={props.cwd}
              sessionID={props.sessionID}
              version={props.version}
              visible={props.visible && tab === "Worktrees"}
            />
          ) : tab === "Workflows" && panelTabs.includes("Workflows") ? (
            <WorkflowsPanel
              cwd={props.cwd}
              sessionID={props.sessionID}
              version={props.version}
              visible={props.visible && tab === "Workflows"}
              onOpenSession={props.onOpenSession}
            />
          ) : null}
        </div>
      )}
      {props.connected && panelTabs.filter((value) => value.startsWith(SITE_PREFIX)).map((value) => <SitePanel key={value}
        address={value.slice(SITE_PREFIX.length)} server={props.server} hidden={tab !== value} onNavigate={(address) => moveSite(value, address)} />)}
    </aside>
  );
}

