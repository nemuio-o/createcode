import { useEffect, useRef, useState, type ReactNode } from "react";
import { Check, Circle, CircleDot, CircleHelp, CircleSlash, GripVertical, PanelTop, PanelTopClose, X } from "lucide-react";
import { query, type Run } from "../../api";
import { useI18n } from "../../i18n";
import { planStepWord, runStatusLabel, stateWordLabel, type StateWord } from "../conversation/stateWords";
import type { PlanStep } from "../conversation/planEvents";
import { githubRunState } from "../workspace/githubModel";
import { readFeed, useFeeds, type Feed } from "../home/next/feeds";
import { changeMark, middlePath, projectKey, useGitSummaries } from "../home/next/gitSummary";
import { useGithubSummaries } from "../home/next/githubSummary";
import { setNoteText, useNote } from "../home/next/localNotes";
import { byteText, compactNumber } from "../home/next/families/workspace";
import { latestPerWorkflow } from "../home/next/families/code";
import { clock, localDay, ms } from "../home/next/widgetUtils";
import { DETAIL_ITEMS, moveDetail, toggleDetail, type DetailId } from "./detailsModel";

type Props = {
  sessionID: string;
  server: string;
  cwd: string;
  connected: boolean;
  runs: Run[];
  steps: PlanStep[];
  /** Changes whenever the thread or its folder may have changed. */
  version: string;
  items: DetailId[];
  onItems: (items: DetailId[]) => void;
  placement: "tab" | "top";
  /** Switches between the tab and the part above the tabs; absent when the window is too low for two parts. */
  onMove?: () => void;
  onClose?: () => void;
  onOpenPanel: (panel: string) => void;
  onOpenSession: (id: string) => void;
  /** The list of this thread's schedules, where they are cancelled. */
  onOpenSchedules?: () => void;
};

type Schedule = { ID: string; SessionID: string; Prompt?: string; RunAt: number; Status: string };

const REFRESH_DELAY = 800;
const FILES_SHOWN = 4;
const SCHEDULES = "/schedules?status=active";
const USAGE_TODAY = "/usage?bucket=day&days=1";

const STEP_ICONS: Partial<Record<StateWord, typeof Check>> = { completed: Check, running: CircleDot, stopped: CircleSlash, unknown: CircleHelp };

const record = (value: unknown) => value && typeof value === "object" && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
const number = (value: unknown) => typeof value === "number" && Number.isFinite(value) ? value : undefined;
const ready = (feed: Feed | undefined) => feed?.state === "ready" ? feed.value : undefined;

/** Counts changes of `version`, but waits for a quiet moment so a busy run does not read Git for every message. */
function useQuietVersion(version: string) {
  const [count, setCount] = useState(0);
  const seen = useRef(version);
  useEffect(() => {
    if (seen.current === version) return;
    const timer = setTimeout(() => { seen.current = version; setCount((value) => value + 1); }, REFRESH_DELAY);
    return () => clearTimeout(timer);
  }, [version]);
  return count;
}

