import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, Maximize2, Minimize2 } from "lucide-react";
import { useI18n } from "../../i18n";
import type { Approval, PendingQuestion } from "../../api";
import { ApprovalDock } from "./ApprovalDock";
import { QuestionCard } from "./QuestionCard";
import { PlanApprovalCard } from "./PlanPanel";
import type { Plan, PlanDecision } from "./planEvents";
import { decisionAgeLabel } from "./decisionAge";
import { approvalKindLabel } from "./approvalModel";

type PendingDecision =
  | { key: "plan"; kind: "plan" }
  | { key: string; kind: "approval"; approval: Approval }
  | { key: string; kind: "question"; question: PendingQuestion };

export function DecisionDock({
  plan,
  planBusy,
  planError,
  onPlanDecide,
  onSwitchToBuild,
  canSwitchToBuild,
  onAskForRevision,
  approvals,
  onApprovalDecide,
  onApprovalVerify,
  onApprovalRevise,
  approvalBusyID,
  approvalUncertainID,
  restricted = false,
  questions = [],
  onQuestionAnswer,
  now = Date.now,
}: {
  plan: Plan | undefined;
  planBusy: boolean;
  planError: string;
  onPlanDecide: (decision: PlanDecision, comment: string) => Promise<void>;
  onSwitchToBuild: () => void;
  canSwitchToBuild: boolean;
  onAskForRevision: (comment: string) => void;
  approvals: Approval[];
  onApprovalDecide: (id: string, action: "allow" | "allow-session" | "allow-always" | "deny") => Promise<void>;
  onApprovalVerify: (id: string) => Promise<void>;
  /** "Stop and revise" on a tool approval: stop the run and draft a revision (nothing is sent). */
  onApprovalRevise?: (approval: Approval) => void;
  approvalBusyID: string;
  approvalUncertainID: string;
  /** The folder runs in Restricted Mode, so "always allow" only lasts for this session. */
  restricted?: boolean;
  /** ask_user requests waiting for an answer, oldest first. */
  questions?: PendingQuestion[];
  onQuestionAnswer?: (id: string, answers: string[][]) => Promise<void>;
  now?: () => number;
}) {
  const { t } = useI18n();
  const pending = useMemo(() => {
    const decisions: PendingDecision[] = [];
    if (plan?.status === "awaiting_approval") decisions.push({ key: "plan", kind: "plan" });
    for (const approval of approvals) decisions.push({ key: approval.id, kind: "approval", approval });
    if (onQuestionAnswer) for (const question of questions) decisions.push({ key: question.id, kind: "question", question });
    return decisions;
  }, [plan, approvals, questions, onQuestionAnswer]);
  const [selection, setSelection] = useState<{ key: string | null; index: number }>({ key: null, index: 0 });
  // The box has a height limit so the message box stays in view. When the
  // plan or the command does not fit, "Expand" lets the box take most of the
  // conversation instead of adding another scroll area.
  const [expanded, setExpanded] = useState(false);
  const [overflowing, setOverflowing] = useState(false);
  const bodyRef = useRef<HTMLDivElement>(null);
  // How many of a waiting question's parts are answered, for the head.
  const [answeredByQuestion, setAnsweredByQuestion] = useState<Record<string, number>>({});
  const reportAnswered = useCallback((id: string, answered: number) => {
    setAnsweredByQuestion((all) => all[id] === answered ? all : { ...all, [id]: answered });
  }, []);
  useLayoutEffect(() => {
    const body = bodyRef.current;
    if (!body) return;
    const measure = () => {
      const scrollers = [body, ...body.querySelectorAll<HTMLElement>(".plan-body, .approval-dock-item > pre")];
      setOverflowing(scrollers.some((element) => element.scrollHeight > element.clientHeight + 1));
    };
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(body);
    for (const element of body.querySelectorAll<HTMLElement>(".plan-body, .approval-dock-item > pre")) observer.observe(element);
    return () => observer.disconnect();
  });
  useEffect(() => {
    if (pending.length === 0 && (selection.key !== null || selection.index !== 0)) {
      setSelection({ key: null, index: 0 });
    }
  }, [pending.length, selection.key, selection.index]);

  // A decided plan (approved, changes requested, rejected) is a result, not a
  // decision: it keeps its own card above the dock so it stays visible while
  // command approvals are waiting.
  const outcome = plan && plan.status !== "awaiting_approval" ? (
    <PlanApprovalCard
      plan={plan}
      busy={planBusy}
      error={planError}
      onDecide={onPlanDecide}
      onSwitchToBuild={onSwitchToBuild}
      canSwitchToBuild={canSwitchToBuild}
      onAskForRevision={onAskForRevision}
    />
  ) : null;
  if (!pending.length) return outcome;

  const total = pending.length;
  const byKey = selection.key ? pending.findIndex((decision) => decision.key === selection.key) : -1;
  const currentIndex = byKey >= 0 ? byKey : Math.min(selection.index, total - 1);
  const current = pending[currentIndex];
  const show = (next: number) => {
    const index = Math.max(0, Math.min(next, total - 1));
    setSelection({ key: pending[index]?.key ?? null, index });
  };
  const stamp = current.kind === "plan" ? (plan?.updated_at || plan?.created_at) : current.kind === "question" ? current.question.created_at : current.approval.requested_at;
  const age = decisionAgeLabel(stamp, now(), t);
  const questionCount = current.kind === "question" ? current.question.questions.length : 0;
  const answeredCount = current.kind === "question" ? Math.min(answeredByQuestion[current.question.id] ?? 0, questionCount) : 0;
  // Several questions: the head says how many are answered, so a second
  // question below the fold is never a surprise.
  const progress = questionCount > 1 ? t(`${answeredCount} of ${questionCount} answered`, `${questionCount} 問中 ${answeredCount} 問回答済み`) : "";
  const heading = current.kind === "plan"
    ? [t("Plan approval", "計画の承認"), plan ? t(`Plan v${plan.version}`, `計画 v${plan.version}`) : "", age]
    : current.kind === "question"
      // Several questions: the count is in the progress ("0 of 2 answered"), so the kind word carries none.
      ? [current.question.questions.length > 1 ? t("Questions", "質問") : t("Question", "質問"), age]
      : [approvalKindLabel(current.approval.tool, t), current.approval.tool, age];
  const [kind, ...rest] = heading.filter(Boolean);
  const restText = rest.length ? ` · ${rest.join(" · ")}` : "";

  return (
    <>
    {outcome}
    <section className={`decision-dock${expanded ? " is-expanded" : ""}`} aria-label={t("Decisions waiting for you", "あなたの判断待ち")}>
      <div className="decision-dock-head">
        <span className="decision-dock-kind">{kind}</span>
        {progress && <span className="decision-dock-meta">· <span className="decision-dock-progress" data-left={answeredCount < questionCount || undefined}>{progress}</span></span>}
        {restText && <span className="decision-dock-meta">{restText}</span>}
        <div className="decision-dock-tools">
        {total > 1 && (
          <div className="decision-dock-nav">
            <span className="decision-dock-count">{t(`${currentIndex + 1} of ${total}`, `${total} 件中 ${currentIndex + 1} 件`)}</span>
            <button
              type="button"
              className="decision-dock-arrow"
              aria-label={t("Previous decision", "前の判断")}
              disabled={currentIndex <= 0}
              onClick={() => show(currentIndex - 1)}
            >
              <ChevronLeft size={14} aria-hidden="true" />
            </button>
            <button
              type="button"
              className="decision-dock-arrow"
              aria-label={t("Next decision", "次の判断")}
              disabled={currentIndex >= total - 1}
              onClick={() => show(currentIndex + 1)}
            >
              <ChevronRight size={14} aria-hidden="true" />
            </button>
          </div>
        )}
        {(overflowing || expanded) && (
          <button
            type="button"
            className="decision-dock-expand"
            aria-pressed={expanded}
            aria-label={expanded ? t("Shrink the decision box", "判断の欄を戻す") : t("Expand the decision box", "判断の欄を広げる")}
            title={expanded ? t("Shrink", "戻す") : t("Expand", "広げる")}
            onClick={() => setExpanded((value) => !value)}
          >
            {expanded ? <Minimize2 size={14} aria-hidden="true" /> : <Maximize2 size={14} aria-hidden="true" />}
          </button>
        )}
        </div>
      </div>
      <div className="decision-dock-body" ref={bodyRef}>
        {current.kind === "plan" ? (
          <PlanApprovalCard
            plan={plan}
            busy={planBusy}
            error={planError}
            onDecide={onPlanDecide}
            onSwitchToBuild={onSwitchToBuild}
            canSwitchToBuild={canSwitchToBuild}
            onAskForRevision={onAskForRevision}
            embedded
          />
        ) : current.kind === "question" ? (
          <QuestionCard key={current.question.id} question={current.question} onAnswer={onQuestionAnswer!} onProgress={(answered) => reportAnswered(current.question.id, answered)} now={now} />
        ) : (
          <ApprovalDock
            approvals={[current.approval]}
            onDecide={onApprovalDecide}
            onVerify={onApprovalVerify}
            busyID={approvalBusyID}
            uncertainID={approvalUncertainID}
            onRevise={onApprovalRevise}
            restricted={restricted}
            showRun={expanded}
            embedded
          />
        )}
      </div>
    </section>
    </>
  );
}
