import { useEffect, useMemo, useRef, useState } from "react";
import SessionStatusIcon from "../home/SessionStatusIcon";
import type { SessionStatusResult } from "../home/sessionStatus";
import { CircleAlert } from "lucide-react";
import { SearchDetail } from "./SearchDetail";
import { formatSearchTime, formatSearchTimeFull, matchCountLabel, searchFailureText } from "./searchFormat";
import { useI18n } from "../../i18n";
import { json } from "../../api";
import type { Project, Session } from "../../api";
import { SearchHighlight } from "./SearchHighlight";

export type SearchKind = "message" | "log" | "session" | "project";
export type SearchHit = {
  id: string;
  kind: SearchKind;
  sessionId?: string;
  projectPath?: string;
  seq?: number;
  eventId?: number;
  intentId?: string;
  runId?: string;
  role?: string;
  tool?: string;
  actor?: string;
  outcome?: string;
  title?: string;
  updatedAt?: number;
  snippet: string;
  matchCount: number;
};
type SearchResponse = { items: SearchHit[] | null; nextCursor?: string; hasMore?: boolean };
type SearchViewProps = {
  /** The state of a thread, from the same source as the sidebar and the tabs. */
  statusOf?: (sessionID: string) => SessionStatusResult;
  sessions: Session[];
  projects: Project[];
  currentSessionId?: string;
  currentProjectPath?: string;
  scopeRequest?: { scope: "all" | "project" | "session"; revision: number };
  initialQuery?: string;
  initialScope?: "all" | "project" | "session";
  initialKind?: string;
  initialPeriod?: string;
  notice?: string;
  onClose: () => void;
  onOpenHit: (hit: SearchHit, query: string) => void;
};
const kinds: Array<{ value: SearchKind; label: string }> = [
  { value: "message", label: "Messages" },
  { value: "log", label: "Logs" },
  { value: "session", label: "Sessions" },
  { value: "project", label: "Projects" },
];
function searchURL(values: Record<string, string>, types: SearchKind[]) {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(values)) if (key !== "types") params.append(key, value);
  types.forEach((type) => params.append("types", type));
  return `/search?${params.toString()}`;
}

