import { useEffect, useState } from "react";
import { AlertTriangle, RefreshCw } from "lucide-react";
import { json, type RunDetail, type Session, type UnknownRun } from "../../api";
import { useI18n } from "../../i18n";

type RecoveryPanelProps = {
  serverURL: string;
  refreshKey: number;
  projectScope: string;
  sessions: Session[];
  sessionProjects: Record<string, string>;
  onOpenSession: (sessionID: string) => void;
};

type RecoveryDetailState = { state: "loading" | "ready" | "failed"; detail?: RunDetail };

function parseUnknownRun(value: unknown): UnknownRun | undefined {
  if (!value || typeof value !== "object") return undefined;
  const item = value as Partial<UnknownRun>;
  if (!(typeof item.RunID === "string" && item.RunID.length > 0
    && typeof item.SessionID === "string" && item.SessionID.length > 0
    && typeof item.Status === "string")) return undefined;
  if (item.Tools !== undefined && item.Tools !== null && (!Array.isArray(item.Tools) || !item.Tools.every((tool) => typeof tool === "string"))) return undefined;
  return { RunID: item.RunID, SessionID: item.SessionID, Status: item.Status, Tools: item.Tools || [] };
}

export default function RecoveryPanel({ serverURL, refreshKey, projectScope, sessions, sessionProjects, onOpenSession }: RecoveryPanelProps) {
  const { t } = useI18n();
  const [items, setItems] = useState<UnknownRun[]>([]);
  const [state, setState] = useState<"loading" | "ready" | "failed">("loading");
  const [retryKey, setRetryKey] = useState(0);
  const [details, setDetails] = useState<Record<string, RecoveryDetailState>>({});
  const [openDetailID, setOpenDetailID] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    let active = true;
    setState("loading");
    void json<{ items?: unknown }>("/recovery", "GET", undefined, undefined, controller.signal)
      .then((response) => {
        if (!Array.isArray(response.items)) throw new Error("Recovery response is incomplete.");
        const byRunID = new Map<string, UnknownRun>();
        for (const value of response.items) {
          const item = parseUnknownRun(value);
          if (item) byRunID.set(item.RunID, item);
        }
        if (!active) return;
        setItems([...byRunID.values()]);
        setState("ready");
      })
      .catch(() => {
        if (active && !controller.signal.aborted) setState("failed");
      });
    return () => {
      active = false;
      controller.abort();
    };
  }, [serverURL, refreshKey, retryKey]);

  const sessionByID = new Map(sessions.map((session) => [session.id, session]));
  const visibleItems = projectScope
    ? items.filter((item) => (sessionProjects[item.SessionID] || sessionByID.get(item.SessionID)?.cwd) === projectScope)
    : items;

  async function loadDetails(runID: string) {
    if (details[runID]?.state === "ready" || details[runID]?.state === "loading") return;
    setDetails((current) => ({ ...current, [runID]: { state: "loading" } }));
    try {
      const detail = await json<RunDetail>(`/runs/${encodeURIComponent(runID)}/detail`);
      setDetails((current) => ({ ...current, [runID]: { state: "ready", detail } }));
    } catch {
      setDetails((current) => ({ ...current, [runID]: { state: "failed" } }));
    }
  }

  async function toggleDetails(runID: string) {
    if (openDetailID === runID) {
      setOpenDetailID("");
      return;
    }
    setOpenDetailID(runID);
    await loadDetails(runID);
  }

  if (state === "ready" && visibleItems.length === 0) return null;
  if (state === "loading" && visibleItems.length === 0) return null;

  return <section className="home-recovery-panel" aria-label={t("Interrupted runs to review", "確認が必要な中断Run")}>
    <div className="home-recovery-heading">
      <AlertTriangle className="home-recovery-icon" size={17} aria-hidden="true" />
      <div>
        <strong>{t("Interrupted runs need review", "中断したRunの確認が必要です")}</strong>
        <p>{t("Their final effects are not confirmed. Review the saved details before sending similar work. CreateCode will not resend them automatically.", "最終結果が確認できていません。同じ作業を送る前に保存された記録を確認してください。CreateCodeが自動で再送することはありません。")}</p>
      </div>
    </div>
    {state === "failed" && <div className="home-recovery-error" role="alert"><p>{t("Recovery status could not be loaded.", "復旧状態を読み込めませんでした。")}</p><button type="button" className="secondary" onClick={() => setRetryKey((current) => current + 1)}>{t("Retry", "再試行")}</button></div>}
    {state === "loading" && visibleItems.length > 0 && <p role="status" className="home-recovery-tools">{t("Refreshing recovery status…", "復旧状態を更新中…")}</p>}
    <ul className="home-recovery-list">
      {visibleItems.map((item) => {
        const detailID = `recovery-detail-${encodeURIComponent(item.RunID)}`;
        const detailState = details[item.RunID];
        const detail = detailState?.detail;
        const tools = item.Tools || [];
        return <li className="home-recovery-item" key={item.RunID}>
          <div className="home-recovery-item-head"><code title={item.RunID}>{t("Run", "Run")} {item.RunID}</code><span>{t("Outcome needs review", "結果の確認が必要")}</span></div>
          <p className="home-recovery-tools">{tools.length ? t(`Recorded tools: ${[...new Set(tools)].join(", ")}`, `記録されたツール: ${[...new Set(tools)].join("、")}`) : t("No tool operations were recorded.", "ツール操作の記録はありません。")}</p>
          <div className="home-recovery-item-actions">
            <button type="button" className="secondary" aria-expanded={openDetailID === item.RunID} aria-controls={detailID} onClick={() => void toggleDetails(item.RunID)}>{openDetailID === item.RunID ? t("Hide details", "詳細を閉じる") : t("Review details", "詳細を確認")}</button>
            <button type="button" className="secondary" onClick={() => onOpenSession(item.SessionID)}>{t("Open session", "セッションを開く")}</button>
          </div>
          {openDetailID === item.RunID && <div className="home-recovery-detail" id={detailID}>
            {detailState?.state === "loading" && <p role="status">{t("Loading saved Run details…", "保存されたRun詳細を読み込み中…")}</p>}
            {detailState?.state === "failed" && <p role="alert">{t("Saved Run details could not be loaded.", "Runの保存記録を読み込めませんでした。")} <button type="button" className="text-button" onClick={() => void loadDetails(item.RunID)}>{t("Retry", "再試行")}</button></p>}
            {detail && <>
              <p><strong>{t("Original request", "元の指示")}</strong>: {detail.run.Prompt || t("No request text was recorded.", "指示文の記録はありません。")}</p>
              {detail.run.Error && <p><strong>{t("Recorded error", "記録されたエラー")}</strong>: {detail.run.Error}</p>}
              <p>{t(`Tool operations: ${detail.intents?.length || 0} · outcomes still pending: ${detail.pending}`, `ツール操作: ${detail.intents?.length || 0}件 · 結果未確認: ${detail.pending}件`)}</p>
              {detail.intents?.length ? <ul>{detail.intents.map((intent) => <li key={intent.id}>{intent.tool}: {intent.outcome || t("outcome unknown", "結果不明")}</li>)}</ul> : <p>{t("No tool operation details were recorded.", "ツール操作の詳細記録はありません。")}</p>}
            </>}
          </div>}
        </li>;
      })}
    </ul>
    {state !== "failed" && <button type="button" className="text-button" onClick={() => setRetryKey((current) => current + 1)}><RefreshCw size={13} /> {t("Refresh recovery status", "復旧状態を更新")}</button>}
  </section>;
}
