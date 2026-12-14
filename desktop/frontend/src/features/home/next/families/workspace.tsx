import type { WidgetImpl } from "../widgetTypes";
import type { WidgetKindId } from "../widgetKinds";

// Placeholder until the workspace family is built; every kind of the family must stay listed here.
const notBuilt: WidgetImpl = { view: ({ t }) => ({ state: "empty", message: t("Not built yet", "準備中") }) };

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "projects": notBuilt,
  "pinned": notBuilt,
  "connections": notBuilt,
  "storage-room": notBuilt,
  "restore-points": notBuilt,
  "usage-daily": notBuilt,
  "usage-by-model": notBuilt,
};
