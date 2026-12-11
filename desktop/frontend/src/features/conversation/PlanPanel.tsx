import { useRef, useState } from "react";
import { Check, ChevronDown, ChevronRight, Circle, CircleDot, CircleHelp, CircleSlash, ListChecks } from "lucide-react";
import { useI18n } from "../../i18n";
import { planStatusLabel } from "./planEvents";
import type { Plan, PlanDecision, PlanStep } from "./planEvents";
import { planStepWord, runHasEnded, stateWordLabel, type StateWord } from "./stateWords";

const STEP_ICONS: Record<StateWord, typeof Check> = {
  completed: Check,
  running: CircleDot,
  stopped: CircleSlash,
  unknown: CircleHelp,
  waiting: Circle,
  failed: CircleHelp,
  "needs-you": CircleHelp,
};

/**
 * folded: a low window starts with the one-line "2 of 3 done" summary.
 * runStatus: the session's latest run. Once it has ended, a step left "in
 * progress" reads as stopped or outcome unknown (DESIGN 7), never as running.
 */
export function PlanStepsCard({ steps, folded = false, runStatus }: { steps: PlanStep[]; folded?: boolean; runStatus?: string }) {
  const { language, t } = useI18n();
  const done = steps.filter((step) => step.status === "completed").length;
  const allDone = steps.length > 0 && done === steps.length;
  const [override, setOverride] = useState<boolean | null>(null);
  const expanded = override ?? (!allDone && !folded);
  if (!steps.length) return null;
  const ended = !allDone && runHasEnded(runStatus);
  const heading = language === "ja"
    ? `チェックリスト · ${steps.length} 件中 ${done} 件完了${ended ? " · 実行は終了" : ""}`
    : `Checklist · ${done} of ${steps.length} done${ended ? " · run ended" : ""}`;
  return (
    <section className="plan-steps-card" aria-label={t("Checklist", "チェックリスト")} title={t("Progress only. It approves nothing and does not limit edits.", "進捗の目安です。承認や編集範囲の制限には使われません。")}>
      <button type="button" className="plan-steps-heading" aria-expanded={expanded} onClick={() => setOverride(!expanded)}>
        <ListChecks size={14} aria-hidden="true" />
        <strong>{heading}</strong>
        {expanded ? <ChevronDown size={14} aria-hidden="true" /> : <ChevronRight size={14} aria-hidden="true" />}
      </button>
      {expanded && <ol className="plan-steps-list">
        {steps.map((step, index) => {
          const word = planStepWord(step.status, runStatus);
          const Icon = STEP_ICONS[word];
          // A step the ended run left behind says so in words, not only by colour.
          const settled = word === "stopped" || word === "unknown";
          return (
            <li className={`plan-step plan-step-${word}`} key={`${index}-${step.step}`}>
              <Icon size={14} className="plan-step-icon" aria-hidden="true" />
              <span className="plan-step-text">{step.step}</span>
              <span className={settled ? "plan-step-word" : "plan-visually-hidden"}>{stateWordLabel(word, t)}</span>
            </li>
          );
        })}
      </ol>}
    </section>
  );
}

function PlanList({ title, items, ordered = false, mono = false }: {
  title: string;
  items: string[];
  ordered?: boolean;
  mono?: boolean;
}) {
  const { t } = useI18n();
  const [showAll, setShowAll] = useState(false);
  if (!items.length) return null;
  const visible = showAll ? items : items.slice(0, 6);
  const ListTag = ordered ? "ol" : "ul";
  return (
    <section className="plan-section" aria-label={title}>
      <h3>{title}</h3>
      <ListTag className={`plan-list${mono ? " plan-list-mono" : ""}`}>
        {visible.map((item, index) => <li key={`${index}-${item}`}>{item}</li>)}
      </ListTag>
      {items.length > 6 && (
        <button type="button" className="plan-show-all" aria-expanded={showAll} onClick={() => setShowAll((value) => !value)}>
          {showAll ? t("Show less", "折りたたむ") : t(`Show all ${items.length}`, `すべて表示（${items.length} 件）`)}
        </button>
      )}
    </section>
  );
}

/**
 * A submitted plan is a contract: once approved, its file list limits which
 * edits run without asking. The steps checklist above is advisory only.
 */
export function contractScopeText(plan: Plan, t: (english: string, japanese: string) => string): string {
  if (!plan.files.length) {
    return t("Contract plan. It names no files, so it does not limit edits.", "契約型の計画です。ファイルを指定していないため、編集の範囲は制限しません。");
  }
  return plan.status === "approved"
    ? t("Contract plan. Edits outside its files stop for your approval.", "契約型の計画です。指定ファイル以外の編集は承認を求めます。")
    : t("Contract plan. Once approved, edits outside its files stop for your approval.", "契約型の計画です。承認後は、指定ファイル以外の編集で承認を求めます。");
}

