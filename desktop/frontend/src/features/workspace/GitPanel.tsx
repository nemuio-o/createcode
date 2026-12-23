import { useI18n } from "../../i18n";
import { useEffect, useRef, useState } from "react";
import { ChevronRight, GitBranch, RefreshCw } from "lucide-react";
import { APIError, isNotGitRepository, json, query } from "../../api";
import {
  acquireWorkingTreeLock,
  releaseWorkingTreeLock,
  updateWorkingTreeLock,
} from "./workingTreeLock";
import type { WorkingTreeLock } from "./workingTreeLock";
type FileStatus = {
  Path: string;
  OrigPath: string;
  Index: number;
  Worktree: number;
};
type RepoStatus = {
  state: string;
  Branch: string;
  Upstream: string;
  Ahead: number;
  Behind: number;
  Files: FileStatus[] | null;
};
type Commit = { hash: string; subject: string; author: string; date: string };
type StageHunk = {
  Header: string;
  Lines: Array<{ Kind: "context" | "add" | "delete"; Text: string }>;
};
type StageHunkPreview = {
  Available: boolean;
  Reason?: string;
  Path: string;
  Layer: "worktree" | "index";
  State: string;
  Hunks: StageHunk[];
};
type Action = {
  action: string;
  paths?: string[];
  path?: string;
  hunks?: number[];
  message?: string;
  branch?: string;
  revision?: string;
  all?: boolean;
  expectedState: string;
  confirmed?: boolean;
};
const errorText = (error: unknown) =>
  error instanceof Error ? error.message : String(error);
