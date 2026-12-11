// Virtual keyboard compensation for phones (DESIGN.md 8-1).
//
// iOS Safari keeps the layout viewport (and 100dvh) at full height while the
// keyboard is open, so the message box and the decision box would sit under
// the keyboard. The visual viewport does shrink: the difference is the
// keyboard height. It is published as --cc-keyboard-inset on <html>, and
// data-keyboard marks that the keyboard is open (the home-indicator inset is
// covered by the keyboard then). Android Chrome resizes the layout viewport
// itself (interactive-widget=resizes-content), so the inset stays 0 there.

type ViewportLike = Pick<VisualViewport, "height" | "offsetTop" | "addEventListener" | "removeEventListener">;

/** Keyboard height in CSS pixels; small differences (browser chrome) are ignored. */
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
      // iOS scrolls the whole page to reveal the focused field; the shell
      // already shrank to the visible area, so keep it pinned to the top.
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
