import type { WidgetImpl } from "../widgetTypes";
import type { WidgetKindId } from "../widgetKinds";

// Placeholder until the code family is built; every kind of the family must stay listed here.
const notBuilt: WidgetImpl = { view: ({ t }) => ({ state: "empty", message: t("Not built yet", "準備中") }) };

export const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = {
  "uncommitted-files": notBuilt,
  "changed-lines": notBuilt,
  "branch-sync": notBuilt,
  "recent-commits": notBuilt,
  "open-prs": notBuilt,
  "failing-checks": notBuilt,
  "ci-history": notBuilt,
  "releases": notBuilt,
};
