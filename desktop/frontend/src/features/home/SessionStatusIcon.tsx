import { CircleAlert, CircleCheck, Hand } from "lucide-react";
import { useI18n } from "../../i18n";
import { sessionStatusLabel, type SessionStatus } from "./sessionStatus";

export type SessionStatusIconProps = {
  status: SessionStatus;
  approvalCount?: number;
  className?: string;

  decorative?: boolean;
};

export default function SessionStatusIcon({ status, approvalCount = 0, className, decorative = false }: SessionStatusIconProps) {
  const { t } = useI18n();
  const label = sessionStatusLabel(status, approvalCount, t);
  const named = decorative ? { "aria-hidden": true as const } : { role: "img", "aria-label": label, title: label };
  const classes = `session-status-icon is-${status}${className ? ` ${className}` : ""}`;

  if (status === "approval") {
    return <span className={classes} {...named}>
      <Hand size={14} aria-hidden="true" focusable="false" />
      {approvalCount > 0 && <span className="session-status-count" aria-hidden="true">{approvalCount}</span>}
    </span>;
  }

  if (status === "error") {
    return <span className={classes} {...named}>
      <CircleAlert size={14} aria-hidden="true" focusable="false" />
    </span>;
  }

  if (status === "unread") {
    return <span className={classes} {...named}>
      <CircleCheck size={14} aria-hidden="true" focusable="false" />
    </span>;
  }

  return <span className={classes} {...named} />;
}

