import { useEffect, useRef, useState } from "react";
import { ShieldAlert } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";

/**
 * Whether the conversation's folder runs in Restricted Mode. `null` means
 * unknown (not connected, no folder, or the check failed): callers show
 * nothing rather than guess, and the server still fails closed on its side.
 * `refreshKey` re-reads the state, e.g. after the settings panel closes.
 */
export function useWorkspaceRestricted(cwd: string, enabled: boolean, refreshKey: unknown): boolean | null {
  const [restricted, setRestricted] = useState<boolean | null>(null);
  const lastCwd = useRef(cwd);
  useEffect(() => {
    // Never show another folder's state; a plain refresh keeps the current
    // answer on screen until the new one arrives, so the notice does not blink.
    if (lastCwd.current !== cwd || !enabled) setRestricted(null);
    lastCwd.current = cwd;
    if (!enabled || !cwd) return;
    let alive = true;
    json<unknown>(`/workspace/trust?cwd=${encodeURIComponent(cwd)}`)
      // Same rule as the settings panel: anything but an explicit `trusted: true` is restricted.
      .then((value) => { if (alive) setRestricted(!(value && typeof value === "object" && (value as { trusted?: unknown }).trusted === true)); })
      .catch(() => { if (alive) setRestricted(null); });
    return () => { alive = false; };
  }, [cwd, enabled, refreshKey]);
  return restricted;
}

/** One-line notice above the decision box while the folder is not trusted. */
export function RestrictedModeNotice({ onReview }: { onReview: () => void }) {
  const { t } = useI18n();
  return (
    <p className="composer-connection composer-restricted" role="status">
      <ShieldAlert size={14} aria-hidden="true" />
      <span>{t(
        "Restricted Mode: this folder is not trusted, so its own allow rules, hooks and plugin tools are off.",
        "制限モード：このフォルダーは未信頼のため、フォルダー内の許可ルール・フック・プラグインツールは無効です。",
      )}</span>
      <button type="button" className="text-button" onClick={onReview}>{t("Review folder trust", "フォルダーの信頼を確認")}</button>
    </p>
  );
}