export function SearchView({ sessions, projects, currentSessionId, currentProjectPath, initialQuery, initialScope, initialKind, initialPeriod, notice, scopeRequest, statusOf, onClose, onOpenHit }: SearchViewProps) {
  const { language, t } = useI18n();
  const translatedFilter: Record<string, string> = { "24h": "過去24時間", "7d": "過去7日間", "30d": "過去30日間", user: "ユーザー", assistant: "アシスタント", running: "実行中", in_progress: "進行中", waiting: "要確認", completed: "完了", error: "エラー", oldest: "古い順", relevance: "関連度順" };
  const kindLabel = (kind: SearchKind) => ({ message: t("Messages", "メッセージ"), log: t("Logs", "ログ"), session: t("Threads", "スレッド"), project: t("Projects", "プロジェクト") })[kind];
  const requestedScope = scopeRequest?.revision ? scopeRequest.scope : initialScope ?? (currentSessionId ? "session" : "all");
  const [term, setTerm] = useState(initialQuery || "");
  const [scope, setScope] = useState<"all" | "project" | "session">(requestedScope);
  const [selectedKinds, setSelectedKinds] = useState<SearchKind[]>(initialKind && initialKind !== "all" ? [initialKind as SearchKind] : ["message", "log", "session", "project"]);
  const [period, setPeriod] = useState(initialPeriod || "all");
  useEffect(() => { setPeriod(initialPeriod || "all"); }, [initialPeriod]);
  useEffect(() => { setSelectedKinds(initialKind && initialKind !== "all" ? [initialKind as SearchKind] : ["message", "log", "session", "project"]); }, [initialKind]);
  const [customFrom, setCustomFrom] = useState("");
  const [customUntil, setCustomUntil] = useState("");
  const [speaker, setSpeaker] = useState("all");
  const [status, setStatus] = useState("all");
  const [sort, setSort] = useState("newest");
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [cursor, setCursor] = useState("");
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const [failedStep, setFailedStep] = useState<"search" | "more">("search");

  const [searched, setSearched] = useState(false);
  const [retryRevision, setRetryRevision] = useState(0);
  const [copyNotice, setCopyNotice] = useState("");
  const [activeIndex, setActiveIndex] = useState(-1);
  const [pathDisplay, setPathDisplay] = useState<"tail" | "start" | "wrap">("tail");
  const sequence = useRef(0);
  const resolvedSearch = useRef<{ values: Record<string, string>; types: SearchKind[] } | null>(null);
  const activeRequest = useRef<AbortController | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const projectPath = currentProjectPath || sessions.find((session) => session.id === currentSessionId)?.cwd || "";
  const customRangeInvalid = period === "custom" && !!customFrom && !!customUntil && customFrom > customUntil;
  const customRangeEmpty = period === "custom" && !customFrom && !customUntil;
  const availableFilters = useMemo(() => [
    ...(scope !== "all" ? [{ key: "scope", label: scope === "session" ? t("Current thread", "現在のスレッド") : t("Current project", "現在のプロジェクト"), remove: () => setScope("all" as const) }] : []),
    ...selectedKinds.length !== kinds.length ? selectedKinds.map((value) => ({ key: `type:${value}`, label: kindLabel(value), remove: () => setSelectedKinds((current) => current.filter((item) => item !== value)) })) : [],
    ...(period !== "all" ? [{ key: "period", label: period === "custom" ? t("Custom dates", "期間を指定") : t(period, translatedFilter[period] || period), remove: () => { setPeriod("all"); setCustomFrom(""); setCustomUntil(""); } }] : []),
    ...(speaker !== "all" ? [{ key: "speaker", label: t(speaker, translatedFilter[speaker] || speaker), remove: () => setSpeaker("all") }] : []),
    ...(status !== "all" ? [{ key: "status", label: t(status, translatedFilter[status] || status), remove: () => setStatus("all") }] : []),
    ...(sort !== "newest" ? [{ key: "sort", label: t(sort, translatedFilter[sort] || sort), remove: () => setSort("newest") }] : []),
  ], [scope, selectedKinds, period, customFrom, customUntil, speaker, status, sort, language]);

  useEffect(() => { input.current?.focus(); }, []);
  useEffect(() => { if (scopeRequest?.revision) input.current?.focus(); }, [scopeRequest?.revision]);
  useEffect(() => { setTerm(initialQuery || ""); }, [initialQuery]);
  useEffect(() => { setScope(requestedScope); }, [requestedScope, scopeRequest?.revision]);
  useEffect(() => () => { activeRequest.current?.abort(); sequence.current++; }, []);
  useEffect(() => {
    const current = ++sequence.current;
    resolvedSearch.current = null;
    activeRequest.current?.abort();
    const controller = new AbortController();
    activeRequest.current = controller;
    setHits([]); setCursor(""); setHasMore(false); setActiveIndex(-1); setError(""); setSearched(false);
    if (!term.trim() || !selectedKinds.length || customRangeEmpty || customRangeInvalid || (scope === "session" && !currentSessionId) || (scope === "project" && !projectPath)) {
      setLoading(false);
      return () => controller.abort();
    }
    setLoading(true);
    const timer = setTimeout(async () => {
      const values: Record<string, string> = { q: term.trim(), scope, sort, limit: "50" };
      if (scope === "session" && currentSessionId) values.session = currentSessionId;
      if (scope === "project") values.project = projectPath;
      if (period !== "all") {
        if (period === "custom") {
          if (customFrom) values.since = String(new Date(`${customFrom}T00:00:00`).getTime());
          if (customUntil) values.until = String(new Date(`${customUntil}T23:59:59.999`).getTime());
        } else {
          const duration = period === "24h" ? 24 * 60 * 60_000 : period === "7d" ? 7 * 24 * 60 * 60_000 : 30 * 24 * 60 * 60_000;
          values.since = String(Date.now() - duration);
        }
      }
      if (speaker !== "all") values.speaker = speaker;
      if (status !== "all") values.status = status;
      resolvedSearch.current = { values, types: [...selectedKinds] };
      try {
        const result = await json<SearchResponse>(searchURL(values, selectedKinds), "GET", undefined, undefined, controller.signal);
        if (current !== sequence.current) return;
        setHits(result.items || []); setCursor(result.nextCursor || ""); setHasMore(!!result.hasMore); setSearched(true); setLoading(false);
      } catch (reason) {
        if (current !== sequence.current) return;
        setFailedStep("search"); setError(searchFailureText(reason, t)); setLoading(false);
      }
    }, 180);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [term, scope, selectedKinds, period, customFrom, customUntil, speaker, status, sort, currentSessionId, projectPath, retryRevision]);

  async function loadMore() {
    if (!cursor || loading || !resolvedSearch.current) return;
    const current = sequence.current;
    activeRequest.current?.abort();
    const controller = new AbortController();
    activeRequest.current = controller;
    setLoading(true); setError("");
    const { values, types } = resolvedSearch.current;
    try {
      const result = await json<SearchResponse>(searchURL({ ...values, cursor }, types), "GET", undefined, undefined, controller.signal);
      if (current !== sequence.current) return;
      setHits((items) => [...items, ...(result.items || [])]); setCursor(result.nextCursor || ""); setHasMore(!!result.hasMore);
    } catch (reason) {
      if (current === sequence.current) { setFailedStep("more"); setError(searchFailureText(reason, t)); }
    } finally { if (current === sequence.current) setLoading(false); }
  }

  async function copyFilters() {
    const values: Record<string, string> = { q: term.trim(), scope, sort };
    if (scope === "session" && currentSessionId) values.session = currentSessionId;
    if (scope === "project") values.project = projectPath;
    if (period !== "all") {
      if (period === "custom") {
        if (customFrom) values.since = String(new Date(`${customFrom}T00:00:00`).getTime());
        if (customUntil) values.until = String(new Date(`${customUntil}T23:59:59.999`).getTime());
      } else {
        const duration = period === "24h" ? 24 * 60 * 60_000 : period === "7d" ? 7 * 24 * 60 * 60_000 : 30 * 24 * 60 * 60_000;
        values.since = String(Date.now() - duration);
      }
    }
    if (speaker !== "all") values.speaker = speaker;
    if (status !== "all") values.status = status;
    const copiedValues = { ...(resolvedSearch.current?.values || values) };
    delete copiedValues.limit;
    const filters = searchURL(copiedValues, resolvedSearch.current?.types || selectedKinds).slice("/search?".length);
    try {
      if (navigator.clipboard?.writeText) await navigator.clipboard.writeText(filters);
      else {
        const textarea = document.createElement("textarea");
        textarea.value = filters; textarea.setAttribute("readonly", ""); textarea.style.position = "fixed"; textarea.style.opacity = "0";
        document.body.append(textarea); textarea.select();
        const copied = document.execCommand("copy"); textarea.remove();
        if (!copied) throw new Error("Clipboard access is unavailable");
      }
      setCopyNotice(t("Search filters copied.", "検索条件をコピーしました。"));
    } catch (reason) { setCopyNotice(reason instanceof Error ? reason.message : "Could not copy search filters."); }
  }

  function retry() {
    if (failedStep === "more" && cursor) void loadMore();
    else setRetryRevision((value) => value + 1);
  }

  function moveResult(delta: number) {
    if (!hits.length) return;
    const next = activeIndex < 0 ? (delta < 0 ? hits.length - 1 : 0) : (activeIndex + delta + hits.length) % hits.length;
    setActiveIndex(next);
    requestAnimationFrame(() => document.querySelector<HTMLButtonElement>(`[data-search-result="${next}"]`)?.focus());
  }

  const selectedIndex = hits.length ? Math.min(Math.max(activeIndex, 0), hits.length - 1) : -1;

  return <section className="search-view" aria-label={t("Search","検索")}>
    <header className="search-view-header">
      <h1>{t("Search","検索")}</h1>
      <button className="secondary" onClick={onClose}>{t("Back", "元の画面に戻る")} <kbd>Esc</kbd></button>
    </header>
    {notice && <p className="search-context-notice" role="status">{notice}</p>}
    <div className="search-view-controls">
      <label className="search-query"><span className="sr-only">{t("Search query","検索キーワード")}</span><input ref={input} value={term} onChange={(event) => setTerm(event.target.value)} placeholder={t("Search messages, logs, threads, and projects","メッセージ、ログ、スレッド、プロジェクトを検索")} onKeyDown={(event) => {
        if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); moveResult(1); }
        if (event.key === "F3") { event.preventDefault(); moveResult(event.shiftKey ? -1 : 1); }
      }} /></label>
      <details className="search-refinements">
        <summary>{t("Filters", "絞り込み")}{availableFilters.length > 0 ? ` · ${availableFilters.length}${t(" active", "件")}` : ""}</summary>
        <div className="search-filter-grid">
        <label>{t("Scope","範囲")}<select value={scope} onChange={(event) => setScope(event.target.value as typeof scope)}><option value="all">{t("All projects","すべてのプロジェクト")}</option><option value="project" disabled={!projectPath}>{t("Current project","現在のプロジェクト")}</option><option value="session" disabled={!currentSessionId}>{t("Current thread","現在のスレッド")}</option></select></label>
        <label>{t("Period","期間")}<select value={period} onChange={(event) => setPeriod(event.target.value)}><option value="all">{t("Any time","すべての期間")}</option><option value="24h">{t("Past 24 hours","過去24時間")}</option><option value="7d">{t("Past 7 days","過去7日間")}</option><option value="30d">{t("Past 30 days","過去30日間")}</option><option value="custom">{t("Custom dates","期間を指定")}</option></select></label>
        {period === "custom" && <><label>{t("From","開始日")}<input type="date" value={customFrom} onChange={(event) => setCustomFrom(event.target.value)} /></label><label>{t("Until","終了日")}<input type="date" value={customUntil} onChange={(event) => setCustomUntil(event.target.value)} /></label></>}
        <label>{t("Speaker","発言者")}<select value={speaker} onChange={(event) => setSpeaker(event.target.value)}><option value="all">{t("Any speaker","すべての発言者")}</option><option value="user">{t("User","ユーザー")}</option><option value="assistant">{t("Assistant","アシスタント")}</option></select></label>
        <label>{t("Task status","タスクの状態")}<select value={status} onChange={(event) => setStatus(event.target.value)}><option value="all">{t("Any status","すべての状態")}</option><option value="running">{t("Running","実行中")}</option><option value="in_progress">{t("In progress","進行中")}</option><option value="waiting">{t("Needs attention","要確認")}</option><option value="completed">{t("Completed","完了")}</option><option value="error">{t("Error","エラー")}</option></select></label>
        <label>{t("Sort","並び順")}<select value={sort} onChange={(event) => setSort(event.target.value)}><option value="newest">{t("Newest","新しい順")}</option><option value="oldest">{t("Oldest","古い順")}</option><option value="relevance">{t("Relevance","関連度順")}</option></select></label>
      </div>
      <fieldset className="search-kind-filter"><legend>{t("Search in","検索対象")}</legend>{kinds.map((kind) => <label key={kind.value}><input type="checkbox" checked={selectedKinds.includes(kind.value)} onChange={() => setSelectedKinds((current) => current.includes(kind.value) ? current.filter((value) => value !== kind.value) : [...current, kind.value])} />{kindLabel(kind.value)}</label>)}</fieldset>
      <div className="search-copy-row"><button className="text-button" onClick={() => void copyFilters()}>{t("Copy search filters","検索条件をコピー")}</button>{copyNotice && <span role="status">{copyNotice}</span>}</div>
      </details>
      {!!availableFilters.length && <div className="search-chips" aria-label={t("Active filters","適用中の条件")}>{availableFilters.map((filter) => <button key={filter.key} onClick={filter.remove} aria-label={t(`Remove ${filter.label} filter`, `${filter.label}の条件を解除`)}>{filter.label}<span aria-hidden="true">×</span></button>)}</div>}
    </div>
    <div className={`search-results path-display-${pathDisplay} ${hits.length ? "has-detail" : ""}`} aria-live="polite" aria-busy={loading}>
      <div className="search-results-heading"><h2>{t("Results","検索結果")}</h2><div className="search-results-tools">{term.trim() && searched && !error && <span>{matchCountLabel(hits.length, hasMore, t)}</span>}{hits.some((hit) => hit.projectPath) && <label className="search-path-display"><span>{t("Path display", "パス表示")}</span><select aria-label={t("Path display", "パス表示")} value={pathDisplay} onChange={(event) => setPathDisplay(event.target.value as typeof pathDisplay)}><option value="tail">{t("End first", "末尾を優先")}</option><option value="start">{t("Start first", "先頭を優先")}</option><option value="wrap">{t("Wrap", "折り返す")}</option></select></label>}</div></div>
      <div className="search-results-body">
      {loading && !hits.length && <p role="status">{t("Searching…","検索中…")}</p>}
      {customRangeInvalid && <p className="search-error" role="alert">{t("The start date must not be later than the end date.", "開始日は終了日以前にしてください。")}</p>}
      {error && <div className="search-failure" role="alert"><CircleAlert size={16} aria-hidden="true" /><p><strong>{t("Search failed.", "検索に失敗しました。")}</strong> {error}</p><button type="button" className="secondary" disabled={loading} onClick={retry}>{t("Retry", "やり直す")}</button></div>}
      {!loading && !error && !customRangeInvalid && customRangeEmpty && <p className="search-empty">{t("Select a start date or end date.","開始日か終了日を選択してください。")}</p>}
      {!loading && !error && !customRangeInvalid && term.trim() && selectedKinds.length > 0 && !customRangeEmpty && !hits.length && <p className="search-empty">{t("No matching results","一致する結果がありません")}</p>}
      {!selectedKinds.length && <p className="search-empty">{t("Select at least one search type.","検索対象を1つ以上選択してください。")}</p>}
      {hits.map((hit, index) => {
        const session = sessions.find((item) => item.id === hit.sessionId);
        const project = projects.find((item) => item.path === hit.projectPath);
        const title = hit.title || session?.title || project?.name || hit.projectPath || hit.sessionId || t("Search result", "検索結果");
        const state = hit.kind === "session" && session ? statusOf?.(session.id) : undefined;
        const sessionName = session ? session.title || session.id : hit.sessionId || "";

        const showSession = !!sessionName && sessionName !== title;
        const projectLabel = project?.name || hit.projectPath || t("Project unavailable", "プロジェクト不明");
        return <button className={`search-result ${selectedIndex === index ? "active" : ""}`} aria-current={selectedIndex === index ? "true" : undefined} data-thread-id={hit.sessionId || undefined} data-project-path={hit.kind === "project" ? hit.projectPath : undefined} data-search-result={index} onFocus={() => setActiveIndex(index)} key={hit.id} onClick={() => onOpenHit(hit, term.trim())} onKeyDown={(event) => {
          if (event.key === "F3") { event.preventDefault(); moveResult(event.shiftKey ? -1 : 1); }
        }}>
          <span className="search-result-meta"><strong>{hit.intentId ? t("Tool intent", "ツール操作") : ({ message: t("Message", "メッセージ"), log: t("Log", "ログ"), session: t("Thread", "スレッド"), project: t("Project", "プロジェクト") })[hit.kind]}</strong>{hit.role && <span>{hit.role === "user" ? t("User", "ユーザー") : hit.role === "assistant" ? t("Assistant", "アシスタント") : hit.role}</span>}<time dateTime={hit.updatedAt ? new Date(hit.updatedAt).toISOString() : undefined} title={formatSearchTimeFull(hit.updatedAt, language)}>{formatSearchTime(hit.updatedAt, language)}</time></span>
          <strong className="search-result-title" title={title}>{state && <SessionStatusIcon status={state.status} waiting={state.waiting} />}{title}</strong>
          <span className="search-result-context"><SearchHighlight text={hit.snippet} term={term.trim()} /></span>
          <small className="search-result-detail" title={[hit.projectPath || projectLabel, sessionName, hit.matchCount > 1 ? t(`${hit.matchCount} matches`, `${hit.matchCount}件一致`) : ""].filter(Boolean).join(" · ")}><span className="search-result-project"><bdi dir="ltr">{projectLabel}</bdi></span>{showSession && <span className="search-result-session">{sessionName}</span>}{hit.matchCount > 1 && <span className="search-result-count">{t(`${hit.matchCount} matches`, `${hit.matchCount}件一致`)}</span>}</small>
        </button>;
      })}
      {hasMore && <button className="secondary" disabled={loading} onClick={() => void loadMore()}>{loading ? t("Loading…", "読み込み中…") : t("Load more", "続きを表示")}</button>}
      </div>
      {hits.length > 0 && (() => {
        const hit = hits[selectedIndex];
        return <SearchDetail hit={hit} term={term.trim()} session={sessions.find((item) => item.id === hit.sessionId)} project={projects.find((item) => item.path === hit.projectPath)} onOpen={(target) => onOpenHit(target, term.trim())} />;
      })()}
    </div>
  </section>;
}

