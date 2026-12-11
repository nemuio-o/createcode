import { useRef, useState } from "react";
import { useI18n } from "../../i18n";
import type { Run, RunDetail } from "../../api";
import { runStatusLabel, stateWordLabel } from "./stateWords";
export { goalForLatestRun } from "./todoModel";

export function GoalSummary({ goal }: { goal?: string }) {
  const { t } = useI18n();
  if (!goal?.trim()) return null;
  // One line, never cut through the text; the whole goal is in the title.
  return <section className="goal-summary" aria-label={t("Goal", "目標")}><strong>{t("Goal", "目標")}</strong><p title={goal}>{goal}</p></section>;
}

/** Run history. `compact` (a decision waits) folds it to one summary row that
 *  also carries the goal, so the decision buttons and the message box keep
 *  their room; opening it shows every run. */
export function TodoCard({ runs, expanded, onExpandedChange, onLoadRunDetail, compact = false, goal }: { runs: Run[]; expanded?: boolean; onExpandedChange?: (expanded: boolean) => void; onLoadRunDetail?: (runID: string) => Promise<RunDetail>; compact?: boolean; goal?: string }) {
  const { language, t } = useI18n();
  const [localExpanded, setLocalExpanded] = useState(false);
  const [openDetailID, setOpenDetailID] = useState("");
  const [details, setDetails] = useState<Record<string, RunDetail>>({});
  const [detailErrors, setDetailErrors] = useState<Record<string, string>>({});
  const [loadingIDs, setLoadingIDs] = useState<Set<string>>(() => new Set());
  const inFlight = useRef(new Set<string>());
  if (runs.length === 0) return null;
  const isExpanded = expanded ?? localExpanded;
  const shown = isExpanded ? runs : compact ? [] : runs.filter((run) => ["pending", "queued", "running"].includes(run.Status));
  const goalText = compact ? goal?.trim() : "";
  function toggle() {
    const next = !isExpanded;
    setLocalExpanded(next);
    onExpandedChange?.(next);
  }
  async function loadDetail(runID: string) {
    if (!onLoadRunDetail || inFlight.current.has(runID)) return;
    inFlight.current.add(runID);
    setLoadingIDs((current) => new Set(current).add(runID));
    setDetailErrors((current) => {
      const next = { ...current };
      delete next[runID];
      return next;
    });
    try {
      const detail = await onLoadRunDetail(runID);
      setDetails((current) => ({ ...current, [runID]: detail }));
    } catch (error) {
      setDetailErrors((current) => ({ ...current, [runID]: error instanceof Error ? error.message : t("Run details could not be loaded.", "Run詳細を読み込めませんでした。") }));
    } finally {
      inFlight.current.delete(runID);
      setLoadingIDs((current) => {
        const next = new Set(current);
        next.delete(runID);
        return next;
      });
    }
  }
  async function toggleDetail(runID: string) {
    if (openDetailID === runID) {
      setOpenDetailID("");
      return;
    }
    setOpenDetailID(runID);
    if (!details[runID]) await loadDetail(runID);
  }
  return <section className={`todo-card${compact ? " is-compact" : ""}`} aria-label={t("Run history", "実行履歴")}>
    <button className="todo-heading" aria-expanded={isExpanded} onClick={toggle}>{t("Run history", "実行履歴")} <span>{language === "ja" ? `${runs.length}件` : `${runs.length} ${runs.length === 1 ? "run" : "runs"}`}</span>{goalText && <span className="todo-goal" title={goalText}>{t(`Goal: ${goalText}`, `目標：${goalText}`)}</span>}</button>
    {shown.map((run) => {
      const detailOpen = openDetailID === run.ID;
      const detail = details[run.ID];
      const intents = detail?.intents || [];
      const children = detail?.children || [];
      return <div className="todo-run" key={run.ID}>
        <div className={`todo-item todo-${run.Status}`}>
          <span>{runStatusLabel(run.Status, t)}</span>
          <p title={run.Prompt}>{run.Prompt}</p>
          {onLoadRunDetail && <button type="button" className="todo-detail-toggle" aria-expanded={detailOpen} aria-controls={`run-detail-${run.ID}`} onClick={() => void toggleDetail(run.ID)}>{detailOpen ? t("Hide details", "詳細を閉じる") : t("Details", "詳細")}</button>}
        </div>
        {detailOpen && <div className="todo-detail" id={`run-detail-${run.ID}`} aria-label={t("Run details", "Run詳細")}>
          {loadingIDs.has(run.ID) ? <p role="status">{t("Loading run details…", "Run詳細を読み込み中…")}</p> : detailErrors[run.ID] ? <p role="alert">{detailErrors[run.ID]} <button type="button" className="todo-detail-retry" onClick={() => void loadDetail(run.ID)}>{t("Retry", "再試行")}</button></p> : detail ? <>
            <dl className="todo-detail-summary">
              <div><dt>{t("Duration", "所要時間")}</dt><dd>{detail.duration_ms} ms</dd></div>
              <div><dt>{t("Tool operations", "ツール操作")}</dt><dd>{intents.length}</dd></div>
              <div><dt>{t("Pending", "保留")}</dt><dd>{detail.pending}</dd></div>
            </dl>
            {detail.pending > 0 && <p className="todo-detail-warning" role="status">{t("Some tool outcomes need review before resuming this Run.", "再開する前に結果を確認する必要があるツール操作があります。")}</p>}
            {intents.length ? <ul className="todo-intents">{intents.map((intent) => <li key={intent.id}><strong>{intent.tool}</strong><span>{intent.outcome || stateWordLabel("unknown", t)}</span></li>)}</ul> : <p>{t("No tool operations were recorded.", "ツール操作の記録はありません。")}</p>}
            {children.length > 0 && <section className="todo-children" aria-label={t("Delegated runs", "委任したRun")}>
              <h4>{t("Delegated runs", "委任したRun")} <span>{children.length}</span></h4>
              <ul>{children.map((child) => <li key={child.id}>
                <div className="todo-child-heading"><strong>{child.agent_name || t("Sub-agent", "サブエージェント")}</strong><span>{runStatusLabel(child.status, t)}</span></div>
                {child.prompt && <p className="todo-child-prompt">{child.prompt}{child.prompt_truncated ? "…" : ""}</p>}
                {child.response && <pre>{child.response}{child.response_truncated ? "…" : ""}</pre>}
                {child.error && <p className="todo-child-error">{child.error}{child.error_truncated ? "…" : ""}</p>}
              </li>)}</ul>
              {detail.children_truncated && <p role="status">{t("Showing the 50 most recent delegated runs.", "新しい委任Runを50件表示しています。")}</p>}
            </section>}
          </> : null}
        </div>}
      </div>;
    })}
    {!isExpanded && !compact && shown.length === 0 && <p className="todo-empty">{t("No running or waiting runs.", "実行中または待ちの実行はありません。")}</p>}
  </section>;
}
