import { useI18n } from "../../i18n";
import { useEffect, useMemo, useRef, useState } from "react";
import { MessageSquare, Plus } from "lucide-react";
import { items, json, request } from "../../api";
import { SPLIT_DIFF_MIN_WIDTH, splitDiffRows } from "./diffSplit";
type Comment = {
  id: number;
  session_id: string;
  file: string;
  line: number;
  side: string;
  body: string;
  old_line: number;
  new_line: number;
  code: string;
  revision: string;
  resolved: boolean;
  anchor_state: string;
  response_run_id: string;
  response_state: string;
};
type Line = {
  text: string;
  file: string;
  oldLine: number;
  newLine: number;
  side: string;
  line: number;
  code: string;
};
function diffLines(diff: string): Line[] {
  let file = "",
    oldLine = 0,
    newLine = 0;
  return diff.split("\n").map((text) => {
    if (text.startsWith("--- a/")) file = text.slice(6).replace(/\r$/, "");
    if (text.startsWith("+++ b/")) file = text.slice(6).replace(/\r$/, "");
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(text);
    if (hunk) {
      oldLine = Number(hunk[1]);
      newLine = Number(hunk[2]);
    }
    const content =
      !text.startsWith("+++") &&
      !text.startsWith("---") &&
      /^[ +\-]/.test(text) &&
      !!file &&
      !hunk;
    const side = text.startsWith("-") ? "old" : "new";
    const result = {
      text,
      file,
      oldLine: content && !text.startsWith("+") ? oldLine : 0,
      newLine: content && !text.startsWith("-") ? newLine : 0,
      side,
      line: content ? (side === "old" ? oldLine : newLine) : 0,
      code: content ? text.slice(1) : "",
    };
    if (content) {
      if (!text.startsWith("+")) oldLine++;
      if (!text.startsWith("-")) newLine++;
    }
    return result;
  });
}
const errorMessage = (error: unknown) =>
  error instanceof Error ? error.message : String(error);