function fileStatusLabel(file: FileStatus) {
  const index = String.fromCharCode(file.Index);
  const worktree = String.fromCharCode(file.Worktree);
  if (index === "?" && worktree === "?") return "Untracked";
  if (["DD", "AU", "UD", "UA", "DU", "AA", "UU"].includes(index + worktree)) return "Conflict";
  const labels: Record<string, string> = { M: "Modified", A: "Added", D: "Deleted", R: "Renamed", C: "Copied", T: "Type changed" };
  const staged = labels[index];
  const unstaged = labels[worktree];
  return staged && unstaged ? `Staged ${staged.toLowerCase()} · ${unstaged.toLowerCase()}` : staged ? `Staged ${staged.toLowerCase()}` : unstaged || "Changed";
}
function fileStatusJapanese(file: FileStatus) {
  const index = String.fromCharCode(file.Index);
  const worktree = String.fromCharCode(file.Worktree);
  if (index === "?" && worktree === "?") return "未追跡";
  if (["DD", "AU", "UD", "UA", "DU", "AA", "UU"].includes(index + worktree)) return "競合";
  const labels: Record<string, string> = { M: "変更", A: "追加", D: "削除", R: "名前変更", C: "コピー", T: "種類変更" };
  const staged = labels[index];
  const unstaged = labels[worktree];
  return staged && unstaged ? `ステージ済み: ${staged} · 未ステージ: ${unstaged}` : staged ? `ステージ済み: ${staged}` : unstaged || "変更";
}
export default function GitPanel({
  server,
  cwd,
  sessionID,
  version,
  visible,
  hasDirty,
  hasSaving,
  onChanged,
}: {
  server: string;
  cwd: string;
  sessionID: string;
  version: number;
  visible: boolean;
  hasDirty: boolean;
  hasSaving: boolean;
  onChanged: () => void;
}) {
  const { t, language } = useI18n();
  const [status, setStatus] = useState<RepoStatus>();
  const [branches, setBranches] = useState<string[]>([]);
  const [history, setHistory] = useState<Commit[]>([]);
  const [cursor, setCursor] = useState("");
  const [message, setMessage] = useState("");
  const [commitAll, setCommitAll] = useState(false);
  const [selectedPaths, setSelectedPaths] = useState<string[]>([]);
  const [stagePreview, setStagePreview] = useState<StageHunkPreview>();
  const [selectedHunks, setSelectedHunks] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [output, setOutput] = useState("");
  const [pending, setPending] = useState<Action>();
  const [snapshot, setSnapshot] = useState<RepoStatus>();
  const [revision, setRevision] = useState("");
  const [historicalPath, setHistoricalPath] = useState("");
  const [historicalContent, setHistoricalContent] = useState("");
  const [viewedPath, setViewedPath] = useState("");
  const cwdRef = useRef(cwd);
  cwdRef.current = cwd;
  const serverRef = useRef(server);
  serverRef.current = server;
  const hasDirtyRef = useRef(hasDirty);
  hasDirtyRef.current = hasDirty;
  const hasSavingRef = useRef(hasSaving);
  hasSavingRef.current = hasSaving;
  const epochRef = useRef(0);
  const identity = JSON.stringify([server, cwd, sessionID]);
  const previousIdentity = useRef(identity);
  if (previousIdentity.current !== identity) {
    previousIdentity.current = identity;
    epochRef.current++;
  }
  const attempt = useRef({ signature: "", key: "" });
  async function refresh(loadHistory = true) {
    const target = cwd;
    const epoch = epochRef.current;
    try {
      const [s, b, h] = await Promise.all([
        json<RepoStatus>("/git/status" + query({ cwd, sessionID })),
        json<{ items: string[] }>("/git/branches" + query({ cwd, sessionID })),
        loadHistory
          ? json<{ items: Commit[] | null; nextCursor: string }>(
              "/git/history" + query({ cwd, sessionID, limit: "30" }),
            )
          : Promise.resolve(undefined),
      ]);
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
      setStatus(s);
      setBranches(b.items || []);
      if (h) {
        setHistory(h.items || []);
        setCursor(h.nextCursor || "");
      }
    } catch (error) {
      if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
        setError(isNotGitRepository(error) ? "This workspace is not a Git repository." : errorText(error));
    }
  }
  useEffect(() => {
    setBusy(false);
    setStatus(undefined);
    setBranches([]);
    setHistory([]);
    setPending(undefined);
    setRevision("");
    setHistoricalContent("");
    setError("");
    setOutput("");
    setSelectedPaths([]);
    setStagePreview(undefined);
    setSelectedHunks([]);
    if (visible) void refresh();
  }, [server, cwd, sessionID]);
  useEffect(() => {
    if (visible) void refresh(history.length === 0);
  }, [visible, version]);
  async function execute(action: Action, alreadyLocked = false): Promise<"success" | "failure" | "unknown"> {
    if (busy && !alreadyLocked) return "failure";
    const target = cwd;
    const epoch = epochRef.current;
    setBusy(true);
    setError("");
    setOutput("");
    const signature = JSON.stringify([cwd, action]);
    if (attempt.current.signature !== signature)
      attempt.current = { signature, key: crypto.randomUUID() };
    try {
      const value = await json<{ status: RepoStatus; output: string }>(
        "/git/action",
        "POST",
        { cwd, sessionID, ...action },
        { "Idempotency-Key": attempt.current.key },
      );
      attempt.current = { signature: "", key: "" };
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return "success";
      setStatus(value.status);
      setOutput(value.output || "Operation completed.");
      setPending(undefined);
      setSelectedPaths([]);
      if (action.action === "commit") setMessage("");
      await refresh();
      onChanged();
      return "success";
    } catch (error) {
      const outcome =
        error instanceof APIError &&
        error.reachable &&
        error.status < 500 &&
        error.status !== 408
          ? "failure"
          : "unknown";
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return outcome;
      if (error instanceof APIError && error.payload?.state)
        setStatus(error.payload.state as RepoStatus);
      setError(errorText(error));
      setPending(undefined);
      await refresh();
      onChanged();
      return outcome;
    } finally {
      if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
        setBusy(false);
    }
  }
  async function reviewStageHunks(path: string, layer: "worktree" | "index") {
    if (!status || busy) return;
    if (hasSavingRef.current || hasDirtyRef.current) {
      setError(t("Save or explicitly discard your unsaved editor changes before reviewing hunks to stage.", "ステージする変更を確認する前に、エディターの未保存の変更を保存するか破棄してください。"));
      return;
    }
    const target = cwd;
    const epoch = epochRef.current;
    setBusy(true);
    setError("");
    setStagePreview(undefined);
    setSelectedHunks([]);
    try {
      const preview = await json<StageHunkPreview>(
        "/git/stage-preview" + query({ cwd, sessionID, path, layer, expectedState: status.state }),
      );
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
      setStagePreview(preview);
      if (!preview.Available) setError(preview.Reason || "No stageable hunks are available.");
    } catch (error) {
      if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
        setError(errorText(error));
    } finally {
      if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
        setBusy(false);
    }
  }
  async function executeStageHunks(action: Action): Promise<"success" | "failure" | "unknown"> {
    const target = cwd;
    const epoch = epochRef.current;
    setError("");
    setOutput("");
    const signature = JSON.stringify([cwd, action]);
    if (attempt.current.signature !== signature)
      attempt.current = { signature, key: crypto.randomUUID() };
    try {
      const value = await json<{ status: RepoStatus; output: string }>(
        "/git/stage-hunks",
        "POST",
        {
          cwd,
          sessionID,
          path: action.path,
          hunks: action.hunks,
          expectedState: action.expectedState,
          confirmed: action.confirmed,
        },
        { "Idempotency-Key": attempt.current.key },
      );
      attempt.current = { signature: "", key: "" };
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return "success";
      setStatus(value.status);
      setOutput(value.output || "Selected hunks staged.");
      setPending(undefined);
      setStagePreview(undefined);
      setSelectedHunks([]);
      setSelectedPaths([]);
      await refresh();
      onChanged();
      return "success";
    } catch (error) {
      const outcome = error instanceof APIError && error.reachable && error.status < 500 && error.status !== 408
        ? "failure"
        : "unknown";
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return outcome;
      setError(errorText(error));
      setPending(undefined);
      await refresh();
      onChanged();
      return outcome;
    }
  }
  async function prepare(input: Omit<Action, "expectedState">) {
    if (!status || busy) return;
    const target = cwd;
    const epoch = epochRef.current;
    const protectsWorkingTree = ["switch", "restore", "pull", "stash"].includes(input.action);
    const requiresCleanEditor = protectsWorkingTree || input.action === "stage-hunks";
    if (requiresCleanEditor && hasSavingRef.current) {
      setError(t("A file save is still in progress. Wait for it to finish, then review the Git operation again.", "ファイルを保存中です。終わってから、Git の操作をもう一度確認してください。"));
      return;
    }
    if (
      hasDirty &&
      requiresCleanEditor
    ) {
      setError(
        "Save or explicitly discard your unsaved editor changes before changing the working tree.",
      );
      return;
    }
    setError("");
    try {
      const current = await json<RepoStatus>("/git/status" + query({ cwd, sessionID }));
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
      if (current.state !== status.state) {
        setStatus(current);
        setError(
          "The repository changed. Review the refreshed state and try again.",
        );
        onChanged();
        return;
      }
      if (input.action === "stage-hunks" && stagePreview?.State !== current.state) {
        setStatus(current);
        setStagePreview(undefined);
        setSelectedHunks([]);
        setError(t("The unstaged diff changed after review. Refresh and select the hunks again before staging.", "確認したあとに差分が変わりました。更新して、ステージする変更を選び直してください。"));
        onChanged();
        return;
      }
      const action = { ...input, expectedState: current.state };
      if (
        ["push", "restore", "stash", "pull"].includes(action.action) ||
        (action.action === "commit" && action.all) ||
        action.action === "switch" ||
        action.action === "stage-hunks"
      ) {
        setSnapshot(current);
        setPending(action);
      } else await execute(action);
    } catch (error) {
      setError(errorText(error));
    }
  }
  async function confirmPending() {
    if (!pending || busy) return;
    const action = pending;
    const target = cwd;
    const epoch = epochRef.current;
    const protectsWorkingTree = ["switch", "restore", "pull", "stash", "stage-hunks"].includes(action.action);
    const operationLock: WorkingTreeLock | undefined = protectsWorkingTree
      ? {
          server,
          cwd: target,
          operationId: crypto.randomUUID(),
          action: action.action,
          phase: "running",
          detail: `Checking the working tree before ${action.action}.`,
        }
      : undefined;
    if (protectsWorkingTree && hasDirtyRef.current) {
      setPending(undefined);
      setSnapshot(undefined);
      setError(t("New unsaved editor changes were found. Save or explicitly discard them, then review the Git operation again.", "エディターに未保存の変更があります。保存するか破棄してから、Git の操作をもう一度確認してください。"));
      return;
    }
    if (protectsWorkingTree && hasSavingRef.current) {
      setPending(undefined);
      setSnapshot(undefined);
      setError(t("A file save is still in progress. Wait for it to finish, then review the Git operation again.", "ファイルを保存中です。終わってから、Git の操作をもう一度確認してください。"));
      return;
    }
    if (operationLock && !acquireWorkingTreeLock(operationLock)) {
      setPending(undefined);
      setSnapshot(undefined);
      setError(t("A Git operation is already protecting this working tree. Review its status before starting another.", "別の Git の操作がこの作業フォルダを使っています。その状態を確認してから始めてください。"));
      return;
    }
    setBusy(true);
    setError("");
    let preserveLock = false;
    try {
      const current = await json<RepoStatus>("/git/status" + query({ cwd: target, sessionID }));
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
      if (protectsWorkingTree && hasDirtyRef.current) {
        setStatus(current);
        setPending(undefined);
        setSnapshot(undefined);
        setError(t("New unsaved editor changes were found. Save or explicitly discard them, then review the Git operation again.", "エディターに未保存の変更があります。保存するか破棄してから、Git の操作をもう一度確認してください。"));
        return;
      }
      if (protectsWorkingTree && hasSavingRef.current) {
        setStatus(current);
        setPending(undefined);
        setSnapshot(undefined);
        setError(t("A file save is still in progress. Wait for it to finish, then review the Git operation again.", "ファイルを保存中です。終わってから、Git の操作をもう一度確認してください。"));
        return;
      }
      if (current.state !== action.expectedState) {
        setStatus(current);
        setPending(undefined);
        setSnapshot(undefined);
        setError(t("The repository changed after review. The operation was not run; review the refreshed state and try again.", "確認したあとにリポジトリが変わったため、操作は実行していません。更新後の状態を確認して、もう一度お試しください。"));
        onChanged();
        return;
      }
      setSnapshot(current);
      const confirmedAction = { ...action, expectedState: current.state, confirmed: true };
      const outcome = action.action === "stage-hunks"
        ? await executeStageHunks(confirmedAction)
        : await execute(confirmedAction, true);
      if (outcome === "unknown" && operationLock) {
        preserveLock = true;
        updateWorkingTreeLock(operationLock, {
          phase: "unknown",
          detail: `The ${action.action} response was lost. The working tree is locked until its current state can be fetched.`,
        });
        try {
          if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
          const observed = await json<RepoStatus>("/git/status" + query({ cwd: target, sessionID }));
          if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
          setStatus(observed);
          preserveLock = false;
          setError(t(`The ${action.action} response was lost. Current Git status was fetched; review the working tree before continuing.`, `${action.action} の応答を受け取れませんでした。今の Git の状態は取得しました。続ける前に作業フォルダを確認してください。`));
          onChanged();
        } catch {
          updateWorkingTreeLock(operationLock, {
            phase: "unknown",
            detail: `The ${action.action} result is unknown and Git status could not be fetched. Editing and saves remain locked.`,
          });
          if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
            setError(t(`The ${action.action} result is unknown and Git status could not be fetched. Editing and saves remain locked.`, `${action.action} の結果が分からず、Git の状態も取得できません。編集と保存はロックしたままです。`));
        }
      }
    } catch (error) {
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
      setPending(undefined);
      setSnapshot(undefined);
      setError(errorText(error));
      await refresh();
      onChanged();
    } finally {
      if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current) setBusy(false);
      if (operationLock && !preserveLock) releaseWorkingTreeLock(operationLock);
    }
  }
  async function show(hash: string, path = "") {
    const target = cwd;
    const epoch = epochRef.current;
    setBusy(true);
    setError("");
    try {
      const value = await json<{
        revision: string;
        content?: string;
        diff?: string;
      }>("/git/show" + query({ cwd, sessionID, revision: hash, path }));
      if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current) return;
      setRevision(value.revision);
      setHistoricalContent(value.content ?? value.diff ?? "");
      setViewedPath(path);
    } catch (error) {
      if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
        setError(errorText(error));
    } finally {
      if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
        setBusy(false);
    }
  }
  const files = status?.Files || [];
  const staged = files.filter((file) => file.Index !== 32 && file.Index !== 63);
  return (
    <div className="git-panel">
      <div className="pane-heading">
        <h2>
          <GitBranch size={14} />
          {status?.Branch || t("Git repository", "Gitリポジトリ")}
        </h2>
        <button
          className="icon"
          aria-label={t("Refresh Git status", "Gitの状態を更新")}
          disabled={busy}
          onClick={() => void refresh()}
        >
          <RefreshCw size={14} />
        </button>
      </div>
      {error && (
        <div className="workspace-error" role="alert">
          {language === "ja" ? ({ "A file save is still in progress. Wait for it to finish, then review the Git operation again.": "ファイルを保存中です。完了後にGit操作を再確認してください。", "New unsaved editor changes were found. Save or explicitly discard them, then review the Git operation again.": "エディターに新たな未保存の変更があります。保存または破棄してからGit操作を再確認してください。", "A Git operation is already protecting this working tree. Review its status before starting another.": "別のGit操作が作業ツリーを保護しています。新たなGit操作を始める前に状態を確認してください。", "The repository changed after review. The operation was not run; review the refreshed state and try again.": "確認後にリポジトリが変更されたため、操作は実行されていません。更新後の状態を確認して再試行してください。", "This workspace is not a Git repository.": "この作業フォルダはGitリポジトリではありません。" } as Record<string, string>)[error] || error : error}
        </div>
      )}
      {output && (
        <pre className="git-output" role="status">
          {output}
        </pre>
      )}
      {status && (
        <>
          <p className="capability-note">
            {status.Upstream || t("No upstream configured", "追跡先が設定されていません")} · {t(`${status.Ahead} ahead`, `${status.Ahead}件先行`)}
            · {t(`${status.Behind} behind`, `${status.Behind}件遅れ`)}
          </p>
          <div className="git-actions">
            {["fetch", "pull", "push"].map((action) => (
              <button
                className="secondary"
                key={action}
                disabled={busy || action === "pull" && !status.Upstream}
                title={action === "pull" && !status.Upstream ? t("Configure an upstream branch before pulling.", "プルする前に追跡先ブランチを設定してください。") : undefined}
                onClick={() => void prepare({ action })}
              >
                {language === "ja" ? ({ fetch: "フェッチ", pull: "プル", push: "プッシュ" } as Record<string, string>)[action] : action[0].toUpperCase() + action.slice(1)}
              </button>
            ))}
          </div>
          {!status.Upstream && <p className="capability-note">{t("Pull is unavailable until this branch has an upstream.", "このブランチに追跡先を設定するまでプルできません。")}</p>}
          <label className="git-field">
            {t("Switch branch", "ブランチを切り替える")}
            <select
              aria-label={t("Switch branch", "ブランチを切り替える")}
              value={status.Branch}
              disabled={busy}
              onChange={(event) =>
                void prepare({ action: "switch", branch: event.target.value })
              }
            >
              {branches.map((branch) => (
                <option key={branch}>{branch}</option>
              ))}
            </select>
          </label>
          <div className="pane-heading">
            <h2>{t("Working tree", "作業ツリー")}</h2>
            <span>{t(`${files.length} files`, `${files.length}ファイル`)}</span>
          </div>
          {files.map((file) => (
            <div className="git-file-entry" key={file.Path}>
              <label className="git-file">
                <input
                  type="checkbox"
                  checked={selectedPaths.includes(file.Path)}
                  onChange={(event) =>
                    setSelectedPaths((value) =>
                      event.target.checked
                        ? [...value, file.Path]
                        : value.filter((path) => path !== file.Path),
                    )
                  }
                />
                <span>{file.Path}</span>
                <code title={`Index: ${String.fromCharCode(file.Index)} · Working tree: ${String.fromCharCode(file.Worktree)}`}>{language === "ja" ? fileStatusJapanese(file) : fileStatusLabel(file)}</code>
              </label>
              {String.fromCharCode(file.Worktree) === "M" && (
                <button
                  className="text-button git-review-hunks"
                  disabled={busy || hasDirty || hasSaving}
                  onClick={() => void reviewStageHunks(file.Path, "worktree")}
                >
                  {t("Review unstaged hunks…", "未ステージのハンクを確認…")}
                </button>
              )}
              {String.fromCharCode(file.Index) === "M" && (
                <button
                  className="text-button git-review-hunks"
                  disabled={busy}
                  onClick={() => void reviewStageHunks(file.Path, "index")}
                >
                  {t("Review staged hunks", "ステージ済みハンクを確認")}
                </button>
              )}
            </div>
          ))}
          {!files.length && <p className="subtle">{t("Working tree is clean.", "作業ツリーに変更はありません。")}</p>}
          {stagePreview?.Available && (
            <section className="git-stage-preview" aria-label={t("Review unstaged hunks", "未ステージのハンクを確認")}>
              <div className="pane-heading">
                <h3>{stagePreview.Layer === "index" ? t("Staged hunks", "ステージ済みハンク") : t("Unstaged hunks", "未ステージのハンク")}</h3>
                <button
                  className="text-button"
                  disabled={busy}
                  onClick={() => { setStagePreview(undefined); setSelectedHunks([]); }}
                >
                  {t("Close", "閉じる")}
                </button>
              </div>
              <p className="capability-note">{stagePreview.Path} · {stagePreview.Layer === "index"
                ? t("Read-only view of changes already in the Index.", "Indexに入っている変更の読み取り専用表示です。")
                : t("Only the selected lines will be added to the Index.", "選択した行だけをIndexに追加します。")}</p>
              {stagePreview.Hunks.map((hunk, index) => (
                <div className="git-stage-hunk" key={`${index}:${hunk.Header}`}>
                  <span className="git-stage-hunk-heading">
                    {stagePreview.Layer === "worktree" && (
                      <input
                        type="checkbox"
                        checked={selectedHunks.includes(index)}
                        disabled={busy}
                        onChange={(event) => setSelectedHunks((current) => event.target.checked
                          ? [...current, index]
                          : current.filter((item) => item !== index))}
                      />
                    )}
                    <strong>{t(`Hunk ${index + 1}`, `ハンク ${index + 1}`)}</strong>
                    <code>{hunk.Header}</code>
                  </span>
                  <pre>{hunk.Lines.map((line, lineIndex) => (
                    <span className={`git-stage-line ${line.Kind}`} key={`${lineIndex}:${line.Kind}`}>
                      {line.Kind === "add" ? "+" : line.Kind === "delete" ? "−" : " "}{line.Text}{"\n"}
                    </span>
                  ))}</pre>
                </div>
              ))}
              {stagePreview.Layer === "worktree" && (
                <button
                  className="secondary"
                  disabled={busy || !selectedHunks.length || hasDirty || hasSaving}
                  onClick={() => void prepare({ action: "stage-hunks", path: stagePreview.Path, hunks: selectedHunks })}
                >
                  {t(`Review ${selectedHunks.length} selected hunks…`, `選択したハンク ${selectedHunks.length} 件を確認…`)}
                </button>
              )}
            </section>
          )}
          <div className="git-actions">
            <button
              className="secondary"
              disabled={busy || !selectedPaths.length}
              onClick={() =>
                void prepare({ action: "stage", paths: selectedPaths })
              }
            >
              {t("Stage selected", "選択したファイルをステージ")}
            </button>
            <button
              className="text-button"
              disabled={busy || !files.length}
              onClick={() => void prepare({ action: "stash" })}
            >
              {t("Stash all changes…", "すべての変更を一時退避…")}
            </button>
          </div>
          <form
            className="git-commit"
            onSubmit={(event) => {
              event.preventDefault();
              void prepare({
                action: "commit",
                message: message.trim(),
                all: commitAll,
              });
            }}
          >
            <textarea
              aria-label={t("Commit message", "コミットメッセージ")}
              required
              placeholder={t("Commit message", "コミットメッセージ")}
              value={message}
              onChange={(event) => setMessage(event.target.value)}
            />
            <label className="check-label">
              <input
                type="checkbox"
                checked={commitAll}
                onChange={(event) => setCommitAll(event.target.checked)}
              />
              {t("Include all working changes", "作業中の変更をすべて含める")}
            </label>
            <button
              className="primary"
              disabled={
                busy ||
                !message.trim() ||
                (!commitAll && !staged.length) ||
                (commitAll && !files.length)
              }
            >
              {commitAll
                ? t("Commit all changes…", "すべての変更をコミット…")
                : t(`Commit staged (${staged.length})`, `ステージ済みをコミット（${staged.length}）`)}
            </button>
          </form>
          {pending && snapshot && (
            <div
              className="git-confirm"
              role="region"
              aria-label={t("Confirm Git operation", "Git操作の確認")}
            >
              <h3>{t(`Review ${pending.action}`, `${({ fetch: "フェッチ", pull: "プル", push: "プッシュ", switch: "切り替え", stage: "ステージ", "stage-hunks": "ハンクのステージ", stash: "一時退避", commit: "コミット", restore: "復元" } as Record<string, string>)[pending.action] || pending.action}の確認`)}</h3>
              <p>
                {t("Branch", "ブランチ")}: {snapshot.Branch}
                <br />
                {t("Upstream", "追跡先")}: {snapshot.Upstream || t("None", "なし")}
              </p>
              {pending.branch && <p>{t("Switch to", "切り替え先")}: {pending.branch}</p>}
              {pending.action === "push" && (
                <p>
                  {t(`Push ${snapshot.Ahead} local commits to the configured upstream.`, `ローカルのコミット${snapshot.Ahead}件を設定済みの追跡先へプッシュします。`)}
                </p>
              )}
              {pending.action === "pull" && (
                <p>
                  {t("Fast-forward only. Local changes must be committed or explicitly stashed first.", "早送りマージのみ行います。ローカルの変更を先にコミットするか、一時退避してください。")}
                </p>
              )}
              {pending.action === "stash" && (
                <p>
                  {t("Move all tracked and untracked working changes into an explicit Git stash.", "追跡中・未追跡の変更をすべてGitの一時退避領域へ移動します。")}
                </p>
              )}
              {pending.action === "restore" && (
                <p>
                  {t(`Replace ${pending.paths?.join(", ")} with the version at ${pending.revision?.slice(0, 12)}. Existing file content will be overwritten.`, `${pending.paths?.join(", ")}を${pending.revision?.slice(0, 12)}時点の内容で置き換えます。現在のファイル内容は上書きされます。`)}
                </p>
              )}
              <ul>
                {(
                  pending.path ? [pending.path] : pending.paths ||
                  snapshot.Files?.map((file) => file.Path) ||
                  []
                ).map((path) => (
                  <li key={path}>{path}</li>
                ))}
              </ul>
              {pending.action === "stage-hunks" && (
                <>
                  <p>{t("The selected hunks will be added to the Index. The working file will not be overwritten.", "選択したハンクだけをIndexへ追加します。作業中のファイルは上書きしません。")}</p>
                  <ol className="git-confirm-hunks">
                    {(pending.hunks || []).map((index) => (
                      <li key={index}>{stagePreview?.Hunks[index]?.Header || t(`Hunk ${index + 1}`, `ハンク ${index + 1}`)}</li>
                    ))}
                  </ol>
                </>
              )}
              {pending.message && <pre>{pending.message}</pre>}
              <p>
                {t("Confirmation applies to the repository state shown here. A new change will require another review.", "この確認は表示中のリポジトリ状態に適用されます。新たな変更がある場合は再確認が必要です。")}
              </p>
              <div>
                <button
                  className="secondary"
                  disabled={busy}
                  onClick={() => setPending(undefined)}
                >
                  {t("Cancel", "キャンセル")}
                </button>
                <button
                  className="primary"
                  disabled={busy}
                  onClick={() => void confirmPending()}
                >
                  {busy ? t("Working…", "処理中…") : t(`Confirm ${pending.action}`, `${({ fetch: "フェッチ", pull: "プル", push: "プッシュ", switch: "切り替え", stage: "ステージ", "stage-hunks": "ハンクのステージ", stash: "一時退避", commit: "コミット", restore: "復元" } as Record<string, string>)[pending.action] || pending.action}を確認`)}
                </button>
              </div>
            </div>
          )}
        </>
      )}
      <div className="git-history">
        <h2>{t("History", "履歴")}</h2>
        {history.map((commit) => (
          <button
            className={
              revision === commit.hash
                ? "history-entry active"
                : "history-entry"
            }
            key={commit.hash}
            disabled={busy}
            onClick={() => void show(commit.hash)}
          >
            <span>
              {commit.subject}
              <small>
                {commit.hash.slice(0, 8)} · {commit.author} · {commit.date}
              </small>
            </span>
            <ChevronRight size={13} />
          </button>
        ))}
        {cursor && (
          <button
            className="text-button"
            disabled={busy}
            onClick={async () => {
              const target = cwd;
              const epoch = epochRef.current;
              setBusy(true);
              try {
                const value = await json<{
                  items: Commit[] | null;
                  nextCursor: string;
                }>("/git/history" + query({ cwd, sessionID, cursor, limit: "30" }));
                if (serverRef.current !== server || cwdRef.current !== target || epoch !== epochRef.current)
                  return;
                setHistory((previous) => [...previous, ...(value.items || [])]);
                setCursor(value.nextCursor);
              } catch (error) {
                if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
                  setError(errorText(error));
              } finally {
                if (serverRef.current === server && cwdRef.current === target && epoch === epochRef.current)
                  setBusy(false);
              }
            }}
          >
            {t("Load older commits", "以前のコミットを読み込む")}
          </button>
        )}
      </div>
      {revision && (
        <div className="historical-view">
          <div className="pane-heading">
            <h2>{revision.slice(0, 12)}</h2>
            <span>{t("Read only", "読み取り専用")}</span>
          </div>
          <form
            className="file-open"
            onSubmit={(event) => {
              event.preventDefault();
              void show(revision, historicalPath);
            }}
          >
            <input
              aria-label={t("Historical file path", "過去のファイルパス")}
              value={historicalPath}
              onChange={(event) => setHistoricalPath(event.target.value)}
              placeholder={t("File path at this commit", "このコミット時点のファイルパス")}
            />
            <button
              className="icon"
              aria-label={t("View historical file", "過去のファイルを表示")}
              disabled={busy || !historicalPath.trim()}
            >
              <ChevronRight size={15} />
            </button>
          </form>
          <pre>{historicalContent || t("No content at this revision.", "このリビジョンに内容はありません。")}</pre>
          {viewedPath && (
            <button
              className="secondary"
              disabled={busy || hasDirty}
              onClick={() =>
                void prepare({
                  action: "restore",
                  revision,
                  paths: [viewedPath],
                })
              }
            >
              {t("Restore this file…", "このファイルを復元…")}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
