import { useEffect, useImperativeHandle, useRef, useState } from "react";
import type { Ref } from "react";
import { UsersRound, X } from "lucide-react";
import { APIError, items, json } from "../../api";
import { useI18n } from "../../i18n";

type AgentProfile = { id: string; name: string; model?: string };
type Result = { name: string; model?: string; sessionID: string; output?: string; error?: string };
type RequestSnapshot = { sessionID: string; cwd: string; prompt: string; agents: string[] };
const maxTeamProfiles = 8;

export default function TeamRunControl({ sessionID, cwd, prompt, disabled = false, hideTrigger = false, ref, onOpenSession, onOpenSettings }: { sessionID: string; cwd: string; prompt: string; disabled?: boolean; hideTrigger?: boolean; ref?: Ref<{ open: () => void }>; onOpenSession?: (sessionID: string, cwd: string) => void; onOpenSettings?: (category: string) => void }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [profiles, setProfiles] = useState<AgentProfile[]>([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [snapshot, setSnapshot] = useState<RequestSnapshot | null>(null);
  const [results, setResults] = useState<Result[]>([]);
  const [loading, setLoading] = useState(false);
  const [canManage, setCanManage] = useState<boolean | null>(null);
  const [accessError, setAccessError] = useState("");
  const [running, setRunning] = useState(false);
  const [error, setError] = useState("");
  const [unknown, setUnknown] = useState(false);
  const requestRef = useRef<{ signature: string; key: string; body: RequestSnapshot } | null>(null);

  useEffect(() => {
    if (!open) return;
    let current = true;
    setLoading(true);
    setCanManage(null);
    setAccessError("");
    void (async () => {
      let settings: { canEditUserConfig?: boolean };
      try {
        settings = await json<{ canEditUserConfig?: boolean }>("/settings");
      } catch (reason) {
        if (current) {
          setCanManage(false);
          setAccessError(reason instanceof Error ? reason.message : String(reason));
        }
        return;
      }
      if (!current) return;
      if (settings.canEditUserConfig !== true) {
        setCanManage(false);
        return;
      }
      setCanManage(true);
      try {
        const available = await items<AgentProfile>("/agents");
        if (!current) return;
        setProfiles(available);
        setSelected((existing) => existing.filter((name) => available.some((profile) => profile.name === name)));
      } catch (reason) {
        if (current) setError(reason instanceof Error ? reason.message : String(reason));
      } finally {
        if (current) setLoading(false);
      }
    })().finally(() => { if (current) setLoading(false); });
    return () => { current = false; };
  }, [open]);

  async function runTeam(body: RequestSnapshot) {
    const signature = JSON.stringify(body);
    if (!requestRef.current || requestRef.current.signature !== signature) {
      requestRef.current = { signature, key: crypto.randomUUID(), body };
    }
    const request = requestRef.current;
    setRunning(true);
    setError("");
    setUnknown(false);
    try {
      const result = await json<{ results?: Result[] }>("/teams/run", "POST", request.body, { "Idempotency-Key": request.key });
      requestRef.current = null;
      setSnapshot(null);
      setResults(result.results || []);
    } catch (reason) {
      const pending = reason instanceof APIError && reason.status === 409 && reason.payload?.title === "in progress";
      if (reason instanceof APIError && reason.status >= 400 && reason.status < 500 && !pending) {
        requestRef.current = null;
        setSnapshot(null);
        setUnknown(false);
      } else {
        setUnknown(true);
        setSnapshot(request.body);
      }
      setError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setRunning(false);
    }
  }

  function openDialog() {
    setError("");
    setResults([]);
    setSnapshot(requestRef.current?.body || null);
    setOpen(true);
  }

  const effectivePrompt = snapshot?.prompt || prompt.trim();
  const frozen = !!requestRef.current;
  const selectedProfiles = profiles.filter((profile) => selected.includes(profile.name));

  useImperativeHandle(ref, () => ({
    open() {
      if (disabled || !sessionID || !prompt.trim()) return;
      openDialog();
    },
  }), [disabled, sessionID, prompt, openDialog]);

  return <>
    {!hideTrigger && <button type="button" className="team-run-trigger" aria-label={t("Run with agent team", "エージェントチームで実行")} title={t("Run with agent team (Plan only)", "エージェントチームで実行（Planのみ）")} disabled={disabled || !sessionID || !prompt.trim()} onClick={openDialog}><UsersRound size={15} /></button>}
    {open && <div className="team-run-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget && !running && !unknown) setOpen(false); }}>
      <section className="team-run-dialog" role="dialog" aria-modal="true" aria-labelledby="team-run-title">
        <header><div><UsersRound size={17} /><h2 id="team-run-title">{t("Agent team", "エージェントチーム")}</h2></div><button type="button" className="icon" aria-label={t("Close", "閉じる")} disabled={running || unknown} onClick={() => setOpen(false)}><X size={16} /></button></header>
        <p>{t("The current draft is sent to each selected profile in separate Plan-only conversations. This can make multiple model calls. Temporary workspaces are not supported yet.", "現在の下書きを選択した各プロファイルへ、独立したPlan専用会話として送ります。複数回のモデル呼び出しが発生します。一時ワークスペースにはまだ対応していません。")}</p>
        {canManage === false && <p role="note">{accessError
          ? `${t("Admin access could not be verified. Team runs are unavailable until access can be checked.", "管理者権限を確認できません。権限を確認できるまでチーム実行は利用できません。")} ${accessError}`
          : t("This server requires admin access to run an agent team. Ask the server administrator.", "このサーバーでエージェントチームを実行するには管理者権限が必要です。サーバー管理者に依頼してください。")}</p>}
        {!snapshot && canManage !== false && <fieldset disabled={loading || canManage !== true || running || frozen}>
          <legend>{t("Select 2–8 profiles", "プロファイルを2〜8個選択")}</legend>
          {canManage === true && <small>{t(`${selectedProfiles.length} of ${maxTeamProfiles} selected`, `${selectedProfiles.length}/${maxTeamProfiles}個を選択`)}</small>}
          {loading && <span>{t("Loading profiles…", "読み込み中…")}</span>}
          {!loading && !profiles.length && <div className="team-run-empty-profiles"><span>{t("No agent profiles are available. Add profiles in Settings.", "利用できるプロファイルがありません。設定で追加してください。")}</span><button type="button" className="secondary" onClick={() => { setOpen(false); onOpenSettings?.("Agents"); }}>{t("Open agent settings", "エージェント設定を開く")}</button></div>}
          {profiles.map((profile) => <label key={profile.id || profile.name}><input type="checkbox" checked={selected.includes(profile.name)} disabled={!selected.includes(profile.name) && selectedProfiles.length >= maxTeamProfiles} onChange={(event) => setSelected((value) => event.target.checked ? [...value, profile.name] : value.filter((name) => name !== profile.name))} /><span>{profile.name}</span>{profile.model && <small>{profile.model}</small>}</label>)}
        </fieldset>}
        {snapshot && <div className="team-run-prompt"><strong>{unknown ? t("Outcome unknown; retry uses the same request key", "結果未確認。再試行では同じリクエストキーを使用") : t("Prompt snapshot", "実行する下書き")}</strong><p>{snapshot.prompt}</p><span>{snapshot.agents.join(" · ")}</span></div>}
        {!snapshot && <div className="team-run-prompt"><strong>{t("Current draft", "現在の下書き")}</strong><p>{effectivePrompt || t("The draft is empty.", "下書きが空です。")}</p><span title={cwd}>{cwd}</span></div>}
        <div className="team-run-actions">
          {snapshot ? <button type="button" className="primary" disabled={canManage !== true || running} onClick={() => void runTeam(snapshot)}>{running ? t("Running…", "実行中…") : unknown ? t("Retry safely", "同じキーで再確認") : t("Run again", "再実行")}</button> : <button type="button" className="primary" disabled={canManage !== true || running || loading || selectedProfiles.length < 2 || selectedProfiles.length > maxTeamProfiles || !prompt.trim()} onClick={() => { const body = { sessionID, cwd, prompt: prompt.trim(), agents: selectedProfiles.map((profile) => profile.name) }; setSnapshot(body); void runTeam(body); }}>{running ? t("Running…", "実行中…") : t("Run team in Plan mode", "Planモードでチーム実行")}</button>}
        </div>
        {error && <p role="alert" className="team-run-error">{unknown ? `${t("The result may be unknown. Retry safely to retrieve the stored result without starting a duplicate run.", "結果が不明です。同じキーで再試行すると重複実行せず保存済み結果を確認できます。")} ` : ""}{error}</p>}
        {!!results.length && <section className="team-run-results" aria-label={t("Agent results", "エージェントの結果")}>
          {results.map((result) => <article key={result.sessionID}><h3>{result.name}{result.model ? <small> · {result.model}</small> : null}</h3><p>{result.error || result.output || t("No response was returned.", "応答がありません。")}</p><button type="button" className="secondary" onClick={() => onOpenSession?.(result.sessionID, cwd)}>{t("Open conversation", "会話を開く")}</button></article>)}
        </section>}
      </section>
    </div>}
  </>;
}