export function PlanApprovalCard({ plan, busy, error, onDecide, onSwitchToBuild, canSwitchToBuild, onAskForRevision, embedded = false }: {
  plan: Plan | undefined;
  busy: boolean;
  error: string;
  onDecide: (decision: PlanDecision, comment: string) => Promise<void>;
  onSwitchToBuild: () => void;
  canSwitchToBuild: boolean;
  onAskForRevision: (comment: string) => void;
  embedded?: boolean;
}) {
  const { t } = useI18n();
  const [requestingChanges, setRequestingChanges] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const [comment, setComment] = useState("");
  const [detailsOpen, setDetailsOpen] = useState(false);
  const inFlight = useRef(false);

  async function decide(decision: PlanDecision, text: string) {
    if (inFlight.current || busy) return;
    inFlight.current = true;
    try {
      await onDecide(decision, text);
    } finally {
      inFlight.current = false;
    }
  }

  async function sendChanges() {
    const text = comment.trim();
    if (!text) return;
    await decide("revise", text);
    setRequestingChanges(false);
    setComment("");
  }

  async function rejectPlan() {
    await decide("reject", "");
    setRejecting(false);
  }

  if (!plan || plan.status === "superseded") return null;

  return (
    <section className={`plan-approval-card${embedded ? " is-embedded" : ""}`} aria-label={t("Plan approval", "計画の承認")}>
      {embedded
        ? <span className="plan-visually-hidden">{`${t(`Plan v${plan.version}`, `計画 v${plan.version}`)} · ${planStatusLabel(plan.status, t)}`}</span>
        : <div className="plan-card-heading">
          <span className="plan-title"><ListChecks size={14} aria-hidden="true" /><strong>{t(`Plan v${plan.version}`, `計画 v${plan.version}`)}</strong></span>
          <span className={`plan-status plan-status-${plan.status}`}>{planStatusLabel(plan.status, t)}</span>
        </div>}
      {plan.summary && <p className="plan-summary">{plan.summary}</p>}
      {/* While awaiting approval the scope line sits inside the scrollable body,
          so the decision buttons stay in view on short windows. */}
      {plan.status === "approved" && <p className="plan-scope">{contractScopeText(plan, t)}</p>}
      {plan.status !== "awaiting_approval" && (
        <button type="button" className="plan-show-all" aria-expanded={detailsOpen} onClick={() => setDetailsOpen((value) => !value)}>
          {detailsOpen ? t("Hide plan details", "計画の詳細を隠す") : t("Show plan details", "計画の詳細を表示")}
        </button>
      )}
      {(plan.status === "awaiting_approval" || detailsOpen) && <div className="plan-body" tabIndex={0} aria-label={t("Plan details", "計画の詳細")}>
        {plan.status === "awaiting_approval" && <p className="plan-scope">{contractScopeText(plan, t)}</p>}
        <PlanList title={t("Steps", "手順")} items={plan.steps} ordered />
        <PlanList title={t("Files", "ファイル")} items={plan.files} mono />
        <PlanList title={t("How it will be checked", "確認方法")} items={plan.verification} />
      </div>}
      {error && <p className="plan-error" role="alert">{error}</p>}
      {plan.status === "awaiting_approval" && (
        <div className="plan-decision">
          {busy && <p className="plan-saving" role="status">{t("Saving…", "保存中…")}</p>}
          {!requestingChanges && !rejecting && (
            <div className="plan-actions">
              <button type="button" className="secondary" disabled={busy} onClick={() => { setRejecting(true); setRequestingChanges(false); }}>{t("Reject", "却下")}</button>
              <button type="button" className="secondary" disabled={busy} onClick={() => { setRequestingChanges(true); setRejecting(false); }}>{t("Request changes", "修正を依頼")}</button>
              <button type="button" className="primary" disabled={busy} onClick={() => void decide("approve", "")}>{t("Approve plan", "計画を承認")}</button>
            </div>
          )}
          {requestingChanges && (
            <div className="plan-change">
              <label htmlFor="plan-change-comment">{t("What should change?", "どこを修正しますか？")}</label>
              <textarea id="plan-change-comment" value={comment} onChange={(event) => setComment(event.target.value)} rows={3} />
              <div className="plan-actions">
                <button type="button" className="secondary" disabled={busy} onClick={() => { setRequestingChanges(false); setComment(""); }}>{t("Cancel", "キャンセル")}</button>
                <button type="button" className="primary" disabled={busy || !comment.trim()} onClick={() => void sendChanges()}>{t("Send", "送信")}</button>
              </div>
            </div>
          )}
          {rejecting && (
            <div className="plan-reject">
              <p>{t("Reject this plan? Build mode stays blocked until a new plan is approved.", "この計画を却下しますか？新しい計画を承認するまで、実装モードでは実行できません。")}</p>
              <div className="plan-actions">
                <button type="button" className="secondary" disabled={busy} onClick={() => setRejecting(false)}>{t("Keep plan", "計画を保持")}</button>
                <button type="button" className="plan-reject-confirm" disabled={busy} onClick={() => void rejectPlan()}>{t("Reject plan", "計画を却下")}</button>
              </div>
            </div>
          )}
        </div>
      )}
      {plan.status === "approved" && (
        <div className="plan-outcome">
          <p>{canSwitchToBuild
            ? t("Approved. Switch to Build to carry it out.", "承認済みです。実装に切り替えると実行できます。")
            : t("Approved. Build mode follows this plan.", "承認済みです。実装モードはこの計画に沿って進みます。")}</p>
          {canSwitchToBuild && <button type="button" className="primary" onClick={onSwitchToBuild}>{t("Switch to Build", "実装に切り替え")}</button>}
        </div>
      )}
      {plan.status === "draft" && (
        <div className="plan-outcome">
          <p>{t("Changes requested. Send your request in Plan mode so the agent revises the plan.", "修正を依頼しました。計画モードで依頼を送ると、エージェントが計画を直します。")}</p>
          {plan.comment && <p className="plan-comment">{plan.comment}</p>}
          {plan.comment && <button type="button" className="secondary" onClick={() => onAskForRevision(plan.comment)}>{t("Put the request in the message box", "依頼を入力欄に入れる")}</button>}
        </div>
      )}
      {plan.status === "rejected" && (
        <div className="plan-outcome">
          <p>{t("Rejected. Build mode stays blocked until a new plan is approved. Ask for a new plan in Plan mode.", "却下しました。新しい計画を承認するまで、実装モードでは実行できません。計画モードで新しい計画を依頼してください。")}</p>
          {plan.comment && <p className="plan-comment">{plan.comment}</p>}
        </div>
      )}
    </section>
  );
}
