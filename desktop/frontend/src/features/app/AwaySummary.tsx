import { useEffect, useMemo, useState } from "react";
import { AlertTriangle, CheckCircle2, ShieldAlert, X } from "lucide-react";
import type { Approval, Notice, Run, Session } from "../../api";
import { useI18n } from "../../i18n";
import { displayDate } from "../../state";
import { awayDue, collectAway } from "./awayModel";
if (typeof document !== "undefined") void import("./app.css").catch(() => {});

/**
 * A dismissible, non-modal panel shown when the reader comes back after being
 * away (window hidden, or no input for ten minutes). It summarises what
 * finished, what failed and which approvals are waiting, each opening its
 * session. It is a plain section, not a dialog, so it never blocks the app.
 */
export default function AwaySummary({
  sessions,
  runs,
  approvals,
  notices,
  onOpenSession,
}: {
  sessions: Session[];
  runs: Run[];
  approvals: Approval[];
  notices?: Notice[];
  onOpenSession: (id: string) => void;
}) {
  const { t } = useI18n();
  const [since, setSince] = useState<number | null>(null);

  useEffect(() => {
    let lastActive = Date.now();
    let hiddenAt = 0;
    const reveal = (from: number) => setSince((value) => value ?? from);
    const activity = () => {
      const now = Date.now();
      if (awayDue(now, lastActive)) reveal(lastActive);
      lastActive = now;
    };
    const onVisibility = () => {
      const now = Date.now();
      if (document.visibilityState === "hidden") {
        hiddenAt = now;
        lastActive = now;
      } else {
        if (hiddenAt && awayDue(now, hiddenAt)) reveal(hiddenAt);
        lastActive = now;
        hiddenAt = 0;
      }
    };
    window.addEventListener("pointerdown", activity);
    window.addEventListener("keydown", activity);
    window.addEventListener("pointermove", activity);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.removeEventListener("pointerdown", activity);
      window.removeEventListener("keydown", activity);
      window.removeEventListener("pointermove", activity);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, []);

  const titleOf = (sessionId: string) =>
    sessions.find((session) => session.id === sessionId)?.title || t("A session", "セッション");

  const data = useMemo(
    () => (since === null ? null : collectAway({ since, runs, approvals, titleOf })),
    // The panels are intentionally recomputed whenever the underlying data
    // moves so a run that finishes while it is open is counted.
    [since, runs, approvals, sessions],
  );

  if (since === null || data === null) return null;

  const close = () => setSince(null);

  return (
    <section
      className="app-away"
      aria-labelledby="app-away-title"
      tabIndex={-1}
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.preventDefault();
          close();
        }
      }}
    >
      <div className="app-away-head">
        <div>
          <h2 id="app-away-title">{t("While you were away", "離席中に起きたこと")}</h2>
          <p className="app-away-since">
            {t(`Since ${displayDate(since)}`, `${displayDate(since)} 以降`)}
          </p>
        </div>
        <button
          type="button"
          className="app-away-close"
          aria-label={t("Dismiss summary", "要約を閉じる")}
          title={t("Dismiss", "閉じる")}
          onClick={close}
        >
          <X size={15} />
        </button>
      </div>

      {data.total === 0 ? (
        <p className="app-away-empty" role="status">
          {t(
            "Nothing finished, failed or needs approval. New activity will appear here after you step away.",
            "完了・失敗・承認待ちはありません。離席後に新しい動きがあるとここに表示されます。",
          )}
        </p>
      ) : (
        <div className="app-away-body">
          {data.completed.length > 0 && (
            <div className="app-away-group">
              <h3>
                <CheckCircle2 size={14} aria-hidden="true" />
                {t(`Completed (${data.completed.length})`, `完了 (${data.completed.length})`)}
              </h3>
              <ul>
                {data.completed.map((item) => (
                  <li key={item.id}>
                    <button type="button" className="app-away-item" onClick={() => onOpenSession(item.session)}>
                      <span className="app-away-title">{item.title || titleOf(item.session)}</span>
                      <span className="app-away-detail">{titleOf(item.session)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {data.failed.length > 0 && (
            <div className="app-away-group">
              <h3>
                <AlertTriangle size={14} aria-hidden="true" />
                {t(`Failed (${data.failed.length})`, `失敗 (${data.failed.length})`)}
              </h3>
              <ul>
                {data.failed.map((item) => (
                  <li key={item.id}>
                    <button type="button" className="app-away-item" onClick={() => onOpenSession(item.session)}>
                      <span className="app-away-title">{item.title || titleOf(item.session)}</span>
                      <span className="app-away-detail">{titleOf(item.session)}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {data.approvals.length > 0 && (
            <div className="app-away-group">
              <h3>
                <ShieldAlert size={14} aria-hidden="true" />
                {t(`Approvals waiting (${data.approvals.length})`, `承認待ち (${data.approvals.length})`)}
              </h3>
              <ul>
                {data.approvals.map((item) => (
                  <li key={item.id}>
                    <button type="button" className="app-away-item" onClick={() => onOpenSession(item.session)}>
                      <span className="app-away-title">{titleOf(item.session)}</span>
                      <span className="app-away-detail">{item.tool}</span>
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
