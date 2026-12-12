type ViewportLike = Pick<VisualViewport, "height" | "offsetTop" | "addEventListener" | "removeEventListener">;

export function keyboardInset(innerHeight: number, viewport: Pick<VisualViewport, "height" | "offsetTop">) {
  const covered = Math.round(innerHeight - viewport.height - viewport.offsetTop);
  return covered > 80 ? covered : 0;
}

export function watchVisualViewport(
  root: HTMLElement = document.documentElement,
  win: Pick<Window, "innerHeight" | "scrollTo" | "requestAnimationFrame" | "cancelAnimationFrame"> & { visualViewport?: ViewportLike | null } = window,
) {
  const viewport = win.visualViewport;
  if (!viewport) return () => {};
  let frame = 0;
  let last = -1;
  const apply = () => {
    frame = 0;
    const inset = keyboardInset(win.innerHeight, viewport);
    if (inset === last) return;
    last = inset;
    root.style.setProperty("--cc-keyboard-inset", `${inset}px`);
    if (inset > 0) {
      root.setAttribute("data-keyboard", "");

      win.scrollTo(0, 0);
    } else root.removeAttribute("data-keyboard");
  };
  const schedule = () => {
    if (!frame) frame = win.requestAnimationFrame(apply);
  };
  viewport.addEventListener("resize", schedule);
  viewport.addEventListener("scroll", schedule);
  apply();
  return () => {
    viewport.removeEventListener("resize", schedule);
    viewport.removeEventListener("scroll", schedule);
    if (frame) win.cancelAnimationFrame(frame);
    root.style.removeProperty("--cc-keyboard-inset");
    root.removeAttribute("data-keyboard");
  };
}

