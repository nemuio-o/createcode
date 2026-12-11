import { APIError, isNotGitRepository } from "../../api";

/* Why the work pane could not load its changes. The pane shows a sentence that
   says what happened and what to do next (PRODUCT 3: "when it cannot"), never the
   server's raw message alone. */
export type WorkspaceFailure =
  | { kind: "rate-limited" }
  | { kind: "auth" }
  | { kind: "unreachable" }
  | { kind: "not-git" }
  | { kind: "other"; detail: string };

type Translate = (english: string, japanese: string) => string;

export function classifyWorkspaceFailure(error: unknown): WorkspaceFailure {
  if (isNotGitRepository(error)) return { kind: "not-git" };
  if (error instanceof APIError) {
    if (error.status === 429) return { kind: "rate-limited" };
    if (error.status === 401 || error.status === 403) return { kind: "auth" };
    if (error.reachable === false || error.status === 0) return { kind: "unreachable" };
    return { kind: "other", detail: error.message };
  }
  // fetch() rejects with a TypeError when the server cannot be reached at all.
  if (error instanceof TypeError) return { kind: "unreachable" };
  return { kind: "other", detail: error instanceof Error ? error.message : String(error) };
}

export function workspaceFailureText(failure: WorkspaceFailure, t: Translate): string {
  switch (failure.kind) {
    case "rate-limited":
      return t(
        "The server is receiving too many requests. Wait a moment, then retry.",
        "サーバーへの要求が多すぎます。少し待ってから再試行してください。",
      );
    case "auth":
      return t(
        "The server did not accept this connection. Check the token in the connection settings, then retry.",
        "サーバーがこの接続を受け付けませんでした。接続設定のトークンを確かめてから再試行してください。",
      );
    case "unreachable":
      return t(
        "The server could not be reached. Check that it is running, then retry.",
        "サーバーに届きませんでした。サーバーが動いているか確かめてから再試行してください。",
      );
    case "not-git":
      return t(
        "This folder is not a Git repository. Changes and diffs are unavailable.",
        "このフォルダーはGitリポジトリではありません。変更と差分は表示できません。",
      );
    default:
      return t(
        `Changes could not be loaded: ${failure.detail}`,
        `変更を読み込めませんでした：${failure.detail}`,
      );
  }
}

/* A retry helps unless the folder itself is the reason. */
export const canRetryWorkspaceFailure = (failure: WorkspaceFailure) => failure.kind !== "not-git";
