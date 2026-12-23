type Translate = (english: string, japanese: string) => string;

const UNITS: Record<string, [string, string, string]> = {
  daily: ["day", "日", "毎日"],
  weekly: ["week", "週", "毎週"],
  monthly: ["month", "か月", "毎月"],
};

/** How often a schedule repeats, in the same words on Home and in the schedules of a thread. */
export function repeatText(recurrence: string, every: number | undefined, t: Translate): string {
  const unit = UNITS[recurrence];
  if (!unit) return recurrence;
  return every && every > 1 ? t(`Every ${every} ${unit[0]}s`, `${every} ${unit[1]}ごと`) : t(`Every ${unit[0]}`, unit[2]);
}

/** How many of the planned runs have happened. */
export function occurrenceText(done: number | undefined, total: number, t: Translate): string {
  return t(`${done || 0} of ${total}`, `${total} 回中 ${done || 0} 回`);
}
