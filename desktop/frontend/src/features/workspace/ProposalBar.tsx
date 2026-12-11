import { useCallback, useEffect, useRef, useState } from "react";
import { Bot, Check, Undo2 } from "lucide-react";
import { APIError, json, query } from "../../api";
import { useI18n } from "../../i18n";

// The AI's last proposal for one file, as GET /files/history returns it.
export type Proposal = {
  available: boolean;
  index?: number;
  run_id?: string;
  created_at?: number;
  matches_current: boolean;
  reason?: "" | "none" | "too_large" | "legacy";
  etag?: string;
};
type HistoryResponse = { proposal?: Proposal };

type Phase = "idle" | "confirming" | "restoring" | "restored";

function errorMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error);
}

// ProposalBar sits above a single-file diff. It says when the file no longer
// matches what the AI wrote (the user edited it afterwards) and offers to go
// back to the AI's version after an inline confirmation.
export default function ProposalBar({
  path,
  cwd,
  sessionID,
  version,
  diff = "",
  onRestored,
}: {
  path: string;
  cwd: string;
  sessionID: string;
  version: number;
  // The file's current diff text: when it changes (an edit made outside the
  // app, then a refresh), the proposal is read again.
  diff?: string;
  onRestored: () => void;
}) {
  const { t } = useI18n();
  const sequence = useRef(0);
  const [proposal, setProposal] = useState<Proposal | null>(null);
  const [phase, setPhase] = useState<Phase>("idle");
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const current = ++sequence.current;
    try {
      const history = await json<HistoryResponse>(
        "/files/history" + query({ cwd, sessionID, path, limit: "1" }),
      );
      if (current !== sequence.current) return;
      const next = history?.proposal ?? null;
      setProposal(next);
      // A later edit hides the "restored" note again and brings back the button.
      if (next && !next.matches_current) setPhase((value) => (value === "restored" ? "idle" : value));
    } catch {
      // History is optional context for the diff; without it the bar stays hidden.
      if (current === sequence.current) setProposal(null);
    }
  }, [cwd, sessionID, path]);

  // Another file (or workspace) starts from a clean bar; a new diff version
  // only reloads, so the "restored" note survives the refresh it causes.
  useEffect(() => {
    setPhase("idle");
    setError("");
  }, [cwd, sessionID, path]);

  useEffect(() => {
    void load();
    return () => {
      sequence.current++;
    };
  }, [load, version, diff]);

  async function restore() {
    if (!proposal?.available || phase === "restoring") return;
    setPhase("restoring");
    setError("");
    try {
      await json(
        "/files/history/restore" + query({ cwd, sessionID }),
        "POST",
        { path, target: "proposal", expected_etag: proposal.etag ?? "" },
      );
      setPhase("restored");
      await load();
      onRestored();
    } catch (reason) {
      setPhase("idle");
      if (reason instanceof APIError && reason.status === 409) {
        setError(t(
          "The file changed. It has been reloaded; try again.",
          "ファイルが変わりました。読み直したので、もう一度お試しください。",
        ));
      } else {
        setError(errorMessage(reason));
      }
      await load();
    }
  }

  if (phase === "restored" && (!proposal || proposal.matches_current)) {
    return <div className="proposal-bar is-done" role="status">
      <Check size={14} aria-hidden="true" />
      <span className="proposal-bar-text">{t("Back to the AI's version.", "AI の案に戻しました。")}</span>
    </div>;
  }
  if (!proposal) return null;
  if (!proposal.available) {
    if (proposal.reason !== "too_large") return null;
    return <div className="proposal-bar" role="note">
      <Bot size={14} aria-hidden="true" />
      <span className="proposal-bar-text">{t(
        "This file is too large to go back to the AI's version.",
        "大きいファイルなので AI の案に戻せません。",
      )}</span>
    </div>;
  }
  if (proposal.matches_current) return null;

  const busy = phase === "restoring";
  return <div className="proposal-bar" role="group" aria-label={t("AI's version of this file", "このファイルの AI の案")}>
    <div className="proposal-bar-row">
      <Bot size={14} aria-hidden="true" />
      <span className="proposal-bar-text">{t(
        "Differs from the AI's version (you edited it).",
        "AI の案と違います（あなたの直しがあります）。",
      )}</span>
      {phase === "idle" && <button
        type="button"
        className="secondary proposal-bar-open"
        onClick={() => { setError(""); setPhase("confirming"); }}
      >
        <Undo2 size={14} aria-hidden="true" />
        {t("Back to the AI's version", "AI の案に戻す")}
      </button>}
    </div>
    {(phase === "confirming" || busy) && <div className="proposal-bar-confirm" role="group" aria-label={t("Confirm going back to the AI's version", "AI の案に戻す確認")}>
      <p>{t(
        "The current content will be replaced with the AI's version. The current content stays in the file history.",
        "今の中身を AI の案に置き換えます。今の中身は履歴に残ります。",
      )}</p>
      <div className="proposal-bar-actions">
        <button type="button" className="primary proposal-bar-apply" disabled={busy} onClick={() => void restore()}>
          {busy ? t("Restoring…", "戻しています…") : t("Restore", "戻す")}
        </button>
        <button type="button" className="secondary proposal-bar-cancel" disabled={busy} onClick={() => setPhase("idle")}>
          {t("Cancel", "やめる")}
        </button>
      </div>
    </div>}
    {error && <p className="proposal-bar-error" role="alert">{error}</p>}
  </div>;
}
