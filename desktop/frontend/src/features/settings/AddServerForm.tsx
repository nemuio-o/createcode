import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import { openExternalURL } from "../../externalURL";
import { useI18n } from "../../i18n";
import { authorizationValue, splitCommand } from "./extensionsModel";
import type { NewServer, RecommendedServer } from "./extensionsModel";

type Pair = { id: number; name: string; value: string };

/** Adds a server by URL or by command. Sending the form is the consent to exactly what it shows. */
export function AddServerForm({ preset, busy, onAdd, onCancel }: {
  /** A known service that needs a key: its name and address are filled in. */
  preset?: RecommendedServer;
  busy: boolean;
  /** Resolves to an error to show, or "" when it was added. */
  onAdd: (server: NewServer) => Promise<string>;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  const [name, setName] = useState(preset?.name ?? "");
  const [kind, setKind] = useState<"url" | "command">("url");
  const [url, setURL] = useState(preset?.url ?? "");
  const [command, setCommand] = useState("");
  const [key, setKey] = useState("");
  const [pairs, setPairs] = useState<Pair[]>([]);
  const [error, setError] = useState("");
  const nextId = useRef(1);
  const first = useRef<HTMLInputElement>(null);
  useEffect(() => { first.current?.focus(); }, []);

  const remote = kind === "url";
  const parts = splitCommand(command);
  const ready = !!name.trim() && (remote ? !!url.trim() && (!preset || !!key.trim()) : parts.length > 0);
  const pairName = remote ? t("Header name", "ヘッダー名") : t("Variable name", "変数名");
  const setPair = (id: number, part: Partial<Pair>) => setPairs((all) => all.map((pair) => pair.id === id ? { ...pair, ...part } : pair));

  return <form className="pv-form ext-form" aria-label={preset ? t(`Add ${preset.name}`, `${preset.name} を追加`) : t("Add your own", "自分で追加")} onSubmit={(event) => {
    event.preventDefault();
    if (busy || !ready) return;
    setError("");
    const extra = Object.fromEntries(pairs.filter((pair) => pair.name.trim()).map((pair) => [pair.name.trim(), pair.value]));
    const server: NewServer = remote
      ? { name: name.trim(), url: url.trim(), headers: { ...extra, ...(key.trim() ? { Authorization: authorizationValue(key) } : {}) } }
      : { name: name.trim(), command: parts[0], args: parts.slice(1), env: extra };
    void onAdd(server).then((problem) => { if (problem) setError(problem); });
  }}>
    <h4>{preset ? t(`Add ${preset.name}`, `${preset.name} を追加`) : t("Add your own", "自分で追加")}</h4>
    {!preset && <>
      <label className="pv-field">{t("Name", "名前")}
        <input ref={first} maxLength={64} autoComplete="off" value={name} disabled={busy} onChange={(event) => setName(event.target.value)} />
      </label>
      <fieldset className="ext-kind">
        <legend>{t("How to connect", "つなぎ方")}</legend>
        <label><input type="radio" name="mcp-kind" checked={remote} disabled={busy} onChange={() => { setKind("url"); setPairs([]); }} />{t("URL", "URL")}</label>
        <label><input type="radio" name="mcp-kind" checked={!remote} disabled={busy} onChange={() => { setKind("command"); setPairs([]); setKey(""); }} />{t("Command", "コマンド")}</label>
      </fieldset>
    </>}
    {remote ? <>
      {preset ? <p className="pv-note">{url}</p> : <label className="pv-field">{t("Server URL", "サーバーのURL")}
        <input type="url" autoComplete="off" spellCheck={false} placeholder="https://mcp.example.com/mcp" value={url} disabled={busy} onChange={(event) => setURL(event.target.value)} />
      </label>}
      <label className="pv-field">{preset ? t("Access token", "アクセストークン") : t("Access token (only if the service gives you one)", "アクセストークン（サービスから受け取った場合だけ）")}
        <input ref={preset ? first : undefined} type="password" autoComplete="new-password" spellCheck={false} value={key} disabled={busy} onChange={(event) => setKey(event.target.value)} />
      </label>
      {preset?.keyURL && <div className="pv-actions"><button type="button" className="text-button" onClick={() => openExternalURL(preset.keyURL!)}>{t(`Create a token at ${preset.name}`, `${preset.name} でトークンを作る`)}</button></div>}
    </> : <label className="pv-field">{t("Command", "コマンド")}
      <input autoComplete="off" spellCheck={false} placeholder="npx -y @example/mcp-server" value={command} disabled={busy} onChange={(event) => setCommand(event.target.value)} />
    </label>}
    {!preset && <div className="ext-pairs" role="group" aria-label={remote ? t("Other headers", "ほかのヘッダー") : t("Environment variables", "環境変数")}>
      {pairs.map((pair) => <div className="ext-pair" key={pair.id}>
        <input aria-label={pairName} placeholder={remote ? "X-API-Key" : "API_KEY"} autoComplete="off" spellCheck={false} value={pair.name} disabled={busy} onChange={(event) => setPair(pair.id, { name: event.target.value })} />
        <input type="password" aria-label={t(`Value of ${pair.name || pairName}`, `${pair.name || pairName} の値`)} placeholder={t("Value", "値")} autoComplete="new-password" spellCheck={false} value={pair.value} disabled={busy} onChange={(event) => setPair(pair.id, { value: event.target.value })} />
        <button type="button" className="icon" aria-label={t(`Remove ${pair.name || pairName}`, `${pair.name || pairName} を外す`)} disabled={busy} onClick={() => setPairs((all) => all.filter((item) => item.id !== pair.id))}><X size={14} aria-hidden="true" /></button>
      </div>)}
      <button type="button" className="text-button" disabled={busy} onClick={() => setPairs((all) => [...all, { id: nextId.current++, name: "", value: "" }])}>{remote ? t("Add a header", "ヘッダーを足す") : t("Add an environment variable", "環境変数を足す")}</button>
    </div>}
    <p className="pv-note">{remote
      ? t("The agent's requests, and the token if you enter one, are sent to this URL. Values are stored on this server only.", "エージェントの依頼と、入力したトークンを、このURLへ送ります。値はこのサーバーにだけ保存します。")
      : t("This command runs on the CreateCode server with your user permissions. Add only commands you trust. Values are stored on this server only.", "このコマンドは、CreateCode のサーバー上であなたのユーザー権限で動きます。信頼できるものだけを追加してください。値はこのサーバーにだけ保存します。")}</p>
    {error && <p className="pv-result" role="alert">{error}</p>}
    <div className="pv-actions">
      <button type="submit" className="primary" disabled={busy || !ready}>{busy ? t("Adding…", "追加中…") : remote ? t("Add", "追加") : t("Add and allow to run", "実行を許可して追加")}</button>
      <button type="button" className="secondary" disabled={busy} onClick={onCancel}>{t("Cancel", "キャンセル")}</button>
    </div>
  </form>;
}
