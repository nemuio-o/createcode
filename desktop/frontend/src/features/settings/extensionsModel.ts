import type { MCPAuth } from "./MCPSignIn";

type Translate = (en: string, ja: string) => string;

export type MCPServer = {
  name: string;
  source: string;
  transport: string;
  enabled: boolean;
  trusted: boolean;
  needsTrust: boolean;
  envKeys: string[];
  headerKeys: string[];
  native: boolean;
  digest?: string;
  command?: string;
  args?: string[];
  url?: string;
  auth?: MCPAuth;
  disabledTools?: string[];
};

export type MCPTool = { name: string; description: string; enabled: boolean };
export type MCPCheck = { ok: boolean; needsSignIn: boolean; message: string; tools: MCPTool[] };
export type NewServer = { name: string; url?: string; command?: string; args?: string[]; headers?: Record<string, string>; env?: Record<string, string> };

/** A server of the official MCP registry. Without a URL or a command it cannot be added here. */
export type RegistryServer = {
  id: string; name: string; description: string;
  /** The domain or GitHub account the registry has checked. */
  publisher: string;
  version: string; homepage?: string;
  /** Of its GitHub repository; absent when unknown. */
  stars?: number;
  url?: string; command?: string; args?: string[];
  values: { name: string; description: string; required: boolean; secret: boolean; default?: string }[];
  /** The file of a GitHub repository this was read from; none for an entry of the registry. */
  source?: string;
  /** Arguments that only stand for the reader's own value. */
  replace?: string[];
};
/** A public repository found on GitHub. */
export type GitHubRepo = { repo: string; description: string; stars: number; updatedAt: string };

/** A name a server can be saved under, from whatever the registry calls it. */
export function serverName(name: string, taken: string[]): string {
  const base = name.normalize("NFKD").replace(/[^A-Za-z0-9 _.-]+/g, " ").replace(/\s+/g, " ").trim().slice(0, 60).trim() || "server";
  const used = new Set([...taken.map((item) => item.toLowerCase()), "auth", "check", ".", ".."]);
  let result = base;
  for (let count = 2; used.has(result.toLowerCase()); count++) result = `${base} ${count}`;
  return result;
}

/** Where a server definition comes from, in words. */
export function sourceLabel(source: string, t: Translate): string {
  switch (source) {
    case "createcode-user": return t("Added here", "ここで追加");
    case "createcode": return t("This project (.createcode/mcp.json)", "このプロジェクト（.createcode/mcp.json）");
    case "claude-project": return t("This project (.mcp.json)", "このプロジェクト（.mcp.json）");
    case "claude-user": return t("Claude Code settings", "Claude Code の設定");
    case "claude-desktop": return t("Claude Desktop settings", "Claude Desktop の設定");
    case "opencode": return t("opencode settings", "opencode の設定");
    case "plugin": return t("A plugin", "プラグイン");
    default: return source;
  }
}

export type RecommendedServer = {
  name: string;
  description: [en: string, ja: string];
  /** Who runs the service. */
  maker: string;
  /** File name in public/service-logos. */
  logo?: string;
  /** Requests to start from, shown on its page. */
  examples: [en: string, ja: string][];
  /** open: works at once; signin: asks for sign-in in the browser; key: needs a token; local: runs a command on the server. */
  kind: "open" | "signin" | "key" | "local";
  url?: string;
  command?: string;
  args?: string[];
  keyURL?: string;
};

