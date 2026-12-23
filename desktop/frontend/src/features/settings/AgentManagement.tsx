import { useI18n } from "../../i18n";
import { useCallback, useEffect, useState } from "react";
import { APIError, items, request } from "../../api";

type Agent = {
  id: string;
  name: string;
  model: string;
  cwd: string;
  mode: string;
  system: string;
  created_at: number;
  updated_at: number;
};

type AgentValues = Pick<Agent, "name" | "model" | "cwd" | "mode" | "system">;
type Editor = { kind: "create" | "edit"; name: string; etag: string; values: AgentValues };

const emptyValues = (): AgentValues => ({ name: "", model: "", cwd: "", mode: "plan", system: "" });

export function AgentManagement({ onAgentsChanged }: { onAgentsChanged?: () => Promise<void> }) {
  const { t, language } = useI18n();
  const [agents, setAgents] = useState<Agent[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [editor, setEditor] = useState<Editor | null>(null);
  const [duplicate, setDuplicate] = useState<{ source: string; name: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState("");

  const reload = useCallback(async () => {
    setLoading(true);
    setLoadError("");
    try {
      setAgents(await items<Agent>("/agents"));
    } catch (reason) {
      setLoadError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { void reload(); }, [reload]);

  function beginCreate() {
    setError("");
    setNotice("");
    setDuplicate(null);
    setDeleteTarget("");
    setEditor({ kind: "create", name: "", etag: "", values: emptyValues() });
  }

  async function beginEdit(name: string) {
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const current = await request(`/agents/${encodeURIComponent(name)}`);
      const value = JSON.parse(current.body) as Agent;
      const etag = current.headers.ETag || current.headers.etag || "";
      if (!etag) throw new Error("The server did not provide an agent version. Editing is disabled for safety.");
      setEditor({ kind: "edit", name, etag, values: { name: value.name, model: value.model, cwd: value.cwd, mode: value.mode || "plan", system: value.system } });
      setDuplicate(null);
      setDeleteTarget("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setBusy(false);
    }
  }

  async function save(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!editor || busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    const values = { ...editor.values, name: editor.values.name.trim() };
    try {
      if (editor.kind === "create") {
        await request("/agents", "POST", values);
      } else {
        await request(`/agents/${encodeURIComponent(editor.name)}`, "PUT", {
          model: values.model, cwd: values.cwd, mode: values.mode, system: values.system,
        }, { "If-Match": editor.etag });
      }
      setEditor(null);
      setNotice(editor.kind === "create" ? t("Agent created.", "エージェントを作成しました。") : t("Agent updated.", "エージェントを更新しました。"));
      await reload();
      await onAgentsChanged?.();
    } catch (reason) {
      if (reason instanceof APIError && reason.status === 412) {
        setError(t("This agent changed on the server. Your edits are retained; reload the agent before deciding how to continue.", "サーバー上のエージェントが変更されました。編集内容は保持されています。再読み込みしてから操作してください。"));
      } else {
        setError(t(`Could not confirm the ${editor.kind === "create" ? "creation" : "update"}. The agent list will be refreshed; check it before trying again. ${reason instanceof Error ? reason.message : String(reason)}`, `操作結果を確認できませんでした。エージェント一覧を更新します。再試行する前に結果を確認してください。 ${reason instanceof Error ? reason.message : String(reason)}`));
        await reload();
        await onAgentsChanged?.();
      }
    } finally {
      setBusy(false);
    }
  }

  async function createDuplicate() {
    if (!duplicate || busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await request(`/agents/${encodeURIComponent(duplicate.source)}/duplicate`, "POST", { to: duplicate.name.trim() });
      setNotice(t("Agent duplicated.", "エージェントを複製しました。"));
      setDuplicate(null);
      await reload();
      await onAgentsChanged?.();
    } catch (reason) {
      setError(t(`Could not confirm the duplicate. The agent list will be refreshed; check it before trying again. ${reason instanceof Error ? reason.message : String(reason)}`, `複製結果を確認できませんでした。一覧を更新します。再試行する前に結果を確認してください。 ${reason instanceof Error ? reason.message : String(reason)}`));
      await reload();
      await onAgentsChanged?.();
    } finally {
      setBusy(false);
    }
  }

  async function removeAgent(name: string) {
    if (busy) return;
    if (deleteTarget !== name) {
      setDeleteTarget(name);
      setDuplicate(null);
      setEditor(null);
      return;
    }
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await request(`/agents/${encodeURIComponent(name)}`, "DELETE");
      setNotice(t("Agent deleted.", "エージェントを削除しました。"));
      setDeleteTarget("");
      await reload();
      await onAgentsChanged?.();
    } catch (reason) {
      setError(t(`Could not confirm deletion. The agent list will be refreshed; check it before trying again. ${reason instanceof Error ? reason.message : String(reason)}`, `削除結果を確認できませんでした。一覧を更新します。再試行する前に結果を確認してください。 ${reason instanceof Error ? reason.message : String(reason)}`));
      setDeleteTarget("");
      await reload();
      await onAgentsChanged?.();
    } finally {
      setBusy(false);
    }
  }

  const optionalFields = editor ? <>
    <label>{t("Model override (optional)", "モデルの上書き（任意）")}<input aria-label={t("Agent model", "エージェントのモデル")} placeholder={t("Use the conversation's current model", "会話中のモデルを使用")} value={editor.values.model} disabled={busy} onChange={(event) => setEditor({ ...editor, values: { ...editor.values, model: event.target.value } })} /><small>{t("Leave blank to inherit the model selected for each conversation.", "空欄なら会話ごとに選択したモデルを使います。")}</small></label>
    <details className="agent-management-advanced"><summary>{t("CLI workspace default (advanced)", "CLIの作業フォルダ（詳細）")}</summary><p>{t("Used by CLI commands only when no workspace is supplied. Desktop threads always stay in their selected workspace.", "CLIで作業フォルダを指定しない場合に使います。デスクトップの会話は選択済みの作業フォルダを維持します。")}</p><label>{t("CLI workspace path", "CLIの作業フォルダパス")}<input aria-label={t("Agent workspace path", "エージェントの作業フォルダ")} value={editor.values.cwd} disabled={busy} onChange={(event) => setEditor({ ...editor, values: { ...editor.values, cwd: event.target.value } })} /></label></details>
    <label>{t("Mode", "モード")}<select aria-label={t("Agent mode", "エージェントのモード")} value={editor.values.mode} disabled={busy} onChange={(event) => setEditor({ ...editor, values: { ...editor.values, mode: event.target.value } })}><option value="plan">{t("Plan", "計画")}</option><option value="build">{t("Build", "実行")}</option></select></label>
    <label>{t("System instructions", "システム指示")}<textarea aria-label={t("Agent system instructions", "エージェントへのシステム指示")} rows={5} value={editor.values.system} disabled={busy} onChange={(event) => setEditor({ ...editor, values: { ...editor.values, system: event.target.value } })} /></label>
  </> : null;

  return (
    <section className="agent-management" aria-label={t("Agent configuration", "エージェント設定")}>
      <div className="agent-management-heading">
        <div>
          <h3>{t("Agent definitions", "エージェント定義")}</h3>
          <p>{t("Manage named agent defaults. Team coordination and extension settings are separate features.", "エージェントの既定設定を管理します。")}</p>
        </div>
        <button type="button" className="secondary" disabled={busy} onClick={beginCreate}>{t("New agent", "エージェントを追加")}</button>
      </div>
      {loadError && <div role="alert" className="session-management-load-error"><p>{t("Could not load agent definitions.", "エージェント設定を読み込めませんでした。")} {loadError}</p><button type="button" className="secondary" disabled={loading} onClick={() => void reload()}>{t("Retry loading", "再読み込み")}</button></div>}
      {error && <p role="alert" className="field-error">{error}</p>}
      {notice && <p role="status" className="session-management-notice">{notice}</p>}
      {loading ? <p role="status">{t('Loading agents…', 'エージェントを読み込み中…')}</p> : !loadError && (agents.length ? (
        <div className="agent-management-list">
          {agents.map((agent) => (
            <article className="agent-management-row" key={agent.name}>
              <div className="agent-management-copy">
                <strong>{agent.name}</strong>
                <small>{agent.model || t("No model selected", "モデル未選択")} · {agent.mode || t("default mode", "既定モード")}{agent.cwd ? ` · ${agent.cwd}` : ""}</small>
              </div>
              <div className="agent-management-actions">
                <button type="button" className="secondary" disabled={busy} onClick={() => void beginEdit(agent.name)}>{t("Edit", "編集")}</button>
                <button type="button" className="secondary" disabled={busy} onClick={() => { setDuplicate({ source: agent.name, name: `${agent.name}-copy` }); setEditor(null); setDeleteTarget(""); setError(""); setNotice(""); }}>{t("Duplicate", "複製")}</button>
                <button type="button" className={deleteTarget === agent.name ? "danger" : "secondary"} disabled={busy} onClick={() => void removeAgent(agent.name)}>{deleteTarget === agent.name ? t("Confirm delete", "削除を確定") : t("Delete", "削除")}</button>
              </div>
            </article>
          ))}
        </div>
      ) : <p className="session-management-empty">{t("No custom agents configured.", "カスタムエージェントはありません。")}</p>)}
      {duplicate && (
        <section className="agent-management-editor" aria-label={t("Duplicate agent", "エージェントの複製")}>
          <h4>{t(`Duplicate ${duplicate.source}`, `${duplicate.source}を複製`)}</h4>
          <label>{t("New agent name", "新しいエージェント名")}<input aria-label={t("Duplicate agent name", "複製するエージェント名")} value={duplicate.name} onChange={(event) => setDuplicate({ ...duplicate, name: event.target.value })} /></label>
          <div className="agent-management-form-actions"><button type="button" className="primary" disabled={busy || !duplicate.name.trim()} onClick={() => void createDuplicate()}>{t("Create duplicate", "複製を作成")}</button><button type="button" className="secondary" disabled={busy} onClick={() => setDuplicate(null)}>{t("Cancel", "キャンセル")}</button></div>
        </section>
      )}
      {editor && (
        <form className="agent-management-editor" onSubmit={(event) => void save(event)} aria-label={editor.kind === "create" ? t("Create agent", "エージェントを作成") : t(`Edit ${editor.name}`, `${editor.name}を編集`)}>
          <h4>{editor.kind === "create" ? t("New agent", "エージェントを追加") : t(`Edit ${editor.name}`, `${editor.name}を編集`)}</h4>
          {editor.kind === "create" && <p className="agent-management-note">{t("Only an agent name is required. Leave the other fields blank or at their defaults to get started.", "必須なのはエージェント名だけです。まずは他の項目を空欄・既定値のまま作成できます。")}</p>}
          <label>{t("Agent name", "エージェント名")}<input aria-label={t("Agent name", "エージェント名")} required disabled={editor.kind === "edit" || busy} value={editor.values.name} onChange={(event) => setEditor({ ...editor, values: { ...editor.values, name: event.target.value } })} /></label>
          {editor.kind === "create" ? <details className="agent-management-advanced"><summary>{t("Optional agent settings", "エージェントの任意設定")}</summary>{optionalFields}</details> : optionalFields}
          <div className="agent-management-form-actions"><button type="submit" className="primary" disabled={busy || !editor.values.name.trim()}>{busy ? t("Saving…", "保存中…") : editor.kind === "create" ? t("Create agent", "作成") : t("Save agent", "保存")}</button><button type="button" className="secondary" disabled={busy} onClick={() => setEditor(null)}>{t("Cancel", "キャンセル")}</button></div>
        </form>
      )}
    </section>
  );
}
