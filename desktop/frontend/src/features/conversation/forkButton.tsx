import { useRef, useState } from "react";
import { GitBranch } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { useInlineConfirm, useOpener } from "./useInlineConfirm";
import { forkHeaders, forkPath, forkRequestBody, forkedSessionID, isForkConflict, type ForkResult } from "./fork";

function errorText(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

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
  const { opener, back } = useOpener(state !== "idle");
  const cancel = () => { back(); setState("idle"); setError(""); };
  const keep = useInlineConfirm(state === "confirm", cancel);

  const create = async () => {
    setError("");
    setState("busy");
    try {
      const result = await json<ForkResult>(forkPath(sessionID), "POST", forkRequestBody(seq), forkHeaders(key.current));
      const id = forkedSessionID(result);
      if (!id) {
        setError(t("The server did not return a new thread.", "サーバーから新しいスレッドが返されませんでした。"));
        setState("confirm");
        return;
      }
      key.current = crypto.randomUUID();
      setState("idle");
      onCreated(id);
    } catch (reason) {
      setError(isForkConflict(reason)
        ? t("This thread is running. Wait for the current run to finish, then branch.", "このスレッドは実行中です。現在の実行が終わってから分岐してください。")
        : errorText(reason));
      setState("confirm");
    }
  };

  if (state === "idle") {
    const label = t("Branch from here", "ここから分岐");
    return (
      <button
        ref={opener}
        type="button"
        className="message-action-button"
        aria-label={label}
        title={t("Create a new thread with the conversation up to this message", "このメッセージまでの会話を複製した新しいスレッドを作る")}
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
    >
      <span>{t("Create a new thread with the conversation up to this message?", "このメッセージまでの会話を複製した新しいスレッドを作成しますか？")}</span>
      <button type="button" className="message-action-button is-primary" disabled={state === "busy"} onClick={() => void create()}>
        {state === "busy" ? t("Creating…", "作成中…") : t("Create", "作成")}
      </button>
      <button ref={keep} type="button" className="message-action-button" disabled={state === "busy"} onClick={cancel}>
        {t("Cancel", "キャンセル")}
      </button>
      {error ? <span className="fork-error" role="alert">{error}</span> : null}
    </span>
  );
}

