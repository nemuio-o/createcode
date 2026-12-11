import { useEffect, useState } from "react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import {
  behaviourChanges,
  editorCommandIssue,
  firstFileFromTree,
} from "./behaviourModel";
import { useBehaviourSettings } from "./useBehaviourSettings";

const editorExamples = [
  { command: "code", label: ["Visual Studio Code", "Visual Studio Code"] },
  { command: "cursor", label: ["Cursor", "Cursor"] },
  { command: "notepad++", label: ["Notepad++", "Notepad++"] },
  { command: "code -g", label: ["Visual Studio Code, open at a line", "Visual Studio Code（行指定）"] },
] as const;

/**
 * The command "Open in editor" and the related handover tool use on the server.
 * Validation is mirrored from the server so obvious mistakes are caught before
 * the round trip; server-side errors from a save are shown beside the field.
 * "Test" opens a file inside the current workspace through
 * POST /api/v1/open-in-editor.
 */
export function EditorSettings({ cwd }: { cwd: string }) {
  const { t } = useI18n();
  const settings = useBehaviourSettings(cwd);
  const [command, setCommand] = useState("");
  const [initialised, setInitialised] = useState(false);
  const [testPath, setTestPath] = useState("");
  const [testing, setTesting] = useState(false);
  const [testStatus, setTestStatus] = useState("");
  const [testError, setTestError] = useState("");

  useEffect(() => {
    if (!settings.snapshot || initialised) return;
    setCommand(settings.snapshot.value.editorCommand);
    setInitialised(true);
  }, [settings.snapshot, initialised]);

  const issue = editorCommandIssue(command);
  const payload = settings.snapshot ? behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, editorCommand: command }) : {};
  const dirty = settings.snapshot ? payload.editorCommand !== undefined : false;

  async function save() {
    if (settings.saving || issue || !settings.snapshot) return;
    await settings.save(behaviourChanges(settings.snapshot.value, { ...settings.snapshot.value, editorCommand: command }));
  }

  async function testOpen() {
    if (testing) return;
    setTesting(true);
    setTestStatus("");
    setTestError("");
    try {
      let relative = testPath.trim();
      if (!relative) {
        const tree = await json<unknown>(`/files/tree?cwd=${encodeURIComponent(cwd)}&depth=2`);
        relative = firstFileFromTree(tree);
        if (!relative) {
          setTestError(t("No file was found in this workspace. Enter a relative path to test the editor.", "この作業場所にファイルが見つかりません。テストする相対パスを入力してください。"));
          return;
        }
        setTestPath(relative);
      }
      const result = await json<{ path?: string; line?: number }>("/open-in-editor", "POST", { path: relative });
      setTestStatus(t(`Asked the editor to open ${result.path || relative}.`, `${result.path || relative} をエディタで開くよう要求しました。`));
    } catch (reason) {
      setTestError(reason instanceof Error ? reason.message : String(reason));
    } finally {
      setTesting(false);
    }
  }

  const statusText = (() => {
    if (settings.saveError === "conflict") return t("Settings changed elsewhere. The latest values were loaded; review them before saving again.", "設定が別の場所で変更されています。最新の値を読み込みました。確認してから保存してください。");
    if (settings.saveError) return settings.saveError;
    if (settings.notice === "saved") return t("Saved.", "保存しました。");
    return "";
  })();

  return (
    <section className="settings-phase4" aria-label={t("Editor", "エディタ")}>
      <h3>{t("Editor", "エディタ")}</h3>
      <p className="phase4-note">
        {t(
          "The command the server runs when you choose Open in editor. It also decides how handover links open. Shell metacharacters are rejected so it cannot chain a second command.",
          "「エディタで開く」を選んだときにサーバーが実行するコマンドです。引き継ぎ文書のリンクもこれで開きます。2つ目のコマンドを続けられないよう、シェルのメタ文字は拒否されます。",
        )}
      </p>

      {settings.loading && <p className="phase4-status" role="status">{t("Loading editor settings…", "エディタの設定を読み込み中…")}</p>}
      {settings.loadError && (
        <div role="alert" className="field-error">
          <p>{t("Could not load editor settings.", "エディタの設定を読み込めませんでした。")} {settings.loadError}</p>
          <button type="button" className="secondary" onClick={settings.reload}>{t("Retry loading", "再読み込み")}</button>
        </div>
      )}

      {!settings.loading && !settings.loadError && (
        <>
          <label>
            {t("Editor command", "エディタのコマンド")}
            <input
              type="text"
              spellCheck={false}
              autoComplete="off"
              placeholder={t("Leave empty to use code", "空の場合は code を使います")}
              value={command}
              disabled={!settings.canEdit || settings.saving}
              aria-invalid={issue ? true : undefined}
              aria-describedby="editor-command-help"
              onChange={(event) => { setCommand(event.target.value); setTestStatus(""); setTestError(""); }}
            />
          </label>
          {issue === "newline" && (
            <p className="field-error" role="alert">{t("The editor command must not contain a newline.", "エディタのコマンドに改行は使えません。")}</p>
          )}
          {issue === "metacharacter" && (
            <p className="field-error" role="alert">{t("The editor command must not contain ; & | > or <.", "エディタのコマンドに ; & | > < は使えません。")}</p>
          )}
          <p className="phase4-status" id="editor-command-help">
            {t(
              "It runs on the computer that hosts the server. Leave it empty to use VS Code. Examples:",
              "サーバーを動かしているPCで実行されます。空にするとVS Codeを使います。例:",
            )}
          </p>
          <ul className="phase4-examples">
            {editorExamples.map((example) => (
              <li key={example.command}>
                <span className="phase4-code">{example.command}</span>
                <span>{t(example.label[0], example.label[1])}</span>
              </li>
            ))}
          </ul>

          <div className="phase4-actions">
            <button type="button" className="primary" disabled={settings.saving || !settings.canEdit || !!issue || !dirty} onClick={() => void save()}>
              {settings.saving ? t("Saving…", "保存中…") : t("Save", "保存")}
            </button>
            <button type="button" disabled={!dirty || settings.saving} onClick={() => setCommand(settings.snapshot?.value.editorCommand || "")}>
              {t("Discard change", "変更を取り消す")}
            </button>
          </div>
          {statusText && <p className="phase4-status" role={settings.saveError ? "alert" : "status"}>{statusText}</p>}

          <h4>{t("Test the editor", "エディタを試す")}</h4>
          <p className="phase4-status">
            {cwd
              ? t("Opens a file in the current workspace through the server, using the saved command.", "保存済みのコマンドで、現在の作業場所のファイルをサーバー経由で開きます。")
              : t("Open a conversation or project first so the test knows which workspace to use.", "テスト先の作業場所を決めるため、先に会話かプロジェクトを開いてください。")}
          </p>
          <label>
            {t("File to open (relative path)", "開くファイル（相対パス）")}
            <input
              type="text"
              spellCheck={false}
              autoComplete="off"
              placeholder={t("Leave empty to use the first file in the workspace", "空の場合は作業場所の最初のファイルを使います")}
              value={testPath}
              disabled={!cwd || testing}
              onChange={(event) => setTestPath(event.target.value)}
            />
          </label>
          <div className="phase4-actions">
            <button type="button" disabled={!cwd || testing} onClick={() => void testOpen()}>
              {testing ? t("Opening…", "開いています…") : t("Test", "テスト")}
            </button>
          </div>
          {testStatus && <p className="phase4-status is-ok" role="status">{testStatus}</p>}
          {testError && <p className="field-error" role="alert">{testError}</p>}
        </>
      )}
    </section>
  );
}
