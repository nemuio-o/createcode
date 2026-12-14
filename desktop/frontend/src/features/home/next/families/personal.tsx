import type { WidgetImpl } from "../widgetTypes";
import type { WidgetKindId } from "../widgetKinds";

// Placeholder until the personal family is built; every kind of the family must stay listed here.
const notBuilt: WidgetImpl = { view: ({ t }) => ({ state: "empty", message: t("Not built yet", "準備中") }) };

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "todos": notBuilt,
  "week-progress": notBuilt,
  "note": notBuilt,
  "news": notBuilt,
};
