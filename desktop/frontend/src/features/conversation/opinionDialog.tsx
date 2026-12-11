import { useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Search, X } from "lucide-react";
import { json } from "../../api";
import { useI18n } from "../../i18n";
import { MarkdownMessage } from "./MarkdownMessage";
import {
  isOpinionSelectionValid,
  normalizeOpinionItems,
  OPINION_MODEL_LIMIT,
  opinionQuestion,
  opinionRequestBody,
  selectableOpinionModels,
  splitOpinionModels,
  toggleOpinionModel,
  type OpinionItem,
  type OpinionModelChoice,
  type OpinionResultView,
} from "./opinion";

function errorText(reason: unknown) {
  return reason instanceof Error ? reason.message : String(reason);
}

function OpinionModelOption({
  model,
  checked,
  atLimit,
  disabled,
  onToggle,
}: {
  model: OpinionModelChoice;
  checked: boolean;
  atLimit: boolean;
  disabled: boolean;
  onToggle: () => void;
}) {
  return (
    <label className={`opinion-model${checked ? " is-checked" : ""}${atLimit ? " is-limit" : ""}`}>
      <input
        type="checkbox"
        className="opinion-model-check"
        checked={checked}
        disabled={atLimit || disabled}
        onChange={onToggle}
      />
      <span className="opinion-model-copy">
        <span className="opinion-model-name">{model.name}</span>
        <small className="opinion-model-group">{model.group}</small>
      </span>
    </label>
  );
}

/**
 * Asks 1-3 other models for a second opinion on one reply. The question is
 * editable and the results stay in this dialog; nothing is added to the
 * conversation, and each result can be quoted back into the composer.
 */
