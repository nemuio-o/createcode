import type { ReactNode } from "react";
import type { Approval, Notice, PendingQuestion, Project, Run, Session, WaitingPlan } from "../../../api";
import type { Feeds } from "./feeds";
import type { GitSummary } from "./gitSummary";
import type { GithubSummary } from "./githubSummary";
import type { Cells } from "./gridLayout";

export type Family = "decisions" | "runs" | "code" | "workspace" | "personal";

export type Translate = (en: string, ja: string) => string;

export type LoadState = "loading" | "ready" | "failed";

/** State of a widget's answer; always paired with words in the answer or rows. */
export type ChipTone = "needs" | "running" | "done" | "failed" | "warn" | "neutral";

export type NextHomeData = {
  approvals: Approval[];
  questions?: PendingQuestion[];
  /** Plans waiting for a decision; missing when the server cannot list them. */
  plans?: WaitingPlan[];
  runs: Run[];
  sessions: Session[];
  projects: Project[];
  notices: Notice[];
  sessionProjects?: Record<string, string>;

  approvalsState: LoadState;
  questionsState: LoadState;
  noticesState: LoadState;
  /** ms of the last successful /status read. */
  statusAt?: number;

  loading: boolean;
  runState: LoadState;
  connected: boolean;
  now: number;

  /** Git summaries keyed by projectKey(path). */
  git: Record<string, GitSummary>;
  gitFor: (path: string) => GitSummary;
  /** GitHub summary of `project`. */
  github: GithubSummary;
  githubFor: (path: string) => GithubSummary;
  /** Feeds keyed by feedKey(path); ready feeds carry fetchedAt. */
  feeds: Feeds;
  /** The project this entry shows: its own setting, else the Home's changes project ("" when none). */
  project: string;
  /** The Home-wide project chosen for code widgets. */
  changesProject: string;
  /** Normalised server URL (no trailing slash), for localStorage keys. */
  server: string;

  title?: string;
  description?: string;
};

export type NextHomeActions = {
  openSession: (id: string) => void;
  /** Opens the schedules of a thread; falls back to openSession. */
  openSchedules?: (sessionID: string) => void;
  newSection: () => void;
  refresh: () => void;
  stopRun?: (run: Run) => void;
  openProject?: (path: string) => void;
  /** Opens the project's Git changes or history; falls back to openProject. */
  openProjectGit?: (path: string, tab: "changes" | "history", target?: string) => void;
  addProject?: () => void;
  /** Changes the project this entry reads (code and other project-scoped widgets). */
  chooseProject?: (path: string) => void;
  openNotice?: (notice: Notice) => void;
  readAllNotices?: () => void;
  /** POST /notifications/{id}/resolve with an Idempotency-Key, then refreshes notices. Rejects on failure. */
  resolveNotice?: (id: string) => Promise<void>;
  openSettings?: () => void;
};

export type WidgetState = "loading" | "ready" | "empty" | "unavailable" | "failed";

export type WidgetView = {
  state: WidgetState;
  /** The headline number or word; its numbers are drawn large and its words small. */
  answer?: string;
  /**
   * How the card opens when it is two rows or taller. value (default): the name over a large answer.
   * count: a very large number beside the name. line: name and answer on one line, for a card whose chart or list says the most.
   */
  lead?: "value" | "count" | "line";
  /** The answer is lines added and removed: + and − parts take the diff colours. */
  signed?: boolean;
  /** Tints the whole card: only for something the user has to decide. */
  tint?: "needs";
  /** Spoken form of the answer. */
  answerLabel?: string;
  answerTone?: "needs" | "muted";
  answerNote?: string;
  /** State of the answer; needs, failed and warn colour it, always next to words that say the same. */
  tone?: ChipTone;
  /** Shown after the name, e.g. the project name. */
  detail?: string;
  message?: string;
  partial?: string;
  action?: { label: string; onClick: () => void };
  retry?: () => void;
  /** Footnote such as "Updated 3 min ago". */
  updated?: string;
  children?: ReactNode;
};

export type WidgetCtx = { cells: Cells; data: NextHomeData; actions: NextHomeActions; t: Translate; language: string };

export type FeedContext = { project: string; latestSession: string; recentSessions: string[]; feeds: Feeds };

export type WidgetImpl = {
  view: (ctx: WidgetCtx) => WidgetView;
  /** GET paths this widget needs; called again whenever feeds change. */
  feeds?: (ctx: FeedContext) => string[];
};
