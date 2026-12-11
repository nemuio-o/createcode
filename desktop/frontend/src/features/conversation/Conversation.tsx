import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState, type ComponentType } from "react";
import { useI18n } from "../../i18n";
import { ArrowDown, Image as ImageIcon, Pencil } from "lucide-react";
import { json, type Approval, type EventRow, type Run, type RunDetail, type StoredMessage } from "../../api";
import type { PlanStep } from "./planEvents";
import { isStoppedStatus } from "./stoppedRun";
import { StoppedRunList } from "./StoppedRunList";
import { resumeOffer, resumeReasonText, retryOffer, retryReasonText, timeLimitText, useRunControls } from "./runResume";
import QueuedInstructions from "./QueuedInstructions";
import { ActivityStream } from "./ActivityStream";
import { SearchHighlight } from "../search/SearchHighlight";
import { lastAssistantSeq, regeneratePlan } from "./messageActions";
import { MarkButton, RegenerateButton, RewindToHereButton, SendToSessionButton } from "./messageActionControls";
import { QuoteButton } from "../composer/QuoteButton";
import { ForkButton } from "./forkButton";
import { SecondOpinionButton } from "./secondOpinionButton";
import { Subagents } from "./Subagents";
import { UncertainNotice } from "./UncertainNotice";
import { toolResultFailed, uncertainReasons } from "./uncertainOutput";
import { precedingUserRequest, type OpinionModelChoice } from "./opinion";
import { countLabel, runStatusLabel, stateWordLabel } from "./stateWords";

type MarkdownRenderer = ComponentType<{ content: string }>;
type MarkdownLoader = () => Promise<{ MarkdownMessage: MarkdownRenderer }>;
type ConversationToolCall = NonNullable<StoredMessage["Message"]["tool_calls"]>[number];
type ToolOperation = { call: ConversationToolCall; result?: StoredMessage };

let markdownModule: ReturnType<MarkdownLoader> | null = null;

function loadMarkdown(): ReturnType<MarkdownLoader> {
  if (!markdownModule) {
    markdownModule = import("./MarkdownMessage").catch((error: unknown) => {
      markdownModule = null;
      throw error;
    });
  }
  return markdownModule;
}

export function MessageContent({ content, loader = loadMarkdown }: { content: string; loader?: MarkdownLoader }) {
  const { t } = useI18n();
  const [MarkdownMessage, setMarkdownMessage] = useState<MarkdownRenderer | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let active = true;
    setMarkdownMessage(null);
    setFailed(false);
    void loader().then(({ MarkdownMessage: component }) => {
      if (active) setMarkdownMessage(() => component);
    }).catch(() => {
      if (active) setFailed(true);
    });
    return () => { active = false; };
  }, [loader, attempt]);
  if (failed) {
    return <div className="markdown-content markdown-load-error" role="alert">
      <p>{t("Formatted message could not be loaded. The original text is retained.", "整形済みメッセージを読み込めませんでした。元の文章は保持されています。")} <button onClick={() => setAttempt((value) => value + 1)}>{t("Retry formatting","整形を再試行")}</button></p>
      <pre>{content}</pre>
    </div>;
  }
  return MarkdownMessage ? <MarkdownMessage content={content} /> : <div className="markdown-content" aria-busy="true" />;
}

type InlineImagePreview = { index: number; mediaType: string; data: string };
const inlineImagePreviewRequests = new Map<string, Promise<InlineImagePreview[]>>();

function loadInlineImagePreviews(sessionID: string, seq: number) {
  const key = `${sessionID}:${seq}`;
  const cached = inlineImagePreviewRequests.get(key);
  if (cached) return cached;
  const request = json<{ inlineImages?: InlineImagePreview[] }>(`/sessions/${encodeURIComponent(sessionID)}/messages/${seq}?includeInlineImages=1`)
    .then((result) => Array.isArray(result.inlineImages) ? result.inlineImages : [])
    .catch((error) => {
      inlineImagePreviewRequests.delete(key);
      throw error;
    });
  inlineImagePreviewRequests.set(key, request);
  return request;
}

