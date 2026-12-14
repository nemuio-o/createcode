import type { WidgetImpl } from "../widgetTypes";
import type { WidgetKindId } from "../widgetKinds";

// Placeholder until the runs family is built; every kind of the family must stay listed here.
const notBuilt: WidgetImpl = { view: ({ t }) => ({ state: "empty", message: t("Not built yet", "準備中") }) };

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "running": notBuilt,
  "run-silence": notBuilt,
  "scheduled": notBuilt,
  "results": notBuilt,
  "outcome-mix": notBuilt,
  "resume": notBuilt,
  "activity": notBuilt,
  "timeline": notBuilt,
};
