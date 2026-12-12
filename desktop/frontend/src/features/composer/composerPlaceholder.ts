type Translate = (en: string, ja: string) => string;

export function composerPlaceholder({ addsToRun, questionWaiting }: { addsToRun: boolean; questionWaiting: boolean }, t: Translate): string {
  if (questionWaiting) return t("Answer above, or add context here", "上で答えるか、ここで補足を書く");
  if (addsToRun) return t("Add an instruction to this run", "実行中の作業に指示を追加");
  return t("Ask or describe a task", "頼みたいことを書く");
}

