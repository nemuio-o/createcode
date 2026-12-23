import { useI18n } from "../../i18n";
import { useEffect, useRef, useState } from "react";
import { Plus, RefreshCw, Square } from "lucide-react";
import { APIError, items, json, query } from "../../api";
import {
  unknownDeliveryLedger,
  isXtermFocusReport,
} from "./safety";
import {
  ShellDeliveryNotice,
  useShellInputBlocked,
} from "./ShellDeliveryNotice";
import { shellInputQueue, ShellInputQueueStatus } from "./shellInputQueue";
import EnvironmentSetupPanel from "./EnvironmentSetupPanel";
import IsolatedCommandPanel from "./IsolatedCommandPanel";
import { TEXT_SIZE_EVENT } from "../app/textSize";
import "./environment-setup.css";
import { Terminal as XTerm } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import "@xterm/xterm/css/xterm.css";
type Terminal = {
  id: string;
  cwd: string;
  sessionID: string;
  status: string;
  output: string;
  cols: number;
  rows: number;
  truncated: boolean;
};
const errorText = (error: unknown) =>
  error instanceof Error ? error.message : String(error);

function terminalFontMetrics(): { fontSize: number; lineHeight: number } {
  if (typeof document === "undefined") return { fontSize: 12, lineHeight: 20 };
  const probe = document.createElement("span");
  probe.setAttribute("aria-hidden", "true");
  probe.style.cssText = "position:absolute;visibility:hidden;pointer-events:none;font:var(--cc-type-code)/var(--cc-leading-code) var(--cc-font-code);";
  document.body.appendChild(probe);
  const style = getComputedStyle(probe);
  const fontSize = parseFloat(style.fontSize) || 12;
  const lineHeight = parseFloat(style.lineHeight) || 20;
  probe.remove();
  return { fontSize, lineHeight };
}
export default function ShellPanel({
  cwd,
  sessionID,
  server,
  visible,
}: {
  cwd: string;
  sessionID: string;
  server: string;
  visible: boolean;
}) {
  const { t, language } = useI18n();
  const shellStatus = (status: string) => language === "ja" ? ({ running: "実行中", stopped: "停止", exited: "終了", failed: "失敗" } as Record<string, string>)[status] || status : status;
  const [terminals, setTerminals] = useState<Terminal[]>([]);
  const [terminalListLoaded, setTerminalListLoaded] = useState(false);
  const [selected, setSelected] = useState("");
  const [terminal, setTerminal] = useState<Terminal>();
  const [input, setInput] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [confirmStop, setConfirmStop] = useState(false);
  const [capture, setCapture] = useState(true);
  const identity = JSON.stringify([server, cwd, sessionID]);
  const activeShellIdentity = JSON.stringify([identity, terminal?.id || selected]);
  const deliveryUnknown = useShellInputBlocked(activeShellIdentity);
  const inputQueue = shellInputQueue(activeShellIdentity, terminal?.id || selected);
  const identityRef = useRef(identity);
  identityRef.current = identity;
  const epochRef = useRef(0);
  const previousIdentity = useRef(identity);
  if (previousIdentity.current !== identity) {
    previousIdentity.current = identity;
    epochRef.current++;
  }
  const output = useRef<HTMLDivElement>(null);
  const renderer = useRef<XTerm | undefined>(undefined);
  const relayout = useRef<() => void>(() => {});
  const renderedSnapshot = useRef("");
  const terminalRef = useRef(terminal);
  terminalRef.current = terminal;
  const sendRawRef = useRef<(text: string) => void>(() => {});
  const createKey = useRef(crypto.randomUUID());
  const storageKey = "createcode.terminal:" + identity;
  function sendRaw(text: string) {
    if (
      !terminal ||
      terminal.status !== "running" ||
      !text ||
      unknownDeliveryLedger().has(activeShellIdentity)
    )
      return;
    if (!inputQueue.enqueue(text)) {
      setError(t("Shell input queue is full. Wait for pending input to finish before typing.", "入力の待ちがいっぱいです。先の入力が終わるまで待ってください。"));
    }
  }
  async function list() {
    const key = identity;
    const epoch = epochRef.current;
    try {
      const value = await items<Terminal>(
        "/terminals" + query({ cwd, session: sessionID }),
      );
      if (identityRef.current !== key || epoch !== epochRef.current) return;
      setTerminals(value);
      setTerminalListLoaded(true);
      let previous = selected;
      try {
        previous ||= localStorage.getItem(storageKey) || "";
      } catch {}
      const found = value.find((terminal) => terminal.id === previous);
      const current =
        found ||
        value.find((terminal) => terminal.status === "running") ||
        value[0];
      setSelected(current?.id || "");
      setTerminal(current);
      if (previous && !found)
        setError(
          "The previous terminal is no longer available. A server restart ends its shell process.",
        );
    } catch (error) {
      if (identityRef.current === key && epoch === epochRef.current)
        setError(errorText(error));
    }
  }
  useEffect(() => {
    setBusy(false);
    setTerminals([]);
    setTerminalListLoaded(false);
    setTerminal(undefined);
    setSelected("");
    setInput("");
    setError("");
    setConfirmStop(false);
    createKey.current = crypto.randomUUID();
  }, [identity]);
  useEffect(() => {
    if (visible) void list();
  }, [identity, visible]);
  useEffect(() => {
    if (!visible || !selected) return;
    let active = true;
    const key = identity;
    const epoch = epochRef.current;
    let running = false;
    const poll = async () => {
      if (running) return;
      running = true;
      try {
        const value = await json<Terminal>(
          `/terminals/${encodeURIComponent(selected)}`,
        );
        if (
          !active ||
          key !== identityRef.current ||
          epoch !== epochRef.current
        )
          return;
        setTerminal(value);
        setTerminals((list) =>
          list.map((item) => (item.id === value.id ? value : item)),
        );
      } catch (error) {
        if (
          active &&
          key === identityRef.current &&
          epoch === epochRef.current
        ) {
          setError(errorText(error));
          if (error instanceof APIError && error.status === 404) {
            setTerminal(undefined);
            setSelected("");
          }
        }
      } finally {
        running = false;
      }
    };
    void poll();
    const timer = setInterval(() => void poll(), 1000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [visible, selected, identity]);
  useEffect(() => {
    if (selected) {
      try {
        localStorage.setItem(storageKey, selected);
      } catch {}
    }
  }, [selected, storageKey]);

  async function create() {
    const key = identity;
    const epoch = epochRef.current;
    setBusy(true);
    setError("");
    try {
      const value = await json<Terminal>(
        "/terminals",
        "POST",
        { cwd, sessionID, cols: 100, rows: 30 },
        { "Idempotency-Key": createKey.current },
      );
      createKey.current = crypto.randomUUID();
      if (identityRef.current !== key || epoch !== epochRef.current) return;
      setTerminals((previous) => [
        ...previous.filter((item) => item.id !== value.id),
        value,
      ]);
      setSelected(value.id);
      setTerminal(value);
    } catch (error) {
      if (identityRef.current === key && epoch === epochRef.current)
        setError(errorText(error));
    } finally {
      if (identityRef.current === key && epoch === epochRef.current)
        setBusy(false);
    }
  }
  async function send(text: string, clear = false) {
    if (
      !terminal ||
      terminal.status !== "running" ||
      !text ||
      deliveryUnknown
    )
      return;
    const key = identity,
      submitted = input;
    const epoch = epochRef.current;
    if (!inputQueue.enqueue(text)) {
      setError(t("Shell input queue is full. Wait for pending input to finish before typing.", "入力の待ちがいっぱいです。先の入力が終わるまで待ってください。"));
      return;
    }
    setError("");
    if (clear && key === identityRef.current && epoch === epochRef.current)
      setInput((current) => (current === submitted ? "" : current));
    renderer.current?.scrollToBottom();
  }
  sendRawRef.current = sendRaw;
  useEffect(() => {
    const element = output.current;
    if (!element || !visible || !terminal) return;
    const target = terminal.id,
      key = identity,
      epoch = epochRef.current;
    const colors = () => {
      const style = getComputedStyle(document.documentElement);
      return {
        background: style.getPropertyValue("--cc-bg").trim(),
        foreground: style.getPropertyValue("--cc-text").trim(),
        cursor: style.getPropertyValue("--cc-text").trim(),
        selectionBackground: style.getPropertyValue("--cc-accent-soft").trim(),
      };
    };
    const style = getComputedStyle(document.documentElement);
    const metrics = terminalFontMetrics();
    const view = new XTerm({
      cols: terminal.cols,
      rows: terminal.rows,
      fontFamily: style.getPropertyValue("--cc-font-code").trim(),
      fontSize: metrics.fontSize,
      lineHeight: metrics.lineHeight / metrics.fontSize,
      screenReaderMode: true,
      scrollback: 5000,
      disableStdin:
        !capture || terminal.status !== "running" || deliveryUnknown,
      theme: colors(),
    });
    const fit = new FitAddon();
    view.loadAddon(fit);
    view.open(element);
    renderer.current = view;
    renderedSnapshot.current = "";
    const data = view.onData((text) => {
      if (
        !isXtermFocusReport(text) &&
        identityRef.current === key &&
        epochRef.current === epoch &&
        terminalRef.current?.id === target
      )
        sendRawRef.current(text);
    });
    let timer: ReturnType<typeof setTimeout>;
    let disposed = false;
    let dimensions = "";
    const resize = () => {
      clearTimeout(timer);
      timer = setTimeout(() => {
        if (disposed || !element.clientWidth || !element.clientHeight) return;
        fit.fit();
        const cols = Math.max(20, Math.min(500, view.cols)),
          rows = Math.max(5, Math.min(300, view.rows));
        if (view.cols !== cols || view.rows !== rows) view.resize(cols, rows);
        const size = cols + "x" + rows;
        if (size === dimensions || terminalRef.current?.status !== "running")
          return;
        dimensions = size;
        void json(
          "/terminals/" + encodeURIComponent(target) + "/resize",
          "POST",
          { cols, rows },
        ).catch((error) => {
          if (
            !disposed &&
            identityRef.current === key &&
            epochRef.current === epoch
          )
            setError(errorText(error));
        });
      }, 150);
    };
    const observer = new ResizeObserver(resize);
    observer.observe(element);
    resize();
    const applyFont = () => {
      const next = terminalFontMetrics();
      const ratio = next.lineHeight / next.fontSize;
      if (
        next.fontSize === view.options.fontSize &&
        Math.abs((view.options.lineHeight || 1) - ratio) < 0.0001
      )
        return;
      view.options.fontSize = next.fontSize;
      view.options.lineHeight = ratio;
      view.refresh(0, Math.max(0, view.rows - 1));
      resize();
    };
    relayout.current = applyFont;
    const theme = new MutationObserver(() => {
      view.options.theme = colors();
    });
    theme.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["data-theme"],
    });
    return () => {
      disposed = true;
      clearTimeout(timer);
      observer.disconnect();
      theme.disconnect();
      data.dispose();
      view.dispose();
      if (renderer.current === view) {
        renderer.current = undefined;
        renderedSnapshot.current = "";
      }
      if (relayout.current === applyFont) relayout.current = () => {};
    };
  }, [visible, terminal?.id, identity, deliveryUnknown]);
  useEffect(() => {
    const onTextSize = () => relayout.current();
    window.addEventListener(TEXT_SIZE_EVENT, onTextSize);
    return () => window.removeEventListener(TEXT_SIZE_EVENT, onTextSize);
  }, []);
  useEffect(() => {
    if (renderer.current)
      renderer.current.options.disableStdin =
        !capture || terminal?.status !== "running" || deliveryUnknown;
  }, [capture, terminal?.status, deliveryUnknown]);
  useEffect(() => {
    const view = renderer.current;
    if (!view || !terminal || !visible) return;
    const next = terminal.output,
      previous = renderedSnapshot.current;
    if (next === previous) return;
    if (next.startsWith(previous)) view.write(next.slice(previous.length));
    else {
      view.reset();
      view.write(next);
    }
    renderedSnapshot.current = next;
  }, [terminal?.output, terminal?.id, visible, identity]);

  return (
    <div className="shell-panel">
      <div className="pane-heading">
        <h2>{t("Shell", "シェル")}</h2>
        <div>
          <button
            className="icon"
            aria-label={t("Refresh shell list", "シェル一覧を更新")}
            disabled={busy}
            onClick={() => void list()}
          >
            <RefreshCw size={14} />
          </button>
          {terminal && <button
            className="icon"
            aria-label={t("New shell", "新しいシェル")}
            disabled={busy}
            onClick={() => void create()}
          >
            <Plus size={15} />
          </button>}
        </div>
      </div>
      <p className="capability-note">
        {t("Shells run on the server. Hiding this pane keeps them running.", "シェルはサーバー上で実行されます。この画面を閉じても動作は続きます。")}
      </p>
      {visible && <EnvironmentSetupPanel key={identity} cwd={cwd} sessionID={sessionID} canUseCommand={terminal?.status === "running" && !deliveryUnknown} shellInput={input} onUseCommand={setInput} />}
      {visible && <IsolatedCommandPanel key={identity} cwd={cwd} sessionID={sessionID} server={server} />}
      {error && !deliveryUnknown && (
        <p className="field-error" role="alert">
          {t(error, error === "Shell input queue is full. Wait for pending input to finish before typing." ? "シェルの入力待ちがいっぱいです。待機中の入力が完了してから入力してください。" : error)}
        </p>
      )}
      <ShellDeliveryNotice identity={activeShellIdentity} />
      {terminalListLoaded &&
        unknownDeliveryLedger()
          .listFor(identity)
          .map(([key]) => {
            const [, terminalID] = JSON.parse(key) as [string, string];
            if (
              terminalID === (terminal?.id || selected) ||
              terminals.some((item) => item.id === terminalID)
            )
              return null;
            return (
              <ShellDeliveryNotice
                key={key}
                identity={key}
                unavailable
                terminalLabel={terminalID.slice(0, 8)}
              />
            );
          })}
      {terminals.length > 0 && (
        <select
          aria-label={t("Select shell", "シェルを選択")}
          value={selected}
          onChange={(event) => {
            const value = terminals.find(
              (item) => item.id === event.target.value,
            );
            setSelected(event.target.value);
            setTerminal(value);
            setConfirmStop(false);
          }}
        >
          {terminals.map((item, index) => (
            <option key={item.id} value={item.id}>
              {t(`Shell ${index + 1}`, `シェル ${index + 1}`)} · {shellStatus(item.status)} · {item.id.slice(0, 8)}
            </option>
          ))}
        </select>
      )}
      {terminal ? (
        <>
          <div className="shell-status">
            <span>
              {shellStatus(terminal.status)} · {terminal.cols}×{terminal.rows}
            </span>
            <label>
              <input
                type="checkbox"
                checked={capture}
                onChange={(event) => setCapture(event.target.checked)}
              />
              {t("Type in terminal (send keys immediately)", "ターミナルへ直接入力（キーを即時送信）")}
            </label>
            <button
              className="icon"
              aria-label={t("Stop shell", "シェルを停止")}
              disabled={terminal.status !== "running" || busy}
              onClick={() => setConfirmStop(true)}
            >
              <Square size={12} />
            </button>
          </div>
          {confirmStop && (
            <div
              className="git-confirm"
              role="region"
              aria-label={t("Confirm shell stop", "シェルの停止を確認")}
            >
              <p>{t("Stop this shell and its running foreground command?", "このシェルと実行中のフォアグラウンドコマンドを停止しますか？")}</p>
              <div>
                <button
                  className="secondary"
                  onClick={() => setConfirmStop(false)}
                >
                  {t("Cancel", "キャンセル")}
                </button>
                <button
                  className="primary"
                  disabled={busy}
                  onClick={async () => {
                    const targetIdentity = identity;
                    const epoch = epochRef.current;
                    setBusy(true);
                    try {
                      const value = await json<Terminal>(
                        `/terminals/${encodeURIComponent(terminal.id)}`,
                        "DELETE",
                      );
                      if (
                        targetIdentity !== identityRef.current ||
                        epoch !== epochRef.current
                      )
                        return;
                      setTerminal(value);
                      setTerminals((items) =>
                        items.map((item) =>
                          item.id === value.id ? value : item,
                        ),
                      );
                      setConfirmStop(false);
                    } catch (error) {
                      if (
                        targetIdentity === identityRef.current &&
                        epoch === epochRef.current
                      )
                        setError(errorText(error));
                    } finally {
                      if (
                        targetIdentity === identityRef.current &&
                        epoch === epochRef.current
                      )
                        setBusy(false);
                    }
                  }}
                >
                  {t("Stop shell", "シェルを停止")}
                </button>
              </div>
            </div>
          )}
          {terminal.truncated && (
            <p className="capability-note">
              {t("Earlier output exceeded the server buffer and is no longer available.", "以前の出力はサーバーのバッファ容量を超えたため、表示できません。")}
            </p>
          )}
          <div
            className="terminal-emulator"
            ref={output}
            role="region"
            aria-label={t("Interactive shell", "対話型シェル")}
          />
          <form
            className="shell-input"
            onSubmit={(event) => {
              event.preventDefault();
              void send(input + "\r", true);
            }}
          >
            <textarea
              aria-label={t("Shell input", "シェルへの入力")}
              value={input}
              disabled={terminal.status !== "running" || deliveryUnknown}
              maxLength={16000}
              onChange={(event) => setInput(event.target.value)}
              placeholder={t("Enter a command or response…", "コマンドまたは応答を入力…")}
            />
            <div>
              <button
                type="button"
                className="secondary"
                disabled={busy || terminal.status !== "running"}
                onClick={() => void send("\u0003")}
              >
                {t("Interrupt", "割り込み")}
              </button>
              <button
                className="primary"
                disabled={
                  busy || !input || terminal.status !== "running" || deliveryUnknown
                }
              >
                {busy ? t("Sending…", "送信中…") : t("Send input", "入力を送信")}
              </button>
            </div>
          </form>
          <ShellInputQueueStatus queue={inputQueue} />
        </>
      ) : (
        <div className="empty-state">
          <h2>{t("No active shell", "実行中のシェルはありません")}</h2>
          <p>{t("Create a server-owned shell in this workspace.", "この作業スペースにサーバー管理のシェルを作成します。")}</p>
          <button
            className="secondary"
            disabled={busy}
            onClick={() => void create()}
          >
            <Plus size={14} />
            {t("New shell", "新しいシェル")}
          </button>
        </div>
      )}
    </div>
  );
}