export default function DiffReview({
  sessionID,
  diff,
  visibleDiff,
  version,
  onReply,
  initialScroll,
  onScroll,
}: {
  sessionID: string;
  diff: string;
  visibleDiff: string;
  version: number;
  initialScroll: number;
  onScroll: (scroll: number) => void;
  onReply: () => void;
}) {
  const { t, language } = useI18n();
  const scrollElement = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (scrollElement.current) scrollElement.current.scrollTop = initialScroll;
  }, [sessionID, visibleDiff]);
  const lines = useMemo(() => diffLines(visibleDiff), [visibleDiff]);
  // A wide diff area shows the old and new text side by side (screen-size plan 5-4).
  const rootElement = useRef<HTMLDivElement>(null);
  const [split, setSplit] = useState(false);
  useEffect(() => {
    const element = rootElement.current;
    if (!element || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => setSplit(entry.contentRect.width >= SPLIT_DIFF_MIN_WIDTH));
    observer.observe(element);
    return () => observer.disconnect();
  }, []);
  const splitRows = useMemo(() => split ? splitDiffRows(lines) : [], [split, lines]);
  const allLines = useMemo(() => diffLines(diff), [diff]);
  const [comments, setComments] = useState<Comment[]>([]);
  const [revision, setRevision] = useState("");
  const [anchor, setAnchor] = useState<Line>();
  const [anchorRevision, setAnchorRevision] = useState("");
  const [anchorDiff, setAnchorDiff] = useState("");
  const [hashedDiff, setHashedDiff] = useState("");
  const [body, setBody] = useState("");
  const bodyRef = useRef(body);
  bodyRef.current = body;
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [showResolved, setShowResolved] = useState(false);
  const [reattach, setReattach] = useState<Comment>();
  const [newAnchor, setNewAnchor] = useState<{
    line: Line;
    revision: string;
    diff: string;
  }>();
  const attempt = useRef({ signature: "", key: "" });
  const retryKeys = useRef(new Map<number, string>());
  const sessionRef = useRef(sessionID);
  sessionRef.current = sessionID;
  async function refresh() {
    if (!sessionID) {
      setComments([]);
      return;
    }
    const id = sessionID;
    try {
      const value = await items<Comment>(
        `/sessions/${encodeURIComponent(id)}/comments`,
      );
      if (sessionRef.current === id) setComments(value);
    } catch (error) {
      if (sessionRef.current === id) setError(errorMessage(error));
    }
  }
  useEffect(() => {
    setComments([]);
    setBusy(false);
    setNewAnchor(undefined);
    setAnchor(undefined);
    setReattach(undefined);
    setError("");
    void refresh();
  }, [sessionID]);
  useEffect(() => {
    void refresh();
  }, [version]);
  useEffect(() => {
    let alive = true;
    crypto.subtle
      .digest("SHA-256", new TextEncoder().encode(diff))
      .then((hash) => {
        if (alive) {
          setHashedDiff(diff);
          setRevision(
            Array.from(new Uint8Array(hash), (value) =>
              value.toString(16).padStart(2, "0"),
            ).join(""),
          );
        }
      });
    return () => {
      alive = false;
    };
  }, [diff]);
  async function patch(comment: Comment, body: unknown) {
    const path = `/sessions/${encodeURIComponent(sessionID)}/comments/${comment.id}`;
    const response = await request(path);
    const etag = Object.entries(response.headers).find(
      ([name]) => name.toLowerCase() === "etag",
    )?.[1];
    if (!etag)
      throw new Error(
        "The server did not provide a comment version. Refresh before trying again.",
      );
    await request(path, "PATCH", body, { "If-Match": etag });
    await refresh();
  }
  async function chooseLine(line: Line) {
    if (!sessionID || !line.line || hashedDiff !== diff) return;
    if (reattach) {
      setNewAnchor({ line, revision, diff });
    } else {
      if (
        anchor &&
        (anchor.file !== line.file ||
          anchor.side !== line.side ||
          anchor.line !== line.line ||
          anchorDiff !== diff ||
          anchorRevision !== revision)
      )
        setBody("");
      setAnchor(line);
      setAnchorRevision(revision);
      setAnchorDiff(diff);
    }
  }
  function commentButton(line: Line) {
    return (
        <button
          aria-label={t(`Comment on ${line.file} ${line.side} line ${line.line}`, `${line.file} ${line.side} ${line.line}行にコメント`)}
          title={!sessionID ? t("Open a session to comment on this change.", "コメントするにはセッションを開いてください。") : !line.line ? t("Comments attach to file content lines.", "ファイル内容の行にコメントできます。") : busy ? t("Wait for the current comment operation to finish.", "現在のコメント操作が完了するまでお待ちください。") : hashedDiff !== diff ? t("Preparing this revision…", "このリビジョンを準備中…") : t(`Comment on ${line.file}, line ${line.line}`, `${line.file} の ${line.line}行にコメント`)}
          className="line-comment"
          disabled={!sessionID || !line.line || busy || hashedDiff !== diff}
          onClick={() => void chooseLine(line)}
        >
          <Plus size={11} />
        </button>
    );
  }
  // One half of a side-by-side row: the old side shows the old line number, the new side the new one.
  function renderSide(line: Line | null, side: "old" | "new") {
    if (!line) return <div className={`review-line review-side review-side-${side} review-side-empty`} aria-hidden="true" />;
    const changed = line.text.startsWith("+") ? "addition" : line.text.startsWith("-") ? "deletion" : "";
    return (
      <div className={`review-line review-side review-side-${side} ${changed}`}>
        {/* An unchanged line is commented on from the new side only. */}
        {side === "new" || changed ? commentButton(line) : <span className="line-comment-space" aria-hidden="true" />}
        <span className="review-number">{(side === "old" ? line.oldLine : line.newLine) || ""}</span>
        <code>{line.code || " "}</code>
      </div>
    );
  }
  return (
    <div className="diff-review" ref={rootElement}>
      {!sessionID && (
        <p className="capability-note">
          {t("Open a session to discuss specific lines with the assistant.", "特定の行についてアシスタントと話し合うには、セッションを開いてください。")}
        </p>
      )}
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
      {reattach && (
        <div className="anchor-prompt" role="status">
          {t(`Select the current line for comment #${reattach.id}.`, `コメント #${reattach.id} の現在の行を選択してください。`)}
          <button
            className="text-button"
            onClick={() => {
              setReattach(undefined);
              setNewAnchor(undefined);
            }}
          >
            {t("Cancel", "キャンセル")}
          </button>
        </div>
      )}
      {reattach && newAnchor && (
        <div
          className="git-confirm"
          role="region"
          aria-label={t("Confirm comment location", "コメント位置の確認")}
        >
          <h3>{t("Confirm new location", "新しい位置を確認")}</h3>
          <p>
            {newAnchor.line.file} · {newAnchor.line.side} line{" "}
            {newAnchor.line.line}
          </p>
          <pre>{newAnchor.line.code}</pre>
          {newAnchor.diff !== diff && (
            <p className="field-error">
              {t("The diff changed again. Select a current line before confirming.", "差分が再び変更されました。確認する前に現在の行を選択してください。")}
            </p>
          )}
          <div>
            <button
              className="secondary"
              disabled={busy}
              onClick={() => setNewAnchor(undefined)}
            >
              {t("Choose another line", "別の行を選択")}
            </button>
            <button
              className="primary"
              disabled={busy || newAnchor.diff !== diff}
              onClick={async () => {
                setBusy(true);
                setError("");
                try {
                  await patch(reattach, {
                    file: newAnchor.line.file,
                    side: newAnchor.line.side,
                    line: newAnchor.line.line,
                    oldLine: newAnchor.line.oldLine,
                    newLine: newAnchor.line.newLine,
                    code: newAnchor.line.code,
                    revision: newAnchor.revision,
                    anchorState: "matched",
                  });
                  setNewAnchor(undefined);
                  setReattach(undefined);
                } catch (error) {
                  setError(errorMessage(error));
                } finally {
                  setBusy(false);
                }
              }}
            >
              {t("Confirm location", "位置を確定")}
            </button>
          </div>
        </div>
      )}
      <div
        className="review-diff"
        aria-label={t("Working diff", "作業中の差分")}
        ref={scrollElement}
        onScroll={(event) => onScroll(event.currentTarget.scrollTop)}
      >
        {split
          ? splitRows.map((row, index) => row.kind === "full"
            ? <div className={`review-line review-line-full ${row.line.text.startsWith("@@") ? "hunk" : ""}`} key={index}><code>{row.line.text || " "}</code></div>
            : <div className="review-split-row" key={index}>
              {renderSide(row.left, "old")}
              {renderSide(row.right, "new")}
            </div>)
          : lines.map((line, index) => (
          <div
            className={`review-line ${line.text.startsWith("+") ? "addition" : line.text.startsWith("-") ? "deletion" : line.text.startsWith("@@") ? "hunk" : ""}`}
            key={index}
          >
            {commentButton(line)}
            <span className="review-number">{line.oldLine || ""}</span>
            <span className="review-number">{line.newLine || ""}</span>
            <code>{line.text || " "}</code>
          </div>
        ))}
      </div>
      {anchor && (
        <form
          className="diff-comment-compose"
          onSubmit={async (event) => {
            event.preventDefault();
            if (
              busy ||
              !body.trim() ||
              anchorDiff !== diff ||
              hashedDiff !== diff
            )
              return;
            const submittedBody = body;
            const submittedSession = sessionID;
            setBusy(true);
            setError("");
            const payload = {
              file: anchor.file,
              line: anchor.line,
              side: anchor.side,
              oldLine: anchor.oldLine,
              newLine: anchor.newLine,
              code: anchor.code,
              revision: anchorRevision,
              body: body.trim(),
            };
            const signature = JSON.stringify([sessionID, payload]);
            if (attempt.current.signature !== signature)
              attempt.current = { signature, key: crypto.randomUUID() };
            try {
              const response = await json<{
                comment: Comment;
                responseError?: string;
              }>(
                `/sessions/${encodeURIComponent(sessionID)}/comments`,
                "POST",
                payload,
                { "Idempotency-Key": attempt.current.key },
              );
              attempt.current = { signature: "", key: "" };
              if (sessionRef.current !== submittedSession) return;
              setBody((value) => (value === submittedBody ? "" : value));
              if (bodyRef.current === submittedBody) setAnchor(undefined);
              if (response.responseError)
                setError(
                  t(`Comment saved. Assistant response failed: ${response.responseError}`, `コメントは保存されましたが、アシスタントの応答に失敗しました: ${response.responseError}`),
                );
              await refresh();
              onReply();
            } catch (error) {
              setError(errorMessage(error));
            } finally {
              setBusy(false);
            }
          }}
        >
          <strong>
            {anchor.file} · {anchor.side} line {anchor.line}
          </strong>
          <pre>{anchor.code}</pre>
          {anchorDiff !== diff && (
            <p className="field-error" role="alert">
              {t("The diff changed. Select the current line again before sending. Your comment text is retained.", "差分が変更されました。送信前に現在の行を再選択してください。コメント本文は保持されています。")}
            </p>
          )}
          <textarea
            autoFocus
            aria-label={t("Diff comment", "差分へのコメント")}
            required
            value={body}
            onChange={(event) => setBody(event.target.value)}
            placeholder={t("Explain what should change or ask about this line…", "変更すべき内容や、この行についての質問を入力…")}
          />
          <div>
            <button
              className="secondary"
              type="button"
              disabled={busy}
              onClick={() => setAnchor(undefined)}
            >
              {t("Cancel", "キャンセル")}
            </button>
            <button
              className="primary"
              disabled={
                busy ||
                !body.trim() ||
                !anchorRevision ||
                anchorDiff !== diff ||
                hashedDiff !== diff
              }
            >
              {busy ? t("Saving comment…", "コメントを保存中…") : t("Comment and ask assistant", "コメントしてアシスタントに質問")}
            </button>
          </div>
        </form>
      )}
      {sessionID && (
        <div className="review-comments">
          <div className="pane-heading">
            <h2>
              <MessageSquare size={13} />
              {t("Review comments", "レビューコメント")}
            </h2>
            <label>
              <input
                type="checkbox"
                checked={showResolved}
                onChange={(event) => setShowResolved(event.target.checked)}
              />
              {t("Show resolved", "解決済みも表示")}
            </label>
          </div>
          {comments
            .filter((comment) => showResolved || !comment.resolved)
            .map((comment) => {
              const candidates = allLines.filter(
                (line) =>
                  line.file === comment.file &&
                  line.side === comment.side &&
                  line.code === comment.code &&
                  line.line,
              );
              const locationChanged =
                comment.anchor_state !== "matched" ||
                (comment.revision !== revision &&
                  (candidates.length !== 1 ||
                    candidates[0].line !== comment.line));
              return (
                <article className="review-comment" key={comment.id}>
                  <strong>
                    {comment.file} · {comment.side} line {comment.line}
                  </strong>
                  <p>{comment.body}</p>
                  <small>
                    {t("Comment saved · Assistant", "コメントを保存済み · アシスタント")} {language === "ja" ? ({ pending: "待機中", running: "実行中", completed: "完了", failed: "失敗", uncertain: "状態不明", interrupted_unknown: "中断・状態不明" } as Record<string, string>)[comment.response_state] || comment.response_state : comment.response_state}
                    {comment.resolved ? t(" · Resolved", " · 解決済み") : t(" · Unresolved", " · 未解決")}
                  </small>
                  {locationChanged && (
                    <div className="anchor-prompt">
                      {t("The code changed. Confirm where this comment belongs.", "コードが変更されました。コメントの位置を確認してください。")}
                      <button
                        className="text-button"
                        onClick={() => {
                          setReattach(comment);
                          setNewAnchor(undefined);
                        }}
                      >
                        {t("Select current line", "現在の行を選択")}
                      </button>
                    </div>
                  )}
                  <div>
                    <button
                      className="text-button"
                      disabled={busy}
                      onClick={async () => {
                        setBusy(true);
                        try {
                          await patch(comment, { resolved: !comment.resolved });
                        } catch (error) {
                          setError(errorMessage(error));
                        } finally {
                          setBusy(false);
                        }
                      }}
                    >
                      {comment.resolved ? t("Reopen", "再オープン") : t("Resolve", "解決済みにする")}
                    </button>
                    {comment.response_state === "failed" && (
                      <button
                        className="text-button"
                        disabled={busy}
                        onClick={async () => {
                          setBusy(true);
                          setError("");
                          try {
                            let key = retryKeys.current.get(comment.id);
                            if (!key) {
                              key = crypto.randomUUID();
                              retryKeys.current.set(comment.id, key);
                            }
                            await json(
                              `/sessions/${encodeURIComponent(sessionID)}/comments/${comment.id}/respond`,
                              "POST",
                              {},
                              { "Idempotency-Key": key },
                            );
                            retryKeys.current.delete(comment.id);
                            await refresh();
                            onReply();
                          } catch (error) {
                            setError(
                              `Comment remains saved. ${errorMessage(error)}`,
                            );
                          } finally {
                            setBusy(false);
                          }
                        }}
                      >
                        {t("Retry assistant response", "アシスタントの応答を再試行")}
                      </button>
                    )}
                  </div>
                  {["uncertain", "interrupted_unknown"].includes(
                    comment.response_state,
                  ) && (
                    <p className="capability-note">
                      {t("Response status is uncertain. Check running tasks before requesting another response.", "応答の状態は不明です。再度応答を要求する前に実行中のタスクを確認してください。")}
                    </p>
                  )}
                </article>
              );
            })}
          {!comments.length && (
            <p className="subtle">
              {t("Use the line buttons to add a review comment.", "行のボタンからレビューコメントを追加できます。")}
            </p>
          )}
        </div>
      )}
    </div>
  );
}