export default function DetailsPanel(props: Props) {
  const { t, language } = useI18n();
  const [editing, setEditing] = useState(false);
  const refresh = useQuietVersion(props.version);
  const shows = (id: DetailId) => props.connected && !editing && props.items.includes(id);
  const latest = [...props.runs].filter((run) => !run.ParentRunID).sort((a, b) => b.UpdatedAt - a.UpdatedAt)[0];
  const session = encodeURIComponent(props.sessionID);
  const contextPath = `/sessions/${session}/context`;
  const usagePath = `/sessions/${session}/usage`;
  const childrenPath = latest ? "/runs" + query({ parent: latest.ID, limit: "50" }) : "";
  const feeds = useFeeds([
    ...(shows("context") && props.sessionID ? [contextPath, usagePath] : []),
    ...(shows("schedule") ? [SCHEDULES] : []),
    ...(shows("children") && childrenPath ? [childrenPath] : []),
    ...(shows("usage") ? [USAGE_TODAY] : []),
    ...(shows("disk") ? ["/storage"] : []),
  ], refresh);
  const git = useGitSummaries(props.cwd && (shows("changes") || shows("branch")) ? [props.cwd] : [], refresh, shows("changes") ? props.cwd : "", props.sessionID)[projectKey(props.cwd)];
  // CI is read when the panel opens and when a run ends: each read calls GitHub.
  const github = useGithubSummaries(props.cwd && shows("ci") ? [props.cwd] : [], latest?.EndedAt || 0)[projectKey(props.cwd)];

  const failed = (feed: Feed | undefined) => feed?.state === "failed"
    ? <p className="details-quiet">{t("Could not be read.", "読み込めませんでした。")}</p> : null;

  /** The body of a card, or undefined when there is nothing to say yet. */
  const body: Record<DetailId, () => { aside?: string; content: ReactNode } | undefined> = {
    goal: () => {
      const goal = latest?.Goal?.trim();
      if (!goal) return undefined;
      return { content: <><p className="details-text">{goal}</p>{latest.DoneCmd?.trim() && <p className="details-quiet">{t("Done when", "完了の条件")} <code>{latest.DoneCmd}</code></p>}</> };
    },
    checklist: () => {
      if (!props.steps.length) return undefined;
      const done = props.steps.filter((step) => step.status === "completed").length;
      return {
        aside: t(`${done} of ${props.steps.length} done`, `${props.steps.length} 件中 ${done} 件完了`),
        content: <ol className="details-steps">{props.steps.map((step, index) => {
          const word = planStepWord(step.status, latest?.Status);
          const Icon = STEP_ICONS[word] || Circle;
          return <li key={index} data-state={word}><Icon size={14} aria-hidden="true" /><span>{step.step}</span><span className="sr-only">{stateWordLabel(word, t)}</span></li>;
        })}</ol>,
      };
    },
    context: () => {
      const contextFeed = readFeed(feeds, contextPath);
      const usageFeed = readFeed(feeds, usagePath);
      const context = record(ready(contextFeed));
      const usage = record(ready(usageFeed));
      if (!context && !usage) return { content: failed(contextFeed) || <p className="details-quiet">{t("Loading…", "読み込み中…")}</p> };
      const history = number(context?.historyTokens);
      const size = context?.windowKnown === true ? number(context.windowTokens) : undefined;
      const share = history !== undefined && size ? Math.min(100, Math.round(history / size * 100)) : undefined;
      const facts: [string, string][] = usage ? [
        [t("Sent", "入力"), compactNumber(number(usage.input_tokens))],
        [t("Received", "出力"), compactNumber(number(usage.output_tokens))],
        [t("Runs", "実行"), compactNumber(number(usage.runs))],
      ] : [];
      return { content: <>
        {history !== undefined && <div className="details-lead"><strong>{share !== undefined ? share === 0 && history > 0 ? t("Under 1%", "1% 未満") : t(`About ${share}%`, `約 ${share}%`) : compactNumber(history)}</strong>
          <span>{size ? t(`${compactNumber(history)} of ${compactNumber(size)} tokens`, `${compactNumber(history)} / ${compactNumber(size)} トークン`) : t("tokens, limit unknown", "トークン（上限は不明）")}</span></div>}
        {share !== undefined && <meter className="details-meter" min={0} max={100} value={share} aria-label={t("Conversation length against the model's limit", "モデルの上限に対する会話の長さ")}>{share}%</meter>}
        {facts.length > 0 && <dl className="details-facts">{facts.map(([name, value]) => <div key={name}><dt>{name}</dt><dd>{value}</dd></div>)}</dl>}
      </> };
    },
    changes: () => {
      if (!git || git.state === "not-git") return undefined;
      if (git.state === "loading") return { content: <p className="details-quiet">{t("Loading…", "読み込み中…")}</p> };
      if (git.state === "failed") return { content: <p className="details-quiet">{t("Could not be read.", "読み込めませんでした。")}</p> };
      if (!git.files.length) return undefined;
      const lines = new Map(git.lines?.stats.map((stat) => [stat.Path, stat]));
      // Lines that could not be counted (a new file git does not follow yet) are not zero lines.
      const counted = [...lines.values()].filter((stat) => stat.Added !== null && stat.Deleted !== null);
      const sum = (key: "Added" | "Deleted") => counted.reduce((total, stat) => total + (stat[key] ?? 0), 0);
      const partly = counted.length > 0 && counted.length < git.files.length;
      return {
        aside: t(`${git.files.length} ${git.files.length === 1 ? "file" : "files"}`, `${git.files.length} ファイル`),
        content: <>
          {counted.length > 0 && <button type="button" className="details-lines" aria-label={t(`Open the diff: ${sum("Added")} lines added, ${sum("Deleted")} removed`, `差分を開く：追加 ${sum("Added")} 行、削除 ${sum("Deleted")} 行`)} onClick={() => props.onOpenPanel("Diff:*")}>
            <span data-tone="add">+{sum("Added")}</span><span data-tone="delete">−{sum("Deleted")}</span>{partly && <small>{t(`${counted.length} of ${git.files.length} files`, `${git.files.length} ファイル中 ${counted.length} ファイル分`)}</small>}</button>}
          <ul className="details-rows">{git.files.slice(0, FILES_SHOWN).map((file) => {
            const stat = lines.get(file.Path);
            return <li key={file.Path}><button type="button" title={file.Path} onClick={() => props.onOpenPanel(`Diff:${file.Path}`)}>
              <span>{middlePath(file.Path, 32)}</span><small>{stat && stat.Added !== null && stat.Deleted !== null ? `+${stat.Added} −${stat.Deleted}` : changeMark(file)}</small></button></li>;
          })}</ul>
          {git.files.length > FILES_SHOWN && <button type="button" className="text-button" onClick={() => props.onOpenPanel("Diff:*")}>{t(`${git.files.length - FILES_SHOWN} more`, `ほか ${git.files.length - FILES_SHOWN} ファイル`)}</button>}
        </>,
      };
    },
    schedule: () => {
      const feed = readFeed(feeds, SCHEDULES);
      if (feed?.state === "failed") return feed.status === 404 || feed.status === 501 ? undefined : { content: failed(feed) };
      const items = (record(ready(feed))?.items as Schedule[] | null | undefined) ?? [];
      const mine = items.filter((item) => item.SessionID === props.sessionID && item.Status === "pending").sort((a, b) => ms(a.RunAt) - ms(b.RunAt));
      if (!mine.length) return undefined;
      const at = (stamp: number) => localDay(stamp) === localDay(Date.now()) ? t(`Today ${clock(stamp)}`, `今日 ${clock(stamp)}`)
        : `${new Date(stamp).toLocaleDateString(language, { month: "numeric", day: "numeric" })} ${clock(stamp)}`;
      return { content: <ul className="details-rows">{mine.slice(0, 3).map((item) => <li key={item.ID}><button type="button" title={item.Prompt} onClick={props.onOpenSchedules}><span>{item.Prompt?.trim().split("\n")[0] || t("Scheduled run", "予約")}</span><small>{at(ms(item.RunAt))}</small></button></li>)}</ul> };
    },
    children: () => {
      const feed = readFeed(feeds, childrenPath);
      if (feed?.state === "failed") return { content: failed(feed) };
      const items = (record(ready(feed))?.items as Run[] | null | undefined) ?? [];
      if (!items.length) return undefined;
      return { aside: t(`${items.length}`, `${items.length} 件`), content: <ul className="details-rows">{items.slice(0, 6).map((run) => <li key={run.ID}>
        <button type="button" title={run.Prompt} onClick={() => props.onOpenSession(run.SessionID)}><span>{run.AgentName || run.Prompt.trim().split("\n")[0] || t("Child run", "子の実行")}</span><small>{runStatusLabel(run.Status, t)}</small></button></li>)}</ul> };
    },
    branch: () => {
      if (!props.cwd) return undefined;
      return { content: <dl className="details-pairs">
        {git?.state === "ready" && git.branch && <div><dt>{t("Branch", "ブランチ")}</dt><dd title={git.branch}>{git.branch}</dd></div>}
        <div><dt>{t("Folder", "フォルダ")}</dt><dd title={props.cwd}>{props.cwd.split(/[\\/]/).filter(Boolean).at(-1)}</dd></div>
      </dl> };
    },
    ci: () => {
      if (!github || github.state === "none" || github.state === "setup") return undefined;
      if (github.state === "loading") return { content: <p className="details-quiet">{t("Loading…", "読み込み中…")}</p> };
      if (github.state === "failed" || github.runsFailed) return { content: <p className="details-quiet">{t("Could not be read.", "読み込めませんでした。")}</p> };
      const runs = latestPerWorkflow(github.runs).slice(0, 4);
      if (!runs.length) return undefined;
      return { content: <ul className="details-rows">{runs.map((run) => {
        const state = githubRunState(run);
        return <li key={run.databaseId}><button type="button" title={run.displayTitle} onClick={() => props.onOpenPanel("GitHub")}><span>{run.workflowName} · {run.headBranch}</span><small data-tone={state.tone}>{state.tone === "ok" ? t("Passed", "成功") : state.tone === "pending" ? t("Running", "実行中") : state.tone === "bad" ? (run.conclusion === "cancelled" ? t("Cancelled", "中止") : t("Failed", "失敗")) : t("Finished", "終了")}</small></button></li>;
      })}</ul> };
    },
    usage: () => {
      const feed = readFeed(feeds, USAGE_TODAY);
      if (feed?.state === "failed") return { content: failed(feed) };
      const report = record(ready(feed));
      if (!report) return { content: <p className="details-quiet">{t("Loading…", "読み込み中…")}</p> };
      const today = (Array.isArray(report.days) ? report.days : []).map(record).find((day) => day?.day === localDay(Date.now()));
      return { content: <div className="details-lead"><strong>{compactNumber((number(today?.input_tokens) ?? 0) + (number(today?.output_tokens) ?? 0))}</strong><span>{t("tokens", "トークン")}</span></div> };
    },
    disk: () => {
      const feed = readFeed(feeds, "/storage");
      if (feed?.state === "failed") return { content: failed(feed) };
      const volume = record(record(ready(feed))?.disk_volume);
      const free = number(volume?.available_bytes) ?? number(volume?.free_bytes);
      const total = number(volume?.total_bytes);
      if (free === undefined) return feed?.state === "ready" ? undefined : { content: <p className="details-quiet">{t("Loading…", "読み込み中…")}</p> };
      return { content: <div className="details-lead"><strong>{byteText(free)}</strong>{total ? <span>{t(`free of ${byteText(total)}`, `空き（全体 ${byteText(total)}）`)}</span> : null}</div> };
    },
    note: () => ({ content: <DetailsNote server={props.server} /> }),
  };

  const cards = props.connected && !editing
    ? props.items.flatMap((id) => { const card = body[id](); return card ? [{ id, ...card }] : []; }) : [];
  const nameOf = (id: DetailId) => { const item = DETAIL_ITEMS.find((entry) => entry.id === id)!; return t(item.en, item.ja); };
  const moveLabel = props.placement === "tab" ? t("Keep above the tabs", "タブの上に固定") : t("Show as a tab", "タブに戻す");

  return (
    <section className="details-panel" data-placement={props.placement} aria-label={t("Thread details", "このスレッドの情報")}>
      <header className="details-header">
        <h2>{t("This thread", "このスレッド")}</h2>
        <button type="button" className="text-button" aria-pressed={editing} onClick={() => setEditing(!editing)}>{editing ? t("Done", "完了") : t("Edit", "編集")}</button>
        {props.onMove && <button type="button" className="icon" aria-label={moveLabel} title={moveLabel} onClick={props.onMove}>{props.placement === "tab" ? <PanelTop size={16} /> : <PanelTopClose size={16} />}</button>}
        {props.onClose && <button type="button" className="icon" aria-label={t("Hide thread details", "このスレッドの情報を隠す")} title={t("Hide thread details", "このスレッドの情報を隠す")} onClick={props.onClose}><X size={16} /></button>}
      </header>
      <div className="details-body">
        {editing ? <DetailsEditor items={props.items} onItems={props.onItems} nameOf={nameOf} />
          : !props.connected ? <p className="details-note">{t("Connect to the server to see details.", "サーバーに接続すると表示されます。")}</p>
          : cards.length === 0 ? <p className="details-note">{props.items.length ? t("Details appear here as the thread moves on.", "会話が進むと、ここに情報が出ます。") : t("Nothing is chosen. Use Edit to add items.", "表示する項目がありません。「編集」で追加できます。")}</p>
          : cards.map((card) => <div role="group" className="details-card" key={card.id} aria-label={nameOf(card.id)}>
            <h3><span>{nameOf(card.id)}</span>{card.aside && <small>{card.aside}</small>}</h3>
            {card.content}
          </div>)}
      </div>
    </section>
  );
}

