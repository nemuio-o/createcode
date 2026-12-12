type Translate = (en: string, ja: string) => string;

const SHELL_TOOLS = new Set(["bash", "sh", "shell", "powershell", "pwsh", "cmd", "run_command", "exec"]);

export function approvalKindLabel(tool: string, t: Translate): string {
  return SHELL_TOOLS.has(tool.trim().toLowerCase()) ? t("Command approval", "コマンドの承認") : t("Tool approval", "ツールの承認");
}

const TARGET_KEYS = ["command", "cmd", "pattern", "path", "file_path", "filePath", "file", "url", "query", "glob", "name"];

export function approvalTarget(args: string): { key: string; value: string } | null {
  let parsed: unknown;
  try { parsed = JSON.parse(args); } catch { return null; }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
  const record = parsed as Record<string, unknown>;
  for (const key of TARGET_KEYS) {
    const value = record[key];
    if (typeof value === "string" && value.trim()) {
      const line = value.trim().split(/\r?\n/)[0];
      return { key, value: line.length > 120 ? `${line.slice(0, 119)}…` : line };
    }
  }
  return null;
}

export type ApprovalAction = "allow" | "allow-session" | "allow-always" | "deny";

export function approvalDecisionOutcome(status: string, action: ApprovalAction): "applied" | "pending" | "other" {
  const value = status.trim().toLowerCase();
  if (value === "pending") return "pending";
  if (action === "deny") return value === "denied" ? "applied" : "other";
  return value === "approved" ? "applied" : "other";
}

