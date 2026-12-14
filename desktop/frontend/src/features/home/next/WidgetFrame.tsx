import type { ReactNode } from "react";
import type { LucideIcon } from "lucide-react";
import { useI18n } from "../../../i18n";
import type { Cells } from "./gridLayout";
import type { WidgetView } from "./widgetTypes";

export type { WidgetState } from "./widgetTypes";

export type WidgetFrameProps = WidgetView & {
  id: string;
  name: string;
  icon: LucideIcon;
  cells: Cells;
  /** Edit-mode controls, shown under the header. */
  edit?: ReactNode;
};

/**
 * A neutral card: icon chip + name + answer. State colour lives only on the
 * chip and the words. At 1x1 the visible header is the chip and the answer;
 * the name stays as the accessible heading.
 */
export default function WidgetFrame({ id, name, icon: Icon, cells, detail, answer, answerLabel, answerTone, answerNote, tone, state, message, partial, action, retry, updated, children, edit }: WidgetFrameProps) {
  const { t } = useI18n();
  const headingId = `nh-${id}-title`;
  const failed = state === "failed";
  const compact = cells.w === 1 && cells.h === 1;
  const shownAnswer = failed && answer === undefined ? t("Could not read", "読めませんでした") : answer;
  const headAction = failed && retry ? { label: t("Try again", "もう一度"), onClick: retry } : action;
  const chipTone = tone ?? (failed ? "failed" : "neutral");
  return <section className="nh-widget" data-w={cells.w} data-h={cells.h} data-compact={compact || undefined} data-state={state} aria-labelledby={headingId} aria-busy={state === "loading" || undefined}>
    <header className="nh-widget-head">
      <span className="nh-chip" data-chip={chipTone} aria-hidden="true"><Icon size={14} strokeWidth={2} /></span>
      <h2 id={headingId} className={compact ? "sr-only" : undefined}>{name}{detail && <small className="nh-widget-detail" title={detail}>{detail}</small>}</h2>
      {shownAnswer !== undefined && state !== "loading" && <span className="nh-widget-answer" data-tone={failed ? "error" : answerTone} aria-label={failed ? undefined : answerLabel} title={shownAnswer}>{shownAnswer}</span>}
      {answerNote && state !== "loading" && <small className="nh-widget-answer-note">{answerNote}</small>}
      {partial && <span className="nh-widget-partial" title={partial}>{t("Partial", "一部だけ")}<span className="sr-only">: {partial}</span></span>}
      {headAction && !edit && (!compact || failed) &&<button type="button" className="nh-widget-action" onClick={headAction.onClick}>{headAction.label}</button>}
    </header>
    {edit}
    <div className="nh-widget-body">
      {state === "loading" ? <div className="nh-skeleton" aria-hidden="true"><i /><i /><i /></div>
        : state === "ready" ? children
          : <p className="nh-widget-message" role={failed ? "alert" : undefined} title={failed ? message : undefined}>{message}</p>}
    </div>
    {updated && state === "ready" && !compact && <p className="nh-widget-updated">{updated}</p>}
  </section>;
}
