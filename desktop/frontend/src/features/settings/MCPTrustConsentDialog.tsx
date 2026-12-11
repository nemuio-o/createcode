import { useEffect, useId, useRef } from "react";
import { ShieldAlert, X } from "lucide-react";
import { useI18n } from "../../i18n";

export type MCPTrustSubject = {
  name: string;
  source: string;
  transport: string;
  command?: string;
  args?: string[];
  url?: string;
  envKeys: string[];
  headerKeys: string[];
};

/** Quote one argv element the way a POSIX shell would need it, so spaces and quotes stay visible. */
export function quoteArg(arg: string): string {
  if (arg !== "" && /^[A-Za-z0-9_@%+=:,./\\-]+$/.test(arg)) return arg;
  return `'${arg.replace(/'/g, `'\\''`)}'`;
}

/** The exact command line the server will start, every argument shown. */
export function commandParts(server: Pick<MCPTrustSubject, "command" | "args">): string[] {
  return [server.command || "", ...(server.args || [])].filter((part, index) => index > 0 || part !== "").map(quoteArg);
}

export function fullCommandLine(server: Pick<MCPTrustSubject, "command" | "args">): string {
  return commandParts(server).join(" ");
}

/**
 * Consent before a local MCP server may run (MCP 2026-07-28: show the full
 * command before launch). Trust is bound to the definition digest the list
 * showed, so the server rejects the grant if the command changed meanwhile.
 */
export function MCPTrustConsentDialog({ server, busy, onConfirm, onCancel }: {
  server: MCPTrustSubject;
  busy: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const node = ref.current!;
    if (!node.open) node.showModal();
    return () => node.close();
  }, []);
  const local = !!server.command;
  // useId, not the server name: a name with a space would split aria-labelledby.
  const titleID = useId();
  // The list shows the definition as written; ${NAME} values are filled in when the server starts.
  const usesVariables = [server.command || "", ...(server.args || []), server.url || ""].some((part) => part.includes("${"));
  return (
    <dialog
      ref={ref}
      className="dialog mcp-consent-dialog"
      aria-labelledby={titleID}
      // React passes `cancel` up its own tree, so without stopPropagation Esc here
      // would also close the Settings dialog this one is rendered inside.
      onCancel={(event) => { event.preventDefault(); event.stopPropagation(); if (!busy) onCancel(); }}
    >
      <div className="dialog-header">
        <h2 id={titleID}>{local ? t(`Allow ${server.name} to run?`, `${server.name}の実行を許可しますか？`) : t(`Trust ${server.name}?`, `${server.name}を信頼しますか？`)}</h2>
        <button type="button" className="icon" aria-label={t("Close dialog", "ダイアログを閉じる")} disabled={busy} onClick={onCancel}><X size={18} /></button>
      </div>
      <div className="dialog-body">
        <p className="mcp-consent-lead">
          <ShieldAlert size={16} aria-hidden="true" />
          <span>{local
            ? t("CreateCode will start this command on this computer with your user permissions whenever a run uses this server.", "このサーバーを使う実行のたびに、CreateCode はこのコマンドをあなたのユーザー権限でこのコンピューター上で起動します。")
            : t("CreateCode will send requests from runs to this address.", "CreateCode は実行中のリクエストをこのアドレスへ送信します。")}</span>
        </p>
        <h3 className="mcp-consent-label">{local ? t("Full command", "コマンド全文") : t("Address", "アドレス")}</h3>
        <pre className="mcp-consent-command" aria-label={local ? t("Full command", "コマンド全文") : t("Address", "アドレス")}>{local
          // One span per argument: lines wrap between arguments, never at a hyphen inside one.
          ? commandParts(server).map((part, index) => <span key={index}>{index > 0 ? " " : ""}<span className="mcp-consent-arg">{part}</span></span>)
          : server.url || ""}</pre>
        {usesVariables && <p className="mcp-consent-variables">{t(
          "Values written as ${NAME} are filled in from the environment when the server starts, so the command that runs can differ from the text above.",
          "${NAME} の形の値はサーバー起動時に環境から埋め込まれるため、実際に実行されるコマンドは上の表示と異なる場合があります。",
        )}</p>}
        <dl className="mcp-consent-facts">
          <dt>{t("Defined in", "定義元")}</dt>
          <dd>{server.source}</dd>
          <dt>{t("Environment variables", "環境変数")}</dt>
          <dd>{server.envKeys.length ? server.envKeys.join(", ") : t("None", "なし")}</dd>
          {!local && <>
            <dt>{t("Headers", "ヘッダー")}</dt>
            <dd>{server.headerKeys.length ? server.headerKeys.join(", ") : t("None", "なし")}</dd>
          </>}
        </dl>
        <p className="dialog-description mcp-consent-note">{t(
          "If this definition changes later, trust is removed and you are asked again.",
          "この定義が後で変更されると信頼は解除され、再度確認します。",
        )}</p>
        <div className="dialog-actions">
          <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t("Cancel", "キャンセル")}</button>
          <button type="button" className="primary" disabled={busy} onClick={onConfirm}>{local ? t("Allow to run", "実行を許可") : t("Trust server", "サーバーを信頼")}</button>
        </div>
      </div>
    </dialog>
  );
}
