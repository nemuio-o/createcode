import { useI18n } from "../../i18n";
import type { Run } from "../../api";
import { NOTHING_WAITING, waitingLabel, type WaitingCounts } from "../app/waiting";
import { excerpt } from "./messageActions";
import { deriveStatusEntries, statusTarget, statusTone, type StatusEntry, type StatusTarget } from "./statusStrip";
import { stateWordLabel } from "./stateWords";

export function StatusStrip({
  runs,
  waiting,
  sessionID,
  onActivate,
}: {
  runs: Run[];
  waiting: WaitingCounts;
  sessionID: string;
  onActivate: (target: StatusTarget) => void;
}) {
  const { t } = useI18n();
  const entries = deriveStatusEntries({ runs, sessionID, waiting });
  if (!entries.length) return null;
  const label = (entry: StatusEntry) => {
    switch (entry.kind) {
      case "running":
        return stateWordLabel("running", t);
      case "needs-you":
        return waitingLabel(entry.waiting ?? NOTHING_WAITING, t);
      case "queued":
        return stateWordLabel("waiting", t);
      case "failed":
        return entry.error
          ? t(`Last run failed: ${excerpt(entry.error, 70)}`, `直前の実行は失敗: ${excerpt(entry.error, 70)}`)
          : t("Last run failed", "直前の実行は失敗");
      case "unknown":
        return t("Outcome of the last run is unknown", "直前の実行は結果が分からない");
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