function MessageAttachments({ sessionID, message }: { sessionID: string; message: StoredMessage }) {
  const { t } = useI18n();
  const container = useRef<HTMLDivElement>(null);
  const [previews, setPreviews] = useState<InlineImagePreview[]>([]);
  const [status, setStatus] = useState<"idle" | "loading" | "loaded" | "failed">("idle");
  const [attempt, setAttempt] = useState(0);
  const paths = message.Attachments || [];
  const hasInlineImages = paths.some((path) => path.startsWith("browser-upload/") || path.startsWith("browser-preview/"));

  useEffect(() => {
    if (!hasInlineImages) return;
    let active = true;
    const load = () => {
      if (!active) return;
      setStatus("loading");
      void loadInlineImagePreviews(sessionID, message.Seq).then((items) => {
        if (!active) return;
        setPreviews(items);
        setStatus("loaded");
      }).catch(() => {
        if (active) setStatus("failed");
      });
    };
    const node = container.current;
    if (!node || typeof IntersectionObserver === "undefined") {
      load();
      return () => { active = false; };
    }
    const scrollRoot = node.closest(".messages");
    const observer = new IntersectionObserver((entries) => {
      if (entries.some((entry) => entry.isIntersecting)) {
        observer.disconnect();
        load();
      }
    }, { root: scrollRoot, rootMargin: "240px 0px" });
    observer.observe(node);
    return () => { active = false; observer.disconnect(); };
  }, [attempt, hasInlineImages, message.Seq, sessionID]);

  if (!paths.length) return null;
  const previewByIndex = new Map(previews.map((preview) => [preview.index, preview]));
  return <div className="message-attachments" ref={container} aria-label={t("Attachments", "添付ファイル")}>
    {paths.map((path, index) => {
      const name = path.split(/[\\/]/).filter(Boolean).at(-1) || path;
      const preview = previewByIndex.get(index);
      if (preview) return <figure className="message-attachment-preview" key={`${index}:${path}`}>
        <img src={`data:${preview.mediaType};base64,${preview.data}`} alt={name} loading="lazy" />
        <figcaption title={name}>{name}</figcaption>
      </figure>;
      return <span className="message-attachment" key={`${index}:${path}`} title={path}>
        <ImageIcon size={13} />{name}
        {(path.startsWith("browser-upload/") || path.startsWith("browser-preview/")) && status === "loading" && <small>{t("Loading preview…", "プレビューを読み込み中…")}</small>}
        {(path.startsWith("browser-upload/") || path.startsWith("browser-preview/")) && status === "loaded" && <small>{t("Image bytes unavailable", "画像データは保存されていません")}</small>}
        {(path.startsWith("browser-upload/") || path.startsWith("browser-preview/")) && status === "failed" && <button type="button" onClick={() => {
          setStatus("idle");
          inlineImagePreviewRequests.delete(`${sessionID}:${message.Seq}`);
          setAttempt((value) => value + 1);
        }}>{t("Retry preview", "再試行")}</button>}
      </span>;
    })}
  </div>;
}

const scrollPositions = new Map<string, number>();

