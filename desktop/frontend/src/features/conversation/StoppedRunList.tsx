import { useEffect, useState } from "react";
import { Check, Circle, CircleAlert, CircleHelp, Clock } from "lucide-react";
import { useI18n } from "../../i18n";
import type { Approval, Run, RunDetail } from "../../api";
import type { PlanStep } from "./planEvents";
import { doneCount, isEmptySummary, leftCount, summarizeStoppedRun } from "./stoppedRun";
import type { StoppedRunSummary, ToolCount } from "./stoppedRun";

type LoadState = { state: "loading" } | { state: "failed"; message: string } | { state: "ready"; summary: StoppedRunSummary; resumable: boolean };

/** After a run is stopped: what it finished and what is left (roadmap S3). */
export function StoppedRunList({ run, steps, onLoadRunDetail, onLoadExpiredApprovals }: {
  run: Run;
  steps: PlanStep[];
  onLoadRunDetail: (runID: string) => Promise<RunDetail>;
  onLoadExpiredApprovals: () => Promise<Approval[]>;
}) {
  const { language, t } = useI18n();
  const [load, setLoad] = useState<{ runID: string; attempt: number; result: LoadState }>({ runID: "", attempt: 0, result: { state: "loading" } });
  const [attempt, setAttempt] = useState(0);
  const stepKey = steps.map((step) => `${step.status}:${step.step}`).join("\n");

  useEffect(() => {
    let live = true;
    setLoad({ runID: run.ID, attempt, result: { state: "loading" } });
    // Expired approvals are a nice-to-have: the list still shows without them.
    Promise.all([onLoadRunDetail(run.ID), onLoadExpiredApprovals().catch(() => [] as Approval[])])
      .then(([detail, approvals]) => {
        if (live) setLoad({ runID: run.ID, attempt, result: { state: "ready", summary: summarizeStoppedRun(run.ID, steps, detail.intents || [], approvals), resumable: !!detail.resume?.eligible } });
      })
      .catch((error: unknown) => {
        if (live) setLoad({ runID: run.ID, attempt, result: { state: "failed", message: error instanceof Error ? error.message : "" } });
      });
    return () => { live = false; };
    // The steps are compared by their text so a new array with the same steps does not reload.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [run.ID, attempt, stepKey]);

  const result = load.runID === run.ID ? load.result : { state: "loading" as const };
  const heading = t("Before it stopped", "止まるまでに");
  if (result.state === "loading") {
    return <section className="stopped-run" aria-label={heading}><p className="stopped-run-note" role="status">{t("Checking what this run finished…", "この実行で済んだことを確認しています…")}</p></section>;
  }
  if (result.state === "failed") {
    return <section className="stopped-run" aria-label={heading}>
      <p className="stopped-run-note" role="alert">
        {t("What this run finished could not be read", "この実行で済んだことを読み込めませんでした")}{result.message ? `: ${result.message}` : ""}
        {" "}<button type="button" className="stopped-run-retry" onClick={() => setAttempt((value) => value + 1)}>{t("Try again", "もう一度")}</button>
      </p>
    </section>;
  }
  const summary = result.summary;
  if (isEmptySummary(summary)) return null;
  const tools = (items: ToolCount[]) => items.map(({ tool, count }) => count > 1 ? `${tool} ×${count}` : tool).join(", ");
  const done = doneCount(summary);
  const left = leftCount(summary);
  return (
    <section className="stopped-run" aria-label={heading}>
      <h3 className="stopped-run-heading">{heading}</h3>
      <div className="stopped-run-columns">
        <div className="stopped-run-column">
          <h4>{language === "ja" ? `済み ${done} 件` : `Done · ${done}`}</h4>
          {done === 0 ? <p className="stopped-run-note">{t("Nothing finished.", "済んだものはありません。")}</p> : <ul>
            {summary.doneSteps.map((step, index) => <li key={`step-${index}`}><Check size={13} aria-hidden="true" className="stopped-run-done" /><span>{step}</span></li>)}
            {summary.doneTools.length > 0 && <li><Check size={13} aria-hidden="true" className="stopped-run-done" /><span>{t("Tools run", "動かしたツール")}: {tools(summary.doneTools)}</span></li>}
          </ul>}
        </div>
        <div className="stopped-run-column">
          <h4>{language === "ja" ? `残り ${left} 件` : `Left · ${left}`}</h4>
          {left === 0 ? <p className="stopped-run-note">{t("Nothing left from the plan or the tools.", "計画とツールの残りはありません。")}</p> : <ul>
            {summary.leftSteps.map((step, index) => <li key={`left-${index}`}><Circle size={13} aria-hidden="true" /><span>{step}</span></li>)}
            {summary.failedTools.length > 0 && <li><CircleAlert size={13} aria-hidden="true" className="stopped-run-failed" /><span>{t("Ended in an error", "エラーで終わった")}: {tools(summary.failedTools)}</span></li>}
            {summary.unknownTools.length > 0 && <li><CircleHelp size={13} aria-hidden="true" className="stopped-run-unknown" /><span>{t("Outcome unknown, check before running again", "結果が分からない（もう一度動かす前に確かめる）")}: {tools(summary.unknownTools)}</span></li>}
            {summary.expiredApprovals.length > 0 && <li><Clock size={13} aria-hidden="true" className="stopped-run-unknown" /><span>{t("Not run, the approval expired", "承認の期限が切れて動かなかった")}: {tools(summary.expiredApprovals)}</span></li>}
          </ul>}
        </div>
      </div>
      {result.resumable && left > 0 && <p className="stopped-run-note">{t("Resume goal picks up from what is left.", "「目標を再開」で残りから続けます。")}</p>}
    </section>
  );
}