function DetailsNote({ server }: { server: string }) {
  const { t } = useI18n();
  const note = useNote(server);
  return <>
    <textarea className="details-memo" rows={4} aria-label={t("Note", "メモ")} placeholder={t("Shared with the note on Home", "ホームのメモと同じ内容です")} value={note.text} disabled={note.readFailed} onChange={(event) => setNoteText(server, event.target.value)} />
    {(note.readFailed || note.saveFailed) && <p className="details-quiet" role="alert">{note.readFailed ? t("The note could not be read.", "メモを読み込めませんでした。") : t("The note could not be saved.", "メモを保存できませんでした。")}</p>}
  </>;
}

function DetailsEditor({ items, onItems, nameOf }: { items: DetailId[]; onItems: (items: DetailId[]) => void; nameOf: (id: DetailId) => string }) {
  const { t } = useI18n();
  const [dragged, setDragged] = useState<DetailId | "">("");
  const [target, setTarget] = useState<DetailId | "">("");
  const [said, setSaid] = useState("");
  const list = useRef<HTMLUListElement>(null);
  const hidden = DETAIL_ITEMS.map((item) => item.id).filter((id) => !items.includes(id));
  const toggle = (id: DetailId) => <input type="checkbox" role="switch" aria-label={nameOf(id)} checked={items.includes(id)} onChange={() => {
    onItems(toggleDetail(items, id));
    // The row moves to the other list; keep the focus on its switch.
    requestAnimationFrame(() => document.querySelector<HTMLElement>(`.details-edit [data-detail="${id}"] input`)?.focus());
  }} />;
  function move(id: DetailId, index: number) {
    if (index < 0 || index >= items.length) return;
    onItems(moveDetail(items, id, index));
    setSaid(t(`${nameOf(id)}: position ${index + 1} of ${items.length}`, `${nameOf(id)}：${items.length} 件中 ${index + 1} 番目`));
    requestAnimationFrame(() => list.current?.querySelector<HTMLElement>(`[data-detail="${id}"] button`)?.focus());
  }
  return <div className="details-edit">
    <h3 className="sr-only">{t("Shown", "表示する項目")}</h3>
    <ul ref={list}>{items.map((id, index) => <li key={id} data-detail={id} className={`${dragged === id ? "dragging" : ""} ${target === id && dragged !== id ? "drop-target" : ""}`}
      draggable onDragStart={(event) => { event.dataTransfer.setData("text/thread-detail", id); event.dataTransfer.effectAllowed = "move"; setDragged(id); }}
      onDragEnd={() => { setDragged(""); setTarget(""); }}
      onDragOver={(event) => { if (!dragged) return; event.preventDefault(); setTarget(id); }}
      onDrop={(event) => { event.preventDefault(); if (dragged) onItems(moveDetail(items, dragged, index)); setDragged(""); setTarget(""); }}>
      <button type="button" className="icon details-grip" aria-label={t(`Move ${nameOf(id)} with the up and down keys`, `${nameOf(id)}を上下キーで動かす`)} title={t("Drag, or use the up and down keys", "ドラッグか上下キーで並べ替え")}
        onKeyDown={(event) => { if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return; event.preventDefault(); move(id, index + (event.key === "ArrowUp" ? -1 : 1)); }}><GripVertical size={14} /></button>
      <span>{nameOf(id)}</span>{toggle(id)}</li>)}</ul>
    {hidden.length > 0 && <><h3>{t("Not shown", "表示していない項目")}</h3>
      <ul>{hidden.map((id) => <li key={id} data-detail={id}><span>{nameOf(id)}</span>{toggle(id)}</li>)}</ul></>}
    <p className="details-note">{t("An item with nothing to show stays out of the way until it has something.", "中身がない項目は、出すものができるまで表示しません。")}</p>
    <p className="sr-only" role="status">{said}</p>
  </div>;
}
