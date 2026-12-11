import { memo, useEffect, useRef, useState } from "react";
import { useI18n } from "../../i18n";
import { Check, ChevronDown, ChevronRight, ShieldAlert } from "lucide-react";
import type { Approval } from "../../api";
import { approvalTarget } from "./approvalModel";

function formatApprovalArgs(raw: string): string {
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}

type Translate = (english: string, japanese: string) => string;
type AllowAction = "allow" | "allow-session" | "allow-always";

/** Calls the sandbox marked destructive need a second, explicit confirmation (DESIGN.md 8-1). */
export function needsSecondStep(approval: Pick<Approval, "reason_code">) {
  return approval.reason_code === "risk_destructive";
}

/**
 * Why this call stopped at the gate. The risk_* codes come from sandbox mode:
 * work inside the folder runs without asking, so a prompt always names the
 * boundary it crosses.
 */
export function approvalReasonText(code: string | undefined, t: Translate): string {
  switch (code) {
    case "tool_requires_approval":
      return t("This tool requires approval before it runs.", "このツールは実行前の承認が必要です。");
    case "policy_explicit_ask":
      return t("The project policy asks you to confirm this tool call.", "プロジェクトのポリシーにより、このツール呼び出しの確認が必要です。");
    case "repeated_tool_call":
      return t("The same call repeated several times in a row. Allow it, or stop the run and revise the instruction.", "同じ呼び出しが何度も続きました。許可するか、止めて指示を直してください。");
    case "risk_network":
      return t("Sends or fetches data over the network. A command allowed here runs outside the sandbox.", "ネットワークでデータを送受信します。ここで許可したコマンドはサンドボックスの外で実行します。");
    case "risk_destructive":
      return t("Deletes or discards work, and the change cannot be rewound.", "削除や作業の破棄を伴い、巻き戻せません。");
    case "risk_outside_workspace":
      return t("Changes a file outside this folder.", "このフォルダーの外のファイルを変更します。");
    case "risk_protected_path":
      return t("Touches a protected file (Git hooks, agent settings, or environment files) that can run code or change permissions later.", "後でコードを実行したり権限を変えたりできる保護対象のファイル（Git フック・エージェント設定・環境ファイル）に触れます。");
    case "risk_outside_plan":
      return t("Edits a file outside the approved plan.", "承認済み計画の範囲外のファイルを編集します。");
    case "risk_unsandboxed":
      return t("Runs outside the OS sandbox, with your full access.", "OS サンドボックスの外で、あなたの権限のまま実行します。");
    case "risk_untrusted_workspace":
      return t("Runs code from a folder that is not trusted.", "未信頼のフォルダーのコードを実行します。");
    default:
      return t("Review the requested action before allowing it.", "許可する前に、要求された操作を確認してください。");
  }
}

