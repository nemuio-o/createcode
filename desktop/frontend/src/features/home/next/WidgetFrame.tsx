import type { ReactNode } from "react";
import { useI18n } from "../../../i18n";
import type { WidgetSize } from "./gridLayout";

export type WidgetState = "loading" | "ready" | "empty" | "unavailable" | "failed";

export type WidgetFrameProps = {
  id: string;
  name: string;

  detail?: string;

  answer?: string;

  answerLabel?: string;

  answerTone?: "needs" | "muted";

  answerNote?: string;
  size: WidgetSize;
  state: WidgetState;

  message?: string;
  partial?: string;
  action?: { label: string; onClick: () => void };
  retry?: () => void;
  children?: ReactNode;

  edit?: ReactNode;

  bare?: boolean;
};

export default function WidgetFrame({ id, name, detail, answer, answerLabel, answerTone, answerNote, size, state, message, partial, action, retry, children, edit, bare }: WidgetFrameProps) {
  const { t } = useI18n();
  const headingId = `nh-${id}-title`;

  const failed = state === "failed";
  const shownAnswer = failed && answer === undefined ? t("Could not read", "読めませんでした") : answer;
  const headAction = failed && retry ? { label: t("Try again", "もう一度"), onClick: retry } : action;
  return <section className="nh-widget" data-bare={bare || undefined} data-size={size} data-state={state} aria-labelledby={headingId} aria-busy={state === "loading" || undefined}>
    <header className={bare && !edit ? "nh-widget-head sr-only" : "nh-widget-head"}>
      <h2 id={headingId}>{name}{detail && <small className="nh-widget-detail" title={detail}>{detail}</small>}</h2>
      {shownAnswer !== undefined && state !== "loading" && <span className="nh-widget-answer" data-tone={failed ? "error" : answerTone} aria-label={failed ? undefined : answerLabel} title={shownAnswer}>{shownAnswer}</span>}
      {answerNote && state !== "loading" && <small className="nh-widget-answer-note">{answerNote}</small>}
      {partial && <span className="nh-widget-partial" title={partial}>{t("Partial", "一部だけ")}<span className="sr-only">: {partial}</span></span>}
      {headAction && !edit && <button type="button" className="nh-widget-action" onClick={headAction.onClick}>{headAction.label}</button>}
    </header>
    {edit}
    <div className="nh-widget-body">
      {state === "loading" ? <div className="nh-skeleton" aria-hidden="true"><i /><i /><i /></div>
        : state === "ready" ? children
          : <p className="nh-widget-message" role={failed ? "alert" : undefined} title={failed ? message : undefined}>{message}</p>}
    </div>
  </section>;
}