/** Servers run by the maker of each service. The addresses come from their own documentation. */
export const RECOMMENDED_SERVERS: RecommendedServer[] = [
  { name: "Notion", kind: "signin", url: "https://mcp.notion.com/mcp", description: ["Search, read, and write pages", "ページの検索、閲覧、作成"], maker: "Notion", logo: "notion", examples: [
    ["Find the latest meeting notes in Notion and list the open tasks.", "Notion の最新の議事録から、残っている作業を一覧にして。"],
    ["Write up this change as a Notion page.", "今回の変更内容を Notion のページにまとめて。"],
  ] },
  { name: "Linear", kind: "signin", url: "https://mcp.linear.app/mcp", description: ["Issues and projects", "課題とプロジェクト"], maker: "Linear", logo: "linear", examples: [
    ["List the Linear issues assigned to me, most urgent first.", "自分が担当の Linear の課題を、急ぐ順に並べて。"],
    ["Create a Linear issue for this bug with steps to reproduce.", "この不具合を、再現手順つきで Linear に登録して。"],
  ] },
  { name: "GitHub", kind: "key", url: "https://api.githubcopilot.com/mcp/", keyURL: "https://github.com/settings/personal-access-tokens", description: ["Repositories, issues, and pull requests", "リポジトリ、Issue、プルリクエスト"], maker: "GitHub", logo: "github", examples: [
    ["Summarize the open pull requests that wait for my review.", "自分のレビュー待ちのプルリクエストを要約して。"],
    ["Find issues that describe the same problem as this error.", "このエラーと同じ問題の Issue を探して。"],
  ] },
  { name: "Atlassian", kind: "signin", url: "https://mcp.atlassian.com/v1/mcp", description: ["Jira and Confluence", "Jira と Confluence"], maker: "Atlassian", logo: "atlassian", examples: [
    ["Read the Jira ticket and plan the change.", "Jira のチケットを読んで、変更の計画を立てて。"],
    ["Find the design document for this feature in Confluence.", "この機能の設計資料を Confluence から探して。"],
  ] },
  { name: "Sentry", kind: "signin", url: "https://mcp.sentry.dev/mcp", description: ["Errors from your apps", "アプリのエラー調査"], maker: "Sentry", logo: "sentry", examples: [
    ["Show the errors that increased this week and their likely cause.", "今週増えたエラーと、考えられる原因を教えて。"],
    ["Fix the most frequent Sentry error in this project.", "このプロジェクトで一番多い Sentry のエラーを直して。"],
  ] },
  { name: "Supabase", kind: "signin", url: "https://mcp.supabase.com/mcp", description: ["Databases and projects", "データベースとプロジェクト"], maker: "Supabase", logo: "supabase", examples: [
    ["Show the tables of my project and how they relate.", "プロジェクトのテーブルと、そのつながりを教えて。"],
    ["Check the database for missing indexes.", "データベースに足りないインデックスがないか調べて。"],
  ] },
  { name: "Intercom", kind: "signin", url: "https://mcp.intercom.com/mcp", description: ["Customer conversations", "顧客とのやり取り"], maker: "Intercom", logo: "intercom", examples: [
    ["Summarize what customers asked about most this week.", "今週、顧客から多かった質問を要約して。"],
    ["Find conversations that mention this error.", "このエラーに触れている会話を探して。"],
  ] },
  { name: "Context7", kind: "open", url: "https://mcp.context7.com/mcp", description: ["Current documentation of libraries", "ライブラリの最新の資料"], maker: "Upstash", examples: [
    ["Check the current documentation before you use this library.", "このライブラリを使う前に、最新の資料を確認して。"],
    ["Show how this setting changed in the latest version.", "この設定が最新版でどう変わったか調べて。"],
  ] },
  { name: "DeepWiki", kind: "open", url: "https://mcp.deepwiki.com/mcp", description: ["Questions about public GitHub repositories", "公開GitHubリポジトリの解説"], maker: "Cognition", examples: [
    ["Explain how this open source repository is organized.", "この公開リポジトリの構成を説明して。"],
    ["Find where this library handles retries.", "このライブラリが再試行をどこで処理しているか調べて。"],
  ] },
  { name: "Microsoft Learn", kind: "open", url: "https://learn.microsoft.com/api/mcp", description: ["Microsoft and Azure documentation", "Microsoft と Azure の資料"], maker: "Microsoft", logo: "microsoft", examples: [
    ["Find the official steps for this Azure setting.", "この Azure の設定の公式手順を調べて。"],
    ["Check whether this .NET API is still recommended.", "この .NET の API が今も推奨されているか確認して。"],
  ] },
  { name: "Hugging Face", kind: "open", url: "https://huggingface.co/mcp", description: ["Models, datasets, and papers", "モデル、データセット、論文"], maker: "Hugging Face", logo: "huggingface", examples: [
    ["Find a small model for Japanese text classification.", "日本語の文章分類に使える小さなモデルを探して。"],
    ["Compare the licenses of these datasets.", "これらのデータセットのライセンスを比べて。"],
  ] },
  { name: "Playwright", kind: "local", command: "npx", args: ["-y", "@playwright/mcp@latest"], description: ["Operate a browser. Needs Node.js", "ブラウザの操作。Node.js が必要"], maker: "Microsoft", examples: [
    ["Open the local page and check that the form can be sent.", "ローカルのページを開いて、フォームを送れるか確かめて。"],
    ["Take a screenshot of each step of this flow.", "この操作の各段階のスクリーンショットを撮って。"],
  ] },
  { name: "Chrome DevTools", kind: "local", command: "npx", args: ["-y", "chrome-devtools-mcp@latest"], description: ["Inspect pages in Chrome. Needs Node.js", "Chrome でページを調査。Node.js が必要"], maker: "Google", logo: "googlechrome", examples: [
    ["Find what makes this page load slowly.", "このページの表示が遅い原因を調べて。"],
    ["Check the console and network errors on this page.", "このページのコンソールと通信のエラーを確認して。"],
  ] },
];