export function SecondOpinionDialog({
  seq,
  request,
  reply,
  models,
  currentModel,
  onQuote,
  onClose,
}: {
  seq: number;
  request: string;
  reply: string;
  models: OpinionModelChoice[];
  currentModel: string;
  onQuote: (text: string) => void;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const dialog = useRef<HTMLDialogElement>(null);
  const filterID = useId();
  const previousFocus = useRef<HTMLElement | null>(null);
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const options = useMemo(() => selectableOpinionModels(models, currentModel), [models, currentModel]);
  const [selected, setSelected] = useState<string[]>([]);
  const [query, setQuery] = useState("");
  const { pinned, matches } = useMemo(() => splitOpinionModels(options, selected, query), [options, selected, query]);
  const [question, setQuestion] = useState(() => opinionQuestion(request, reply));
  const [state, setState] = useState<"idle" | "asking" | "done">("idle");
  const [results, setResults] = useState<OpinionResultView[]>([]);
  const [error, setError] = useState("");

  useEffect(() => {
    const node = dialog.current;
    if (!node) return;
    previousFocus.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    node.showModal();
    return () => {
      if (node.open) node.close();
      previousFocus.current?.focus?.();
    };
  }, []);

  const valid = isOpinionSelectionValid(selected) && question.trim().length > 0;

  const ask = async () => {
    if (!valid || state === "asking") return;
    setState("asking");
    setError("");
    setResults([]);
    try {
      const result = await json<{ items: OpinionItem[] | null }>("/opinion", "POST", opinionRequestBody(question, selected));
      setResults(normalizeOpinionItems(result.items));
      setState("done");
    } catch (reason) {
      setError(errorText(reason) || t("Could not get a second opinion.", "セカンドオピニオンを取得できませんでした。"));
      setState("idle");
    }
  };

  return createPortal(
    <dialog
      ref={dialog}
      className="opinion-dialog"
      aria-labelledby="opinion-title"
      data-message-seq={seq}
      onCancel={(event) => {
        event.preventDefault();
        closeRef.current();
      }}
      onClick={(event) => {
        if (event.target !== event.currentTarget) return;
        const rect = event.currentTarget.getBoundingClientRect();
        if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) closeRef.current();
      }}
    >
      <header className="opinion-header">
        <h2 id="opinion-title">{t("Second opinion", "セカンドオピニオン")}</h2>
        <button type="button" className="message-action-button" aria-label={t("Close", "閉じる")} title={t("Close", "閉じる")} onClick={onClose}>
          <X size={15} aria-hidden="true" />
        </button>
      </header>
      <p className="opinion-note">
        {t("Asks another model to review this reply. Nothing is added to the conversation.", "別のモデルにこの回答をレビューさせます。会話には追加されません。")}
      </p>

      <fieldset className="opinion-models">
        <legend>{t("Models (choose 1 to 3)", "モデル（1〜3 個選択）")}</legend>
        {options.length === 0 ? (
          <p className="opinion-note">{t("No other models are available.", "他のモデルがありません。")}</p>
        ) : (
          <>
            <div className="opinion-filter-row">
              <label className="opinion-filter-label" htmlFor={`${filterID}-model-filter`}>
                {t("Filter models", "モデルを絞り込む")}
              </label>
              <div className="opinion-filter">
                <Search size={14} aria-hidden="true" />
                <input
                  id={`${filterID}-model-filter`}
                  type="search"
                  value={query}
                  spellCheck={false}
                  autoComplete="off"
                  placeholder={t("Name or provider…", "名前またはプロバイダー…")}
                  onChange={(event) => setQuery(event.target.value)}
                />
              </div>
            </div>
            {pinned.length > 0 ? (
              <>
                <span className="opinion-model-section">{t("Selected", "選択中")}</span>
                <div className="opinion-model-list">
                  {pinned.map((model) => (
                    <OpinionModelOption
                      key={model.id}
                      model={model}
                      checked
                      atLimit={false}
                      disabled={state === "asking"}
                      onToggle={() => setSelected((current) => toggleOpinionModel(current, model.id))}
                    />
                  ))}
                </div>
              </>
            ) : null}
            {matches.length > 0 ? (
              <div className="opinion-model-list">
                {matches.map((model) => (
                  <OpinionModelOption
                    key={model.id}
                    model={model}
                    checked={false}
                    atLimit={selected.length >= OPINION_MODEL_LIMIT}
                    disabled={state === "asking"}
                    onToggle={() => setSelected((current) => toggleOpinionModel(current, model.id))}
                  />
                ))}
              </div>
            ) : matches.length === 0 && query.trim() ? (
              <p className="opinion-model-empty">{t("No models match", "一致するモデルがありません")}</p>
            ) : null}
          </>
        )}
      </fieldset>

      <label className="opinion-question">
        <span>{t("Question to send", "送る質問")}</span>
        <textarea
          value={question}
          spellCheck={false}
          rows={6}
          disabled={state === "asking"}
          onChange={(event) => setQuestion(event.target.value)}
        />
      </label>

      {error ? <p className="field-error" role="alert">{error}</p> : null}

      <div className="opinion-actions">
        <button type="button" className="secondary" onClick={onClose}>{t("Close", "閉じる")}</button>
        <button type="button" className="primary" disabled={!valid || state === "asking"} onClick={() => void ask()}>
          {state === "asking" ? t("Asking…", "問い合わせ中…") : t("Ask", "問い合わせ")}
        </button>
      </div>

      {state === "asking" ? <p className="opinion-note" role="status">{t("Waiting for the models…", "モデルの回答を待っています…")}</p> : null}

      {results.length > 0 ? (
        <section className="opinion-results" aria-label={t("Second opinion results", "セカンドオピニオンの結果")}>
          {results.map((item, index) => (
            <article className="opinion-result" key={`${item.model}-${index}`}>
              <header className="opinion-result-head">
                <strong>{item.model || t("A model", "あるモデル")}</strong>
                {item.content ? (
                  <button type="button" className="message-action-button" onClick={() => { onQuote(item.content); closeRef.current(); }}>
                    {t("Quote into reply", "引用して返信")}
                  </button>
                ) : null}
              </header>
              {item.error ? (
                <p className="field-error" role="alert">{item.error}</p>
              ) : item.content ? (
                <MarkdownMessage content={item.content} />
              ) : (
                <p className="opinion-note">{t("No answer was returned.", "回答が返されませんでした。")}</p>
              )}
            </article>
          ))}
        </section>
      ) : state === "done" && !error ? (
        <p className="opinion-note" role="status">{t("No results were returned.", "結果が返されませんでした。")}</p>
      ) : null}
    </dialog>,
    document.body,
  );
}