export const ApprovalDock = memo(function ApprovalDock({ approvals, onDecide, onVerify, onRevise, busyID, uncertainID, embedded = false, showRun = !embedded, restricted = false }: {
  approvals: Approval[];
  /** "Stop and revise": stop the run and draft a revision in the message box (nothing is sent). */
  onRevise?: (approval: Approval) => void;
  /** Show the run ID (the decision box shows it only when expanded). */
  showRun?: boolean;
  onDecide: (id: string, action: "allow" | "allow-session" | "allow-always" | "deny") => Promise<void>;
  onVerify: (id: string) => Promise<void>;
  busyID: string;
  uncertainID: string;
  embedded?: boolean;
  /** Restricted Mode: the server keeps "always allow" for this session only instead of saving it. */
  restricted?: boolean;
}) {
  const { language, t } = useI18n();
  const [expanded, setExpanded] = useState(approvals.length > 0);
  const [confirming, setConfirming] = useState<{ id: string; action: AllowAction } | null>(null);
  const confirmButton = useRef<HTMLButtonElement>(null);
  const inFlight = useRef(new Set<string>());
  useEffect(() => {
    if (approvals.length > 0) setExpanded(true);
  }, [approvals.length]);
  useEffect(() => {
    if (confirming && !approvals.some((approval) => approval.id === confirming.id)) setConfirming(null);
  }, [approvals, confirming]);
  useEffect(() => {
    if (confirming) confirmButton.current?.focus();
  }, [confirming]);

  const actOnce = async (id: string, action: "allow" | "allow-session" | "allow-always" | "deny") => {
    if (inFlight.current.has(id)) return;
    inFlight.current.add(id);
    try { await onDecide(id, action); } finally { inFlight.current.delete(id); }
  };
  // Destructive calls take two steps: the first press asks, the second allows.
  const allow = (approval: Approval, action: AllowAction) => {
    if (needsSecondStep(approval)) setConfirming({ id: approval.id, action });
    else void actOnce(approval.id, action);
  };
  const confirmLabel = (action: AllowAction) => action === "allow"
    ? t("Allow once, cannot be rewound", "今回のみ許可（巻き戻せません）")
    : action === "allow-session"
      ? t("Allow for this session, cannot be rewound", "このセッションの間は許可（巻き戻せません）")
      : t("Always allow, cannot be rewound", "常に許可（巻き戻せません）");
  const verifyOnce = async (id: string) => {
    if (inFlight.current.has(id)) return;
    inFlight.current.add(id);
    try { await onVerify(id); } finally { inFlight.current.delete(id); }
  };
  if (!approvals.length) return null;
  return (
    <section className={`approval-dock${embedded ? " is-embedded" : ""}`} aria-label={t("Pending approvals", "承認待ち")}>
      {!embedded && <button className="approval-dock-toggle" aria-expanded={expanded} onClick={() => setExpanded((value) => !value)}>
        <ShieldAlert size={15} /><strong>{language === "ja" ? `承認待ち ${approvals.length}件` : `${approvals.length} permission ${approvals.length === 1 ? "request" : "requests"}`}</strong>
        {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
      </button>}
      {(embedded || expanded) && approvals.map((approval) => (
        <div className="approval-dock-item" key={approval.id}>
          {(() => { const target = approvalTarget(approval.args); return <div className="approval-dock-target"><strong>{approval.tool}</strong>{target && <code>{target.key} {target.value}</code>}</div>; })()}
          <p className="approval-dock-reason">{approvalReasonText(approval.reason_code, t)}</p>
          <small className="approval-dock-args-label">{t("Requested arguments", "要求された引数")}</small>
          <pre aria-label={t("Requested arguments", "要求された引数")} tabIndex={0}>{formatApprovalArgs(approval.args)}</pre>
          {showRun && approval.run_id && <small className="approval-dock-run">{t("Run ID", "実行 ID")} {approval.run_id}</small>}
          {uncertainID === approval.id ? <p role="alert">{t("The decision response was not confirmed. Verify the server state before deciding again.","操作の結果を確認できませんでした。再度判断する前にサーバーの状態を確認してください。")}</p> : null}
          <div className="approval-dock-foot">
            {confirming?.id === approval.id && uncertainID !== approval.id ? <div className="approval-dock-confirm" role="group" aria-labelledby={`approval-confirm-note-${approval.id}`}>
              <p id={`approval-confirm-note-${approval.id}`} className="approval-dock-confirm-note">{t("This call deletes or discards work and cannot be rewound. Confirm to let it run.", "この呼び出しは作業を削除・破棄し、巻き戻せません。実行させる場合は確定してください。")}</p>
              <div className="approval-dock-actions">
                <button type="button" className="secondary" disabled={busyID === approval.id} onClick={() => setConfirming(null)}>{t("Back", "戻る")}</button>
                <button type="button" ref={confirmButton} className="danger" disabled={busyID === approval.id} onClick={() => { const action = confirming.action; setConfirming(null); void actOnce(approval.id, action); }}>{confirmLabel(confirming.action)}</button>
              </div>
            </div> : <div className="approval-dock-actions">
              {uncertainID === approval.id ? <button className="secondary" disabled={busyID === approval.id} onClick={() => void verifyOnce(approval.id)}>{t("Verify status","状態を確認")}</button> : <>
                {/* Thumb order: the decisive pair (Deny, Allow once) is last, so on a phone it is the bottom row. */}
                {onRevise && <button className="secondary approval-dock-revise" disabled={busyID === approval.id} onClick={() => onRevise(approval)}>{t("Stop and revise", "止めて指示を直す")}</button>}
                <button
                  className="secondary approval-dock-session"
                  disabled={busyID === approval.id}
                  onClick={() => allow(approval, "allow-session")}
                  title={t("Allow this tool without asking for the rest of this session (until CreateCode restarts)", "CreateCode を再起動するまで、このセッションの間はこのツールを確認なしで許可します")}
                  aria-describedby={`approval-session-note-${approval.id}`}
                >{t("Allow for this session", "このセッションの間は許可")}</button>
                <span id={`approval-session-note-${approval.id}`} className="sr-only">{t("Lasts until CreateCode restarts; it is not saved.", "CreateCode を再起動するまでの間だけ有効で、保存はされません。")}</span>
                <button className="secondary" disabled={busyID === approval.id} onClick={() => void actOnce(approval.id, "deny")}>{t("Deny","拒否")}</button>
                <button className="primary" disabled={busyID === approval.id} onClick={() => allow(approval, "allow")}>
                    {busyID === approval.id ? t("Confirming…", "確認中…") : <><Check size={13} /> {t("Allow once", "今回のみ許可")}</>}
                </button>
              </>}
            </div>}
            {/* A standing rule, set apart from the one-time choices: its own line, warn colour, its note beside it. */}
            {/* Restricted Mode: the server would keep an "always" choice for this session only,
                which is what "Allow for this session" already does, so offer no standing rule. */}
            {uncertainID !== approval.id && confirming?.id !== approval.id ? restricted ?<div className="approval-dock-always">
              <small className="approval-dock-persistent-note">{t("This folder is not trusted, so a tool cannot be always allowed here. Trust the folder in Settings to save project rules.", "このフォルダーは未信頼のため、ツールを常に許可することはできません。プロジェクトのルールを保存するには設定でフォルダーを信頼してください。")}</small>
            </div> : <div className="approval-dock-always">
              <button type="button" className="text-button" disabled={busyID === approval.id} onClick={() => allow(approval, "allow-always")}aria-describedby={`approval-always-note-${approval.id}`}>{t("Always allow this tool in this project", "このプロジェクトでこのツールを常に許可")}</button>
              <small id={`approval-always-note-${approval.id}`} className="approval-dock-persistent-note">{t("Applies to every future call of this tool in this project.", "このプロジェクトでの今後のこのツール呼び出しすべてに適用されます。")}</small>
            </div> : null}
          </div>
        </div>
      ))}
    </section>
  );
});
