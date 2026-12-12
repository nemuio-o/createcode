export type RewindFileChange = { path: string; action: string };
export type RewindPreview = {
  removed_messages: number;
  files_skipped: boolean;
  files_restored: number;
  files_deleted: number;
  changed_files?: RewindFileChange[] | null;
  conversation_only: boolean;

  code_only?: boolean;
  mode?: string;
  dry_run: boolean;
};
export type RewindResult = RewindPreview & { message_seq?: number };

export type RewindChoice = "messages-and-files" | "messages-only" | "files-only";

export type RewindPreviewModel = {
  removedMessages: number;
  files: RewindFileChange[];
  messagesOnly: boolean;

  nothingToDo: boolean;
};

export function rewindPreviewModel(preview: RewindPreview | null): RewindPreviewModel {
  const files = Array.isArray(preview?.changed_files) ? preview!.changed_files!.filter((file) => file.path) : [];
  return {
    removedMessages: Math.max(0, preview?.removed_messages || 0),
    files,
    messagesOnly: !!(preview?.conversation_only || preview?.files_skipped),
    nothingToDo: (preview?.removed_messages || 0) <= 0 && files.length === 0,
  };
}

export function rewindRequest(message: number, choice: RewindChoice | "preview") {
  if (choice === "preview") return { message, dryRun: true, mode: "both" };
  if (choice === "messages-only") return { message, mode: "conversation" };
  if (choice === "files-only") return { message, mode: "code" };
  return { message, mode: "both" };
}

export type RewindFileWord = "restored" | "deleted" | "modified";

export function rewindFileWord(action: string): RewindFileWord {
  if (action === "deleted") return "deleted";
  if (action === "restored") return "restored";
  return "modified";
}

export function rewindSummary(result: RewindResult | null, t: (en: string, ja: string) => string = (en) => en): string {
  if (!result) return "";
  if (result.code_only) {
    return t(
      `Conversation kept; ${result.files_restored} file(s) restored, ${result.files_deleted} file(s) deleted.`,
      `会話はそのまま残し、${result.files_restored}件のファイルを復元、${result.files_deleted}件を削除しました。`,
    );
  }
  if (result.conversation_only || result.files_skipped) {
    return t(
      `${result.removed_messages} message(s) removed; files were not changed.`,
      `${result.removed_messages}件のメッセージを削除しました。ファイルは変更していません。`,
    );
  }
  return t(
    `${result.removed_messages} message(s) removed, ${result.files_restored} file(s) restored, ${result.files_deleted} file(s) deleted.`,
    `${result.removed_messages}件のメッセージを削除し、${result.files_restored}件のファイルを復元、${result.files_deleted}件を削除しました。`,
  );
}

