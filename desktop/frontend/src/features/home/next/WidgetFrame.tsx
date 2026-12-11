import type { ReactNode } from "react";
import { useI18n } from "../../../i18n";
import type { WidgetSize } from "./gridLayout";

export type WidgetState = "loading" | "ready" | "empty" | "unavailable" | "failed";

export type WidgetFrameProps = {
  id: string;
  name: string;
  /** What this copy is narrowed to (a project name), shown small after the name. */
  detail?: string;
  /** The answer shown in the header at every size: a count or a status word. */
  answer?: string;
  /** Spoken form of the answer when the visible text is short (for example "3 waiting"). */
  answerLabel?: string;
  /** Colour of the answer: "needs" when something waits on the user, "muted" for a word that is not a value. */
  answerTone?: "needs" | "muted";
  /** A short line after the answer, in the muted colour (for example how long ago). */
  answerNote?: string;
  size: WidgetSize;
  state: WidgetState;
  /** What is missing or why it failed; shown for empty, unavailable, failed and partial. */
  message?: string;
  partial?: string;
  action?: { label: string; onClick: () => void };
  retry?: () => void;
  children?: ReactNode;
  /** Edit controls shown under the header while the Home is being edited. */
  edit?: ReactNode;
  /** The body carries its own heading (the title row); the header is only read aloud, except while editing. */
  bare?: boolean;
};

/** The frame every new Home widget uses (Home plan 4-2): header with the answer, then the body. */
export default function WidgetFrame({ id, name, detail, answer, answerLabel, answerTone, answerNote, size, state, message, partial, action, retry, children, edit, bare }: WidgetFrameProps) {
  const { t } = useI18n();
  const headingId = `nh-${id}-title`;
  // A failure leads with the way forward: "Try again" takes the header's action place, so it is never
  // pushed out of a small body, and the state word stands in for a missing answer.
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
