export type GithubRepoInfo = { remote: string; branch: string; repo: string };
export type GithubPullRequest = {
  number: number;
  title: string;
  state: string;
  url: string;
  headRefName: string;
  baseRefName: string;
  isDraft: boolean;
  author?: { login?: string };
};
export type GithubRun = {
  databaseId: number;
  workflowName: string;
  status: string;
  conclusion: string;
  headBranch: string;
  headSha: string;
  displayTitle: string;
  createdAt: string;
  url: string;
};
export type GithubRelease = {
  name: string;
  tagName: string;
  publishedAt: string;
  isDraft: boolean;
  isPrerelease: boolean;
  url?: string;
};

export type PaneTone = "pending" | "ok" | "bad" | "neutral";

/**
 * Turns a gh failure into a one-line setup hint, or "" when it is not a
 * setup problem. Only the setup hint is shown for these cases so the pane
 * does not present a raw command line as an error.
 */
export function githubSetupHint(message: string): string {
  const text = message.toLowerCase();
  if (
    /gh (pr|run|release) list:\s*$/.test(text) ||
    text.includes("executable file not found") ||
    text.includes("is not recognized") ||
    text.includes("no such file")
  )
    return "Install the GitHub CLI (gh), then run gh auth login in a terminal.";
  if (
    text.includes("gh auth login") ||
    text.includes("authentication") ||
    text.includes("gh_token") ||
    text.includes("not logged")
  )
    return "Run gh auth login in a terminal, or set GH_TOKEN in the server's environment.";
  if (text.includes("none of the git remotes") || text.includes("not a github"))
    return "The origin remote is not a GitHub repository.";
  if (text.includes("no such remote") || text.includes("no git remotes") || text.includes("not a git repository"))
    return "This project has no GitHub remote (origin) yet.";
  return "";
}

const SETUP_HINT_JA: Record<string, string> = {
  "Install the GitHub CLI (gh), then run gh auth login in a terminal.": "GitHub CLI（gh）をインストールし、ターミナルで gh auth login を実行してください。",
  "Run gh auth login in a terminal, or set GH_TOKEN in the server's environment.": "ターミナルで gh auth login を実行するか、サーバーの環境変数に GH_TOKEN を設定してください。",
  "The origin remote is not a GitHub repository.": "origin リモートは GitHub リポジトリではありません。",
  "This project has no GitHub remote (origin) yet.": "このプロジェクトには GitHub のリモート（origin）がまだありません。",
};

/** The Japanese text of a hint from githubSetupHint. */
export function githubSetupHintJa(hint: string): string {
  return SETUP_HINT_JA[hint] ?? hint;
}

export function githubRunState(run: GithubRun): { tone: PaneTone; label: string } {
  if (run.status !== "completed") return { tone: "pending", label: run.status === "queued" ? "Queued" : "Running" };
  if (run.conclusion === "success") return { tone: "ok", label: "Passed" };
  if (["failure", "timed_out", "startup_failure", "cancelled"].includes(run.conclusion))
    return { tone: "bad", label: run.conclusion === "cancelled" ? "Cancelled" : "Failed" };
  return { tone: "neutral", label: run.conclusion ? run.conclusion.replace(/_/g, " ") : "Finished" };
}

/** A link the app may open in the external browser: https on github.com only. */
export function externalGithubURL(value: unknown): string {
  if (typeof value !== "string" || !value.trim()) return "";
  try {
    const url = new URL(value);
    if (url.protocol !== "https:" || url.hostname !== "github.com") return "";
    if (url.username || url.password) return "";
    return url.href;
  } catch {
    return "";
  }
}

export function releaseLabel(release: GithubRelease): string {
  const name = release.name?.trim();
  return name && name !== release.tagName ? `${release.tagName} · ${name}` : release.tagName;
}

export function shortDate(value: string): string {
  const text = value.trim();
  if (!text) return "";
  const date = new Date(text);
  if (Number.isNaN(date.getTime())) return text;
  return date.toLocaleDateString();
}
