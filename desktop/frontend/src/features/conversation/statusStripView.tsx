import { useI18n } from "../../i18n";
import type { Approval, Run } from "../../api";
import { excerpt } from "./messageActions";
import { deriveStatusEntries, statusTarget, statusTone, type StatusEntry, type StatusTarget } from "./statusStrip";
import { stateWordLabel } from "./stateWords";

/** A single line summarising this session; each part scrolls to its source. */
export function StatusStrip({
  runs,
  approvals,
  questionCount = 0,
  sessionID,
  onActivate,
}: {
  runs: Run[];
  approvals: Approval[];
  /** Questions this session's run is waiting on the user to answer. */
  questionCount?: number;
  sessionID: string;
  onActivate: (target: StatusTarget) => void;
}) {
  const { t } = useI18n();
  const entries = deriveStatusEntries({ runs, approvals, sessionID, questionCount });
  if (!entries.length) return null;
  const label = (entry: StatusEntry) => {
    switch (entry.kind) {
      case "running":
        return stateWordLabel("running", t);
      case "needs-you":
        return stateWordLabel("needs-you", t);
      case "queued":
        return stateWordLabel("waiting", t);
      case "approvals":
        return entry.count === 1
          ? t("1 approval waiting", "承認待ち 1件")
          : t(`${entry.count} approvals waiting`, `承認待ち ${entry.count}件`);
      case "failed":
        return entry.error
          ? t(`Last run failed: ${excerpt(entry.error, 70)}`, `直前の実行は失敗: ${excerpt(entry.error, 70)}`)
          : t("Last run failed", "直前の実行は失敗");
      case "cancelled":
        return t("Last run stopped", "直前の実行を止めた");
      case "completed":
        return t("Last run completed", "直前の実行は完了");
      default:
        return "";
    }
  };
  return (
    <div className="conversation-status-strip" role="status" aria-live="polite" aria-atomic="false">
      {entries.map((entry) => (
        <button
          key={entry.kind}
          type="button"
          className={`status-strip-item tone-${statusTone(entry)}`}
          title={entry.error || undefined}
          onClick={() => onActivate(statusTarget(entry.kind))}
        >
          {label(entry)}
        </button>
      ))}
    </div>
  );
}
