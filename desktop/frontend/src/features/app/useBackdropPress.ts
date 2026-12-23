import { useEffect, useRef, type RefObject } from "react";

/**
 * Closes a native dialog when the space around it is pressed. The press has to start there: selecting text in a field and
 * letting go outside, or dragging a scrollbar, leaves the dialog open.
 */
export function useBackdropPress(dialog: RefObject<HTMLDialogElement | null>, onPress: () => void) {
  const latest = useRef(onPress);
  latest.current = onPress;
  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    let started = false;
    const down = (event: MouseEvent) => { started = event.target === node; };
    const click = (event: MouseEvent) => {
      if (started && event.target === node) latest.current();
      started = false;
    };
    node.addEventListener("mousedown", down);
    node.addEventListener("click", click);
    return () => {
      node.removeEventListener("mousedown", down);
      node.removeEventListener("click", click);
    };
  }, [dialog]);
}
