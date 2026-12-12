type BootstrapOptions = {
  root: HTMLElement;
  /** True inside the desktop app's window (isNativeWindowLocation). */
  native: boolean;
  loadRuntime: () => Promise<unknown>;
  render: () => void;
  reload: () => void;
};

type WailsRuntimeModules = {
  [name: string]: unknown;
  Window: { Minimise(): void; ToggleMaximise(): void; Close(): void };
  Events: {
    On(name: string, callback: (event: { data: unknown }) => void): () => void;
    Emit(name: string, data?: unknown): unknown;
  };
};

type WailsWindow = Window & { wails?: WailsRuntimeModules };

export async function bootstrap({ root, native, loadRuntime, render, reload }: BootstrapOptions): Promise<boolean> {
  try {
    if (native) {
      const modules = await loadRuntime() as WailsRuntimeModules;
      const target = root.ownerDocument.defaultView as WailsWindow | null;
      if (!target || !modules || typeof modules !== "object") throw new Error("Wails runtime modules were unavailable");
      target.wails = { ...target.wails, ...modules };
    }
    render();
    return true;
  } catch (error) {
    const panel = root.ownerDocument.createElement("main");
    panel.className = "startup-error";
    panel.setAttribute("role", "alert");

    const heading = root.ownerDocument.createElement("h1");
    heading.textContent = "CreateCode could not start";
    const explanation = root.ownerDocument.createElement("p");
    explanation.textContent = "The Wails runtime could not be loaded. Reload the app to try again.";
    const detail = root.ownerDocument.createElement("p");
    detail.textContent = `Details: ${error instanceof Error ? error.message : String(error)}`;
    const retry = root.ownerDocument.createElement("button");
    retry.type = "button";
    retry.textContent = "Retry";
    retry.addEventListener("click", reload);

    panel.append(heading, explanation, detail, retry);
    root.replaceChildren(panel);
    return false;
  }
}
