import { Hand } from "lucide-react";
import { useI18n } from "../../i18n";
import { waitingTotal, type WaitingCounts } from "../app/waiting";
import { sessionStatusLabel, type SessionStatus } from "./sessionStatus";

export type SessionStatusIconProps = {
  status: SessionStatus;
  waiting?: WaitingCounts;
  className?: string;

  decorative?: boolean;
};

export default function SessionStatusIcon({ status, waiting, className, decorative = false }: SessionStatusIconProps) {
  const { t } = useI18n();
  const label = sessionStatusLabel(status, waiting, t);
  const named = decorative ? { "aria-hidden": true as const } : { role: "img", "aria-label": label, title: label };
  const classes = `session-status-icon is-${status}${className ? ` ${className}` : ""}`;

  if (status === "waiting") {
    const count = waiting ? waitingTotal(waiting) : 0;
    return <span className={classes} {...named}>
      <Hand size={14} aria-hidden="true" focusable="false" />
      {count > 0 && <span className="session-status-count" aria-hidden="true">{count}</span>}
    </span>;
  }

  // The rest are plain circles drawn in CSS: a ring for done, a filled one for failed, a half-filled one for an unknown outcome.
  return <span className={classes} {...named} />;
}