export const Conversation = memo(function Conversation({ sessionID, messages, events, eventHistoryState, runs, loading,   pendingPrompt,
  onCancelQueued = () => {},
  onCancelRun = () => {},
  onResumeRun = () => {},
  resumingRunId = "",
  onRetryRun,
  retryingRunId = "",
  queuedInstructions,
  onEditResend,
  empty,
  marks,
  onToggleMark,
  onSendToSession,
  onRegenerate,
  canRegenerate = false,
  onRewindTo,
  onLoadRunDetail,
  planSteps = [],
  onLoadExpiredApprovals,
  onQuote,
  onDraftPrompt,
  onFork,
  opinionModels = [],
  currentModel = "",
  onSecondOpinionQuote,
  waitingForYou = false,
  jumpTarget = null, onJumpHandled = () => {} }: {
  sessionID: string;
  messages: StoredMessage[];
  events: EventRow[];
  eventHistoryState: "complete" | "incomplete" | "failed";
  runs: Run[];
  loading: boolean;
  pendingPrompt: string;
  onCancelQueued?: (runId: string) => void;
  onCancelRun?: (runId: string) => void;
  onResumeRun?: (runId: string) => void;
  resumingRunId?: string;
  /** Retry a failed run from the step that failed. Hidden when absent. */
  onRetryRun?: (runId: string) => void;
  retryingRunId?: string;
  /** Instructions the active run accepted and has not read yet (undefined while reading, null when unavailable). */
  queuedInstructions?: string[] | null;
  onEditResend?: (text: string) => void;
  /** Puts text into the composer without sending it. */
  onDraftPrompt?: (text: string) => void;
  marks?: Record<number, boolean>;
  onToggleMark?: (seq: number) => void;
  onSendToSession?: (text: string) => void;
  onRegenerate?: (alreadyRewound?: boolean) => Promise<void>;
  canRegenerate?: boolean;
  onRewindTo?: (text: string) => void | Promise<void>;
  onLoadRunDetail?: (runID: string) => Promise<RunDetail>;
  /** The session's plan steps, for the done / left list after a run is stopped. */
  planSteps?: PlanStep[];
  onLoadExpiredApprovals?: () => Promise<Approval[]>;
  onQuote?: (text: string) => void;
  onFork?: (sessionID: string) => void;
  opinionModels?: OpinionModelChoice[];
  currentModel?: string;
  onSecondOpinionQuote?: (text: string) => void;
  /** The latest run is waiting on the user's answer (a pending question). */
  waitingForYou?: boolean;
  empty: React.ReactNode;
  jumpTarget?: { sessionId: string; seq?: number; eventId?: number; intentId?: string; runId?: string; tool?: string; actor?: string; outcome?: string; updatedAt?: number; snippet: string; term: string } | null;
  onJumpHandled?: (found: boolean) => void;
}) {
  const { t } = useI18n();
  const scroller = useRef<HTMLDivElement>(null);
  const follow = useRef(true);
  const previousSession = useRef(sessionID);
  const [showLatest, setShowLatest] = useState(false);
  const [highlightedTarget, setHighlightedTarget] = useState("");
  const lastReplySeq = lastAssistantSeq(messages);
  const sessionEvents = useMemo(() => events.filter((event) => event.session === sessionID), [events, sessionID]);
  const { toolOperations, groupedToolResults } = useMemo(() => {
    const operations = new Map<number, ToolOperation[]>();
    const groupedResults = new Set<number>();
    for (let index = 0; index < messages.length; index++) {
      const message = messages[index];
      const calls = message.Message.role === "assistant" ? message.Message.tool_calls : undefined;
      if (!calls?.length) continue;

      // Only attach consecutive tool replies. This keeps results under their
      // initiating turn without moving unrelated later messages in the transcript.
      const resultsByCallID = new Map<string, StoredMessage>();
      const callIDs = new Set(calls.map((call) => call.id));
      for (let next = index + 1; next < messages.length && messages[next].Message.role === "tool"; next++) {
        const result = messages[next];
        const callID = result.Message.tool_call_id;
        if (callID && callIDs.has(callID) && !resultsByCallID.has(callID)) {
          resultsByCallID.set(callID, result);
        }
      }
      const batch = calls.map((call) => {
        const result = resultsByCallID.get(call.id);
        if (result) groupedResults.add(result.Seq);
        return { call, result };
      });
      operations.set(message.Seq, batch);
    }
    return { toolOperations: operations, groupedToolResults: groupedResults };
  }, [messages]);
  const latestRun = [...runs].sort((a, b) => b.UpdatedAt - a.UpdatedAt)[0];
  const { resume: resumeInfo, retry: retryInfo } = useRunControls(latestRun, onLoadRunDetail, `${resumingRunId}:${retryingRunId}`);
  const resume = latestRun ? resumeOffer(latestRun, resumeInfo) : null;
  const retry = latestRun && onRetryRun && resume?.kind !== "button" ? retryOffer(latestRun, retryInfo) : null;
  useLayoutEffect(() => {
    const node = scroller.current;
    if (!node) return;
    if (previousSession.current !== sessionID) {
      scrollPositions.set(previousSession.current, node.scrollTop);
      previousSession.current = sessionID;
      node.scrollTop = scrollPositions.get(sessionID) || 0;
      follow.current = node.scrollHeight - node.scrollTop - node.clientHeight < 100;
      setShowLatest(!follow.current);
    }
  }, [sessionID]);
  useLayoutEffect(() => {
    const node = scroller.current;
    if (node && follow.current) node.scrollTop = node.scrollHeight;
    else if (node && (messages.length || events.length)) setShowLatest(true);
  }, [messages, sessionEvents, runs]);
  useLayoutEffect(() => {
    if (!jumpTarget || jumpTarget.sessionId !== sessionID || loading) return;
    const selector = jumpTarget.seq !== undefined
      ? `[data-message-seq="${jumpTarget.seq}"]`
      : jumpTarget.eventId !== undefined ? `[data-event-id="${jumpTarget.eventId}"]`
        : jumpTarget.intentId ? "[data-intent-id]" : "";
    const target = selector ? [...(scroller.current?.querySelectorAll<HTMLElement>(selector) || [])].find((element) => jumpTarget.intentId ? element.dataset.intentId === jumpTarget.intentId : true) || null : null;
    if (target) {
      let disclosure = target.closest("details");
      while (disclosure) {
        disclosure.open = true;
        disclosure = disclosure.parentElement?.closest("details") || null;
      }
      target.classList.add("search-target-highlight");
      target.scrollIntoView?.({ block: "center", behavior: "smooth" });
      target.focus({ preventScroll: true });
      setHighlightedTarget(selector);
      onJumpHandled(true);
    } else {
      onJumpHandled(false);
    }
  }, [jumpTarget, sessionID, loading, messages, sessionEvents, onJumpHandled]);
  // The conversation heading centres its contents on the same column as the
  // thread; it needs the thread's reserved scrollbar width to do so exactly.
  useLayoutEffect(() => {
    const node = scroller.current;
    const host = node?.closest<HTMLElement>(".conversation");
    if (!node || !host) return;
    const measure = () => host.style.setProperty("--cc-thread-gutter", `${Math.max(0, node.offsetWidth - node.clientWidth)}px`);
    measure();
    // The scrollbar appears as the thread grows, without any window resize; the
    // scroller's content box shrinks then, which a ResizeObserver reports.
    if (typeof ResizeObserver === "undefined") {
      window.addEventListener("resize", measure);
      return () => window.removeEventListener("resize", measure);
    }
    const observer = new ResizeObserver(measure);
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  const lastUserSeq = [...messages].reverse().find((message) => message.Message.role === "user" && message.Message.content)?.Seq;
  let previousRole = "";
  const onScroll = () => {
    const node = scroller.current;
    if (!node) return;
    scrollPositions.set(sessionID, node.scrollTop);
    follow.current = node.scrollHeight - node.scrollTop - node.clientHeight < 100;
    setShowLatest(!follow.current);
  };
  return (
    <div className="messages-wrap">
      <div className="messages" ref={scroller} onScroll={onScroll} aria-label={t("Conversation", "会話")}>
        {loading && !messages.length ? <p role="status">{t("Loading conversation…","会話を読み込み中…")}</p> : null}
        {messages.length ? messages.map((message) => {
          if (groupedToolResults.has(message.Seq)) return null;
          const operations = toolOperations.get(message.Seq);
          const operationNames = operations?.map(({ call }) => call.function.name).join(" · ");
          // A reply that continues the previous assistant message keeps its
          // actions but not a second "CreateCode" name line.
          const continued = message.Message.role === "assistant" && previousRole === "assistant";
          previousRole = message.Message.role;
          const editable = onEditResend && message.Seq === lastUserSeq;
          return (
            <article className={`message ${highlightedTarget === `[data-message-seq="${message.Seq}"]` ? "search-target-highlight" : ""} ${message.Message.role}`} data-message-seq={message.Seq} tabIndex={-1} key={message.Seq} style={{ contentVisibility: "auto", containIntrinsicSize: "auto 120px" }}>
              <div className="message-byline">
                <span className={continued ? "sr-only" : undefined}>{message.Message.role === "assistant" ? "CreateCode" : message.Message.role === "user" ? t("You", "あなた") : message.Message.name || message.Message.role}</span>
                {(marks || onSendToSession || onQuote || onFork || onSecondOpinionQuote || onRewindTo || editable || (onRegenerate && canRegenerate)) && (
                  <div className="message-actions" role="group" aria-label={t("Message actions", "メッセージの操作")}>
                    {editable ? <button type="button" className="message-action-button" aria-label={t("Edit latest prompt", "直前の指示を編集")} title={t("Edit latest prompt", "直前の指示を編集")} onClick={() => onEditResend?.(message.Message.content)}><Pencil size={14} aria-hidden="true" /></button> : null}
                    {marks && onToggleMark ? <MarkButton seq={message.Seq} marked={Boolean(marks[message.Seq])} onToggle={onToggleMark} /> : null}
                    {onSendToSession && message.Message.content?.trim() ? <SendToSessionButton onOpen={() => onSendToSession(message.Message.content)} /> : null}
                    {onQuote && (message.Message.role === "user" || message.Message.role === "assistant") && message.Message.content?.trim() ? <QuoteButton text={message.Message.content} onQuote={onQuote} /> : null}
                    {onFork && (message.Message.role === "user" || message.Message.role === "assistant") && message.Message.content?.trim() ? <ForkButton sessionID={sessionID} seq={message.Seq} onCreated={onFork} /> : null}
                    {onRewindTo && canRegenerate && message.Message.role === "user" && message.Seq > 0 && message.Message.content?.trim() ? (
                      <RewindToHereButton sessionID={sessionID} targetSeq={message.Seq - 1} onRewound={() => onRewindTo(message.Message.content)} />
                    ) : null}
                    {onSecondOpinionQuote && message.Message.role === "assistant" && message.Message.content?.trim() ? (
                      <SecondOpinionButton
                        seq={message.Seq}
                        request={precedingUserRequest(messages, message.Seq)}
                        reply={message.Message.content}
                        models={opinionModels}
                        currentModel={currentModel}
                        onQuote={onSecondOpinionQuote}
                      />
                    ) : null}
                    {onRegenerate && canRegenerate && message.Seq === lastReplySeq ? <RegenerateButton onRegenerate={onRegenerate} sessionID={sessionID} targetSeq={regeneratePlan(messages)?.targetSeq ?? null} /> : null}
                  </div>
                )}
              </div>
              {jumpTarget?.sessionId === sessionID && jumpTarget.seq === message.Seq && <p className="conversation-search-match"><small>{t("Search match","検索結果")}</small><br /><SearchHighlight text={jumpTarget.snippet} term={jumpTarget.term} /></p>}
              {message.Message.role === "tool" ? <details className="message-tool-call"><summary>{t("Tool result", "ツール結果")} · {message.Message.name || message.Message.tool_call_id || t("completed", "完了")}</summary>{message.Message.content ? <MessageContent content={message.Message.content} /> : <p className="tool-placeholder">{t("No result text was stored.","結果のテキストは保存されていません。")}</p>}</details> : message.Message.content ? <MessageContent content={message.Message.content} /> : null}
              <UncertainNotice reasons={uncertainReasons(message)} onDraftPrompt={onDraftPrompt} onShowTools={() => showFailedTool(scroller.current, message.Seq)} />
              {message.Attachments?.length ? <MessageAttachments sessionID={sessionID} message={message} /> : null}
              {operations?.length ? <details className="message-tool-batch">
                <summary>
                  <span className="message-tool-batch-label">{t("Tool activity", "ツール操作")}</span>
                  <small className="message-tool-batch-count">{countLabel(operations.length, "tool", "tools", t)}</small>
                  <span className="message-tool-batch-names" title={operationNames}>{operationNames}</span>
                </summary>
                {operations.map(({ call, result }, index) => <details className="message-tool-call" key={`${message.Seq}:${call.id || index}`}>
                  <summary>
                    <span>{t("Tool", "ツール")} · {call.function.name}</span>
                    {result && (toolResultFailed(result) ? <small className="tool-failed" data-tool-failed="">{t("Failed", "失敗")}</small> : <small>{t("Result available", "結果あり")}</small>)}
                  </summary>
                  <div className="tool-operation-body">
                    <div>
                      <strong>{t("Input", "入力")}</strong>
                      <pre>{call.function.arguments || t("No input was recorded.", "入力は記録されていません。")}</pre>
                    </div>
                    {result && <div>
                      <strong>{t("Result", "結果")}</strong>
                      <article className="message tool message-tool-result" data-message-seq={result.Seq} tabIndex={-1}>
                        {result.Message.content ? <MessageContent content={result.Message.content} /> : <p className="tool-placeholder">{t("No result text was stored.", "結果のテキストは保存されていません。")}</p>}
                      </article>
                    </div>}
                  </div>
                </details>)}
              </details> : null}
            </article>
          );
        }) : !latestRun ? empty : null}
        {pendingPrompt && <article className="message user pending-prompt" style={{ contentVisibility: "auto", containIntrinsicSize: "auto 120px" }}><div className="message-byline"><span>{latestRun && ["pending", "queued", "running"].includes(latestRun.Status) ? t("You", "あなた") : t("You · sending", "あなた · 送信中")}</span></div><MessageContent content={pendingPrompt} /></article>}
        <QueuedInstructions pending={latestRun?.Status === "running" ? queuedInstructions : []} />
        {latestRun && (() => {
          const needsYou = waitingForYou && latestRun.Status === "running";
          // A quiet completion needs no card: the heading already says the
          // last run completed. Its subagents, if any, still show.
          if (latestRun.Status === "completed" && !latestRun.Error && !resume) {
            return <div className="run-children"><Subagents runID={latestRun.ID} parentStatus={latestRun.Status} onLoadRunDetail={onLoadRunDetail} /></div>;
          }
          return <div className={`run-state ${needsYou ? "needs-you" : latestRun.Status}`} role="status">
            <strong>{needsYou ? stateWordLabel("needs-you", t) : runStatusLabel(latestRun.Status, t)}</strong>
            {latestRun.Status === "pending" && <button type="button" className="run-cancel" onClick={() => onCancelQueued(latestRun.ID)}>{t("Cancel queued","待ちの実行を取り消す")}</button>}
            {latestRun.Status === "running" && <button type="button" className="run-cancel" onClick={() => onCancelRun(latestRun.ID)}>{t("Stop current run", "実行を止める")}</button>}
            {latestRun.Error && <p>{latestRun.Error}{resumeInfo === null && (!onRetryRun || retryInfo === null) ? ` · ${t("retryability is not reported by the server", "再試行の可否はサーバーから提供されていません")}` : ""}</p>}
            {timeLimitText(latestRun, t) && <p className="run-resume-why">{timeLimitText(latestRun, t)}</p>}
            {retry?.kind === "button" && <button type="button" className="run-resume" disabled={retryingRunId === latestRun.ID} onClick={() => onRetryRun?.(latestRun.ID)}>{retryingRunId === latestRun.ID ? t("Retrying…", "再試行しています…") : retry.failedTool ? t(`Retry from ${retry.failedTool}`, `${retry.failedTool} から再試行`) : t("Retry from the failed step", "失敗した手順から再試行")}</button>}
            {retry?.kind === "blocked" && <p className="run-resume-why">{retryReasonText(retry.reason, t)}</p>}
            {retry?.kind === "retried" && <p className="run-resume-why">{t("Already retried as a new run.", "新しい実行として再試行済みです。")}</p>}
            {resume?.kind === "button" && <button type="button" className="run-resume" disabled={resumingRunId === latestRun.ID} onClick={() => onResumeRun(latestRun.ID)}>{resumingRunId === latestRun.ID ? t("Resuming…", "再開しています…") : t("Resume goal", "目標を再開")}</button>}
            {resume?.kind === "blocked" && <p className="run-resume-why">{resumeReasonText(resume.reason, t)}</p>}
            {resume?.kind === "resumed" && <p className="run-resume-why">{t("Already resumed as a new run.", "新しい実行として再開済みです。")}</p>}
            <Subagents runID={latestRun.ID} parentStatus={latestRun.Status} onLoadRunDetail={onLoadRunDetail} />
          </div>;
        })()}
        {latestRun && isStoppedStatus(latestRun.Status) && onLoadRunDetail && onLoadExpiredApprovals && <StoppedRunList run={latestRun} steps={planSteps} onLoadRunDetail={onLoadRunDetail} onLoadExpiredApprovals={onLoadExpiredApprovals} />}
        <ActivityStream events={sessionEvents} messages={messages} historyState={eventHistoryState} targetEventID={jumpTarget?.sessionId === sessionID ? jumpTarget.eventId : undefined} targetEventMatch={jumpTarget?.sessionId === sessionID && jumpTarget.eventId !== undefined ? { snippet: jumpTarget.snippet, term: jumpTarget.term } : undefined} targetIntent={jumpTarget?.sessionId === sessionID && jumpTarget.intentId ? { id: jumpTarget.intentId, runId: jumpTarget.runId, tool: jumpTarget.tool, actor: jumpTarget.actor, outcome: jumpTarget.outcome, updatedAt: jumpTarget.updatedAt, snippet: jumpTarget.snippet, term: jumpTarget.term } : undefined} />
      </div>
      {showLatest && <button type="button" className="latest-message-button" aria-label={t("Scroll to the latest message", "最新のメッセージへ移動")} onClick={() => {
        const node = scroller.current;
        if (node) node.scrollTop = node.scrollHeight;
        follow.current = true;
        setShowLatest(false);
      }}><ArrowDown size={14} aria-hidden="true" /><span className="latest-message-label">{t("Latest", "最新へ")}</span></button>}
    </div>
  );
});

/** Opens and focuses the latest failed tool result before the answer at `seq`. */
function showFailedTool(list: HTMLElement | null, seq: number) {
  if (!list) return;
  const marks = [...list.querySelectorAll<HTMLElement>("[data-tool-failed]")].filter((mark) => {
    const owner = mark.closest<HTMLElement>("article.message");
    return owner ? Number(owner.dataset.messageSeq) < seq : false;
  });
  const mark = marks[marks.length - 1];
  if (!mark) return;
  const call = mark.closest("details");
  const batch = call?.parentElement?.closest("details");
  if (batch) batch.open = true;
  if (call) call.open = true;
  const summary = call?.querySelector<HTMLElement>("summary");
  summary?.scrollIntoView({ block: "center" });
  summary?.focus();
}
