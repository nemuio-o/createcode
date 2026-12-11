import { useRef, useState } from "react";
import { GitBranch } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { forkHeaders, forkPath, forkRequestBody, forkedSessionID, isForkConflict, type ForkResult } from "./fork";

function errorText(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

/**
 * "Branch from here" copies the conversation up to this message into a new
 * session. It confirms inline because it creates a second session. The API
 * answers 409 while a run is active, which this explains in place.
 */
export function ForkButton({ sessionID, seq, onCreated, disabled = false }: {
  sessionID: string;
  seq: number;
  onCreated: (sessionID: string) => void;
  disabled?: boolean;
}) {
  const { t } = useI18n();
  const [state, setState] = useState<"idle" | "confirm" | "busy">("idle");
  const [error, setError] = useState("");
  const key = useRef(crypto.randomUUID());

  const create = async () => {
    setError("");
    setState("busy");
    try {
      const result = await json<ForkResult>(forkPath(sessionID), "POST", forkRequestBody(seq), forkHeaders(key.current));
      const id = forkedSessionID(result);
      if (!id) {
        setError(t("The server did not return a new session.", "サーバーから新しいセッションが返されませんでした。"));
        setState("confirm");
        return;
      }
      key.current = crypto.randomUUID();
      setState("idle");
      onCreated(id);
    } catch (reason) {
      setError(isForkConflict(reason)
        ? t("This session is running. Wait for the current run to finish, then branch.", "このセッションは実行中です。現在のRunが終わってから分岐してください。")
        : errorText(reason));
      setState("confirm");
    }
  };

  if (state === "idle") {
    const label = t("Branch from here", "ここから分岐");
    return (
      <button
        type="button"
        className="message-action-button"
        aria-label={label}
        title={t("Create a new session with the conversation up to this message", "このメッセージまでの会話を複製した新しいセッションを作る")}
        disabled={disabled}
        onClick={() => setState("confirm")}
      >
        <GitBranch size={14} aria-hidden="true" />
      </button>
    );
  }

  return (
    <span
      className="fork-confirm"
      role="group"
      aria-label={t("Confirm branch", "分岐の確認")}
      onKeyDown={(event) => {
        if (event.key === "Escape") {
          event.stopPropagation();
          setState("idle");
          setError("");
        }
      }}
    >
      <span>{t("Create a new session with the conversation up to this message?", "このメッセージまでの会話を複製した新しいセッションを作成しますか？")}</span>
      <button type="button" className="message-action-button is-primary" disabled={state === "busy"} onClick={() => void create()}>
        {state === "busy" ? t("Creating…", "作成中…") : t("Create", "作成")}
      </button>
      <button type="button" className="message-action-button" disabled={state === "busy"} onClick={() => { setState("idle"); setError(""); }}>
        {t("Cancel", "キャンセル")}
      </button>
      {error ? <span className="fork-error" role="alert">{error}</span> : null}
    </span>
  );
}
