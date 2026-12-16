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
  /** open: works at once; signin: asks for sign-in in the browser; key: needs a token; local: runs a command on the server. */
  kind: "open" | "signin" | "key" | "local";
  url?: string;
  command?: string;
  args?: string[];
  keyURL?: string;
};

/** Servers run by the maker of each service. The addresses come from their own documentation. */
export const RECOMMENDED_SERVERS: RecommendedServer[] = [
  { name: "Notion", kind: "signin", url: "https://mcp.notion.com/mcp", description: ["Search, read, and write pages", "ページの検索、閲覧、作成"] },
  { name: "Linear", kind: "signin", url: "https://mcp.linear.app/mcp", description: ["Issues and projects", "課題とプロジェクト"] },
  { name: "GitHub", kind: "key", url: "https://api.githubcopilot.com/mcp/", keyURL: "https://github.com/settings/personal-access-tokens", description: ["Repositories, issues, and pull requests", "リポジトリ、Issue、プルリクエスト"] },
  { name: "Atlassian", kind: "signin", url: "https://mcp.atlassian.com/v1/mcp", description: ["Jira and Confluence", "Jira と Confluence"] },
  { name: "Sentry", kind: "signin", url: "https://mcp.sentry.dev/mcp", description: ["Errors from your apps", "アプリのエラー調査"] },
  { name: "Supabase", kind: "signin", url: "https://mcp.supabase.com/mcp", description: ["Databases and projects", "データベースとプロジェクト"] },
  { name: "Intercom", kind: "signin", url: "https://mcp.intercom.com/mcp", description: ["Customer conversations", "顧客とのやり取り"] },
  { name: "Context7", kind: "open", url: "https://mcp.context7.com/mcp", description: ["Current documentation of libraries", "ライブラリの最新の資料"] },
  { name: "DeepWiki", kind: "open", url: "https://mcp.deepwiki.com/mcp", description: ["Questions about public GitHub repositories", "公開GitHubリポジトリの解説"] },
  { name: "Microsoft Learn", kind: "open", url: "https://learn.microsoft.com/api/mcp", description: ["Microsoft and Azure documentation", "Microsoft と Azure の資料"] },
  { name: "Hugging Face", kind: "open", url: "https://huggingface.co/mcp", description: ["Models, datasets, and papers", "モデル、データセット、論文"] },
  { name: "Playwright", kind: "local", command: "npx", args: ["-y", "@playwright/mcp@latest"], description: ["Operate a browser. Needs Node.js", "ブラウザの操作。Node.js が必要"] },
  { name: "Chrome DevTools", kind: "local", command: "npx", args: ["-y", "chrome-devtools-mcp@latest"], description: ["Inspect pages in Chrome. Needs Node.js", "Chrome でページを調査。Node.js が必要"] },
];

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
