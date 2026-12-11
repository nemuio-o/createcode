type Translate = (en: string, ja: string) => string;

/** The message box hint. It is short enough for a phone-width box and carries
 *  what the old helper line under the decision box said: while a run is
 *  working, the text joins that run; while a question waits, the buttons
 *  above answer it and the box adds context. */
export function composerPlaceholder({ addsToRun, questionWaiting }: { addsToRun: boolean; questionWaiting: boolean }, t: Translate): string {
  if (questionWaiting) return t("Answer above, or add context here", "上で答えるか、ここで補足を書く");
  if (addsToRun) return t("Add an instruction to this run", "実行中の作業に指示を追加");
  return t("Ask or describe a task", "頼みたいことを書く");
}
