import { useCallback, useEffect, useRef, useState } from "react";
import { FolderGit2, FolderOpen, Plus, RefreshCw, Trash2 } from "lucide-react";
import { APIError, json, query, request } from "../../api";
import { useI18n } from "../../i18n";
import {
  mainWorktreePath,
  managedWorktreeName,
  removableWorktrees,
  worktreeNameProblem,
  worktreeStatusLabel,
  type WorktreeEntry,
} from "./worktreesModel";

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));

type PendingRemoval = { name: string; path: string; branch: string; force: boolean };

/** Git worktrees of the repository: list, create and remove, with inline confirmation. */
export default function WorktreesPanel({
  cwd,
  sessionID,
  version,
  visible,
}: {
  cwd: string;
  sessionID: string;
  version: number;
  visible: boolean;
}) {
  const { t } = useI18n();
  const [entries, setEntries] = useState<WorktreeEntry[]>([]);
  const [state, setState] = useState<"idle" | "loading" | "ready" | "failed">(cwd ? "loading" : "idle");
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [busy, setBusy] = useState("");
  const [created, setCreated] = useState<{ name: string; path: string }>();
  const [confirm, setConfirm] = useState<PendingRemoval>();
  const [removeError, setRemoveError] = useState("");
  const token = useRef(0);

  const load = useCallback(async () => {
    if (!cwd) {
      setState("idle");
      return;
    }
    const mine = ++token.current;
    const live = () => mine === token.current;
    setState("loading");
    try {
      const value = await json<{ items: WorktreeEntry[] | null }>("/worktrees" + query({ cwd, sessionID }));
      if (!live()) return;
      setEntries(value.items || []);
      setError("");
      setState("ready");
    } catch (reason) {
      if (live()) {
        setError(message(reason));
        setState("failed");
      }
    }
  }, [cwd, sessionID]);

  useEffect(() => {
    token.current++;
    setEntries([]);
    setState(cwd ? "loading" : "idle");
    setError("");
    setCreated(undefined);
    setConfirm(undefined);
    setRemoveError("");
  }, [cwd]);

  useEffect(() => {
    if (visible !== false && cwd) void load();
  }, [visible, version, cwd, load]);

  const mainPath = mainWorktreePath(entries, cwd);
  const problem = worktreeNameProblem(name.trim());

  async function create(event: React.FormEvent) {
    event.preventDefault();
    const value = name.trim();
    if (!value || problem || busy) return;
    setBusy("create");
    setError("");
    setCreated(undefined);
    try {
      const result = await json<{ name: string; path: string }>("/worktrees", "POST", {
        cwd: mainPath,
        name: value,
        sessionID,
      });
      setCreated(result);
      setName("");
      await load();
    } catch (reason) {
      setError(message(reason));
    } finally {
      setBusy("");
    }
  }

  async function remove(pending: PendingRemoval) {
    setBusy(pending.name);
    setRemoveError("");
    try {
      await request(
        `/worktrees/${encodeURIComponent(pending.name)}` +
          query({ cwd: mainPath, sessionID, ...(pending.force ? { force: "1" } : {}) }),
        "DELETE",
      );
      if (created && created.path === pending.path) setCreated(undefined);
      setConfirm(undefined);
      await load();
    } catch (reason) {
      const detail = message(reason);
      if (!pending.force && reason instanceof APIError && /uncommitted changes/i.test(detail))
        setConfirm({ ...pending, force: true });
      setRemoveError(detail);
    } finally {
      setBusy("");
    }
  }

  if (!cwd) return <p className="subtle">{t("Choose a workspace to manage its worktrees.", "ワークツリーを管理する作業場所を選択してください。")}</p>;
  const removable = new Set(removableWorktrees(entries).map((entry) => entry.path));

  return (
    <section className="work-pane worktrees-pane" aria-labelledby="worktrees-pane-title">
      <div className="pane-heading">
        <h2 id="worktrees-pane-title">{t("Worktrees", "ワークツリー")}</h2>
        <span>{entries.length > 1 ? `${entries.length - 1}` : ""}</span>
        <button type="button" className="icon" aria-label={t("Refresh worktrees", "ワークツリーを更新")} disabled={busy !== "" || state === "loading"} onClick={() => void load()}>
          <RefreshCw size={14} />
        </button>
      </div>
      <p className="capability-note">{t("Check out another branch in its own folder, side by side.", "別のブランチを隣のフォルダーに展開し、並行して作業できます。")}</p>
      {error && <p className="field-error" role="alert">{error}</p>}
      {state === "loading" && <p className="subtle" role="status">{t("Loading worktrees…", "ワークツリーを読み込み中…")}</p>}
      {state === "failed" && <button type="button" className="text-button" onClick={() => void load()}>{t("Retry", "再試行")}</button>}
      {state === "ready" && (
        <ul className="work-pane-list">
          {entries.map((entry, index) => {
            const managed = index > 0 ? managedWorktreeName(entry.path) : "";
            const confirming = confirm && confirm.path === entry.path;
            const status = worktreeStatusLabel(entry);
            return (
              <li key={entry.path}>
                <div className="work-pane-row work-pane-row-static">
                  <span className="work-pane-icon" aria-hidden="true"><FolderGit2 size={14} /></span>
                  <span>
                    <strong>
                      {entry.detached ? t("Detached HEAD", "切離しHEAD") : entry.branch || t("(no branch)", "（ブランチなし）")}
                      {index === 0 ? ` · ${t("main checkout", "メインの作業ツリー")}` : ""}
                      {entry.current ? ` · ${t("open here", "ここで作業中")}` : ""}
                    </strong>
                    <small title={entry.path}>{entry.path}</small>
                    {status && <small>{status}</small>}
                  </span>
                  {managed && removable.has(entry.path) && !confirming && (
                    <button
                      type="button"
                      className="icon"
                      aria-label={t(`Remove worktree ${managed}`, `ワークツリー${managed}を削除`)}
                      title={t("Remove worktree", "ワークツリーを削除")}
                      disabled={busy !== ""}
                      onClick={() => { setRemoveError(""); setConfirm({ name: managed, path: entry.path, branch: entry.branch, force: false }); }}
                    >
                      <Trash2 size={13} />
                    </button>
                  )}
                </div>
                {confirming && confirm && (
                  <div className="git-confirm work-pane-confirm" role="group" aria-label={t("Confirm worktree removal", "ワークツリー削除の確認")}>
                    <p>
                      {confirm.force
                        ? t(`This worktree has uncommitted changes. Removing it anyway deletes them.`, "このワークツリーには未コミットの変更があります。削除すると失われます。")
                        : t(`Remove the folder for ${confirm.branch || confirm.name}? The branch itself is kept.`, `${confirm.branch || confirm.name}のフォルダーを削除しますか？ブランチ自体は残ります。`)}
                    </p>
                    {removeError && <p className="field-error" role="alert">{removeError}</p>}
                    <div>
                      <button type="button" className="secondary" disabled={busy !== ""} onClick={() => { setConfirm(undefined); setRemoveError(""); }}>
                        {t("Cancel", "キャンセル")}
                      </button>
                      <button
                        type="button"
                        className={confirm.force ? "secondary danger-fill" : "primary"}
                        disabled={busy !== ""}
                        onClick={() => void remove(confirm)}
                      >
                        {busy === confirm.name
                          ? t("Removing…", "削除中…")
                          : confirm.force
                            ? t("Remove and discard changes", "変更を破棄して削除")
                            : t("Remove", "削除")}
                      </button>
                    </div>
                  </div>
                )}
              </li>
            );
          })}
          {entries.length <= 1 && <li className="subtle">{t("No other worktrees yet.", "他のワークツリーはまだありません。")}</li>}
        </ul>
      )}
      {created && (
        <div className="work-pane-note" role="status">
          <span><FolderOpen size={13} aria-hidden="true" /> {t(`Created ${created.path}`, `${created.path}を作成しました`)}</span>
        </div>
      )}
      <form className="work-pane-form" onSubmit={(event) => void create(event)}>
        <label htmlFor="worktree-new-name">{t("New worktree (creates branch cc/<name>)", "新しいワークツリー（ブランチ cc/<name> を作成）")}</label>
        <div className="work-pane-form-row">
          <input
            id="worktree-new-name"
            value={name}
            autoComplete="off"
            spellCheck={false}
            placeholder={t("name, e.g. fix-login", "名前（例: fix-login）")}
            aria-invalid={problem ? true : undefined}
            aria-describedby={problem ? "worktree-new-name-error" : undefined}
            onChange={(event) => setName(event.target.value)}
          />
          <button type="submit" className="secondary" disabled={busy !== "" || !name.trim() || !!problem}>
            <Plus size={13} aria-hidden="true" /> {busy === "create" ? t("Creating…", "作成中…") : t("Create", "作成")}
          </button>
        </div>
        {problem && (
          <p className="field-error" id="worktree-new-name-error">
            {problem === "dot"
              ? t("The name cannot start with a dot.", "名前をドットで始めることはできません。")
              : t("Use letters, numbers, - or _ (no spaces or slashes).", "英数字と - または _ を使用してください（空白やスラッシュは不可）。")}
          </p>
        )}
      </form>
    </section>
  );
}
