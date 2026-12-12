import { APIError } from "../../api";

export type Translate = (english: string, japanese: string) => string;

export function matchCountLabel(count: number, more: boolean, t: Translate): string {
  const shown = `${count}${more ? "+" : ""}`;
  return count === 1 && !more ? t("1 match", "1件") : t(`${shown} matches`, `${shown}件`);
}

export function formatSearchTime(ms: number | undefined, language: string): string {
  if (!ms || !Number.isFinite(ms)) return "";
  return new Date(ms).toLocaleString(language === "ja" ? "ja-JP" : "en-US", { dateStyle: "medium", timeStyle: "short" });
}

export function formatSearchTimeFull(ms: number | undefined, language: string): string {
  if (!ms || !Number.isFinite(ms)) return "";
  return new Date(ms).toLocaleString(language === "ja" ? "ja-JP" : "en-US", { dateStyle: "medium", timeStyle: "medium" });
}

export function searchFailureText(reason: unknown, t: Translate): string {
  const message = reason instanceof Error ? reason.message : String(reason ?? "");
  if (reason instanceof APIError) {
    if (reason.status === 429) return t("The server is limiting requests. Try again in a moment.", "サーバーが要求を制限しています。少し待ってからやり直してください。");
    if (reason.reachable === false || reason.status === 0) return t("CreateCode could not be reached. Check that it is running, then try again.", "CreateCode に接続できません。起動しているか確かめてから、やり直してください。");
    if (reason.status >= 500) return t("The server could not finish the search. Try again.", "サーバーが検索を終えられませんでした。やり直してください。");
  }
  return message ? t(`The search did not finish: ${message}`, `検索を終えられませんでした：${message}`) : t("The search did not finish. Try again.", "検索を終えられませんでした。やり直してください。");
}

