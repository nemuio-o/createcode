/**
 * The state words of DESIGN.md 7, in one place. Every run, step and child-run
 * label in the conversation uses these, so one state never reads two ways.
 */
export type Translate = (en: string, ja: string) => string;

export type StateWord = "waiting" | "running" | "needs-you" | "failed" | "completed" | "stopped" | "unknown";

const WORDS: Record<StateWord, [string, string]> = {
  waiting: ["Waiting", "待ち"],
  running: ["Running", "実行中"],
  "needs-you": ["Waiting for you", "承認待ち"],
  failed: ["Failed", "失敗"],
  completed: ["Completed", "完了"],
  stopped: ["Stopped", "止めた"],
  unknown: ["Outcome unknown", "結果が分からない"],
};

/** Maps a server status (runs, child runs, plan steps) to its DESIGN 7 word. */
export function stateWordFor(status: string): StateWord | undefined {
  switch (status) {
    case "pending":
    case "queued":
      return "waiting";
    case "running":
    case "in_progress":
      return "running";
    case "failed":
      return "failed";
    case "completed":
    case "done":
      return "completed";
    case "cancelled":
      return "stopped";
    case "interrupted":
    case "interrupted_unknown":
      return "unknown";
    default:
      return undefined;
  }
}

export function stateWordLabel(word: StateWord, t: Translate): string {
  const [en, ja] = WORDS[word];
  return t(en, ja);
}

/** The DESIGN 7 word for a server status; unknown statuses say so instead of going blank. */
export function runStatusLabel(status: string, t: Translate): string {
  const word = stateWordFor(status);
  return word ? stateWordLabel(word, t) : t(`Status unavailable: ${status || "none"}`, `状態を取得できません: ${status || "なし"}`);
}

/** Terminal run statuses: after these nothing moves until a new run starts. */
export function runHasEnded(status: string | undefined): boolean {
  return status === "completed" || status === "failed" || status === "cancelled" || status === "interrupted_unknown";
}

/**
 * How a plan step reads once its run is known. A step still "in_progress" after
 * the run ended did not finish: it is "stopped" when the user stopped the run,
 * otherwise its outcome is unknown.
 */
export function planStepWord(stepStatus: string, runStatus?: string): StateWord {
  if (stepStatus === "completed") return "completed";
  if (stepStatus === "in_progress") {
    if (!runHasEnded(runStatus)) return "running";
    return runStatus === "cancelled" ? "stopped" : "unknown";
  }
  return "waiting";
}

export function countLabel(count: number, singular: string, plural: string, t: Translate): string {
  return t(`${count} ${count === 1 ? singular : plural}`, `${count}件`);
}
