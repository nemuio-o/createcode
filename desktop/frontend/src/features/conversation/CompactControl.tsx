import { useEffect, useRef, useState } from "react";
import { ChevronDown, ChevronRight } from "lucide-react";
import { APIError } from "../../api";
import { useI18n } from "../../i18n";

export type CompactResult = {
  summary: string;
  through_seq: number;
  dropped_messages: number;
};

type CompactControlProps = {
  sessionID: string;
  disabledReason?: string;
  compact: (sessionID: string, focus: string) => Promise<CompactResult>;
};

type Failure = { empty: boolean; message: string };

function isNothingToCompact(reason: unknown): reason is APIError {
  return (
    reason instanceof APIError &&
    reason.status === 400 &&
    (/nothing to compact/i.test(reason.message) ||
      reason.payload?.title === "nothing to compact")
  );
}

function failureText(reason: unknown): string {
  const message = reason instanceof Error ? reason.message : String(reason);
  return message.trim().replace(/[.\s]+$/, "");
}

export function CompactControl({ sessionID, disabledReason, compact }: CompactControlProps) {
  const { t } = useI18n();
  const [focus, setFocus] = useState("");
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<CompactResult | null>(null);
  const [showSummary, setShowSummary] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);
  const busy = useRef(false);
  const activeSession = useRef(sessionID);

  useEffect(() => {
    activeSession.current = sessionID;
    setResult(null);
    setShowSummary(false);
    setFailure(null);
  }, [sessionID]);

  async function run() {
    if (busy.current || disabledReason || !sessionID) return;
    busy.current = true;
    const target = sessionID;
    setRunning(true);
    setResult(null);
    setShowSummary(false);
    setFailure(null);
    try {
      const next = await compact(target, focus.trim());
      if (activeSession.current !== target) return;
      setResult(next);
    } catch (reason) {
      if (activeSession.current !== target) return;
      setFailure({ empty: isNothingToCompact(reason), message: failureText(reason) });
    } finally {
      busy.current = false;
      setRunning(false);
    }
  }

  return (
    <section className="compact-control" aria-labelledby="compact-control-title">
      <h3 id="compact-control-title" className="compact-control-title">
        {t("Compact conversation", "会話を圧縮")}
      </h3>
      <p className="compact-control-intro">
        {t(
          "Replace older messages with a summary the agent keeps using. The messages stay visible here.",
          "古いメッセージを、エージェントが引き続き使う要約に置き換えます。メッセージはここに表示されたままです。",
        )}
      </p>
      <label className="compact-control-focus">
        <span>{t("Focus (optional)", "焦点（任意）")}</span>
        <input
          type="text"
          value={focus}
          placeholder={t("For example: keep the API decisions", "例: APIの決定事項を残す")}
          disabled={running}
          onChange={(event) => setFocus(event.target.value)}
        />
      </label>
      <button
        type="button"
        className="primary compact-control-run"
        disabled={running || !!disabledReason || !sessionID}
        onClick={() => void run()}
      >
        {running ? t("Compacting…", "圧縮中…") : t("Compact now", "今すぐ圧縮")}
      </button>
      {disabledReason && (
        <p className="compact-control-disabled" role="note">
          {disabledReason}
        </p>
      )}
      {running && (
        <p className="compact-control-status" role="status">
          {t(
            "Summarizing the conversation. This can take a minute.",
            "会話を要約しています。1分ほどかかることがあります。",
          )}
        </p>
      )}
      {result && !running && (
        <div className="compact-control-result">
          <p className="compact-control-status" role="status">
            {t(
              `Compacted ${result.dropped_messages} messages into a summary.`,
              `${result.dropped_messages}件のメッセージを要約に圧縮しました。`,
            )}
          </p>
          <button
            type="button"
            className="compact-control-summary-toggle"
            aria-expanded={showSummary}
            onClick={() => setShowSummary((value) => !value)}
          >
            {showSummary ? (
              <ChevronDown size={13} aria-hidden="true" />
            ) : (
              <ChevronRight size={13} aria-hidden="true" />
            )}
            {showSummary ? t("Hide summary", "要約を隠す") : t("Show summary", "要約を表示")}
          </button>
          {showSummary && (
            <div className="compact-control-summary" tabIndex={0}>
              {result.summary}
            </div>
          )}
        </div>
      )}
      {failure && (
        <p className="compact-control-error" role="alert">
          {failure.empty
            ? t(
                "There is not enough conversation to compact yet (at least 4 messages).",
                "まだ圧縮できるほど会話がありません（最低4件のメッセージが必要です）。",
              )
            : t(
                `Compaction failed: ${failure.message}. Nothing was changed.`,
                `圧縮に失敗しました: ${failure.message}。変更はありません。`,
              )}
        </p>
      )}
    </section>
  );
}
