import { useCallback, useEffect, useState } from "react";

export type CloseMode = "quit" | "tray";

export type CloseBehaviorEvents = {
  Emit(name: string, data?: unknown): unknown;
  On(name: string, callback: (event: { data: unknown }) => void): () => void;
};

const CLOSE_MODE_KEY = "createcode:close-mode";

type CloseStorage = Pick<Storage, "getItem" | "setItem">;

export function readCloseMode(storage: CloseStorage = window.localStorage): CloseMode {
  try {
    return storage.getItem(CLOSE_MODE_KEY) === "tray" ? "tray" : "quit";
  } catch {
    return "quit";
  }
}

export function writeCloseMode(mode: CloseMode, storage: CloseStorage = window.localStorage): void {
  try {
    storage.setItem(CLOSE_MODE_KEY, mode);
  } catch {

  }
}

export function useCloseBehavior(activeRuns: number, events?: CloseBehaviorEvents) {
  const [mode, setModeState] = useState<CloseMode>(() => readCloseMode());
  const [confirmOpen, setConfirmOpen] = useState(false);
  const native = events ?? (typeof window !== "undefined" ? window.wails?.Events : undefined);
  const nativeAvailable = Boolean(native);

  const setMode = useCallback((next: CloseMode) => {
    writeCloseMode(next);
    setModeState(next);
  }, []);

  useEffect(() => {
    if (!native) return;
    native.Emit("createcode:window-state", { closeMode: mode, activeRuns });
  }, [native, mode, activeRuns]);

  useEffect(() => {
    if (!native) return;
    return native.On("createcode:confirm-quit", () => setConfirmOpen(true));
  }, [native]);

  const confirmQuit = useCallback(() => {
    native?.Emit("createcode:quit-confirmed");
    setConfirmOpen(false);
  }, [native]);

  const cancelQuit = useCallback(() => setConfirmOpen(false), []);

  return { mode, setMode, confirmOpen, confirmQuit, cancelQuit, nativeAvailable };
}