const sameAddress = (url?: string) => url?.replace(/\/$/, "");

/** The known service a server connects to. Its address or command decides, never the name, which anyone can choose. */
export function knownService(server: Pick<MCPServer, "url" | "command" | "args">): RecommendedServer | undefined {
  return RECOMMENDED_SERVERS.find((item) => item.url ? sameAddress(item.url) === sameAddress(server.url)
    : !!item.command && item.command === server.command && item.args?.join(" ") === server.args?.join(" "));
}

/** Whether a file is in the folder. Windows paths compare without case. */
export function isInside(path: string, folder: string): boolean {
  const plain = (value: string) => {
    const slashes = value.replace(/\\/g, "/").replace(/\/+$/, "");
    return /^[a-z]:/i.test(slashes) ? slashes.toLowerCase() : slashes;
  };
  return !!folder && plain(path).startsWith(`${plain(folder)}/`);
}

/** Splits a command line at spaces, keeping quoted parts whole. Backslashes stay, for Windows paths. */
export function splitCommand(line: string): string[] {
  const parts: string[] = [];
  let part = "";
  let quote = "";
  let open = false;
  for (const char of line.trim()) {
    if (quote) {
      if (char === quote) quote = "";
      else part += char;
    } else if (char === '"' || char === "'") {
      quote = char;
      open = true;
    } else if (/\s/.test(char)) {
      if (part || open) parts.push(part);
      part = "";
      open = false;
    } else part += char;
  }
  if (part || open) parts.push(part);
  return parts;
}

/** The line splitCommand reads back as the same parts. */
export function joinCommand(parts: string[]): string {
  return parts.map((part) => !part || /[\s"']/.test(part) ? part.split('"').map((piece) => piece ? `"${piece}"` : "").join(`'"'`) || '""' : part).join(" ");
}

/** A token on its own is sent the usual way; a value with a space already names its scheme. */
export function authorizationValue(key: string): string {
  const value = key.trim();
  return /\s/.test(value) ? value : `Bearer ${value}`;
}

export function matches(query: string, ...texts: (string | undefined)[]): boolean {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const all = texts.filter(Boolean).join(" ").toLowerCase();
  return words.every((word) => all.includes(word));
}

export function errorText(reason: unknown): string {
  return reason instanceof Error ? reason.message : String(reason);
}

/** Adds the folder the settings are for. What a folder brings is allowed per folder, so reads and changes must name the same one. */
export function inFolder(path: string, cwd: string): string {
  return cwd ? `${path}${path.includes("?") ? "&" : "?"}cwd=${encodeURIComponent(cwd)}` : path;
}

/** What is open in place of the list. `ask`: start with the question whether to remove it. */
export type ExtensionView =
  | { page: "server"; name: string; ask?: boolean }
  | { page: "known"; name: string }
  | { page: "add"; known?: string }
  | { page: "plugin"; name: string; ask?: boolean }
  | { page: "offer"; source: string; name: string }
  | { page: "source" }
  | { page: "found"; server: RegistryServer }
  | { page: "repo"; repo: GitHubRepo }
  | { page: "server-repo"; repo: GitHubRepo }
  | { page: "skill"; path: string };
