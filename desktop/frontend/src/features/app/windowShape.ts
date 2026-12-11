import { useEffect, useState } from "react";

// One place that measures the window (screen-size plan 1 and 7). Ratio decides
// how areas are arranged, width how much fits side by side, height how much fits
// top to bottom.

export type WindowShapeName = "tall" | "square" | "landscape" | "wide";
/** overlay: the sidebar opens over the content; rail: a thin icon strip; full: icons and text. */
export type NavigationMode = "overlay" | "rail" | "full";

export type WindowShape = {
  width: number;
  height: number;
  ratio: number;
  shape: WindowShapeName;
  navigation: NavigationMode;
  /** The sidebar and work pane open over the content instead of beside it. */
  compact: boolean;
  /** Too narrow for the app name in the title bar; dialogs fill the window. */
  narrow: boolean;
  /** Too low for dialogs at their own height; they fill the window top to bottom. */
  short: boolean;
  /** beside: the work pane stays open next to the conversation; overlay: it opens over it when asked. */
  workPane: WorkPanePlacement;
};

export type WorkPanePlacement = "beside" | "overlay";

// Ratios of real snapped windows fall into four groups (0.45-0.64, 0.92-0.95,
// 1.23-1.27, 1.84-1.90); the borders sit between them, at least 0.14 from each.
export const SHAPE_BORDERS = { square: 0.78, landscape: 1.08, wide: 1.55 } as const;
/** Same edge as the CSS @media (max-width: 760px) rules for the overlay layout. */
export const OVERLAY_MAX_WIDTH = 760;
/** Text sidebar only when the conversation column (840) + page edges (48) + sidebar (220) fit. */
export const FULL_SIDEBAR_MIN_WIDTH = 1108;
export const NARROW_MAX_WIDTH = 600;
export const SHORT_MAX_HEIGHT = 600;
/** The work pane sits beside the conversation when the conversation column (840),
 *  page edges (48), the smallest work pane (420) and the text sidebar (220) fit. */
export const WORK_PANE_BESIDE_MIN_WIDTH = 1528;
/** Below this window height the plan steps start folded to their one-line summary. */
export const PLAN_STEPS_FOLD_HEIGHT = 700;

export function windowShapeFor(width: number, height: number): WindowShape {
  const ratio = height > 0 ? width / height : 1;
  const shape: WindowShapeName = ratio < SHAPE_BORDERS.square ? "tall" : ratio < SHAPE_BORDERS.landscape ? "square" : ratio < SHAPE_BORDERS.wide ? "landscape" : "wide";
  const compact = width <= OVERLAY_MAX_WIDTH;
  const navigation: NavigationMode = compact ? "overlay" : width < FULL_SIDEBAR_MIN_WIDTH ? "rail" : "full";
  const workPane: WorkPanePlacement = (shape === "landscape" || shape === "wide") && width >= WORK_PANE_BESIDE_MIN_WIDTH ? "beside" : "overlay";
  return { width, height, ratio, shape, navigation, compact, narrow: width < NARROW_MAX_WIDTH, short: height < SHORT_MAX_HEIGHT, workPane };
}

export function currentWindowShape(): WindowShape {
  if (typeof window === "undefined") return windowShapeFor(1280, 800);
  return windowShapeFor(window.innerWidth, window.innerHeight);
}

/** Puts the shape on <html> as well as .app-shell: dialogs opened in a portal and the
 *  tokens on :root sit outside the shell (DESIGN.md 8-1). */
export function markRootShape(shape: WindowShape, root: HTMLElement = document.documentElement) {
  root.dataset.shape = shape.shape;
  root.dataset.nav = shape.navigation;
  if (shape.narrow) root.dataset.narrow = ""; else delete root.dataset.narrow;
  if (shape.short) root.dataset.short = ""; else delete root.dataset.short;
}

/** Re-measures on resize and only re-renders when the size changed. */
export function useWindowShape(): WindowShape {
  const [shape, setShape] = useState(currentWindowShape);
  useEffect(() => {
    const measure = () => {
      const next = currentWindowShape();
      setShape((current) => current.width === next.width && current.height === next.height ? current : next);
    };
    window.addEventListener("resize", measure);
    return () => window.removeEventListener("resize", measure);
  }, []);
  return shape;
}
