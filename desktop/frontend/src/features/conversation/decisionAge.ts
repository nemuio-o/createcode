import type { Translate } from "./planEvents";

/**
 * How long a decision has waited, for the decision box and Home's approval
 * rows. Stamps below 1e12 are Unix seconds, larger ones milliseconds; a
 * missing stamp gives an empty string.
 */
export function decisionAgeLabel(stamp: number | undefined, now: number, t: Translate): string {
  if (!stamp) return "";
  const milliseconds = stamp < 1e12 ? stamp * 1000 : stamp;
  const minutes = Math.floor((now - milliseconds) / 60000);
  if (minutes < 1) return t("just now", "たった今");
  return t(`requested ${minutes} min ago`, `${minutes}分前に依頼`);
}
