import { useEffect, useState } from "react";

export type WindowShapeName = "tall" | "square" | "landscape" | "wide";

export type NavigationMode = "overlay" | "rail" | "full";

export type WindowShape = {
  width: number;
  height: number;
  ratio: number;
  shape: WindowShapeName;
  navigation: NavigationMode;

  compact: boolean;

  narrow: boolean;

  short: boolean;

  workPane: WorkPanePlacement;
};

export type WorkPanePlacement = "beside" | "overlay";

export const SHAPE_BORDERS = { square: 0.78, landscape: 1.08, wide: 1.55 } as const;

export const OVERLAY_MAX_WIDTH = 760;

export const FULL_SIDEBAR_MIN_WIDTH = 1108;
export const NARROW_MAX_WIDTH = 600;
export const SHORT_MAX_HEIGHT = 600;

export const WORK_PANE_BESIDE_MIN_WIDTH = 1528;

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

export function markRootShape(shape: WindowShape, root: HTMLElement = document.documentElement) {
  root.dataset.shape = shape.shape;
  root.dataset.nav = shape.navigation;
  if (shape.narrow) root.dataset.narrow = ""; else delete root.dataset.narrow;
  if (shape.short) root.dataset.short = ""; else delete root.dataset.short;
}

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

