import { useEffect, useRef, useState } from "react";
import { ShieldAlert } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";

export function useWorkspaceRestricted(cwd: string, enabled: boolean, refreshKey: unknown): boolean | null {
  const [restricted, setRestricted] = useState<boolean | null>(null);
  const lastCwd = useRef(cwd);
  useEffect(() => {

    if (lastCwd.current !== cwd || !enabled) setRestricted(null);
    lastCwd.current = cwd;
    if (!enabled || !cwd) return;
    let alive = true;
    json<unknown>(`/workspace/trust?cwd=${encodeURIComponent(cwd)}`)

      .then((value) => { if (alive) setRestricted(!(value && typeof value === "object" && (value as { trusted?: unknown }).trusted === true)); })
      .catch(() => { if (alive) setRestricted(null); });
    return () => { alive = false; };
  }, [cwd, enabled, refreshKey]);
  return restricted;
}

export function RestrictedModeNotice({ onReview }: { onReview: () => void }) {
  const { t } = useI18n();
  const text = t(
    "Restricted Mode: this folder is not trusted, so its own allow rules, hooks and plugin tools are off.",
    "制限モード：このフォルダは未信頼のため、フォルダ内の許可ルール・フック・プラグインツールは無効です。",
  );
  return (
    <p className="composer-connection composer-restricted" role="status">
      <ShieldAlert size={14} aria-hidden="true" />
      <span title={text}>{text}</span>
      <button type="button" className="text-button" onClick={onReview}>{t("Review folder trust", "フォルダの信頼を確認")}</button>
    </p>
  );
}

