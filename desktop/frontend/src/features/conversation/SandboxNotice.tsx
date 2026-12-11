import { useEffect, useRef, useState } from "react";
import { ShieldAlert, ShieldCheck } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";

/** GET /sandbox/status: how sandbox mode applies to one folder. */
export type SandboxStatus = {
  mode: string;
  shellSandboxed: boolean;
  platform: string;
  reason: string;
  trusted: boolean;
  autoAllowDomains: number;
  protectedPaths: string[];
};

/** Parses the server answer; anything malformed is `null` (unknown), never "on". */
export function sandboxStatus(value: unknown): SandboxStatus | null {
  if (!value || typeof value !== "object") return null;
  const v = value as Record<string, unknown>;
  if (typeof v.mode !== "string" || typeof v.shellSandboxed !== "boolean") return null;
  return {
    mode: v.mode,
    shellSandboxed: v.shellSandboxed,
    platform: typeof v.platform === "string" ? v.platform : "",
    reason: typeof v.reason === "string" ? v.reason : "",
    trusted: v.trusted === true,
    autoAllowDomains: typeof v.autoAllowDomains === "number" ? v.autoAllowDomains : 0,
    protectedPaths: Array.isArray(v.protectedPaths) ? v.protectedPaths.filter((p): p is string => typeof p === "string") : [],
  };
}

/**
 * The folder's sandbox status. `null` means unknown (not connected, no folder,
 * or the check failed): callers show nothing rather than guess.
 */
export function useSandboxStatus(cwd: string, enabled: boolean, refreshKey: unknown): SandboxStatus | null {
  const [status, setStatus] = useState<SandboxStatus | null>(null);
  const lastCwd = useRef(cwd);
  useEffect(() => {
    if (lastCwd.current !== cwd || !enabled) setStatus(null);
    lastCwd.current = cwd;
    if (!enabled || !cwd) return;
    let alive = true;
    json<unknown>(`/sandbox/status?cwd=${encodeURIComponent(cwd)}`)
      .then((value) => { if (alive) setStatus(sandboxStatus(value)); })
      .catch(() => { if (alive) setStatus(null); });
    return () => { alive = false; };
  }, [cwd, enabled, refreshKey]);
  return status;
}

type Translate = (english: string, japanese: string) => string;

/** Why commands are not sandboxed, in the user's terms. */
export function sandboxOffReason(status: SandboxStatus, t: Translate): string {
  switch (status.reason) {
    case "unsupported_os":
      return t("The OS sandbox is not available on this system yet.", "この OS ではまだ OS サンドボックスを使えません。");
    case "disabled":
      return t("The OS sandbox is turned off by CREATECODE_SANDBOX.", "CREATECODE_SANDBOX により OS サンドボックスがオフです。");
    case "config_error":
      return t("sandbox.json could not be read, so the OS sandbox is off.", "sandbox.json を読めないため、OS サンドボックスはオフです。");
    default:
      return t("The OS sandbox is off.", "OS サンドボックスはオフです。");
  }
}

/** True when sandbox mode is selected but commands cannot run inside the OS sandbox. */
export function sandboxFallback(status: SandboxStatus | null): boolean {
  return !!status && status.mode === "sandbox" && !status.shellSandboxed;
}

/** One-line notice above the decision box when commands fall back to asking. */
export function SandboxFallbackNotice({ status, onReview }: { status: SandboxStatus; onReview: () => void }) {
  const { t } = useI18n();
  return (
    <p className="composer-connection composer-restricted" role="status">
      <ShieldAlert size={14} aria-hidden="true" />
      <span>{sandboxOffReason(status, t)} {t("Commands ask before they run.", "コマンドは実行前に確認します。")}</span>
      <button type="button" className="text-button" onClick={onReview}>{t("Review sandbox", "サンドボックスを確認")}</button>
    </p>
  );
}

/** Read-only summary for Settings: what runs without asking and what always stops. */
export function SandboxSettings({ cwd, refreshKey }: { cwd: string; refreshKey?: unknown }) {
  const { t } = useI18n();
  const status = useSandboxStatus(cwd, !!cwd, refreshKey);
  const sandboxMode = status?.mode === "sandbox";
  return (
    <section className="settings-phase4" aria-label={t("Sandbox", "サンドボックス")}>
      <h3>{t("Sandbox", "サンドボックス")}</h3>
      <p className="phase4-note">
        {t(
          "Work inside this folder runs without asking. Sending data over the network, deleting, changing files outside this folder, editing protected files, and leaving an approved plan always stop for your decision.",
          "このフォルダー内の作業は確認なしで進みます。ネットワーク送信・削除・フォルダー外の変更・保護されたファイルの編集・承認済み計画の範囲外の変更は、必ず判断を求めます。",
        )}
      </p>
      {!cwd && <p className="phase4-status">{t("Open a conversation or project to check its sandbox.", "サンドボックスの状態を見るには会話かプロジェクトを開いてください。")}</p>}
      {cwd && !status && <p className="phase4-status" role="status">{t("Sandbox status is not available.", "サンドボックスの状態を取得できません。")}</p>}
      {cwd && status && (
        <ul className="phase4-status sandbox-facts">
          <li>
            {sandboxMode && status.shellSandboxed && status.trusted ? <ShieldCheck size={14} aria-hidden="true" /> : <ShieldAlert size={14} aria-hidden="true" />}
            <span>
              <strong>{t("Commands", "コマンド")}</strong>{" "}
              {!sandboxMode
                ? t(`Approval mode is "${status.mode}", so the sandbox does not decide.`, `承認モードが「${status.mode}」のため、サンドボックスは判断に使われません。`)
                : status.shellSandboxed
                  ? status.trusted
                    ? t("Run inside the OS sandbox without asking: no network, writes only inside this folder.", "OS サンドボックス内で確認なしに実行します（ネットワークなし、書き込みはこのフォルダー内のみ）。")
                    : t("Run inside the OS sandbox, but ask first because this folder is not trusted.", "OS サンドボックス内で実行しますが、フォルダーが未信頼のため先に確認します。")
                  : `${sandboxOffReason(status, t)} ${t("Commands ask before they run.", "コマンドは実行前に確認します。")}`}
            </span>
          </li>
          {sandboxMode && <li>
            <ShieldCheck size={14} aria-hidden="true" />
            <span><strong>{t("File edits", "ファイルの編集")}</strong>{" "}{t("Inside this folder run without asking and can be rewound.", "このフォルダー内は確認なしで進み、巻き戻せます。")}</span>
          </li>}
          {sandboxMode && status.protectedPaths.length > 0 && <li>
            <ShieldAlert size={14} aria-hidden="true" />
            <span><strong>{t("Always ask", "常に確認")}</strong>{" "}<code>{status.protectedPaths.join("  ")}</code></span>
          </li>}
        </ul>
      )}
    </section>
  );
}
