import { IMPLS as code } from "./families/code";
import { IMPLS as decisions } from "./families/decisions";
import { IMPLS as personal } from "./families/personal";
import { IMPLS as runs } from "./families/runs";
import { IMPLS as workspace } from "./families/workspace";
import type { WidgetKindId } from "./widgetKinds";
import type { FeedContext, WidgetCtx, WidgetImpl, WidgetView } from "./widgetTypes";

const IMPLS: Partial<Record<WidgetKindId, WidgetImpl>> = { ...decisions, ...runs, ...code, ...workspace, ...personal };

export function widgetImpl(kind: WidgetKindId): WidgetImpl | undefined {
  return IMPLS[kind];
}

/** The view of one widget; a missing or throwing impl becomes a failed card instead of breaking Home. */
export function widgetView(kind: WidgetKindId, ctx: WidgetCtx): WidgetView {
  const impl = IMPLS[kind];
  if (!impl) return { state: "unavailable", message: ctx.t("This widget is not available.", "このウィジェットは使えません。") };
  try {
    return impl.view(ctx);
  } catch (reason) {
    console.error(`Home widget ${kind} failed to render`, reason);
    return { state: "failed", message: ctx.t("This widget could not be shown.", "このウィジェットを表示できませんでした。"), retry: ctx.actions.refresh };
  }
}

/** GET paths a widget needs for this context (deduplicated by the board via feedKey). */
export function feedPathsFor(kind: WidgetKindId, ctx: FeedContext): string[] {
  try {
    return IMPLS[kind]?.feeds?.(ctx).filter(Boolean) ?? [];
  } catch {
    return [];
  }
}
